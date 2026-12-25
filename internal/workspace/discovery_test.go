package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestSpecFromProfileUsesRequestedLocaleForFallbackRules(t *testing.T) {
	profile := &domain.WorkspaceProfile{
		Name: "demo",
		Projects: []domain.WorkspaceProject{
			{ID: "backend", Path: "backend"},
		},
		Contracts: []domain.WorkspacePath{{Path: "contracts"}},
		Shared:    []domain.WorkspacePath{{Path: "shared"}},
		Infra:     []domain.WorkspacePath{{Path: "infra"}},
	}

	spec := SpecFromProfile(profile, "en-US")

	require.Len(t, spec.Rules, 1)
	require.Equal(t, "Define cross-project boundaries first", spec.Rules[0].Title)
	for _, route := range spec.Routing {
		require.NotRegexp(t, `[\p{Han}]`, route.Reason)
	}
}

func TestDiscoverProjectsUsesOnlyFirstLevelGitRepositories(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "backend", "go.mod"), "module example.com/backend\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "backend", ".git"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "backend", "internal"), 0755))
	writeFile(t, filepath.Join(root, "nested", "service", "go.mod"), "module example.com/service\n")
	writeFile(t, filepath.Join(root, "frontend", "package.json"), `{"dependencies":{"react":"latest"}}`)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "frontend", ".git"), 0755))
	writeFile(t, filepath.Join(root, "not-a-repo", "go.mod"), "module example.com/not-a-repo\n")
	writeFile(t, filepath.Join(root, "README.md"), "# workspace\n")

	projects := DiscoverProjects(root)

	require.Len(t, projects, 2)
	require.Equal(t, "backend", projects[0].ID)
	require.Equal(t, "backend", projects[0].Path)
	require.Equal(t, "backend", projects[0].Type)
	require.Equal(t, "go", projects[0].Language)
	require.Equal(t, "frontend", projects[1].ID)
	require.Equal(t, "frontend", projects[1].Path)
	require.Equal(t, "frontend", projects[1].Type)
	require.Equal(t, "javascript", projects[1].Language)
}

func TestDiscoverProjectsClassifiesGitRepositoriesByMarkers(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "dotnet", "service.csproj"), "<Project />\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "dotnet", ".git"), 0755))
	writeFile(t, filepath.Join(root, "infra", "Chart.yaml"), "apiVersion: v2\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "infra", ".git"), 0755))
	writeFile(t, filepath.Join(root, "php", "composer.json"), "{}\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "php", ".git"), 0755))
	writeFile(t, filepath.Join(root, "rust", "Cargo.toml"), "[package]\n")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "rust", ".git"), 0755))

	projects := DiscoverProjects(root)

	require.Len(t, projects, 4)
	require.Equal(t, "dotnet", projects[0].ID)
	require.Equal(t, "backend", projects[0].Type)
	require.Equal(t, "csharp", projects[0].Language)
	require.Equal(t, "infra", projects[1].ID)
	require.Equal(t, "infra", projects[1].Type)
	require.Equal(t, "unknown", projects[1].Language)
	require.Equal(t, "php", projects[2].ID)
	require.Equal(t, "php", projects[2].Language)
	require.Equal(t, "rust", projects[3].ID)
	require.Equal(t, "rust", projects[3].Language)
}

func TestDiscoverProjectsIncludesShellGitRepositories(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "base-xengine", ".git"), 0755))
	writeFile(t, filepath.Join(root, "base-xengine", "install.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(root, "base-xengine", "functions.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(root, "base-xengine", "install.ini"), "[install]\n")

	projects := DiscoverProjects(root)

	require.Len(t, projects, 1)
	require.Equal(t, "base-xengine", projects[0].ID)
	require.Equal(t, "base-xengine", projects[0].Path)
	require.Equal(t, "infra", projects[0].Type)
	require.Equal(t, "shell", projects[0].Language)
}

func TestDetectProjectKindAndLanguageDistinguishesNodeLanguage(t *testing.T) {
	jsRoot := t.TempDir()
	writeFile(t, filepath.Join(jsRoot, "package.json"), `{"dependencies":{"react":"latest"}}`)

	projectType, language, ok := DetectProjectKindAndLanguage(jsRoot)
	require.True(t, ok)
	require.Equal(t, "frontend", projectType)
	require.Equal(t, "javascript", language)

	tsRoot := t.TempDir()
	writeFile(t, filepath.Join(tsRoot, "package.json"), `{"devDependencies":{"typescript":"latest","vite":"latest"}}`)
	writeFile(t, filepath.Join(tsRoot, "tsconfig.json"), "{}")

	projectType, language, ok = DetectProjectKindAndLanguage(tsRoot)
	require.True(t, ok)
	require.Equal(t, "frontend", projectType)
	require.Equal(t, "typescript", language)
}

func TestDiscoverProjectsPrioritizesAppLanguagesOverShellInstallScripts(t *testing.T) {
	root := t.TempDir()

	// 带 install.sh / update.sh 的 Go 微服务与 Vue/TS 前端不得被误判为 infra/shell。
	require.NoError(t, os.MkdirAll(filepath.Join(root, "go-svc", ".git"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "go-svc", "internal"), 0o755))
	writeFile(t, filepath.Join(root, "go-svc", "go.mod"), "module example.com/gosvc\n")
	writeFile(t, filepath.Join(root, "go-svc", "install.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(root, "go-svc", "update.sh"), "#!/bin/sh\n")

	require.NoError(t, os.MkdirAll(filepath.Join(root, "web-ui", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "web-ui", "package.json"), `{"dependencies":{"vue":"^3.0.0"}}`)
	writeFile(t, filepath.Join(root, "web-ui", "tsconfig.json"), `{}`)
	writeFile(t, filepath.Join(root, "web-ui", "install.sh"), "#!/bin/sh\n")

	require.NoError(t, os.MkdirAll(filepath.Join(root, "java-svc", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "java-svc", "pom.xml"), "<project/>\n")
	writeFile(t, filepath.Join(root, "java-svc", "postinst.sh"), "#!/bin/sh\n")

	projects := DiscoverProjects(root)
	require.Len(t, projects, 3)

	require.Equal(t, "go-svc", projects[0].ID)
	require.Equal(t, "backend", projects[0].Type)
	require.Equal(t, "go", projects[0].Language)

	require.Equal(t, "java-svc", projects[1].ID)
	require.Equal(t, "backend", projects[1].Type)
	require.Equal(t, "java", projects[1].Language)

	require.Equal(t, "web-ui", projects[2].ID)
	require.Equal(t, "frontend", projects[2].Type)
	require.Equal(t, "typescript", projects[2].Language)
}

func TestInferProjectKindAndLanguageProbesOneLevelSubdirectoriesWhenTopLevelHasNoMarkers(t *testing.T) {
	root := t.TempDir()

	// 1. app/ 子目录下含工程标记文件（如 pyproject.toml）。
	require.NoError(t, os.MkdirAll(filepath.Join(root, "py-template", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "py-template", "version.info"), "1.0.0\n")
	writeFile(t, filepath.Join(root, "py-template", "app", "pyproject.toml"), "[project]\nname = 'tpl'\n")

	// 2. frontend/ 子目录下含 package.json。
	require.NoError(t, os.MkdirAll(filepath.Join(root, "portal", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "portal", "frontend", "package.json"), `{"devDependencies":{"typescript":"^5.0.0"}}`)

	// 3. app/ 或 src/ 下无清单文件但含明确源码文件。
	require.NoError(t, os.MkdirAll(filepath.Join(root, "raw-templates", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "raw-templates", "app", "render.go"), "package app\n")

	projects := DiscoverProjects(root)
	require.Len(t, projects, 3)

	require.Equal(t, "portal", projects[0].ID)
	require.Equal(t, "frontend", projects[0].Type)
	require.Equal(t, "typescript", projects[0].Language)

	require.Equal(t, "py-template", projects[1].ID)
	require.Equal(t, "backend", projects[1].Type)
	require.Equal(t, "python", projects[1].Language)

	require.Equal(t, "raw-templates", projects[2].ID)
	require.Equal(t, "backend", projects[2].Type)
	require.Equal(t, "go", projects[2].Language)
}

func TestInferProjectKindAndLanguageDetectsTemplateRepositoriesAsTemplate(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scaffold-templates", ".git"), 0o755))
	writeFile(t, filepath.Join(root, "scaffold-templates", "service", "handler.go.tpl"), "package {{.Package}}\n")
	writeFile(t, filepath.Join(root, "scaffold-templates", "layout", "base.tmpl"), "{{define \"base\"}}{{end}}\n")

	projects := DiscoverProjects(root)
	require.Len(t, projects, 1)
	require.Equal(t, "scaffold-templates", projects[0].ID)
	require.Equal(t, "template", projects[0].Language)
}

func TestDetectProjectKindAndLanguageSupportsAllMainstreamLanguagesAndHybridRepos(t *testing.T) {
	// 1. 多语言混合仓（5 个 Python + 1 个 Go 辅助脚本）必须按主导语言识别为 python，严禁偏向 Go。
	hybridPy := t.TempDir()
	writeFile(t, filepath.Join(hybridPy, "src", "a.py"), "print(1)\n")
	writeFile(t, filepath.Join(hybridPy, "src", "b.py"), "print(2)\n")
	writeFile(t, filepath.Join(hybridPy, "src", "c.py"), "print(3)\n")
	writeFile(t, filepath.Join(hybridPy, "src", "d.py"), "print(4)\n")
	writeFile(t, filepath.Join(hybridPy, "src", "e.py"), "print(5)\n")
	writeFile(t, filepath.Join(hybridPy, "src", "helper.go"), "package main\n")
	_, lang, ok := DetectProjectKindAndLanguage(hybridPy)
	require.True(t, ok)
	require.Equal(t, "python", lang)

	// 2. Dockerfile + 源码文件不应停留为 unknown，而应补充识别出真实源码语言。
	dockerCpp := t.TempDir()
	writeFile(t, filepath.Join(dockerCpp, "Dockerfile"), "FROM alpine\n")
	writeFile(t, filepath.Join(dockerCpp, "src", "engine.cpp"), "int main() { return 0; }\n")
	writeFile(t, filepath.Join(dockerCpp, "src", "engine.h"), "#pragma once\n")
	projectType, lang, ok := DetectProjectKindAndLanguage(dockerCpp)
	require.True(t, ok)
	require.Equal(t, "service", projectType)
	require.Equal(t, "cpp", lang)

	// 3. 纯 C / Vue / Kotlin 源码仓探测。
	cRepo := t.TempDir()
	writeFile(t, filepath.Join(cRepo, "src", "main.c"), "int main(void) { return 0; }\n")
	writeFile(t, filepath.Join(cRepo, "src", "util.h"), "void util(void);\n")
	_, lang, ok = DetectProjectKindAndLanguage(cRepo)
	require.True(t, ok)
	require.Equal(t, "c", lang)

	vueRepo := t.TempDir()
	writeFile(t, filepath.Join(vueRepo, "src", "App.vue"), "<template><div/></template>\n")
	projectType, lang, ok = DetectProjectKindAndLanguage(vueRepo)
	require.True(t, ok)
	require.Equal(t, "frontend", projectType)
	require.Equal(t, "vue", lang)

	// 4. InferLanguageFromNavigation 按索引文件数主导判定，支持多语言混合与纯模板仓。
	require.Equal(t, "rust", InferLanguageFromNavigation(&codegraph.Index{
		Files: []codegraph.File{
			{Path: "src/lib.rs", Language: "rust"},
			{Path: "src/main.rs", Language: "rust"},
			{Path: "scripts/tool.go", Language: "go"},
		},
	}))
	require.Equal(t, "template", InferLanguageFromNavigation(&codegraph.Index{
		Unindexed: []string{"templates/api.tpl", "templates/model.tmpl"},
	}))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0644))
}
