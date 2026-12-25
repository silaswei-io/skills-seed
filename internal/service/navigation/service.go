// Package navigation 将本地结构事实保存为导航快照，不写入语义学习指纹或模式库。
package navigation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/repositoryscopeconfig"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

// snapshot 同时绑定权威输入版本，避免仅因源码未变而继续投影旧约束。
type snapshot struct {
	codegraph.Index
	AuthorityRevision string `json:"authority_revision"`
}

// RefreshResult 携带刷新后的索引、刷新前快照与文件选择结果，供后续阶段复用并做签名级 diff。
type RefreshResult struct {
	Index     *codegraph.Index
	Previous  *codegraph.Index
	Changed   bool
	Hash      string
	Selection *fileanalysis.FileSelection
}

// SnapshotPath 位于持久知识目录之外，也不受运行日志清理影响。
func SnapshotPath(root string) string {
	return filepath.Join(root, codegraph.IndexDir, "navigation.json")
}

// Refresh 复用统一文件选择策略，索引只接收允许参与源码学习的精确路径。
func Refresh(ctx context.Context, cfg config.Reader, root string) (*codegraph.Index, bool, error) {
	result, err := RefreshWithDetails(ctx, cfg, root)
	if err != nil {
		return nil, false, err
	}
	return result.Index, result.Changed, nil
}

// RefreshWithDetails 刷新本地导航索引并返回旧快照和文件选择结果，避免同一次运行重复扫描。
func RefreshWithDetails(ctx context.Context, cfg config.Reader, root string) (*RefreshResult, error) {
	selection, err := fileanalysis.SelectFiles(fileanalysis.SelectOptions{Root: root, Policy: fileanalysis.NewConfiguredSelectionPolicy(cfg, root)})
	if err != nil {
		return nil, err
	}
	scanPaths := filterCodeGraphScanPaths(root, selection.Paths())
	index, err := codegraph.Scan(ctx, root, scanPaths, cfg.GetCodeGraphConfig().EffectiveRuntime())
	if err != nil {
		return nil, err
	}
	// 将仓内通用 IDL 契约文件（.proto/.graphql/.gql 及标准 OpenAPI/Swagger）从 unindexed 提升为正式符号索引。
	codegraph.MergeContractIndex(root, index)
	excludeDirs := repositoryscopeconfig.WorkspaceProjectDirs(cfg, root)
	revision, err := analyzer.EngineeringKnowledgeRevisionWithExcludes(root, excludeDirs)
	if err != nil {
		return nil, err
	}
	index.AuthorityPaths, err = analyzer.EngineeringKnowledgePathsWithExcludes(root, excludeDirs)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(snapshot{Index: *index, AuthorityRevision: revision})
	if err != nil {
		return nil, err
	}
	path := SnapshotPath(root)
	previousBytes, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var previousIndex *codegraph.Index
	if len(previousBytes) > 0 {
		var prev codegraph.Index
		if json.Unmarshal(previousBytes, &prev) == nil {
			codegraph.NormalizeIndex(&prev)
			previousIndex = &prev
		}
	}
	changed := !bytes.Equal(previousBytes, data)
	if changed {
		if err := fileio.WriteFileAtomic(path, data, 0600); err != nil {
			return nil, err
		}
	}
	return &RefreshResult{
		Index:     index,
		Previous:  previousIndex,
		Changed:   changed,
		Hash:      fmt.Sprintf("%x", sha256.Sum256(data)),
		Selection: selection,
	}, nil
}

// Hash 将生成产物绑定到已保存的本地扫描版本，查询索引不能替代生成提交。
func Hash(root string) (string, error) {
	data, err := os.ReadFile(SnapshotPath(root))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// filterCodeGraphScanPaths 在送入 CodeGraph 解析前前置剔除生成文件（含文件头 DO NOT EDIT / @generated 嗅探）、测试与夹具源码，
// 与下游模块聚合规则保持一致，避免无效符号和无解引用膨胀 .codegraph。
func filterCodeGraphScanPaths(root string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	filtered := make([]string, 0, len(paths))
	for _, path := range paths {
		if sourcecode.GeneratedFileExcludeReason(root, path) == "" {
			filtered = append(filtered, path)
		}
	}
	return filtered
}
