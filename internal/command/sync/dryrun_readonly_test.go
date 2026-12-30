package sync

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
	"github.com/stretchr/testify/require"
)

func TestWorkspaceSyncDryRunOpensChildContainersReadOnly(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	wsRoot := t.TempDir()
	wsSeed := filepath.Join(wsRoot, ".skills-seed")
	wsRepo, err := config.NewRepository(wsSeed, "en-US")
	require.NoError(t, err)
	wsCfg := wsRepo.Get()
	wsCfg.Project.Name = "suite"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, wsRepo.Update(wsCfg))

	childRoot := filepath.Join(wsRoot, "backend")
	require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".git"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644))

	childSeed := filepath.Join(childRoot, ".skills-seed")
	childRepo, err := config.NewRepository(childSeed, "en-US")
	require.NoError(t, err)
	childCfg := childRepo.Get()
	childCfg.Project.Name = "backend"
	childCfg.Project.Mode = domain.ModeProject
	childCfg.Project.RootPath = childRoot
	require.NoError(t, childRepo.Update(childCfg))

	// 在子项目放置旧版 cache/snapshots 文件，验证工作区 sync --dry-run 以 ReadOnly 打开子容器且绝不删除它。
	snapshotFile := filepath.Join(childSeed, "cache", "snapshots", "legacy.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(snapshotFile), 0o755))
	require.NoError(t, os.WriteFile(snapshotFile, []byte(`{"keep":true}`), 0o644))

	wsCont, err := container.NewContainerWithOptions(context.Background(), wsSeed, container.Options{ReadOnly: true})
	require.NoError(t, err)
	defer wsCont.Close()

	var out bytes.Buffer
	err = runSyncDryRun(context.Background(), &out, wsCont, nil, false, config.SemanticModeOff, false)
	require.NoError(t, err)
	require.FileExists(t, snapshotFile, "workspace sync --dry-run must open child containers in ReadOnly mode without deleting snapshots")
}
