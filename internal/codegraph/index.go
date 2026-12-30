package codegraph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// File 是索引中的结构事实，不代表业务语义已被学习。
type File struct {
	Path     string `json:"path"`
	Language string `json:"language"`
	Hash     string `json:"contentHash"`
}

// Node 保留能力检索和源码定位需要的公开字段。
type Node struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Kind                string `json:"kind"`
	Parent              string `json:"parentName,omitempty"`
	ParentKind          string `json:"parentKind,omitempty"`
	Path                string `json:"filePath"`
	Line                int    `json:"startLine"`
	EndLine             int    `json:"endLine"`
	Signature           string `json:"signature"`
	Visibility          string `json:"visibility,omitempty"`
	DeclarationHash     string `json:"declarationHash,omitempty"`
	Exported            bool   `json:"isExported,omitempty"`
	DeclarationOnly     bool   `json:"declarationOnly,omitempty"`
	TopLevelSelfInvoked bool   `json:"topLevelSelfInvoked,omitempty"`
	CrossFileInDegree   int    `json:"crossFileInDegree,omitempty"`
}

// Call 是 CodeGraph 已解析的符号调用，不将普通文件引用误认为行为调用。
type Call struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Dependency 是静态解析出的文件依赖，不保证覆盖动态业务调用。
type Dependency struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Index 是用于生成导航的快照，未索引文件必须显式展示。
type Index struct {
	AuthorityPaths []string     `json:"authority_paths,omitempty"` // 本地发现的权威来源，保持原始规则边界。
	Files          []File       `json:"files"`
	Nodes          []Node       `json:"nodes"`
	Calls          []Call       `json:"calls,omitempty"`
	Dependencies   []Dependency `json:"dependencies"`
	Unindexed      []string     `json:"unindexed"`
}

// Scan 在独立索引中同步精确路径集合，整个请求只打开一次 SDK。
func Scan(ctx context.Context, root string, paths []string, runtime string) (*Index, error) {
	data, err := invoke(ctx, root, map[string]any{"action": "scan", "paths": paths}, runtime)
	if err != nil {
		return nil, err
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("decode CodeGraph index: %w", err)
	}
	// 统一在 Scan 尾部并入通用 IDL 契约（.proto/.graphql/.gql 及标准 OpenAPI/Swagger），确保所有直调 Scan 与导航刷新的路径口径一致。
	MergeContractIndex(root, &index)
	normalizeIndex(root, &index)
	PopulateStructuralSignatures(root, &index)
	return &index, nil
}

// NormalizeIndex 补齐 SDK 未标注的语言可见性元数据。
func NormalizeIndex(index *Index) {
	if index == nil {
		return
	}
	normalizeIndex("", index)
}

// normalizeGoExports 补齐 SDK 未标注的 Go 导出方法，并校验所属父类型（receiver）的导出性。
func normalizeGoExports(index *Index) {
	if index == nil {
		return
	}
	for i := range index.Nodes {
		node := &index.Nodes[i]
		if node.Kind == "method" && strings.HasSuffix(node.Path, ".go") {
			parentType := strings.TrimSpace(node.Parent)
			if parentType == "" || node.ParentKind == "file" {
				parentType = parseGoReceiverTypeName(node.Signature)
			}
			exported := token.IsExported(node.Name)
			if exported && parentType != "" {
				exported = isExportedGoTypeName(parentType)
			}
			node.Exported = exported
		}
	}
}

func isExportedGoTypeName(raw string) bool {
	base := goBaseTypeName(raw)
	if base == "" {
		return false
	}
	return token.IsExported(base)
}

func goBaseTypeName(raw string) string {
	s := strings.TrimSpace(raw)
	for strings.HasPrefix(s, "*") || strings.HasPrefix(s, "(") {
		s = strings.TrimSpace(s[1:])
	}
	s = strings.TrimRight(s, ")")
	if bracket := strings.IndexByte(s, '['); bracket >= 0 {
		s = s[:bracket]
	}
	if dot := strings.LastIndexByte(s, '.'); dot >= 0 {
		s = s[dot+1:]
	}
	return strings.TrimSpace(s)
}

func parseGoReceiverTypeName(signature string) string {
	sig := strings.TrimSpace(signature)
	if !strings.HasPrefix(sig, "func") {
		return ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(sig, "func"))
	if !strings.HasPrefix(rest, "(") {
		return ""
	}
	closeIdx := strings.IndexByte(rest, ')')
	if closeIdx <= 1 {
		return ""
	}
	recvSpec := strings.TrimSpace(rest[1:closeIdx])
	fields := strings.Fields(recvSpec)
	if len(fields) == 0 {
		return ""
	}
	return goBaseTypeName(fields[len(fields)-1])
}

// Query 只读查询已扫描结构；调用方负责在查询前更新本地索引。
func Query(ctx context.Context, root, action string, args []string, runtime string) (json.RawMessage, error) {
	return invoke(ctx, root, map[string]any{"action": action, "args": args}, runtime)
}

// QueryReadOnly 在绝对只读模式下查询已存在的 CodeGraph 索引（专用于隔离 Git worktree 主仓回退）。
// 该入口严禁对目标根目录执行 MkdirAll、写锁文件、schema 升级、sync、compact 或删库操作。
func QueryReadOnly(ctx context.Context, root, action string, args []string, selection string) (json.RawMessage, error) {
	if !isReadOnlyQueryAction(action) {
		return nil, fmt.Errorf("CodeGraph read-only mode forbids action %q", action)
	}
	if _, err := validateReadOnlyIndexDir(root); err != nil {
		return nil, err
	}
	return invokeReadOnly(ctx, root, map[string]any{
		"action":   action,
		"args":     args,
		"readOnly": true,
	}, selection)
}

func isReadOnlyQueryAction(action string) bool {
	switch action {
	case "query", "node", "callers", "callees", "impact", "trace":
		return true
	default:
		return false
	}
}

func invoke(ctx context.Context, root string, request any, selection string) ([]byte, error) {
	if err := os.MkdirAll(filepath.Join(root, IndexDir), 0700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(root, IndexDir, "skills-seed.lock"))
	locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, ctx.Err()
	}
	defer lock.Unlock()
	return runBridge(ctx, root, request, selection)
}

func invokeReadOnly(ctx context.Context, root string, request map[string]any, selection string) ([]byte, error) {
	// 由 Go 父进程统一托管隔离 0700 快照临时目录并在返回时 defer 清理，
	// 防止 Node 子进程被信号或超时强杀时在系统临时目录残留主仓数据库副本。
	snapshotDir, err := os.MkdirTemp("", "skills-seed-cg-ro-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(snapshotDir) }()
	if runtime.GOOS != "windows" {
		_ = os.Chmod(snapshotDir, 0o700)
	}
	payload := make(map[string]any, len(request)+1)
	for k, v := range request {
		payload[k] = v
	}
	payload["snapshotDir"] = snapshotDir
	return runBridge(ctx, root, payload, selection)
}

func runBridge(ctx context.Context, root string, request any, selection string) ([]byte, error) {
	home, err := runtimeHome(ctx, selection)
	if err != nil {
		return nil, err
	}
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	bridge, err := runtimeFiles.ReadFile("bridge.cjs")
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	// -e 避免落盘桥接脚本；参数位置与脚本文件执行方式保持一致。
	cmd := exec.CommandContext(ctx, filepath.Join(home, node), "--liftoff-only", "--disable-warning=ExperimentalWarning", "-e", string(bridge), "skills-seed", home)
	cmd.Dir = root
	for _, value := range os.Environ() {
		key := value
		if eq := strings.IndexByte(value, '='); eq >= 0 {
			key = value[:eq]
		}
		if strings.EqualFold(key, "CODEGRAPH_DIR") || strings.EqualFold(key, "NODE_OPTIONS") || strings.EqualFold(key, "NODE_PATH") {
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	cmd.Env = append(cmd.Env, "CODEGRAPH_DIR="+IndexDir)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("CodeGraph: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Load 不把索引缺失伪装为空项目，也不触发 AI 或隐式全量扫描。
func Load(root string) (*Index, error) {
	data, err := os.ReadFile(filepath.Join(root, IndexDir, "navigation.json"))
	if err != nil {
		return nil, fmt.Errorf("load local navigation (run skills-seed sync first): %w", err)
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, err
	}
	normalizeIndex(root, &index)
	PopulateStructuralSignatures(root, &index)
	return &index, nil
}
