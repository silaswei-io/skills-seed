package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/repositoryscope"
	"github.com/stretchr/testify/require"
)

func TestLocaleDefaultsAndNormalization(t *testing.T) {
	require.Equal(t, i18n.DefaultLocale, DefaultToolLocale)
	require.Equal(t, i18n.LocaleEnglish, DefaultSkillsLocale)
	require.True(t, DefaultSaveRenderedPrompts)
	require.False(t, DefaultAutoDeleteRenderedPrompts)
	require.Equal(t, DefaultSaveRenderedPrompts, DefaultSaveAgentOutputs)
	require.Equal(t, DefaultAutoDeleteRenderedPrompts, DefaultAutoDeleteAgentOutputs)
	require.False(t, DefaultIncludeSkillsSeedGeneratedNotice)
	require.Equal(t, i18n.LocaleChinese, NormalizeToolLocale(""))
	require.Equal(t, i18n.LocaleEnglish, NormalizeSkillsLocale(""))
	require.Equal(t, i18n.LocaleEnglish, NormalizeToolLocale("en-US"))
	require.Equal(t, i18n.LocaleChinese, NormalizeSkillsLocale("zh-CN"))
	require.True(t, IsSupportedLocale(""))
	require.True(t, IsSupportedLocale("zh-CN"))
	require.False(t, IsSupportedLocale("fr-FR"))
}

func TestCodeGraphRuntimeDefault(t *testing.T) {
	require.Equal(t, "auto", (CodeGraphConfig{}).EffectiveRuntime())
	require.Equal(t, "external", (CodeGraphConfig{Runtime: "external"}).EffectiveRuntime())
	require.Equal(t, "embedded", (CodeGraphConfig{Runtime: "embedded"}).EffectiveRuntime())
}

func TestDefaultSkillsPathForTarget(t *testing.T) {
	require.Equal(t, ".claude/skills/skills-seed-skills", DefaultSkillsPathForTarget("claude"))
	require.Equal(t, ".agents/skills/skills-seed-skills", DefaultSkillsPathForTarget("codex"))
	require.Equal(t, ".skills/skills-seed-skills", DefaultSkillsPathForTarget("custom"))
	require.Equal(t, ".skills/skills-seed-skills", DefaultSkillsPathForTarget(""))
}

func TestLearnExcludePatterns(t *testing.T) {
	excludes := LearnExcludePatterns([]string{"vendor/**"}, []string{".agents/skills/demo", ""})

	require.Contains(t, excludes, ".git/**")
	require.Contains(t, excludes, ".skills-seed/**")
	require.Contains(t, excludes, ".claude/**")
	require.Contains(t, excludes, ".agents/**")
	require.Contains(t, excludes, "vendor/**")
	require.Contains(t, excludes, ".agents/skills/demo/**")
}

func TestDefaultExcludePatternsPreservesNestedTemplateDirsAndBlocksHiddenToolDirs(t *testing.T) {
	patterns := DefaultExcludePatterns()
	require.NotContains(t, patterns, ".*")

	scope := repositoryscope.New(patterns)
	for _, allowed := range []string{
		"app/.template/a.tpl",
		"internal/.template/handler.tpl",
		"services/api/.templates/route.tmpl",
		"pkg/.specs/schema.sql",
		".github/workflows/ci.yml",
	} {
		require.Equal(t, repositoryscope.PathClassProject, scope.Classify(allowed), "nested source/template path %s must not be excluded by default", allowed)
	}

	toolMetaPaths := []string{
		".codegraph/codegraph.db",
		"subproj/.codegraph/codegraph.db",
		".skills-seed/config.yaml",
		"subproj/.skills-seed/store/project.db",
		".skills-seed.backup/20261225/knowledge/store/documents/semantic-baseline.json",
		"subproj/.skills-seed.backup/20261225/knowledge/runtime/local-supplement.json",
		".agents/skills/demo/SKILL.md",
		"subproj/.agents/skills/demo/SKILL.md",
		".claude/skills/demo/SKILL.md",
		"subproj/.claude/skills/demo/SKILL.md",
		".skills/demo/SKILL.md",
		"subproj/.skills/demo/SKILL.md",
	}
	builtinScope := repositoryscope.New(LearnBuiltinExcludePatterns())
	for _, blocked := range toolMetaPaths {
		require.Equal(t, repositoryscope.PathClassExcluded, scope.Classify(blocked), "DefaultExcludePatterns must exclude root and nested meta dir %s", blocked)
		require.Equal(t, repositoryscope.PathClassExcluded, builtinScope.Classify(blocked), "LearnBuiltinExcludePatterns must exclude root and nested meta dir %s", blocked)
	}
	require.Equal(t, repositoryscope.PathClassProject, builtinScope.Classify("app/.template/a.tpl"))

	for _, blocked := range []string{
		".test/quality/cache/go-mod/dependency/service.go",
		".git/config",
		"subproj/.git/HEAD",
		".idea/workspace.xml",
		"subproj/.idea/misc.xml",
		".vscode/settings.json",
		".cache/build/meta.json",
		"web/.next/static/chunk.js",
		"py/.venv/lib/site.py",
		".env",
		".env.local",
		".DS_Store",
	} {
		require.Equal(t, repositoryscope.PathClassExcluded, scope.Classify(blocked), "hidden tool/cache/env path %s must remain excluded by default", blocked)
	}

	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.NotContains(t, repo.GetExclude(), ".*")
	require.Equal(t, patterns, repo.GetExclude())
}

func TestRepositoryLoadNormalizesLegacyDotWildcardExcludeInPlace(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))

	legacyYAML := `profile:
  name: templates
  mode: project
  locale: zh-CN
exclude:
  gitignore: true
  paths:
    - "custom_first/**"
    - ".*"
    - ".DS_Store"
    - "vendor/**"
    - ".*"
    - "custom_last/*.gen.go"
`
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(legacyYAML), 0o644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	excludes := repo.GetExclude()
	require.NotContains(t, excludes, ".*")
	require.Equal(t, "custom_first/**", excludes[0], "must expand legacy '.*' in place after preceding custom entries")
	require.Equal(t, DefaultHiddenExcludePatterns()[0], excludes[1], "legacy '.*' should expand in place to DefaultHiddenExcludePatterns")
	require.Contains(t, excludes, "vendor/**")
	require.Contains(t, excludes, "custom_last/*.gen.go")

	// 确认去重生效（例如 .DS_Store 与重复的 ".*" 不应产生重复项）。
	seen := make(map[string]int, len(excludes))
	for _, item := range excludes {
		seen[item]++
		require.Equal(t, 1, seen[item], "duplicate exclude pattern %q after normalization", item)
	}

	// 验证存量仓库加载后自动恢复 */.template/ 等嵌套源码模板目录，且严格阻断工具/隐藏元目录与用户自定义项。
	scope := repositoryscope.New(excludes)
	for _, allowed := range []string{
		"app/.template/model/model.go.tpl.tpl",
		"services/api/.template/handler.tpl",
		".github/workflows/ci.yml",
	} {
		require.Equal(t, repositoryscope.PathClassProject, scope.Classify(allowed), "nested template/workflow path %s must be allowed after legacy '.*' normalization", allowed)
	}
	for _, blocked := range []string{
		".git/config",
		"sub/.git/HEAD",
		".codegraph/codegraph.db",
		"sub/.codegraph/codegraph.db",
		".skills-seed/config.yaml",
		"sub/.skills-seed/store/project.db",
		".skills-seed.backup/20261225/knowledge/store/documents/semantic-baseline.json",
		"sub/.skills-seed.backup/20261225/knowledge/runtime/local-supplement.json",
		".agents/skills/demo/SKILL.md",
		".claude/skills/demo/SKILL.md",
		".skills/demo/SKILL.md",
		".env",
		".DS_Store",
		"custom_first/foo.go",
		"custom_last/bar.gen.go",
		"vendor/pkg/a.go",
	} {
		require.Equal(t, repositoryscope.PathClassExcluded, scope.Classify(blocked), "path %s must remain excluded", blocked)
	}

	// 验证不含裸 ".*" 的现代配置保持原样不被改动。
	modernSeedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(modernSeedPath, 0o755))
	modernYAML := `profile:
  name: modern
  mode: project
  locale: zh-CN
exclude:
  gitignore: true
  paths:
    - "vendor/**"
    - ".env.*"
    - "custom/**"
`
	require.NoError(t, os.WriteFile(filepath.Join(modernSeedPath, "config.yaml"), []byte(modernYAML), 0o644))
	modernRepo, err := NewRepository(modernSeedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, []string{"vendor/**", ".env.*", "custom/**"}, modernRepo.GetExclude())
}
