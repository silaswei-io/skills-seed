package rule

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestRepositoryPersistsRuleTextAndExplicitScope(t *testing.T) {
	seedPath := t.TempDir()
	repo := NewRepository(seedPath)
	rule := domain.Rule{
		ID:               "foundation-code",
		Name:             "底座代码保护",
		Content:          "# 底座代码保护\n\n未经明确授权不得修改。",
		Summary:          "保护受明确范围约束的代码。",
		RouteTerms:       []string{"代码边界", "修改", "代码边界"},
		AffectedProjects: []string{"backend", "frontend"},
		Paths:            []string{"shared/contracts/**"},
	}

	require.NoError(t, repo.Save(rule))

	stored, err := repo.Get(rule.ID)
	require.NoError(t, err)
	require.Equal(t, rule.Name, stored.Name)
	require.Equal(t, rule.Content, stored.Content)
	require.Equal(t, rule.Summary, stored.Summary)
	require.Equal(t, []string{"代码边界", "修改"}, stored.RouteTerms)
	require.Equal(t, rule.AffectedProjects, stored.AffectedProjects)
	require.Equal(t, rule.Paths, stored.Paths)
	require.FileExists(t, filepath.Join(seedPath, "rules", rule.ID, "RULE.md"))
	require.FileExists(t, filepath.Join(seedPath, "rules", rule.ID, "metadata.yaml"))
}

func TestRepositoryRejectsSymlinksInRules(t *testing.T) {
	parent := t.TempDir()
	secretFile := filepath.Join(parent, "secret.txt")
	require.NoError(t, os.WriteFile(secretFile, []byte("SECRET_API_KEY"), 0o600))

	seedPath := filepath.Join(parent, "repo", ".skills-seed")
	repo := NewRepository(seedPath)
	require.NoError(t, repo.Save(domain.Rule{
		ID:      "safe-rule",
		Name:    "Safe Rule",
		Content: "content",
	}))

	// 1. RULE.md 为指向外部文件的符号链接必须被拒绝。
	ruleMD := filepath.Join(seedPath, "rules", "safe-rule", "RULE.md")
	require.NoError(t, os.Remove(ruleMD))
	require.NoError(t, os.Symlink(secretFile, ruleMD))

	_, err := repo.Get("safe-rule")
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
	_, err = repo.List()
	require.Error(t, err)

	// 2. 规则目录本身为符号链接必须被 List 拒绝。
	seedPath2 := filepath.Join(parent, "repo2", ".skills-seed")
	repo2 := NewRepository(seedPath2)
	outsideDir := filepath.Join(parent, "outside-rule")
	require.NoError(t, os.MkdirAll(outsideDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath2, "rules"), 0o755))
	require.NoError(t, os.Symlink(outsideDir, filepath.Join(seedPath2, "rules", "linked-rule")))
	_, err = repo2.List()
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")

	// 3. rules 根目录本身为符号链接时，Save 必须拒绝写向外部目录。
	outsideRules := filepath.Join(parent, "outside-rules")
	require.NoError(t, os.MkdirAll(outsideRules, 0o755))
	seedPath3 := filepath.Join(parent, "repo3", ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath3, 0o755))
	require.NoError(t, os.Symlink(outsideRules, filepath.Join(seedPath3, "rules")))
	repo3 := NewRepository(seedPath3)
	err = repo3.Save(domain.Rule{ID: "escape", Name: "Escape", Content: "payload"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
	require.NoDirExists(t, filepath.Join(outsideRules, "escape"))

	// 4. 目标规则目录本身为符号链接时，Save 必须拒绝。
	err = repo2.Save(domain.Rule{ID: "linked-rule", Name: "Linked", Content: "payload"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
}
