package initcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/stretchr/testify/require"
)

func TestResetCmdResetsSelectedKnowledge(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	patternPath := filepath.Join(seedPath, "store", "project.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(patternPath), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("project: {}\n"), 0o644))
	require.NoError(t, os.WriteFile(patternPath, []byte("patterns"), 0o644))

	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { require.NoError(t, os.Chdir(previousDir)) })

	command := ResetCmd()
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetArgs([]string{"patterns"})
	require.NoError(t, command.Execute())
	require.NoFileExists(t, patternPath)
	require.NotEmpty(t, output.String())
}

func TestResetCmdRejectsInvalidKnowledgeScope(t *testing.T) {
	command := ResetCmd()
	command.SetArgs([]string{"unknown"})
	require.Error(t, command.Execute())
}

func TestResetCmdRejectsMixedKnowledgeScopes(t *testing.T) {
	command := ResetCmd()
	command.SetArgs([]string{"all", "patterns"})
	require.Error(t, command.Execute())
}

func TestResetCmdClearsRuntimeByFlagAndArg(t *testing.T) {
	for _, args := range [][]string{{"--runtime"}, {"runtime"}} {
		t.Run(args[0], func(t *testing.T) {
			projectRoot := t.TempDir()
			seedPath := filepath.Join(projectRoot, ".skills-seed")
			runtimeFile := filepath.Join(seedPath, "runtime", "logs", "run.log")
			require.NoError(t, os.MkdirAll(filepath.Dir(runtimeFile), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("project: {}\n"), 0o644))
			require.NoError(t, os.WriteFile(runtimeFile, []byte("log\n"), 0o644))

			t.Chdir(projectRoot)
			command := ResetCmd()
			output := &bytes.Buffer{}
			command.SetOut(output)
			command.SetArgs(args)
			require.NoError(t, command.Execute())
			require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
			require.NotEmpty(t, output.String())
		})
	}
}

func TestResetCmdRuntimeDryRunDoesNotDelete(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	runtimeFile := filepath.Join(seedPath, "runtime", "debug.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(runtimeFile), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("project: {}\n"), 0o644))
	require.NoError(t, os.WriteFile(runtimeFile, []byte("keep\n"), 0o644))

	t.Chdir(projectRoot)
	command := ResetCmd()
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetArgs([]string{"--runtime", "--dry-run"})
	require.NoError(t, command.Execute())
	require.FileExists(t, runtimeFile)
	require.NotEmpty(t, output.String())
}

func TestResetCmdRuntimeClosesActiveLoggerBeforeClearing(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	logDir := filepath.Join(seedPath, "runtime", "logs")
	require.NoError(t, os.MkdirAll(logDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("project: {}\n"), 0o644))
	require.NoError(t, logger.InitWithRetention(logDir, "reset", logger.ParseLevel("info"), 5))
	require.NotEmpty(t, logger.CurrentLogPath())

	t.Chdir(projectRoot)
	command := ResetCmd()
	output := &bytes.Buffer{}
	command.SetOut(output)
	command.SetArgs([]string{"--runtime"})
	require.NoError(t, command.Execute())
	require.Empty(t, logger.CurrentLogPath())
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
}

func TestResetCmdFindsSeedFromSubdirectoryAndCascadesAcrossWorkspaceChildren(t *testing.T) {
	wsRoot := t.TempDir()
	rootSeed := filepath.Join(wsRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(filepath.Join(rootSeed, "runtime", "logs"), 0o755))
	wsConfig := `profile:
  name: demo-ws
  mode: workspace
workspace:
  projects:
    - id: api
      path: api
      type: backend
      language: go
    - id: web
      path: web
      type: frontend
      language: typescript
`
	require.NoError(t, os.WriteFile(filepath.Join(rootSeed, "config.yaml"), []byte(wsConfig), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(rootSeed, "runtime", "logs", "root.log"), []byte("root"), 0o644))

	for _, child := range []string{"api", "web"} {
		childSeed := filepath.Join(wsRoot, child, ".skills-seed")
		for rel, content := range map[string]string{
			"config.yaml":                                "project:\n  mode: project\n",
			"store/project.db":                           "db",
			"store/documents/semantic-baseline.json":     `{"version":1}`,
			"cache/navigation.json":                      `{}`,
			"runtime/local-supplement.json":              `{}`,
			"runtime/logs/child.log":                     "log",
			"cache/generated-skills/codex/manifest.json": `{"schema_version":2}`,
		} {
			target := filepath.Join(childSeed, filepath.FromSlash(rel))
			require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
			require.NoError(t, os.WriteFile(target, []byte(content), 0o644))
		}
	}

	// 从工作区下的非子仓子目录向上查找根 .skills-seed，验证 FindSeedPath 与级联知识重置。
	subDir := filepath.Join(wsRoot, "docs", "nested")
	require.NoError(t, os.MkdirAll(subDir, 0o755))
	t.Chdir(subDir)

	resetPatternsCmd := ResetCmd()
	out := &bytes.Buffer{}
	resetPatternsCmd.SetOut(out)
	resetPatternsCmd.SetArgs([]string{"patterns"})
	require.NoError(t, resetPatternsCmd.Execute())
	require.NotEmpty(t, out.String())

	for _, child := range []string{"api", "web"} {
		childSeed := filepath.Join(wsRoot, child, ".skills-seed")
		require.NoFileExists(t, filepath.Join(childSeed, "store", "project.db"))
		require.NoFileExists(t, filepath.Join(childSeed, "store", "documents", "semantic-baseline.json"))
		require.NoFileExists(t, filepath.Join(childSeed, "cache", "navigation.json"))
		require.NoFileExists(t, filepath.Join(childSeed, "runtime", "local-supplement.json"))
		require.FileExists(t, filepath.Join(childSeed, "cache", "generated-skills", "codex", "manifest.json"))
	}

	// 验证工作区模式下 reset --runtime 级联清理根与全部子仓 runtime 目录。
	resetRuntimeCmd := ResetCmd()
	out.Reset()
	resetRuntimeCmd.SetOut(out)
	resetRuntimeCmd.SetArgs([]string{"--runtime"})
	require.NoError(t, resetRuntimeCmd.Execute())
	require.NoDirExists(t, filepath.Join(rootSeed, "runtime"))
	for _, child := range []string{"api", "web"} {
		require.NoDirExists(t, filepath.Join(wsRoot, child, ".skills-seed", "runtime"))
	}
}

func TestCollectWorkspaceChildSeedPathsSkipsSymlinkedChildSeed(t *testing.T) {
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside-victim")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "config.yaml"), []byte("profile:\n  name: victim\n"), 0o644))

	wsRoot := filepath.Join(parent, "ws")
	rootSeed := filepath.Join(wsRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(rootSeed, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rootSeed, "config.yaml"), []byte(`profile:
  name: ws
  mode: workspace
workspace:
  projects:
    - id: linked
      path: linked
    - id: ok
      path: ok
`), 0o644))

	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "linked"), 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(wsRoot, "linked", ".skills-seed")))

	okSeed := filepath.Join(wsRoot, "ok", ".skills-seed")
	require.NoError(t, os.MkdirAll(okSeed, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(okSeed, "config.yaml"), []byte("profile:\n  name: ok\n"), 0o644))

	got := collectWorkspaceChildSeedPaths(rootSeed, true)
	require.Equal(t, []string{filepath.Clean(okSeed)}, got)
}
