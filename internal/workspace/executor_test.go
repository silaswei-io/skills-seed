package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestEffectiveParallelism(t *testing.T) {
	require.Equal(t, 1, EffectiveParallelism(domain.ModeProject, 0, 5))
	require.Equal(t, 3, EffectiveParallelism(domain.ModeWorkspace, 0, 3))
	require.Equal(t, defaultWorkspaceParallelismCap, EffectiveParallelism(domain.ModeWorkspace, 0, 20))
	require.Equal(t, 9, EffectiveParallelism(domain.ModeWorkspace, 9, 20))
}

func TestEffectiveProjectParallelism(t *testing.T) {
	require.Equal(t, 1, EffectiveProjectParallelism(domain.ModeProject, 0, 5))
	require.Equal(t, 1, EffectiveProjectParallelism(domain.ModeProject, 4, 5))
	require.Equal(t, 1, EffectiveProjectParallelism(domain.ModeWorkspace, 0, 0))
	require.Equal(t, 1, EffectiveProjectParallelism(domain.ModeWorkspace, 1, 13))
	require.Equal(t, 4, EffectiveProjectParallelism(domain.ModeWorkspace, 0, 13))
	require.Equal(t, 2, EffectiveProjectParallelism(domain.ModeWorkspace, 0, 2))
	require.Equal(t, 6, EffectiveProjectParallelism(domain.ModeWorkspace, 6, 13))
	require.Equal(t, 3, EffectiveProjectParallelism(domain.ModeWorkspace, 6, 3))
}

func TestEffectiveLocalParallelismDecoupledFromAgent(t *testing.T) {
	require.Equal(t, 1, EffectiveLocalParallelism(domain.ModeProject, 5))
	require.Equal(t, 1, EffectiveLocalParallelism(domain.ModeWorkspace, 0))
	require.Equal(t, 1, EffectiveLocalParallelism(domain.ModeWorkspace, 1))
	want := max(1, runtime.NumCPU())
	require.Equal(t, min(want, 100), EffectiveLocalParallelism(domain.ModeWorkspace, 100))
	require.Equal(t, min(want, 2), EffectiveLocalParallelism(domain.ModeWorkspace, 2))
}

func TestRunProjectTasksReturnsOriginatingErrorInsteadOfSiblingCancellation(t *testing.T) {
	rootCause := errors.New("normalization failed")
	var started sync.WaitGroup
	started.Add(2)

	err := RunProjectTasks(context.Background(), []config.WorkspaceProjectConfig{
		{ID: "canceled-project", Path: "a"},
		{ID: "failed-project", Path: "b"},
	}, 2, func(ctx context.Context, project config.WorkspaceProjectConfig) error {
		started.Done()
		started.Wait()
		if project.ID == "failed-project" {
			return rootCause
		}
		<-ctx.Done()
		return ctx.Err()
	})

	require.ErrorIs(t, err, rootCause)
	require.ErrorContains(t, err, "failed-project")
	require.NotContains(t, err.Error(), "canceled-project")
}

func TestRunProjectTasksReturnsCanceledContextWithoutRunningTasks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	called := false
	err := RunProjectTasks(ctx, []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend"},
	}, 1, func(ctx context.Context, project config.WorkspaceProjectConfig) error {
		called = true
		return nil
	})

	require.ErrorIs(t, err, context.Canceled)
	require.False(t, called)
}

func TestResolveProjectRootRejectsPathOutsideWorkspaceRoot(t *testing.T) {
	require.NoError(t, i18n.Init(i18n.LocaleEnglish))
	workspaceRoot := t.TempDir()

	projectRoot, err := ResolveProjectRoot(workspaceRoot, config.WorkspaceProjectConfig{ID: "backend", Path: "backend"})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(workspaceRoot, "backend"), projectRoot)

	_, err = ResolveProjectRoot(workspaceRoot, config.WorkspaceProjectConfig{ID: "escaped", Path: "../escaped"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "outside workspace root")

	// 子项目路径为指向工作区外部的符号链接时，同样必须经 CanonicalWithinRoot 拦截。
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	outside := filepath.Join(parent, "outside-repo")
	require.NoError(t, os.MkdirAll(ws, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(ws, "linked-child")))

	_, err = ResolveProjectRoot(ws, config.WorkspaceProjectConfig{ID: "linked", Path: "linked-child"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "outside workspace root")
}
