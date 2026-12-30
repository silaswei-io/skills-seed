package learncurrent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceCurrentRunChildRejectsUnsafeLogsPath(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := cfgRepo.Get()
	cfg.Logging.Enabled = true
	cfg.Logging.LogsPath = "."
	cfg.Logging.Level = "info"
	cfg.Logging.MaxLogFiles = 5

	run := &learnWorkspaceCurrentRun{}
	childCont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfg,
		ConfigRepo: cfgRepo,
	}

	_, _, err = run.runChild(context.Background(), childCont, "child", &workspaceProjectProgress{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "logs_path")

	entries, readErr := os.ReadDir(seedPath)
	require.NoError(t, readErr)
	for _, entry := range entries {
		require.NotEqual(t, ".log", filepath.Ext(entry.Name()), "must not write log files directly under .skills-seed/")
	}
}
