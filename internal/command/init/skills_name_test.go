package initcmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestInitCommandCustomSkillsName(t *testing.T) {
	for _, tt := range []struct {
		name     string
		args     []string
		wantDir  string
		wantPath string
	}{
		{name: "default", args: []string{"--skills-name", "team-guide"}, wantDir: ".agents/skills", wantPath: ".agents/skills/team-guide"},
		{name: "custom-dir", args: []string{"--skills-name", "team-guide", "--skills-dir", ".custom/skills"}, wantDir: ".custom/skills", wantPath: ".custom/skills/team-guide"},
		{name: "legacy-claude", args: []string{"--skills-name", "team-guide", "--skills", "claude"}, wantDir: ".claude/skills", wantPath: ".claude/skills/team-guide"},
		{name: "legacy-codex", args: []string{"--skills-name", "team-guide", "--skills", "codex"}, wantDir: ".agents/skills", wantPath: ".agents/skills/team-guide"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			initGitDir(t, root)
			t.Chdir(root)
			cmd := Cmd()
			cmd.SetArgs(tt.args)
			require.NoError(t, cmd.Execute())
			repo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
			require.NoError(t, err)
			require.Equal(t, filepath.Base(root), repo.GetProjectConfig().Name)
			require.Equal(t, "team-guide", repo.GetSkillsConfig().Name)
			require.Equal(t, tt.wantDir, repo.GetEffectiveSkillsDir())
			require.Equal(t, tt.wantPath, repo.GetEffectiveSkillsPath())
		})
	}
}

func TestInitRejectsInvalidSkillsNameBeforeWriting(t *testing.T) {
	root := t.TempDir()
	initGitDir(t, root)
	t.Chdir(root)
	cmd := Cmd()
	cmd.SetArgs([]string{"--skills-name", "../escape"})
	require.Error(t, cmd.Execute())
	require.NoDirExists(t, filepath.Join(root, ".skills-seed"))
	require.Error(t, initializeSkillWithOptions(root, "en-US", domain.ModeProject, initializeSkillOptions{skillsName: "../escape"}))
	require.NoDirExists(t, filepath.Join(root, ".skills-seed"))

	require.NoError(t, initializeSkillWithOptions(root, "en-US", domain.ModeProject, initializeSkillOptions{}))
	path := filepath.Join(root, ".skills-seed", "config.yaml")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Error(t, resetSkillWithOptions("en-US", domain.ModeProject, initializeSkillOptions{skillsName: "../escape"}))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NoDirExists(t, filepath.Join(root, ".skills-seed.backup"))
}

func TestWorkspaceCustomSkillsNameIsNotInherited(t *testing.T) {
	root := t.TempDir()
	initGitDir(t, root)
	for _, child := range []string{"new-child", "existing-child"} {
		childRoot := filepath.Join(root, child)
		require.NoError(t, os.MkdirAll(childRoot, 0o755))
		initGitDir(t, childRoot)
		require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module example.com/"+child+"\n"), 0o644))
	}
	require.NoError(t, initializeSkillWithOptions(filepath.Join(root, "existing-child"), "en-US", domain.ModeProject, initializeSkillOptions{skillsName: "child-guide"}))
	require.NoError(t, initializeSkillWithOptions(root, "en-US", domain.ModeWorkspace, initializeSkillOptions{skillsName: "team-guide", skillsDir: ".agents/skills", skillsLinks: []string{".claude/skills"}}))
	for _, tt := range []struct {
		path   string
		name   string
		output string
		links  []string
	}{
		{"", "team-guide", ".agents/skills/team-guide", []string{".claude/skills"}},
		{"new-child", "", ".agents/skills/new-child-dev", []string{".claude/skills"}},
		{"existing-child", "child-guide", ".agents/skills/child-guide", []string{}},
	} {
		repo, err := config.NewRepository(filepath.Join(root, tt.path, ".skills-seed"), "en-US")
		require.NoError(t, err)
		require.Equal(t, tt.name, repo.GetSkillsConfig().Name)
		require.Equal(t, tt.output, repo.GetEffectiveSkillsPath())
		require.Equal(t, tt.links, repo.GetEffectiveSkillsLinks())
	}
}
