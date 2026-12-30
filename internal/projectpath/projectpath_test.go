package projectpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	projectRoot := t.TempDir()
	skillsDir := filepath.Join(projectRoot, ".agents", "skills")
	require.NoError(t, os.MkdirAll(skillsDir, 0o755))
	// 相对于 .agents/skills，两层 ".." 精确指向 projectRoot 本身，覆盖 root equality 防线。
	require.NoError(t, os.Symlink(filepath.Join("..", ".."), filepath.Join(skillsDir, "demo")))

	_, err := ResolveOutput(projectRoot, ".agents/skills/demo")
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot be the project root")

	_, err = ResolveCanonicalOutput(projectRoot, ".agents/skills/demo")
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot be the project root")
}

func TestIsGlobalConfigDirSymlinkHomeAndCaseInsensitivity(t *testing.T) {
	t.Run("detects non-existent ~/.skills-seed under symlinked HOME", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on Windows")
		}
		base := t.TempDir()
		realHome := filepath.Join(base, "real-home")
		linkHome := filepath.Join(base, "link-home")
		require.NoError(t, os.MkdirAll(realHome, 0o755))
		require.NoError(t, os.Symlink(realHome, linkHome))

		t.Setenv("SKILLS_SEED_HOME", "")
		t.Setenv("HOME", linkHome)

		// ~/.skills-seed 尚不存在时，realHome/.skills-seed 与 linkHome/.skills-seed 均应识别为全局目录。
		require.True(t, IsGlobalConfigDir(filepath.Join(realHome, ".skills-seed")))
		require.True(t, IsGlobalConfigDir(filepath.Join(linkHome, ".skills-seed")))
	})

	t.Run("case-insensitive comparison on darwin and windows", func(t *testing.T) {
		if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
			t.Skip("case-insensitive filesystem check applies to darwin/windows")
		}
		base := t.TempDir()
		home := filepath.Join(base, "MixedCaseUser")
		require.NoError(t, os.MkdirAll(home, 0o755))
		t.Setenv("SKILLS_SEED_HOME", "")
		t.Setenv("HOME", home)
		if runtime.GOOS == "windows" {
			t.Setenv("USERPROFILE", home)
		}

		lowerPath := filepath.Join(base, strings.ToLower("MixedCaseUser"), ".skills-seed")
		require.True(t, IsGlobalConfigDir(lowerPath))
	})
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
	require.NoError(t, os.Symlink(".", filepath.Join(seedPath, "self-logs")))

	valid, err := ResolveLogsDir(seedPath, "runtime/logs")
	require.NoError(t, err)
	require.NotEmpty(t, valid)

	for _, bad := range []string{".", "runtime/..", "../outside", "../../outside", outside, "~/logs", "escape-logs", "self-logs"} {
		_, err := ResolveLogsDir(seedPath, bad)
		require.Error(t, err, "expected error for logs_path=%q", bad)
	}

	// seedPath 本身为逃逸符号链接时必须被拒绝。
	symlinkSeedParent := filepath.Join(parent, "repo-link")
	require.NoError(t, os.MkdirAll(symlinkSeedParent, 0o755))
	symlinkSeed := filepath.Join(symlinkSeedParent, ".skills-seed")
	require.NoError(t, os.Symlink(outside, symlinkSeed))
	_, err = ResolveLogsDir(symlinkSeed, "runtime/logs")
	require.Error(t, err, "symlinked seedPath must be rejected")
}

func TestFindSeedPathStopsAtGitWorktreeBoundary(t *testing.T) {
	mainRepo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(mainRepo, ".git"), 0o755))
	mainSeed := filepath.Join(mainRepo, ".skills-seed")
	require.NoError(t, os.MkdirAll(mainSeed, 0o755))

	// 普通仓内子目录（无 .git 边界）仍可正常向上找到主仓 .skills-seed。
	normalSub := filepath.Join(mainRepo, "internal", "service")
	require.NoError(t, os.MkdirAll(normalSub, 0o755))
	t.Chdir(normalSub)
	found, err := FindSeedPath()
	require.NoError(t, err)
	expectedResolved, _ := filepath.EvalSymlinks(mainSeed)
	foundResolved, _ := filepath.EvalSymlinks(found)
	require.Equal(t, expectedResolved, foundResolved)

	// 嵌套 linked worktree（.worktrees/ 与 .claude/worktrees/）顶层含 .git 文件，必须硬截断，严禁穿透命中主仓 .skills-seed。
	for _, relWT := range []string{
		".worktrees/feat-1",
		".worktrees/feat-1/pkg/sub",
		".claude/worktrees/agent-1",
		".claude/worktrees/agent-1/cmd/app",
	} {
		t.Run(relWT, func(t *testing.T) {
			wtRoot := filepath.Join(mainRepo, filepath.FromSlash(strings.Join(strings.Split(relWT, "/")[:2], "/")))
			if strings.HasPrefix(relWT, ".claude/") {
				wtRoot = filepath.Join(mainRepo, ".claude", "worktrees", "agent-1")
			}
			require.NoError(t, os.MkdirAll(wtRoot, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(wtRoot, ".git"), []byte("gitdir: ../../.git/worktrees/demo\n"), 0o644))
			targetDir := filepath.Join(mainRepo, filepath.FromSlash(relWT))
			require.NoError(t, os.MkdirAll(targetDir, 0o755))

			t.Chdir(targetDir)
			_, err := FindSeedPath()
			require.Error(t, err, "nested worktree %q must never penetrate main repo .skills-seed", relWT)
		})
	}
}

func TestFindSeedPathAllowsMainRepoSubmoduleAndBlocksNestedWorktreeAndWorktreeSubmodule(t *testing.T) {
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v in %s failed: %s", args, dir, string(out))
	}

	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	require.NoError(t, os.MkdirAll(subOrigin, 0o755))
	runGit(subOrigin, "init", "-b", "main")
	runGit(subOrigin, "config", "user.name", "Test")
	runGit(subOrigin, "config", "user.email", "test@example.com")
	require.NoError(t, os.MkdirAll(filepath.Join(subOrigin, "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(subOrigin, "pkg", "lib.go"), []byte("package pkg\n"), 0o644))
	runGit(subOrigin, "add", ".")
	runGit(subOrigin, "commit", "-m", "init sub")

	super := filepath.Join(base, "super")
	require.NoError(t, os.MkdirAll(super, 0o755))
	runGit(super, "init", "-b", "main")
	runGit(super, "config", "user.name", "Test")
	runGit(super, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(super, ".gitignore"), []byte("/.skills-seed/\n/.worktrees/\n"), 0o644))
	runGit(super, "add", ".")
	runGit(super, "commit", "-m", "init super")
	runGit(super, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "libs/sub")
	runGit(super, "commit", "-m", "add sub")

	superSeed := filepath.Join(super, ".skills-seed")
	require.NoError(t, os.MkdirAll(superSeed, 0o755))
	expectedSuperSeed, err := filepath.EvalSymlinks(superSeed)
	require.NoError(t, err)

	// R2-P1-1: 正常主仓 submodule 及其深层子目录（自身无 .skills-seed）应继续向上定位父仓 .skills-seed。
	for _, subDir := range []string{
		filepath.Join(super, "libs", "sub"),
		filepath.Join(super, "libs", "sub", "pkg"),
	} {
		t.Chdir(subDir)
		got, findErr := FindSeedPath()
		require.NoError(t, findErr, "main-repo submodule %s must find parent .skills-seed", subDir)
		gotResolved, evalErr := filepath.EvalSymlinks(got)
		require.NoError(t, evalErr)
		require.Equal(t, expectedSuperSeed, gotResolved)
	}

	// 独立嵌套 Git 仓库（.git 为目录）必须截断，不穿透父仓。
	standaloneNested := filepath.Join(super, "standalone-nested")
	require.NoError(t, os.MkdirAll(filepath.Join(standaloneNested, ".git"), 0o755))
	t.Chdir(standaloneNested)
	_, err = FindSeedPath()
	require.Error(t, err)

	// 真实嵌套 linked worktree 及其内部 submodule 必须截断，严禁穿透命中父仓 .skills-seed。
	nestedWT := filepath.Join(super, ".worktrees", "feat-r2")
	runGit(super, "worktree", "add", "-b", "feat/r2", nestedWT)
	runGit(nestedWT, "-c", "protocol.file.allow=always", "submodule", "update", "--init")

	t.Chdir(nestedWT)
	_, err = FindSeedPath()
	require.Error(t, err, "real nested linked worktree must stop at git boundary")

	t.Chdir(filepath.Join(nestedWT, "libs", "sub"))
	_, err = FindSeedPath()
	require.Error(t, err, "submodule inside nested linked worktree must not penetrate main repo .skills-seed")
}

func TestFindReadOnlySeedConfigUpTo(t *testing.T) {
	wsRoot := t.TempDir()
	apiRoot := filepath.Join(wsRoot, "services", "api")
	deepDir := filepath.Join(apiRoot, "internal", "handler")
	require.NoError(t, os.MkdirAll(deepDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, ".skills-seed"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(wsRoot, ".skills-seed", "config.yaml"), []byte("profile:\n  name: ws\n  mode: workspace\n  locale: zh-CN\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(apiRoot, ".skills-seed"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(apiRoot, ".skills-seed", "config.yaml"), []byte("profile:\n  name: api\n  mode: project\n  locale: en-US\n"), 0o644))

	foundRoot, cfg, found, err := FindReadOnlySeedConfigUpTo(deepDir, wsRoot)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "api", cfg.Project.Name)
	require.Equal(t, "en-US", cfg.Project.Locale)
	canonAPI, _ := filepath.EvalSymlinks(apiRoot)
	require.Equal(t, canonAPI, foundRoot)

	// 若中间目录的 .skills-seed 为指向外部的符号链接，必须显式返回 ErrUnsafeSeedPath。
	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		badChild := filepath.Join(wsRoot, "services", "bad")
		require.NoError(t, os.MkdirAll(badChild, 0o755))
		require.NoError(t, os.Symlink(outside, filepath.Join(badChild, ".skills-seed")))
		_, _, _, unsafeErr := FindReadOnlySeedConfigUpTo(badChild, wsRoot)
		require.ErrorIs(t, unsafeErr, ErrUnsafeSeedPath)
	}
}
