package knowledge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/stretchr/testify/require"
)

func TestResetAllScopeMovesKnowledgeAndPreservesConfiguration(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	seedLayout := layout.New(seedPath)
	writeResetFixture(t, seedPath, seedLayout)

	result, err := Reset(seedPath, AllScope())
	require.NoError(t, err)
	require.NotEmpty(t, result.BackupPath)
	require.ElementsMatch(t, []string{
		"patterns",
		"rules",
		"workflows",
		"project-profile",
		"workspace-profile",
		"workspace-spec",
		"child-project-profiles",
		"command-checkpoints",
	}, result.Resources)

	for _, path := range []string{
		seedLayout.ProjectDB(),
		seedLayout.Rules(),
		seedLayout.Workflows(),
		seedLayout.ProjectProfile(),
		seedLayout.WorkspaceProfile(),
		seedLayout.WorkspaceSpec(),
		seedLayout.StoreDocuments("projects"),
		seedLayout.CommandStates(),
	} {
		require.NoFileExists(t, path)
	}
	require.FileExists(t, filepath.Join(seedPath, "config.yaml"))
	require.FileExists(t, filepath.Join(seedPath, "context", "team.md"))
	require.FileExists(t, filepath.Join(result.BackupPath, "store", "project.db"))
	require.FileExists(t, filepath.Join(result.BackupPath, "rules", "security", "RULE.md"))
	require.FileExists(t, filepath.Join(result.BackupPath, "workflows", "release", "WORKFLOW.md"))
	require.FileExists(t, filepath.Join(result.BackupPath, "store", "documents", "project-profile.json"))
}

func TestResetSelectedScopeLeavesOtherKnowledgeActive(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	seedLayout := layout.New(seedPath)
	writeResetFixture(t, seedPath, seedLayout)

	result, err := Reset(seedPath, Scope{Patterns: true, Cache: true})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"patterns", "command-checkpoints"}, result.Resources)
	require.NoFileExists(t, seedLayout.ProjectDB())
	require.NoDirExists(t, seedLayout.CommandStates())
	require.FileExists(t, filepath.Join(seedLayout.Rules(), "security", "RULE.md"))
	require.FileExists(t, filepath.Join(seedLayout.Workflows(), "release", "WORKFLOW.md"))
	require.FileExists(t, seedLayout.ProjectProfile())
}

func TestResetRequiresScopeAndInitializedState(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	_, err := Reset(seedPath, Scope{})
	require.ErrorIs(t, err, ErrScopeRequired)

	_, err = Reset(seedPath, Scope{Patterns: true})
	require.ErrorIs(t, err, ErrSeedNotFound)
}

func TestResetAllowsAnAlreadyEmptyScope(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("project: {}\n"), 0o644))

	result, err := Reset(seedPath, Scope{Rules: true})
	require.NoError(t, err)
	require.Empty(t, result.Resources)
	require.Empty(t, result.BackupPath)
}

func TestResetPatternsAndCacheMoveSemanticBaselineAndSupplementAndPreserveGeneratedManifest(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	seedLayout := layout.New(seedPath)
	writeResetFixture(t, seedPath, seedLayout)

	for path, content := range map[string]string{
		seedLayout.SemanticBaseline():                                  `{"version":1}` + "\n",
		seedLayout.NavigationCache():                                   `{"files":[]}` + "\n",
		seedLayout.LocalSupplement():                                   `{"pending_modules":[]}` + "\n",
		seedLayout.Cache("generated-skills", "codex", "manifest.json"): `{"schema_version":2}` + "\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}

	result, err := Reset(seedPath, Scope{Patterns: true, Cache: true})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"patterns",
		"semantic-baseline",
		"command-checkpoints",
		"navigation-cache",
		"local-supplement",
	}, result.Resources)

	require.NoFileExists(t, seedLayout.ProjectDB())
	require.NoFileExists(t, seedLayout.SemanticBaseline())
	require.NoFileExists(t, seedLayout.NavigationCache())
	require.NoFileExists(t, seedLayout.LocalSupplement())
	// 受管生成产物清单必须保留，避免下次 sync 遗留过期 skill 文件。
	require.FileExists(t, seedLayout.Cache("generated-skills", "codex", "manifest.json"))
}

func TestResetRejectsSymlinkedSeedAndIntermediateDirs(t *testing.T) {
	parent := t.TempDir()
	victim := filepath.Join(parent, "victim")
	require.NoError(t, os.MkdirAll(victim, 0o755))
	victimFile := filepath.Join(victim, "navigation.json")
	require.NoError(t, os.WriteFile(victimFile, []byte(`{"victim":true}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(victim, "config.yaml"), []byte("profile:\n  name: victim\n"), 0o644))

	// 1. seedPath 本身为符号链接时拒绝重置，且不移动外部文件。
	repo1 := filepath.Join(parent, "repo1")
	require.NoError(t, os.MkdirAll(repo1, 0o755))
	linkedSeed := filepath.Join(repo1, ".skills-seed")
	require.NoError(t, os.Symlink(victim, linkedSeed))
	_, err := Reset(linkedSeed, AllScope())
	require.Error(t, err)
	require.FileExists(t, victimFile)

	// 2. 中间目录 .skills-seed/cache 为符号链接时拒绝重置，且不移动外部 navigation.json。
	repo2 := filepath.Join(parent, "repo2")
	seed2 := filepath.Join(repo2, ".skills-seed")
	require.NoError(t, os.MkdirAll(seed2, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seed2, "config.yaml"), []byte("profile:\n  name: repo2\n"), 0o644))
	require.NoError(t, os.Symlink(victim, filepath.Join(seed2, "cache")))
	_, err = Reset(seed2, Scope{Cache: true})
	require.Error(t, err)
	require.FileExists(t, victimFile)
}

func writeResetFixture(t *testing.T, seedPath string, seedLayout layout.Layout) {
	t.Helper()
	for path, content := range map[string]string{
		filepath.Join(seedPath, "config.yaml"):                                              "project: {}\n",
		filepath.Join(seedPath, "context", "team.md"):                                       "team context\n",
		seedLayout.ProjectDB():                                                              "patterns\n",
		filepath.Join(seedLayout.Rules(), "security", "RULE.md"):                            "rule\n",
		filepath.Join(seedLayout.Workflows(), "release", "WORKFLOW.md"):                     "workflow\n",
		seedLayout.ProjectProfile():                                                         "{}\n",
		seedLayout.WorkspaceProfile():                                                       "{}\n",
		seedLayout.WorkspaceSpec():                                                          "{}\n",
		filepath.Join(seedLayout.StoreDocuments("projects"), "api", "project-profile.json"): "{}\n",
		filepath.Join(seedLayout.CommandStates(), "sync", "state.json"):                     "{}\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}
