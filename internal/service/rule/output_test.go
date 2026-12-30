package rule

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestWriteProjectsOriginalRuleTextWithoutRewriting(t *testing.T) {
	output := t.TempDir()
	content := "# 底座代码保护\n\n未经明确授权不得修改 `internal/platform/**`。"

	require.NoError(t, Write([]domain.Rule{{ID: "foundation", Name: "底座代码保护", Content: content}}, output))

	data, err := os.ReadFile(filepath.Join(output, "rules", "foundation.md"))
	require.NoError(t, err)
	require.Equal(t, content+"\n", string(data))
}

func TestApplicableToProjectRequiresExplicitTarget(t *testing.T) {
	rules := []domain.Rule{
		{ID: "shared", AffectedProjects: []string{"backend", "frontend"}},
		{ID: "backend-path", Paths: []string{"services/backend/**"}},
		{ID: "root-only", Paths: []string{"shared/contracts/**"}},
	}

	got := ApplicableToProject(rules, "backend", "services/backend")

	require.Len(t, got, 2)
	require.Equal(t, "shared", got[0].ID)
	require.Equal(t, "backend-path", got[1].ID)
}

func TestWorkspaceBacklinkReferencesResolvesRelativePathAndScopesChildPaths(t *testing.T) {
	wsRoot := t.TempDir()
	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "platform-workspace-dev")
	childSkillOut := filepath.Join(wsRoot, "services", "order", ".agents", "skills", "order-dev")

	refs, err := WorkspaceBacklinkReferences([]domain.Rule{
		{
			ID:               "repo-boundary",
			Name:             "Repository Boundary",
			Summary:          "Do not edit generated storage wrappers",
			AffectedProjects: []string{"order", "inventory"},
			Paths:            []string{"services/order/internal/repo/**", "services/inventory/internal/repo/**"},
			RouteTerms:       []string{"storage"},
		},
		{
			ID:               "whole-child",
			Name:             "Whole Child Policy",
			AffectedProjects: []string{"order"},
			Paths:            []string{"services/order/**"},
		},
	}, childSkillOut, wsSkillOut, "services/order")
	require.NoError(t, err)
	require.Len(t, refs, 2)

	require.Equal(t, "../../../../../.agents/skills/platform-workspace-dev/rules/repo-boundary.md", refs[0].Path)
	require.Equal(t, []string{"internal/repo/**"}, refs[0].Paths)

	require.Equal(t, "../../../../../.agents/skills/platform-workspace-dev/rules/whole-child.md", refs[1].Path)
	require.Empty(t, refs[1].Paths)
}

func TestApplicableToProjectSupportsGlobalWildcardAliasDotSlashAndRouteTermMatches(t *testing.T) {
	rules := []domain.Rule{
		{ID: "global-empty", Name: "Global Workspace Policy"},
		{ID: "wildcard-project", AffectedProjects: []string{"*"}},
		{ID: "alias-match", AffectedProjects: []string{"shared_kernel"}},
		{ID: "dot-slash-path", Paths: []string{"./libs/shared-kernel/pkg/**"}},
		{ID: "parent-glob", Paths: []string{"libs/**"}},
		{ID: "segment-glob", Paths: []string{"*/go.mod"}},
		{ID: "route-term-named", AffectedProjects: []string{"app-a"}, RouteTerms: []string{"shared-kernel", "gomod.sh"}},
		{ID: "route-term-generic-word", AffectedProjects: []string{"app-a"}, RouteTerms: []string{"docs", "api", "agent"}},
		{ID: "unrelated", AffectedProjects: []string{"app-b"}, Paths: []string{"apps/app-b/**"}},
	}

	gotLib := ApplicableToProject(rules, "shared-kernel", "libs/shared-kernel")
	gotLibIDs := make([]string, 0, len(gotLib))
	for _, r := range gotLib {
		gotLibIDs = append(gotLibIDs, r.ID)
	}
	require.Equal(t, []string{
		"global-empty",
		"wildcard-project",
		"alias-match",
		"dot-slash-path",
		"parent-glob",
		"route-term-named",
	}, gotLibIDs)

	// 顶层单段路径子仓可命中 */go.mod，而通用单字项目名 agent 不被 route_terms 中的 "agent" 误命中。
	gotTop := ApplicableToProject(rules, "agent", "agent")
	gotTopIDs := make([]string, 0, len(gotTop))
	for _, r := range gotTop {
		gotTopIDs = append(gotTopIDs, r.ID)
	}
	require.Equal(t, []string{
		"global-empty",
		"wildcard-project",
		"segment-glob",
	}, gotTopIDs)

	// 验证 scopePathsToChildProject 收敛 ./ 前缀与父目录/段级通配路径。
	require.Equal(t, []string{"pkg/**"}, scopePathsToChildProject([]string{"./libs/shared-kernel/pkg/**"}, "libs/shared-kernel"))
	require.Nil(t, scopePathsToChildProject([]string{"libs/**"}, "libs/shared-kernel"))
	require.Equal(t, []string{"go.mod"}, scopePathsToChildProject([]string{"*/go.mod"}, "agent"))
}

func TestApplicableToProjectDoubleStarDirectoryPrefixDoesNotFalseMatchUnrelatedProjects(t *testing.T) {
	rules := []domain.Rule{
		{ID: "dir-prefixed-billing", Paths: []string{"**/services/billing/**"}},
		{ID: "dir-prefixed-billing-docs", Paths: []string{"**/billing/docs/**"}},
		{ID: "pure-file-gomod", Paths: []string{"**/go.mod"}},
		{ID: "pure-file-proto", Paths: []string{"**/*.proto"}},
		{ID: "bare-ext-proto", Paths: []string{"*.proto"}},
		{ID: "bare-dir-prefix-glob", Paths: []string{"core-*"}},
	}

	gotCatalog := ApplicableToProject(rules, "catalog", "services/catalog")
	catalogIDs := make([]string, 0, len(gotCatalog))
	for _, r := range gotCatalog {
		catalogIDs = append(catalogIDs, r.ID)
	}
	require.Equal(t, []string{"pure-file-gomod", "pure-file-proto", "bare-ext-proto"}, catalogIDs,
		"directory-prefixed **/services/billing/** and **/billing/docs/** must never match services/catalog")

	gotBilling := ApplicableToProject(rules, "billing", "services/billing")
	billingIDs := make([]string, 0, len(gotBilling))
	for _, r := range gotBilling {
		billingIDs = append(billingIDs, r.ID)
	}
	require.Equal(t, []string{"dir-prefixed-billing", "dir-prefixed-billing-docs", "pure-file-gomod", "pure-file-proto", "bare-ext-proto"}, billingIDs)

	gotCore := ApplicableToProject(rules, "core-lib", "core-lib")
	coreIDs := make([]string, 0, len(gotCore))
	for _, r := range gotCore {
		coreIDs = append(coreIDs, r.ID)
	}
	require.Equal(t, []string{"pure-file-gomod", "pure-file-proto", "bare-ext-proto", "bare-dir-prefix-glob"}, coreIDs)

	require.Nil(t, scopePathsToChildProject([]string{"**/services/billing/**"}, "services/billing"))
	require.Equal(t, []string{"docs/**"}, scopePathsToChildProject([]string{"**/billing/docs/**"}, "services/billing"))
	require.Equal(t, []string{"**/go.mod"}, scopePathsToChildProject([]string{"**/go.mod"}, "services/catalog"))
}

func TestSyncManagedPreservesUnmanagedUserFilesAndCleansExpiredManagedRules(t *testing.T) {
	output := t.TempDir()
	rulesDir := filepath.Join(output, "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))

	// 用户自建的非受管文件与先前受管的旧规则文件共存。
	userCustomPath := filepath.Join(rulesDir, "user-custom-note.md")
	staleManagedPath := filepath.Join(rulesDir, "old-rule.md")
	require.NoError(t, os.WriteFile(userCustomPath, []byte("keep me"), 0o644))
	require.NoError(t, os.WriteFile(staleManagedPath, []byte("stale"), 0o644))

	managedFiles := []string{"SKILL.md", "rules/old-rule.md"}
	require.NoError(t, SyncManaged([]domain.Rule{{ID: "new-rule", Name: "New", Content: "# New"}}, output, managedFiles))

	require.FileExists(t, userCustomPath)
	userContent, err := os.ReadFile(userCustomPath)
	require.NoError(t, err)
	require.Equal(t, "keep me", string(userContent))
	require.NoFileExists(t, staleManagedPath)
	require.FileExists(t, filepath.Join(rulesDir, "new-rule.md"))

	// 清空全部规则时，仅删除受管规则，保留用户文件。
	require.NoError(t, SyncManaged(nil, output, []string{"rules/new-rule.md"}))
	require.NoFileExists(t, filepath.Join(rulesDir, "new-rule.md"))
	require.FileExists(t, userCustomPath)
}
