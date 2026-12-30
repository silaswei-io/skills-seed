package generator

import (
	"context"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/repositoryscopeconfig"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

// indexedSymbolCount 统计 CodeGraph 索引中除 file/import 外真实可查询的符号节点数。
func indexedSymbolCount(index *codegraph.Index) int {
	if index == nil || len(index.Nodes) == 0 {
		return 0
	}
	count := 0
	for _, n := range index.Nodes {
		if n.Kind == "file" || n.Kind == "import" {
			continue
		}
		if strings.TrimSpace(n.Name) == "" {
			continue
		}
		count++
	}
	return count
}

// appendNavigation 只生成查询入口，不把结构图复制成大量目录和符号页面。
// 当项目 0 索引符号时，切换为无符号导航模板以隐藏无效的 codegraph query/callers/callees 命令。
func appendNavigation(p *skillgen.Plan, index *codegraph.Index, methods []domain.BusinessMethod, authorityPaths []string, skippedBindingFiles int, hasBindingsSummary bool) {
	templateName := "project/references/code-navigation"
	if indexedSymbolCount(index) == 0 {
		templateName = "project/references/code-navigation-unindexed"
	} else if skippedBindingFiles > 0 {
		templateName = "project/references/code-navigation-bindings"
	}
	filesCount := 0
	unindexedCount := 0
	if index != nil {
		filesCount = len(index.Files)
		unindexedCount = len(index.Unindexed)
	}
	p.AddFile("references/code-navigation.md", skillgen.RelativeTemplate, templateName, struct {
		Files, Unindexed    int
		AuthorityPaths      []string
		HasBusinessMethods  bool
		SkippedBindingFiles int
		HasBindingsSummary  bool
	}{filesCount, unindexedCount, authorityPaths, len(methods) > 0, skippedBindingFiles, hasBindingsSummary})
}

// localKnowledge 只投影证据指纹仍有效的语义知识；不修改原知识或语义学习基线。
func (s *GeneratorService) localKnowledge(ctx context.Context, root string, profile *domain.ProjectProfile, patterns []domain.Pattern) (*domain.ProjectProfile, []domain.Pattern, error) {
	return s.localKnowledgeWithChanges(ctx, root, profile, patterns, nil)
}

func (s *GeneratorService) localKnowledgeWithChanges(ctx context.Context, root string, profile *domain.ProjectProfile, patterns []domain.Pattern, precomputed *fileanalysis.FileChanges) (*domain.ProjectProfile, []domain.Pattern, error) {
	current := make(map[string]bool)
	profileCurrent := false
	if s.fileTracker != nil {
		changes := precomputed
		if changes == nil {
			var err error
			changes, err = fileanalysis.PrepareCurrentChanges(ctx, s.fileTracker, s.configRepo, root, root, domain.FileAnalysisScope{}, nil)
			if err != nil {
				return nil, nil, err
			}
		}
		for _, file := range changes.Unchanged {
			current[file] = true
		}
		excludeDirs := repositoryscopeconfig.WorkspaceProjectDirs(s.configRepo, root)
		revision, err := analyzer.EngineeringKnowledgeRevisionWithExcludes(root, excludeDirs)
		if err != nil {
			return nil, nil, err
		}
		profileCurrent = changes.PreviousAnalyzedCount > 0 && !changes.HasChanges() && profile != nil && profile.AuthorityRevision == revision
	}
	if !profileCurrent {
		preservedGeneratedAt := ""
		if s.fileTracker == nil && profile != nil {
			preservedGeneratedAt = strings.TrimSpace(profile.GeneratedAt)
		}
		profile = s.fallbackProjectProfile()
		if preservedGeneratedAt != "" {
			profile.GeneratedAt = preservedGeneratedAt
		}
	}
	retained := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		if pattern.AllowsHardConstraint() {
			retained = append(retained, pattern)
			continue
		}
		valid := len(pattern.EvidenceLocations) > 0
		isSignatureRetainedStale := domain.NormalizePatternStatus(pattern.Status) == domain.PatternStatusStale && pattern.StaleReason != ""
		for _, evidence := range pattern.EvidenceLocations {
			if isSignatureRetainedStale {
				// 签名未变时保留旧知识（标记为 stale），只要证据文件仍存在且已提交基线即保留投影。
				if _, err := sourcecode.EvidenceDigest(root, evidence.Path); err != nil {
					valid = false
					break
				}
				if s.fileTracker != nil && !current[evidence.Path] {
					valid = false
					break
				}
				continue
			}
			if evidence.ContentHash != "" {
				hash, err := sourcecode.EvidenceDigest(root, evidence.Path)
				if err != nil || hash != evidence.ContentHash {
					valid = false
					break
				}
				continue
			}
			if !current[evidence.Path] {
				valid = false
				break
			}
		}
		if valid && (pattern.Source != domain.SourceLearnedCurrent || pattern.IsSemanticKnowledge()) {
			retained = append(retained, pattern)
		}
	}
	return profile, retained, nil
}
