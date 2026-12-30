package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestRepositorySaveReplacesPairAndPreservesScripts(t *testing.T) {
	repo := NewRepository(t.TempDir())
	require.NoError(t, repo.Save(domain.Workflow{ID: "deploy", Name: "Deploy", Content: "old", Summary: "验证变更。", RouteTerms: []string{"验证", "变更", "验证"}}))
	scriptPath := filepath.Join(repo.ScriptsDir("deploy"), "run.sh")
	require.NoError(t, os.WriteFile(scriptPath, []byte("#!/bin/sh\n"), 0o755))

	require.NoError(t, repo.Save(domain.Workflow{ID: "deploy", Name: "Deploy v2", Content: "new"}))

	workflow, err := repo.Get("deploy")
	require.NoError(t, err)
	require.Equal(t, "Deploy v2", workflow.Name)
	require.Equal(t, "new", workflow.Content)
	require.Equal(t, "", workflow.Summary)
	require.Empty(t, workflow.RouteTerms)
	require.FileExists(t, scriptPath)
}

func TestRepositoryRejectsSymlinksInWorkflowAndScripts(t *testing.T) {
	parent := t.TempDir()
	secretFile := filepath.Join(parent, "global-config.yaml")
	require.NoError(t, os.WriteFile(secretFile, []byte("api_key: sk-secret"), 0o600))

	// 1. 脚本文件为符号链接必须被 Scripts/Get/List 拒绝。
	seedPath1 := filepath.Join(parent, "repo1", ".skills-seed")
	repo1 := NewRepository(seedPath1)
	require.NoError(t, repo1.Save(domain.Workflow{ID: "deploy", Name: "Deploy", Content: "steps"}))
	require.NoError(t, os.Symlink(secretFile, filepath.Join(repo1.ScriptsDir("deploy"), "leak.sh")))

	_, err := repo1.Scripts("deploy")
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
	_, err = repo1.Get("deploy")
	require.Error(t, err)
	_, err = repo1.List()
	require.Error(t, err)

	// 2. WORKFLOW.md 为符号链接必须被拒绝。
	seedPath2 := filepath.Join(parent, "repo2", ".skills-seed")
	repo2 := NewRepository(seedPath2)
	require.NoError(t, repo2.Save(domain.Workflow{ID: "release", Name: "Release", Content: "steps"}))
	wfMD := filepath.Join(seedPath2, "workflows", "release", "WORKFLOW.md")
	require.NoError(t, os.Remove(wfMD))
	require.NoError(t, os.Symlink(secretFile, wfMD))

	_, err = repo2.Get("release")
	require.Error(t, err)
	require.Contains(t, err.Error(), "symlink")
}
