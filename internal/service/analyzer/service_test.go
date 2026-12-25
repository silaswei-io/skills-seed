package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetProjectStructure(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "cmd"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "internal"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))

	svc := &AnalyzerService{}
	structure, err := svc.GetProjectStructure(tmpDir)
	require.NoError(t, err)
	assert.Contains(t, structure, "cmd")
	assert.Contains(t, structure, "internal")
	assert.Contains(t, structure, "main.go")
}

func TestBuildCodebaseRunContextUsesCurrentFilesWithoutSourceSnapshots(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "service.go")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("package internal\nfunc Run() {}\n"), 0o644))
	svc := NewAnalyzerService(nil, &mocks.MockConfigReader{})
	run, err := svc.BuildCodebaseRunContext(context.Background(), root, "go", AnalyzeCodebaseOptions{
		FocusPaths:       []string{path},
		SelectedFiles:    []domain.FileInfo{{Path: "internal/service.go"}},
		SelectedFilesSet: true,
	})
	require.NoError(t, err)
	require.Equal(t, []agent.SampleFile{{Path: "internal/service.go"}}, run.SampleFiles)
	require.NoDirExists(t, filepath.Join(root, ".skills-seed", "cache", "snapshots"))
	require.NoDirExists(t, filepath.Join(root, ".skills-seed", "runtime", "diffs"))
}

func TestGetProjectStructureUsesConfiguredExclude(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "internal", "generated"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "internal", "generated", "wire.go"), []byte("package generated"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))

	mockAgent := &mocks.MockAgent{NameVal: "test", AvailableVal: true}
	svc := NewAnalyzerService(mockAgent, &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go", RootPath: tmpDir},
		Exclude:    []string{"internal/generated/**"},
	})
	structure, err := svc.GetProjectStructure(tmpDir)

	require.NoError(t, err)
	assert.Contains(t, structure, "main.go")
	assert.NotContains(t, structure, "wire.go")
}

func TestFindMainFiles(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "cmd", "server"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "cmd", "server", "main.go"), []byte("package main"), 0644))

	svc := &AnalyzerService{}
	mainFiles := svc.FindMainFiles(tmpDir)
	assert.NotEmpty(t, mainFiles)
	assert.Contains(t, mainFiles, "main.go")
}

func TestCollectSampleFiles(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "internal", "service"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "internal", "service", "user.go"), []byte("package service"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main_test.go"), []byte("package main"), 0644))

	svc := &AnalyzerService{}
	files := svc.collectSampleFilesFromRoots(tmpDir, nil, "go")
	assert.NotEmpty(t, files)
	assertSamplePathsContain(t, files, "main.go", "internal/service/user.go")
	for _, file := range files {
		assert.NotEqual(t, "main_test.go", file.Path)
	}
}

func TestCollectSampleFiles_ReturnsPathsWithoutEmbeddingContent(t *testing.T) {
	tmpDir := t.TempDir()
	longUTF8Content := "package main\n\n// " + strings.Repeat("创建SSH会话", 400)
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "webshell.go"), []byte(longUTF8Content), 0644))

	svc := &AnalyzerService{}
	files := svc.collectSampleFilesFromRoots(tmpDir, nil, "go")

	require.Len(t, files, 1)
	assert.Equal(t, "webshell.go", files[0].Path)
}

func TestCollectSampleFiles_DoesNotTreatVendorAsKeyword(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "vendor", "pkg"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "vendor", "pkg", "lib.go"), []byte("package pkg"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))

	svc := &AnalyzerService{}
	files := svc.collectSampleFilesFromRoots(tmpDir, nil, "go")
	assertSamplePathsContain(t, files, "main.go", "vendor/pkg/lib.go")
}

func TestCollectSampleFilesKeepsSourceFilesUnderDocs(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "docs", "examples"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "docs", "examples", "main.go"), []byte("package main"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "docs", "Guide.MD"), []byte("# guide"), 0644))

	svc := &AnalyzerService{}
	files := svc.collectSampleFilesFromRoots(tmpDir, nil, "go")

	require.Len(t, files, 1)
	require.Equal(t, "docs/examples/main.go", files[0].Path)
}

func TestCollectSampleFiles_UsesConfiguredExclude(t *testing.T) {
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "internal", "generated"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "internal", "generated", "wire.go"), []byte("package generated"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main"), 0644))

	mockAgent := &mocks.MockAgent{NameVal: "test", AvailableVal: true}
	svc := NewAnalyzerService(mockAgent, &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Locale: "zh-CN", Language: "go"},
		AgentCfg:   config.AgentConfig{Engine: "test"},
		Exclude:    []string{"internal/generated/**"},
	})

	files := svc.collectSampleFilesFromRoots(tmpDir, nil, "go")
	require.NotEmpty(t, files)
	for _, f := range files {
		assert.NotContains(t, f.Path, "internal/generated")
	}
}

func assertSamplePathsContain(t *testing.T, files []agent.SampleFile, expected ...string) {
	t.Helper()
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	for _, path := range expected {
		require.Contains(t, paths, path)
	}
}

func TestNewAnalyzerService_DefaultLocale(t *testing.T) {
	mockAgent := &mocks.MockAgent{NameVal: "test", AvailableVal: true}
	svc := NewAnalyzerService(mockAgent, nil)
	assert.NotNil(t, svc)
}
