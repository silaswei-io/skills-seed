package runtimeclean

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeLifecycle(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	runtimePath := filepath.Join(seedPath, "runtime")
	require.Equal(t, runtimePath, Path(seedPath))

	exists, err := Exists(seedPath)
	require.NoError(t, err)
	require.False(t, exists)

	require.NoError(t, os.MkdirAll(runtimePath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(runtimePath, "run.log"), []byte("log"), 0o644))
	exists, err = Exists(seedPath)
	require.NoError(t, err)
	require.True(t, exists)

	require.NoError(t, Clear(seedPath))
	require.NoDirExists(t, runtimePath)
	require.NoError(t, Clear(seedPath))
}

func TestExistsReturnsFalseForRuntimeFile(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(Path(seedPath), []byte("file"), 0o644))

	exists, err := Exists(seedPath)
	require.NoError(t, err)
	require.False(t, exists)
}

func TestClearMigratesLegacyGeneratedSkillManifestsWithoutOverwritingCache(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	codexLegacy := filepath.Join(seedPath, "runtime", "generated-skills", "codex", "manifest.json")
	claudeLegacy := filepath.Join(seedPath, "runtime", "generated-skills", "claude", "manifest.json")
	claudeCache := filepath.Join(seedPath, "cache", "generated-skills", "claude", "manifest.json")
	codexCache := filepath.Join(seedPath, "cache", "generated-skills", "codex", "manifest.json")

	require.NoError(t, os.MkdirAll(filepath.Dir(codexLegacy), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(claudeLegacy), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(claudeCache), 0o755))

	codexPayload := `{"schema_version":2,"target_agent":"codex","output_files":[{"path":"rules/old-deleted-rule.md","sha256":"abc"}]}` + "\n"
	require.NoError(t, os.WriteFile(codexLegacy, []byte(codexPayload), 0o644))
	require.NoError(t, os.WriteFile(claudeLegacy, []byte(`{"schema_version":1,"target_agent":"claude-stale"}`), 0o644))
	require.NoError(t, os.WriteFile(claudeCache, []byte(`{"schema_version":2,"target_agent":"claude-fresh"}`), 0o644))

	require.NoError(t, Clear(seedPath))
	require.NoDirExists(t, Path(seedPath))

	migratedCodex, err := os.ReadFile(codexCache)
	require.NoError(t, err)
	require.Equal(t, codexPayload, string(migratedCodex))

	keptClaude, err := os.ReadFile(claudeCache)
	require.NoError(t, err)
	require.Contains(t, string(keptClaude), "claude-fresh", "已存在的新版 cache manifest 不得被遗留 runtime 清单覆盖")
}
