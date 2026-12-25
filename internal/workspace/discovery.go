package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

// ignoredDirs 是工作区自动发现时跳过的目录，避免依赖、构建产物和生成内容被识别为子项目。
var ignoredDirs = map[string]bool{
	".git":         true,
	".skills-seed": true,
	".claude":      true,
	".agents":      true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"coverage":     true,
}

// projectMarkerFiles 是用于识别子项目根目录的典型项目、构建、依赖和部署配置文件。
var projectMarkerFiles = []string{
	"install.sh",
	"_install.sh",
	"update.sh",
	"preinst.sh",
	"postinst.sh",
	"postinst_after.sh",
	"functions.sh",
	"install.ini",
	"package.json",
	"pnpm-workspace.yaml",
	"pnpm-lock.yaml",
	"yarn.lock",
	"package-lock.json",
	"bun.lock",
	"bun.lockb",
	"deno.json",
	"deno.jsonc",
	"tsconfig.json",
	"vite.config.ts",
	"vite.config.js",
	"next.config.js",
	"nuxt.config.ts",
	"go.mod",
	"go.work",
	"pyproject.toml",
	"requirements.txt",
	"setup.py",
	"setup.cfg",
	"Pipfile",
	"poetry.lock",
	"uv.lock",
	"Cargo.toml",
	"pom.xml",
	"mvnw",
	"build.gradle",
	"build.gradle.kts",
	"settings.gradle",
	"settings.gradle.kts",
	"gradlew",
	"build.sbt",
	"composer.json",
	"Gemfile",
	"mix.exs",
	"CMakeLists.txt",
	"Dockerfile",
	"docker-compose.yml",
	"docker-compose.yaml",
	"compose.yml",
	"compose.yaml",
	"buf.yaml",
	"buf.work.yaml",
	"openapi.yaml",
	"openapi.yml",
	"Chart.yaml",
	"kustomization.yaml",
	"main.tf",
}

// projectMarkerExtensions 是用于识别 .NET 等工程文件的项目标记扩展名。
var projectMarkerExtensions = []string{
	".csproj",
	".fsproj",
	".vbproj",
	".sln",
}

// markerGroups 按生态或用途组织项目标记，用于推断子项目类型和语言。
var markerGroups = map[string][]string{
	"shell": {
		"install.sh",
		"_install.sh",
		"update.sh",
		"preinst.sh",
		"postinst.sh",
		"postinst_after.sh",
		"functions.sh",
		"install.ini",
	},
	"node": {
		"package.json",
		"pnpm-workspace.yaml",
		"pnpm-lock.yaml",
		"yarn.lock",
		"package-lock.json",
		"bun.lock",
		"bun.lockb",
		"deno.json",
		"deno.jsonc",
		"tsconfig.json",
		"vite.config.ts",
		"vite.config.js",
		"next.config.js",
		"nuxt.config.ts",
	},
	"go":        {"go.mod", "go.work"},
	"python":    {"pyproject.toml", "requirements.txt", "setup.py", "setup.cfg", "Pipfile", "poetry.lock", "uv.lock"},
	"java":      {"pom.xml", "mvnw", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts", "gradlew"},
	"dotnet":    {".csproj", ".fsproj", ".vbproj", ".sln"},
	"contracts": {"buf.yaml", "buf.work.yaml", "openapi.yaml", "openapi.yml"},
	"infra":     {"Chart.yaml", "kustomization.yaml", "main.tf"},
	"container": {"Dockerfile", "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"},
}

// DiscoverProjects 从工作区根目录的第一层目录自动发现子项目候选
func DiscoverProjects(root string) []config.WorkspaceProjectConfig {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	projects := make([]config.WorkspaceProjectConfig, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		name := entry.Name()
		if ignoredDirs[name] {
			continue
		}

		project, ok := detectProject(root, name)
		if !ok {
			continue
		}
		projects = append(projects, project)
	}

	sort.Slice(projects, func(i, j int) bool {
		return projects[i].Path < projects[j].Path
	})
	return projects
}

func detectProject(root, rel string) (config.WorkspaceProjectConfig, bool) {
	abs := filepath.Join(root, rel)
	if !isGitRepository(abs) {
		return config.WorkspaceProjectConfig{}, false
	}

	projectType, language := InferProjectKindAndLanguage(abs)
	id := sanitizeID(filepath.Base(rel))
	if id == "" {
		id = "project"
	}
	return config.WorkspaceProjectConfig{
		ID:       id,
		Path:     filepath.ToSlash(rel),
		Type:     projectType,
		Language: language,
	}, true
}

// fallbackSourceSubdirs 是顶层未命中项目标记时向下探测一层的常见源码子目录列表。
var fallbackSourceSubdirs = []string{"app", "src", "backend", "frontend"}

func DetectProjectKindAndLanguage(root string) (string, string, bool) {
	markerRoot, subHint, markers := resolveProjectMarkers(root)
	if len(markers) > 0 {
		projectType, language := inferTypeAndLanguage(markerRoot, markers)
		projectType = refineSubdirProjectType(subHint, projectType)
		return projectType, language, true
	}
	if projectType, language, ok := detectSubdirSourceExtensionLanguage(root); ok {
		return projectType, language, true
	}
	return "", "", false
}

func InferProjectKindAndLanguage(root string) (string, string) {
	if projectType, language, ok := DetectProjectKindAndLanguage(root); ok {
		return projectType, language
	}
	return "project", "unknown"
}

func resolveProjectMarkers(root string) (string, string, map[string]bool) {
	markers := collectProjectMarkers(root)
	if len(markers) > 0 {
		return root, "", markers
	}
	for _, sub := range fallbackSourceSubdirs {
		subAbs := filepath.Join(root, sub)
		info, err := os.Stat(subAbs)
		if err != nil || !info.IsDir() {
			continue
		}
		subMarkers := collectProjectMarkers(subAbs)
		if len(subMarkers) > 0 {
			return subAbs, sub, subMarkers
		}
	}
	return root, "", markers
}

func refineSubdirProjectType(subHint, projectType string) string {
	if subHint == "frontend" && (projectType == "backend" || projectType == "project") {
		return "frontend"
	}
	return projectType
}

func detectSubdirSourceExtensionLanguage(root string) (string, string, bool) {
	type extRule struct {
		ext         string
		projectType string
		language    string
	}
	rules := []extRule{
		{ext: ".go", projectType: "backend", language: "go"},
		{ext: ".ts", projectType: "backend", language: "typescript"},
		{ext: ".tsx", projectType: "frontend", language: "typescript"},
		{ext: ".vue", projectType: "frontend", language: "typescript"},
		{ext: ".js", projectType: "backend", language: "javascript"},
		{ext: ".jsx", projectType: "frontend", language: "javascript"},
		{ext: ".py", projectType: "backend", language: "python"},
		{ext: ".rs", projectType: "service", language: "rust"},
		{ext: ".java", projectType: "backend", language: "java"},
		{ext: ".cs", projectType: "backend", language: "csharp"},
		{ext: ".php", projectType: "backend", language: "php"},
		{ext: ".rb", projectType: "backend", language: "ruby"},
		{ext: ".ex", projectType: "backend", language: "elixir"},
		{ext: ".exs", projectType: "backend", language: "elixir"},
		{ext: ".cpp", projectType: "library", language: "cpp"},
		{ext: ".cc", projectType: "library", language: "cpp"},
		{ext: ".tpl", projectType: "library", language: "template"},
		{ext: ".tmpl", projectType: "library", language: "template"},
		{ext: ".proto", projectType: "contracts", language: "protobuf"},
		{ext: ".sh", projectType: "infra", language: "shell"},
	}

	for _, sub := range fallbackSourceSubdirs {
		subAbs := filepath.Join(root, sub)
		entries, err := os.ReadDir(subAbs)
		if err != nil {
			continue
		}
		counts := make(map[string]int)
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if ext != "" {
				counts[ext]++
			}
		}
		for _, rule := range rules {
			if counts[rule.ext] > 0 {
				return refineSubdirProjectType(sub, rule.projectType), rule.language, true
			}
		}
	}

	// 顶层与常见一级子目录均未命中工程清单时，浅层扫描前 3 层目录后缀以识别纯模板仓（.tpl/.tmpl）或契约仓（.proto）。
	treeCounts := collectShallowExtensionCounts(root, 3)
	for _, rule := range rules {
		if treeCounts[rule.ext] > 0 {
			return rule.projectType, rule.language, true
		}
	}
	return "", "", false
}

func collectShallowExtensionCounts(root string, maxDepth int) map[string]int {
	counts := make(map[string]int)
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				if ignoredDirs[name] || strings.HasPrefix(name, ".") {
					continue
				}
				walk(filepath.Join(dir, name), depth+1)
				continue
			}
			if ext := strings.ToLower(filepath.Ext(name)); ext != "" {
				counts[ext]++
			}
		}
	}
	walk(root, 0)
	return counts
}

func isGitRepository(root string) bool {
	return pathExists(filepath.Join(root, ".git"))
}

func collectProjectMarkers(abs string) map[string]bool {
	markers := map[string]bool{}
	for _, marker := range projectMarkerFiles {
		if pathExists(filepath.Join(abs, marker)) {
			markers[marker] = true
		}
	}

	entries, err := os.ReadDir(abs)
	if err != nil {
		return markers
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		for _, ext := range projectMarkerExtensions {
			if strings.HasSuffix(name, ext) {
				markers[ext] = true
			}
		}
	}
	return markers
}

func inferTypeAndLanguage(abs string, markers map[string]bool) (string, string) {
	if hasAnyMarker(markers, markerGroups["node"]) {
		if isFrontendPackage(filepath.Join(abs, "package.json")) {
			return "frontend", inferNodeLanguage(abs, markers)
		}
		return "backend", inferNodeLanguage(abs, markers)
	}
	if hasAnyMarker(markers, markerGroups["go"]) {
		if pathExists(filepath.Join(abs, "cmd")) || pathExists(filepath.Join(abs, "internal")) {
			return "backend", "go"
		}
		return "library", "go"
	}
	if hasAnyMarker(markers, markerGroups["python"]) {
		return "backend", "python"
	}
	if markers["Cargo.toml"] {
		return "service", "rust"
	}
	if hasAnyMarker(markers, markerGroups["java"]) {
		return "backend", "java"
	}
	if markers["build.sbt"] {
		return "backend", "scala"
	}
	if markers["composer.json"] {
		return "backend", "php"
	}
	if markers["Gemfile"] {
		return "backend", "ruby"
	}
	if markers["mix.exs"] {
		return "backend", "elixir"
	}
	if markers["CMakeLists.txt"] {
		return "library", "cpp"
	}
	if hasAnyMarker(markers, markerGroups["dotnet"]) {
		return "backend", "csharp"
	}
	if hasAnyMarker(markers, markerGroups["shell"]) {
		return "infra", "shell"
	}
	if hasAnyMarker(markers, markerGroups["contracts"]) {
		return "contracts", "unknown"
	}
	if hasAnyMarker(markers, markerGroups["infra"]) {
		return "infra", "unknown"
	}
	if hasAnyMarker(markers, markerGroups["container"]) {
		return "service", "unknown"
	}
	return "project", "unknown"
}

func inferNodeLanguage(abs string, markers map[string]bool) string {
	if markers["tsconfig.json"] || markers["vite.config.ts"] || markers["nuxt.config.ts"] {
		return "typescript"
	}
	data, err := os.ReadFile(filepath.Join(abs, "package.json"))
	if err != nil {
		return "javascript"
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "javascript"
	}
	for _, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name := range deps {
			switch strings.ToLower(name) {
			case "typescript", "ts-node", "tsx":
				return "typescript"
			}
		}
	}
	return "javascript"
}

func hasAnyMarker(markers map[string]bool, names []string) bool {
	for _, name := range names {
		if markers[name] {
			return true
		}
	}
	return false
}

func isFrontendPackage(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Scripts         map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}

	for _, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name := range deps {
			switch strings.ToLower(name) {
			case "react", "vue", "@angular/core", "next", "nuxt", "vite", "svelte":
				return true
			}
		}
	}
	if _, ok := pkg.Scripts["dev"]; ok {
		return pathExists(filepath.Join(filepath.Dir(path), "src")) || pathExists(filepath.Join(filepath.Dir(path), "pages"))
	}
	return false
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sanitizeID(value string) string {
	value = strings.ToLower(value)
	var b strings.Builder
	previousHyphen := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			previousHyphen = false
			continue
		}
		if !previousHyphen {
			b.WriteRune('-')
			previousHyphen = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// ProfileFromConfig 从配置构造工作区画像（保留配置中手工声明的依赖与特殊路径）
func ProfileFromConfig(name, root string, cfg config.WorkspaceConfig) *domain.WorkspaceProfile {
	projects := make([]domain.WorkspaceProject, 0, len(cfg.Projects))
	for _, project := range cfg.Projects {
		projects = append(projects, domain.WorkspaceProject{
			ID:       project.ID,
			Path:     project.Path,
			Type:     project.Type,
			Language: project.Language,
		})
	}

	return &domain.WorkspaceProfile{
		Name:         name,
		RootPath:     root,
		Projects:     projects,
		Shared:       cleanWorkspacePaths(cfg.Shared),
		Contracts:    cleanWorkspacePaths(cfg.Contracts),
		Infra:        cleanWorkspacePaths(cfg.Infra),
		Dependencies: cleanWorkspaceDependencies(cfg.Dependencies),
	}
}
