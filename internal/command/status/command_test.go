package status

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	"github.com/stretchr/testify/require"
)

func TestStatusProjectReadOnlyDoesNotCreateDB(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}

	cmd := Cmd(cont)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(nil)

	require.NoError(t, cmd.Execute())
	require.NoFileExists(t, layout.New(seedPath).ProjectDB())
	text := out.String()
	require.Contains(t, text, "demo-app")
	require.Contains(t, text, "project")
}

func TestStatusProjectShowsCodeGraphBaselineAndPatterns(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	navPath := navigation.SnapshotPath(root)
	require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0o755))
	require.NoError(t, os.WriteFile(navPath, []byte(`{"files":[{"path":"main.go"}],"nodes":[{"id":"n1"}],"calls":[{"source":"n1","target":"n2"}]}`), 0o644))

	baselinePath := layout.New(seedPath).SemanticBaseline()
	require.NoError(t, os.MkdirAll(filepath.Dir(baselinePath), 0o755))
	require.NoError(t, os.WriteFile(baselinePath, []byte(`{"version":1,"files":[{"path":"main.go"}],"nodes":[{"id":"n1"}],"file_hashes":{"main.go":"abc"}}`), 0o644))

	repo, err := boltdb.NewPatternRepository(layout.New(seedPath).ProjectDB())
	require.NoError(t, err)
	require.NoError(t, repo.Save(context.Background(), &domain.Pattern{
		ID:          "p1",
		Name:        "Init Pattern",
		Category:    domain.CategoryStructure,
		Description: "desc",
		Rule:        "rule",
		Confidence:  0.9,
		Status:      domain.PatternStatusActive,
	}))
	require.NoError(t, repo.Close())

	cont, err := container.NewContainer(context.Background(), seedPath)
	require.NoError(t, err)
	defer cont.Close()

	cmd := Cmd(cont)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())

	text := out.String()
	require.Contains(t, text, "demo-app")
	require.Contains(t, text, "1")

	// 验证对新版紧凑型 version=2 semantic-baseline.json 的只读解析。
	require.NoError(t, os.WriteFile(baselinePath, []byte(`{"version":2,"entries":{"main.go":{"l":"go","ch":"abc","sym":[{"n":"Run","k":"function","e":true},{"n":"Cfg","k":"struct","e":true}]}}}`), 0o644))
	out.Reset()
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "2")
}

func TestStatusWorkspaceListsChildProjects(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-ws"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "api", Language: "go"},
	}
	require.NoError(t, cfgRepo.Update(cfg))

	childSeed := filepath.Join(root, "api", ".skills-seed")
	require.NoError(t, os.MkdirAll(childSeed, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(childSeed, "config.yaml"), []byte("project: {}\n"), 0o644))

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}

	cmd := Cmd(cont)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())

	text := out.String()
	require.Contains(t, text, "demo-ws")
	require.Contains(t, text, "workspace")
	require.Contains(t, text, "api")
}

func TestStatusReadsReadOnlyPatternDBWithoutWritePermission(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "ro-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	dbPath := layout.New(seedPath).ProjectDB()
	repo, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)
	require.NoError(t, repo.Save(context.Background(), &domain.Pattern{
		ID:          "ro-pattern",
		Name:        "Read-only pattern",
		Category:    domain.CategoryStructure,
		Description: "desc",
		Rule:        "rule",
		Confidence:  0.9,
		Status:      domain.PatternStatusActive,
	}))
	require.NoError(t, repo.Close())
	require.NoError(t, os.Chmod(dbPath, 0o400))
	t.Cleanup(func() { _ = os.Chmod(dbPath, 0o600) })

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}
	cmd := Cmd(cont)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "1 total (active 1, stale 0)")
}

func TestStatusReportsLockedAndCorruptedStorageExplicitly(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "diag-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	// 1. 写入损坏的 navigation.json 与 semantic-baseline.json，并持有 project.db 排他写锁。
	navPath := navigation.SnapshotPath(root)
	require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0o755))
	require.NoError(t, os.WriteFile(navPath, []byte("{bad-json"), 0o644))

	baselinePath := layout.New(seedPath).SemanticBaseline()
	require.NoError(t, os.MkdirAll(filepath.Dir(baselinePath), 0o755))
	require.NoError(t, os.WriteFile(baselinePath, []byte("{bad-baseline"), 0o644))

	dbPath := layout.New(seedPath).ProjectDB()
	lockedWriter, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}
	var out bytes.Buffer
	cmd := Cmd(cont)
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())
	require.NoError(t, lockedWriter.Close())

	text := out.String()
	require.Contains(t, text, "CodeGraph")
	require.Contains(t, text, "读取失败")
	require.Contains(t, text, "语义基线")
	require.Contains(t, text, "写锁占用")
	require.NotContains(t, text, "共 0 条")

	// 2. 破坏 project.db 文件头，验证提示数据库损坏而非静默显示 0。
	require.NoError(t, os.WriteFile(dbPath, []byte("not-a-bolt-database"), 0o600))
	out.Reset()
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "project.db")
	require.Contains(t, out.String(), "读取失败")
	require.NotContains(t, out.String(), "共 0 条")
}

func TestStatusWorkspaceRejectsEscapingChildProjectPath(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	parent := t.TempDir()
	outside := filepath.Join(parent, "outside-secret-repo")
	outsideSeed := filepath.Join(outside, ".skills-seed")
	require.NoError(t, os.MkdirAll(outsideSeed, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outsideSeed, "config.yaml"), []byte("profile:\n  name: secret\n"), 0o644))
	outsideDB := layout.New(outsideSeed).ProjectDB()
	patRepo, err := boltdb.NewPatternRepository(outsideDB)
	require.NoError(t, err)
	require.NoError(t, patRepo.Save(context.Background(), &domain.Pattern{
		ID:          "secret-pat",
		Name:        "Secret",
		Category:    domain.CategoryStructure,
		Description: "desc",
		Rule:        "rule",
		Confidence:  0.9,
		Status:      domain.PatternStatusActive,
	}))
	require.NoError(t, patRepo.Close())

	wsRoot := filepath.Join(parent, "workspace")
	wsSeed := filepath.Join(wsRoot, ".skills-seed")
	cfgRepo, err := config.NewRepository(wsSeed, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-ws"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = wsRoot
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "escape", Path: "../outside-secret-repo", Language: "go"},
	}
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{
		SeedPath:   wsSeed,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}
	var out bytes.Buffer
	cmd := Cmd(cont)
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())

	text := out.String()
	require.Contains(t, text, "escape")
	require.Contains(t, text, "path:")
	// 严禁读取外部仓库的 initialized 状态或 pattern 数量。
	require.NotContains(t, text, i18n.Get("StatusStateReady"))
}

func TestStatusDisplaysPrimarySkillsPathAndConfiguredLinks(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills", ".cursor/skills"}
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}
	cmd := Cmd(cont)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())

	text := out.String()
	require.Contains(t, text, ".agents/skills/demo-app-dev")
	require.Contains(t, text, "links: .claude/skills, .cursor/skills")
}
