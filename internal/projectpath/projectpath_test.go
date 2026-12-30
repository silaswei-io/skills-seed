package projectpath

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindSeedPath(t *testing.T) {
	t.Run("found in current directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		seedDir := filepath.Join(tmpDir, ".skills-seed")
		require.NoError(t, os.MkdirAll(seedDir, 0755))

		origDir, _ := os.Getwd()
		require.NoError(t, os.Chdir(tmpDir))
		defer os.Chdir(origDir)

		result, err := FindSeedPath()
		assert.NoError(t, err)
		// macOS 中 /var 是 /private/var 的符号链接，这里同时解析两边。
		expectedResolved, _ := filepath.EvalSymlinks(seedDir)
		resultResolved, _ := filepath.EvalSymlinks(result)
		assert.Equal(t, expectedResolved, resultResolved)
	})

	t.Run("not found", func(t *testing.T) {
		tmpDir := t.TempDir()

		origDir, _ := os.Getwd()
		require.NoError(t, os.Chdir(tmpDir))
		defer os.Chdir(origDir)

		_, err := FindSeedPath()
		assert.Error(t, err)
		require.NoError(t, i18n.Init("zh-CN"))
		assert.Equal(t, i18n.Get("ErrNotInitialized"), err.Error())
	})

	t.Run("skips global config directory when walking up", func(t *testing.T) {
		fakeHome := t.TempDir()
		globalSeedDir := filepath.Join(fakeHome, ".skills-seed")
		require.NoError(t, os.MkdirAll(globalSeedDir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(globalSeedDir, "config.yaml"), []byte("llm:\n  provider: openai\n"), 0o600))
		t.Setenv("SKILLS_SEED_HOME", globalSeedDir)

		subDir := filepath.Join(fakeHome, "uninitialized-repo")
		require.NoError(t, os.MkdirAll(subDir, 0o755))

		origDir, _ := os.Getwd()
		require.NoError(t, os.Chdir(subDir))
		defer os.Chdir(origDir)

		_, err := FindSeedPath()
		assert.Error(t, err)
		require.NoError(t, i18n.Init("zh-CN"))
		assert.Equal(t, i18n.Get("ErrNotInitialized"), err.Error())
	})
}

func TestFindSeedPathFromStopsWhenParentDoesNotChange(t *testing.T) {
	parentCalls := 0
	parentOf := func(path string) string {
		parentCalls++
		switch path {
		case `C:\repo\child`:
			return `C:\repo`
		case `C:\repo`:
			return `C:\`
		case `C:\`:
			return `C:\`
		default:
			return path
		}
	}

	_, found := findSeedPathFrom(
		`C:\repo\child`,
		func(string) bool { return false },
		parentOf,
	)

	assert.False(t, found)
	assert.LessOrEqual(t, parentCalls, 3)
}

func TestLoadConfig(t *testing.T) {
	t.Run("valid config", func(t *testing.T) {
		tmpDir := t.TempDir()
		configContent := []byte(`
profile:
  name: "test-project"
  language: "go"
  locale: "zh-CN"
llm:
  provider: "anthropic"
  timeout: 300
learning:
  current:
    mode: "normal"
skills:
  dir: ".agents/skills"
logging:
  level: "INFO"
`)
		configPath := filepath.Join(tmpDir, "config.yaml")
		require.NoError(t, os.WriteFile(configPath, configContent, 0644))

		cfg, err := LoadConfig(tmpDir)
		assert.NoError(t, err)
		assert.NotNil(t, cfg)
		assert.Equal(t, "test-project", cfg.Project.Name)
		assert.Equal(t, "go", cfg.Project.Language)
		assert.Equal(t, 300, cfg.LLM.Timeout)
	})

	t.Run("non-existent path", func(t *testing.T) {
		_, err := LoadConfig("/non/existent/path")
		assert.Error(t, err)
	})

	t.Run("invalid yaml", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "config.yaml")
		require.NoError(t, os.WriteFile(configPath, []byte("invalid: [yaml: content"), 0644))

		_, err := LoadConfig(tmpDir)
		assert.Error(t, err)
	})
}

func TestResolveExpandsWindowsStyleHomePrefix(t *testing.T) {
	projectRoot := t.TempDir()

	resolved, err := Resolve(projectRoot, `~\skills-seed`)

	require.NoError(t, err)
	assert.True(t, filepath.IsAbs(resolved))
	assert.Contains(t, filepath.ToSlash(resolved), "/skills-seed")
	assert.NotContains(t, resolved, "~")
}

func TestResolveOutputRejectsPathsOutsideProjectRoot(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	require.NoError(t, os.MkdirAll(projectRoot, 0755))

	inside, err := ResolveOutput(projectRoot, ".agents/skills/demo")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(projectRoot, ".agents", "skills", "demo"), inside)

	_, err = ResolveOutput(projectRoot, "../outside")
	require.Error(t, err)
	assert.Contains(t, err.Error(), i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
		"OutputPath":  "../outside",
		"ProjectRoot": projectRoot,
	}))

	outsidePath := filepath.Join(parent, "outside")
	_, err = ResolveOutput(projectRoot, outsidePath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
		"OutputPath":  outsidePath,
		"ProjectRoot": projectRoot,
	}))

	_, err = ResolveOutput(projectRoot, ".")
	require.Error(t, err)
}

func TestResolveOutputRejectsSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(projectRoot, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(projectRoot, ".agents")))

	_, err := ResolveOutput(projectRoot, ".agents/skills/demo")
	require.Error(t, err)
}

func TestResolveCanonicalOutputReturnsResolvedTarget(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	realOutputParent := filepath.Join(projectRoot, "generated")
	require.NoError(t, os.MkdirAll(realOutputParent, 0o755))
	require.NoError(t, os.Symlink(realOutputParent, filepath.Join(projectRoot, ".agents")))

	resolved, err := ResolveCanonicalOutput(projectRoot, ".agents/skills/demo")

	require.NoError(t, err)
	expected, err := filepath.EvalSymlinks(realOutputParent)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(expected, "skills", "demo"), resolved)

	_, err = ResolveCanonicalOutput(projectRoot, "../outside")
	require.Error(t, err)
}

func TestRelative(t *testing.T) {
	projectRoot := filepath.Join("tmp", "project")
	paths := []string{
		filepath.Join(projectRoot, "internal", "service"),
		filepath.Join(projectRoot, "cmd", "skills-seed"),
	}

	result := Relative(projectRoot, paths)

	assert.Equal(t, []string{"internal/service", "cmd/skills-seed"}, result)
}

func TestResolveOutputRejectsSymlinkPointingToProjectRoot(t *testing.T) {
	projectRoot := t.TempDir()
	skillsDir := filepath.Join(projectRoot, ".agents", "skills")
	require.NoError(t, os.MkdirAll(skillsDir, 0o755))
	require.NoError(t, os.Symlink(filepath.Join("..", "..", ".."), filepath.Join(skillsDir, "demo")))

	_, err := ResolveOutput(projectRoot, ".agents/skills/demo")
	require.Error(t, err)

	_, err = ResolveCanonicalOutput(projectRoot, ".agents/skills/demo")
	require.Error(t, err)
}

func TestLoadConfigDerivesAuthoritativeProjectRootFromSeedPath(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: demo
  root_path: "../.."
  locale: zh-CN
`), 0o644))

	cfg, err := LoadConfig(seedPath)
	require.NoError(t, err)
	require.Equal(t, filepath.Clean(projectRoot), cfg.Project.RootPath)
}

func TestResolveLogsDirRejectsTraversalAbsoluteAndSymlinkEscape(t *testing.T) {
	parent := t.TempDir()
	seedPath := filepath.Join(parent, "repo", ".skills-seed")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(seedPath, "escape-logs")))

	valid, err := ResolveLogsDir(seedPath, "runtime/logs")
	require.NoError(t, err)
	require.NotEmpty(t, valid)

	for _, bad := range []string{"../outside", "../../outside", outside, "~/logs", "escape-logs"} {
		_, err := ResolveLogsDir(seedPath, bad)
		require.Error(t, err, "expected error for logs_path=%q", bad)
	}
}
