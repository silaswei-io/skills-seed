package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/stretchr/testify/require"
)

func TestPromptInputSessionForContextKeepsRuntimeInputsForDebugging(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	ctx := runtimecontext.WithSeedPath(context.Background(), seedPath)

	session, err := NewPromptInputSessionForContext(ctx, "skills-seed-learning-profile-refresh")
	require.NoError(t, err)
	inputPath, err := session.Write("project-structure.txt", "demo\n  main.go")
	require.NoError(t, err)

	session.Cleanup()

	require.FileExists(t, inputPath)
	require.Contains(t, filepath.ToSlash(inputPath), ".skills-seed/runtime")
	require.Regexp(t, `^\d{8}-\d{6}(?:-\d{3,})?-prompt-input-skills-seed-learning-profile-refresh-\d+$`, filepath.Base(filepath.Dir(inputPath)))
}

func TestPromptInputSessionForContextDoesNotCreateUnusedRuntime(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	ctx := runtimecontext.WithSeedPath(context.Background(), seedPath)
	session, err := NewPromptInputSessionForContext(ctx, "skills-seed-learning-supplement")
	require.NoError(t, err)
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))

	path, err := session.UsePathOrWrite("existing-input.json", "input.json", "unused")
	require.NoError(t, err)
	require.Equal(t, "existing-input.json", path)
	path, err = session.Write("empty.txt", " \n ")
	require.NoError(t, err)
	require.Empty(t, path)
	session.Cleanup()
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
}

func TestPromptInputSessionForContextCleansFailedFirstWrite(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	ctx := runtimecontext.WithSeedPath(context.Background(), seedPath)
	session, err := NewPromptInputSessionForContext(ctx, "skills-seed-learning-supplement")
	require.NoError(t, err)

	_, err = session.Write("missing/input.json", `{"content":"demo"}`)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))

	path, err := session.Write("input.json", `{"content":"demo"}`)
	require.NoError(t, err)
	require.FileExists(t, path)
}
