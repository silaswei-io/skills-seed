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
