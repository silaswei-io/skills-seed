package initcmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/stretchr/testify/require"
)

func TestInitCommandDefaultSkillsDirEmptyLinksAndFlags(t *testing.T) {
	t.Run("default writes dir .agents/skills and links []", func(t *testing.T) {
		root := t.TempDir()
		initGitDir(t, root)
		t.Chdir(root)

		cmd := Cmd()
		cmd.SetArgs([]string{"--yes"})
		require.NoError(t, cmd.Execute())

		raw, err := os.ReadFile(filepath.Join(root, ".skills-seed", "config.yaml"))
		require.NoError(t, err)
		require.Contains(t, string(raw), `dir: ".agents/skills"`)
		require.Contains(t, string(raw), "links: []")

		repo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
		require.NoError(t, err)
		require.Equal(t, ".agents/skills", repo.GetEffectiveSkillsDir())
		require.Empty(t, repo.GetEffectiveSkillsLinks())
	})

	t.Run("supports --skills-dir and repeatable --link", func(t *testing.T) {
		root := t.TempDir()
		initGitDir(t, root)
		t.Chdir(root)

		cmd := Cmd()
		cmd.SetArgs([]string{"--yes", "--skills-dir", "custom-skills", "--link", ".claude/skills", "--link", ".cursor/skills"})
		require.NoError(t, cmd.Execute())

		repo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
		require.NoError(t, err)
		require.Equal(t, "custom-skills", repo.GetEffectiveSkillsDir())
		require.Equal(t, []string{".claude/skills", ".cursor/skills"}, repo.GetEffectiveSkillsLinks())
	})

	t.Run("rejects escaping --skills-dir and --link before creating .skills-seed", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "repo")
		outside := filepath.Join(parent, "outside")
		require.NoError(t, os.MkdirAll(root, 0o755))
		require.NoError(t, os.MkdirAll(outside, 0o755))
		initGitDir(t, root)
		t.Chdir(root)

		cmd := Cmd()
		cmd.SetArgs([]string{"--yes", "--skills-dir", "../outside"})
		require.Error(t, cmd.Execute())
		require.NoDirExists(t, filepath.Join(root, ".skills-seed"))

		cmd2 := Cmd()
		cmd2.SetArgs([]string{"--yes", "--link", "../outside"})
		require.Error(t, cmd2.Execute())
		require.NoDirExists(t, filepath.Join(root, ".skills-seed"))

		// 软链越界拦截
		require.NoError(t, os.Symlink(outside, filepath.Join(root, ".claude")))
		cmd3 := Cmd()
		cmd3.SetArgs([]string{"--yes", "--link", ".claude/skills"})
		require.Error(t, cmd3.Execute())
		require.NoDirExists(t, filepath.Join(root, ".skills-seed"))
	})
}

func TestResetSafelyCleansManifestManagedSymlinksOnly(t *testing.T) {
	root := t.TempDir()
	initGitDir(t, root)
	t.Chdir(root)

	cmd := Cmd()
	cmd.SetArgs([]string{"--yes", "--skills-name", "demo-dev", "--link", ".claude/skills"})
	require.NoError(t, cmd.Execute())

	// 创建主目录与受管软链并登记进 manifest.json。
	primary := filepath.Join(root, ".agents", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(primary, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(primary, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: demo\n---\n"), 0o644))

	// 同级放置用户自有技能与真实目录（即使出现在 manifest 中也不允许误删真实目录）。
	userSibling := filepath.Join(root, ".claude", "skills", "my-custom-skill", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(userSibling), 0o755))
	require.NoError(t, os.WriteFile(userSibling, []byte("# Keep me\n"), 0o644))

	userRealDirFile := filepath.Join(root, ".cursor", "skills", "demo-dev", "keep.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(userRealDirFile), 0o755))
	require.NoError(t, os.WriteFile(userRealDirFile, []byte("real dir\n"), 0o644))

	symRes, err := skilloutput.SyncManagedSymlinks(root, primary, []string{".claude/skills"}, nil)
	require.NoError(t, err)
	seedPath := filepath.Join(root, ".skills-seed")
	manifestPath := skilloutput.ManifestPath(seedPath, config.DefaultSkillsTarget)
	require.NoError(t, skilloutput.WriteManifest(primary, manifestPath, skilloutput.Manifest{
		OutputPath: ".agents/skills/demo-dev",
		ManagedSymlinks: append(symRes.Managed, skilloutput.ManagedSymlink{
			LinkPath: ".cursor/skills/demo-dev",
			Target:   "../../.agents/skills/demo-dev",
		}),
	}))

	// 执行完整 reset。
	resetCmd := ResetCmd()
	resetCmd.SetArgs([]string{"--locale", "en-US"})
	require.NoError(t, resetCmd.Execute())

	// 受管软链应被清理；用户同级技能与真实目录必须完整保留。
	_, err = os.Lstat(filepath.Join(root, ".claude", "skills", "demo-dev"))
	require.True(t, os.IsNotExist(err), "managed symlink must be removed on reset")
	require.FileExists(t, userSibling)
	require.FileExists(t, userRealDirFile)
	require.FileExists(t, filepath.Join(primary, "SKILL.md"))

	// 重新初始化后的配置默认写 dir: .agents/skills 与 links: []。
	repo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	require.Equal(t, ".agents/skills", repo.GetEffectiveSkillsDir())
	require.Empty(t, repo.GetEffectiveSkillsLinks())
}
