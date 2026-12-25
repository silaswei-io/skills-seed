package sourcecode

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// Reference 描述需要由结构化索引确认的源码符号。
type Reference struct {
	Path string
	Line int
	Name string
	Kind string
}

// Catalog 是按项目相对路径组织的已解析符号目录。
type Catalog map[string][]Symbol

// Resolver 将一组源码引用解析为符号目录。
type Resolver interface {
	Resolve(ctx context.Context, projectRoot string, refs []Reference) (Catalog, error)
}

type indexContextKey struct{}

// WithIndex 将同轮已刷新的 CodeGraph 索引挂载到上下文，避免模式核验与生成阶段重复启动子进程扫描。
func WithIndex(ctx context.Context, index *codegraph.Index) context.Context {
	if ctx == nil || index == nil {
		return ctx
	}
	return context.WithValue(ctx, indexContextKey{}, index)
}

// IndexFromContext 读取上下文中挂载的当前轮 CodeGraph 索引。
func IndexFromContext(ctx context.Context) *codegraph.Index {
	if ctx == nil {
		return nil
	}
	index, _ := ctx.Value(indexContextKey{}).(*codegraph.Index)
	return index
}

type codeGraphResolver struct {
	index   *codegraph.Index
	runtime string
}

// NewResolver 创建基于配置的 CodeGraph 符号解析器（默认遵循 auto 运行时策略，优先消费上下文中的已构建索引）。
func NewResolver(runtime ...string) Resolver {
	selected := codegraph.DefaultRuntime
	if len(runtime) > 0 && strings.TrimSpace(runtime[0]) != "" {
		selected = strings.TrimSpace(runtime[0])
	}
	return codeGraphResolver{runtime: selected}
}

// NewIndexResolver 创建绑定指定内存 CodeGraph 索引的符号解析器。
func NewIndexResolver(index *codegraph.Index, runtime ...string) Resolver {
	selected := codegraph.DefaultRuntime
	if len(runtime) > 0 && strings.TrimSpace(runtime[0]) != "" {
		selected = strings.TrimSpace(runtime[0])
	}
	return codeGraphResolver{index: index, runtime: selected}
}

func (r codeGraphResolver) Resolve(ctx context.Context, projectRoot string, refs []Reference) (Catalog, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paths := referencePaths(refs)
	catalog := make(Catalog, len(paths))
	if len(paths) == 0 {
		return catalog, nil
	}

	sources := make(map[string][]byte, len(paths))
	validPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resolved, ok := resolveProjectFile(projectRoot, path)
		if !ok {
			continue
		}
		src, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		sources[path] = src
		validPaths = append(validPaths, path)
	}
	if len(validPaths) == 0 {
		return catalog, nil
	}

	activeIndex := r.index
	if activeIndex == nil {
		activeIndex = IndexFromContext(ctx)
	}

	var missingPaths []string
	if activeIndex != nil {
		covered := indexedPathSet(activeIndex)
		nodesByPath := groupNodesByPath(activeIndex)
		importedPaths := importedTargetPathSet(activeIndex)
		for _, path := range validPaths {
			if covered[path] {
				if symbols := nodesToSymbols(nodesByPath[path], sources[path]); len(symbols) > 0 {
					if importedPaths[path] {
						for i := range symbols {
							symbols[i].FileHasExternalImporters = true
						}
					}
					catalog[path] = symbols
					continue
				}
				if _, contractNodes, ok := codegraph.ParseContractFile(path, sources[path]); ok && len(contractNodes) > 0 {
					if symbols := nodesToSymbols(contractNodes, sources[path]); len(symbols) > 0 {
						catalog[path] = symbols
					}
				}
				continue
			}
			missingPaths = append(missingPaths, path)
		}
	} else {
		missingPaths = validPaths
	}

	if len(missingPaths) > 0 {
		// 优先使用纯 Go 轻量解析器处理通用 IDL 契约文件，跳过确定无 AST 符号的模板/声明式文件，避免无意义的 Node 子进程开销。
		var scanPaths []string
		for _, path := range missingPaths {
			if _, contractNodes, ok := codegraph.ParseContractFile(path, sources[path]); ok && len(contractNodes) > 0 {
				if symbols := nodesToSymbols(contractNodes, sources[path]); len(symbols) > 0 {
					catalog[path] = symbols
				}
				continue
			}
			if !shouldResolveBareFileSymbols(path) {
				continue
			}
			scanPaths = append(scanPaths, path)
		}
		if len(scanPaths) > 0 {
			scanned, err := scanIsolatedReferences(ctx, scanPaths, sources, r.runtime)
			if err != nil {
				return nil, err
			}
			nodesByPath := groupNodesByPath(scanned)
			importedPaths := importedTargetPathSet(scanned)
			for _, path := range scanPaths {
				if symbols := nodesToSymbols(nodesByPath[path], sources[path]); len(symbols) > 0 {
					if importedPaths[path] {
						for i := range symbols {
							symbols[i].FileHasExternalImporters = true
						}
					}
					catalog[path] = symbols
				}
			}
		}
	}

	// 对无 AST/IDL 结构化符号的文件（如 .tpl/.tmpl/.sql/.api 及普通声明式配置），
	// 使用与入库校验一致的 line±3 词元窗口核验模式证据符号并记录为零符号锚点，
	// 防止声明式/模板仓已核验的具名证据在生成渲染阶段被 VerifyEvidenceLocations 误裁剪流失。
	resolveZeroSymbolAnchors(catalog, validPaths, sources, refs)

	return catalog, nil
}

func resolveZeroSymbolAnchors(catalog Catalog, validPaths []string, sources map[string][]byte, refs []Reference) {
	if len(validPaths) == 0 || len(refs) == 0 {
		return
	}
	refsByPath := make(map[string][]Reference)
	for _, ref := range refs {
		path := normalizeReferencePath(ref.Path)
		name := strings.TrimSpace(ref.Name)
		if path == "" || name == "" || ref.Line < 1 {
			continue
		}
		refsByPath[path] = append(refsByPath[path], ref)
	}
	for _, path := range validPaths {
		if HasStructuredSymbols(catalog[path]) {
			continue
		}
		pathRefs := refsByPath[path]
		if len(pathRefs) == 0 {
			continue
		}
		src := sources[path]
		if len(src) == 0 {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
		seen := make(map[string]bool, len(pathRefs))
		var anchors []Symbol
		for _, ref := range pathRefs {
			name := strings.TrimSpace(ref.Name)
			matchedLine, ok := MatchZeroSymbolLineWindow(lines, ref.Line, name)
			if !ok {
				continue
			}
			kind := strings.TrimSpace(ref.Kind)
			if kind == "" {
				kind = "file"
			}
			key := fmt.Sprintf("%s\x00%s\x00%d", name, strings.ToLower(kind), matchedLine)
			if seen[key] {
				continue
			}
			seen[key] = true
			anchors = append(anchors, Symbol{
				Name:             name,
				Kind:             kind,
				Line:             matchedLine,
				ZeroSymbolAnchor: true,
			})
		}
		if len(anchors) > 0 {
			catalog[path] = anchors
		}
	}
}

func importedTargetPathSet(index *codegraph.Index) map[string]bool {
	set := make(map[string]bool)
	if index == nil {
		return set
	}
	for _, dep := range index.Dependencies {
		src := normalizeReferencePath(dep.Source)
		dst := normalizeReferencePath(dep.Target)
		if dst != "" && dst != src {
			set[dst] = true
		}
	}
	return set
}

func indexedPathSet(index *codegraph.Index) map[string]bool {
	set := make(map[string]bool)
	if index == nil {
		return set
	}
	for _, f := range index.Files {
		if p := normalizeReferencePath(f.Path); p != "" {
			set[p] = true
		}
	}
	for _, p := range index.Unindexed {
		if norm := normalizeReferencePath(p); norm != "" {
			set[norm] = true
		}
	}
	for _, n := range index.Nodes {
		if p := normalizeReferencePath(n.Path); p != "" {
			set[p] = true
		}
	}
	return set
}

func groupNodesByPath(index *codegraph.Index) map[string][]codegraph.Node {
	byPath := make(map[string][]codegraph.Node)
	if index == nil {
		return byPath
	}
	for _, node := range index.Nodes {
		if p := normalizeReferencePath(node.Path); p != "" {
			byPath[p] = append(byPath[p], node)
		}
	}
	return byPath
}

// scanIsolatedReferences 在独立临时沙箱目录中扫描未命中内存索引的少量引用文件，
// 保证只读校验不会在目标仓库根隐式创建或污染 .codegraph 目录。
func scanIsolatedReferences(ctx context.Context, paths []string, sources map[string][]byte, runtime string) (*codegraph.Index, error) {
	scratch, err := os.MkdirTemp("", "skills-seed-resolve-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)

	for _, relPath := range paths {
		dst := filepath.Join(scratch, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, sources[relPath], 0o600); err != nil {
			return nil, err
		}
	}
	selected := strings.TrimSpace(runtime)
	if selected == "" {
		selected = codegraph.DefaultRuntime
	}
	return codegraph.Scan(ctx, scratch, paths, selected)
}

// EvidenceReferences 返回模式证据中的符号引用。
func EvidenceReferences(values []domain.PatternEvidenceLocation) []Reference {
	refs := make([]Reference, 0, len(values))
	for _, value := range values {
		refs = append(refs, Reference{Path: value.Path, Line: value.Line, Name: value.Symbol, Kind: value.Kind})
	}
	return refs
}

// UtilityReferences 返回工具函数中的符号引用。
func UtilityReferences(values []domain.UtilityFunction) []Reference {
	refs := make([]Reference, 0, len(values))
	for _, value := range values {
		path, line := splitLocation(value.File)
		refs = append(refs, Reference{Path: path, Line: line, Name: value.Name, Kind: "function"})
	}
	return refs
}

// BusinessMethodReferences 返回能力入口中的符号引用。
func BusinessMethodReferences(values []domain.BusinessMethod) []Reference {
	refs := make([]Reference, 0, len(values))
	for _, value := range values {
		path, line := splitLocation(value.DisplayLocation())
		refs = append(refs, Reference{Path: path, Line: line, Name: value.Name, Kind: "function"})
	}
	return refs
}

func referencePaths(refs []Reference) []string {
	seen := map[string]bool{}
	for _, ref := range refs {
		path := normalizeReferencePath(ref.Path)
		if path == "" {
			continue
		}
		if strings.TrimSpace(ref.Name) != "" || shouldResolveBareFileSymbols(path) {
			seen[path] = true
		}
	}
	return sortedKeys(seen)
}

func shouldResolveBareFileSymbols(path string) bool {
	if !IsAnalyzable(path) || IsDeclarativeContractOrTemplate(path) || IsDocument(path) {
		return false
	}
	base := strings.ToLower(filepath.Base(filepath.ToSlash(path)))
	if buildAndDependencyFiles[base] || isDeclarativeConfig(base) {
		return false
	}
	return true
}

func normalizeReferencePath(path string) string {
	return pathx.CleanEvidenceLocationPath(path)
}

func resolveProjectFile(projectRoot, path string) (string, bool) {
	path = normalizeReferencePath(path)
	if path == "" {
		return "", false
	}
	resolved, err := projectpath.CanonicalWithinRoot(projectRoot, filepath.Join(projectRoot, filepath.FromSlash(path)))
	return resolved, err == nil
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for value := range values {
		keys = append(keys, value)
	}
	sort.Strings(keys)
	return keys
}

// EvidenceDigest 验证路径归属后读取当前内容，供已审查证据失效判断使用。
func EvidenceDigest(root, path string) (string, error) {
	resolved, ok := resolveProjectFile(root, path)
	if !ok {
		return "", fmt.Errorf("evidence leaves project: %s", path)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
