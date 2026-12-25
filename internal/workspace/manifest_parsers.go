package workspace

import (
	"encoding/json"
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// manifestWalkSkippedDirs 是递归扫描嵌套包清单时必须跳过的依赖、缓存、构建产物与测试夹具目录。
var manifestWalkSkippedDirs = map[string]bool{
	"node_modules":     true,
	"vendor":           true,
	"dist":             true,
	"build":            true,
	"target":           true,
	"coverage":         true,
	"out":              true,
	"bin":              true,
	"obj":              true,
	"__pycache__":      true,
	"venv":             true,
	"env":              true,
	"virtualenv":       true,
	"testdata":         true,
	"third_party":      true,
	"pods":             true,
	"deriveddata":      true,
	"bower_components": true,
	"jspm_packages":    true,
	"site-packages":    true,
	"eggs":             true,
}

type uniqueOwnerIndex struct {
	owners    map[string]string
	ambiguous map[string]bool
}

func newUniqueOwnerIndex(capacity int) *uniqueOwnerIndex {
	return &uniqueOwnerIndex{
		owners:    make(map[string]string, capacity),
		ambiguous: make(map[string]bool),
	}
}

func (u *uniqueOwnerIndex) add(key, projectID string) {
	key = strings.TrimSpace(key)
	projectID = strings.TrimSpace(projectID)
	if key == "" || projectID == "" || u.ambiguous[key] {
		return
	}
	if prev, exists := u.owners[key]; exists {
		if prev != projectID {
			delete(u.owners, key)
			u.ambiguous[key] = true
		}
		return
	}
	u.owners[key] = projectID
}

func (u *uniqueOwnerIndex) lookup(key string) (string, bool) {
	if u == nil {
		return "", false
	}
	id, ok := u.owners[strings.TrimSpace(key)]
	return id, ok
}

type goModEntry struct {
	dir  string
	data goModParsed
}

type packageJSONEntry struct {
	dir  string
	data packageJSONParsed
}

type cargoTomlEntry struct {
	dir  string
	data cargoTomlParsed
}

type pomXMLEntry struct {
	dir  string
	data pomXMLParsed
}

type pyprojectEntry struct {
	dir  string
	data pyprojectParsed
}

type gradleEntry struct {
	dir      string
	fileName string
	data     gradleParsed
}

type dotnetProjEntry struct {
	dir      string
	fileName string
	data     dotnetProjParsed
}

type pyprojectParsed struct {
	Project          pyprojectProjectSection          `toml:"project"`
	DependencyGroups map[string][]any                 `toml:"dependency-groups"`
	Tool             pyprojectToolSection             `toml:"tool"`
}

type pyprojectProjectSection struct {
	Name                 string              `toml:"name"`
	Dependencies         []string            `toml:"dependencies"`
	OptionalDependencies map[string][]string `toml:"optional-dependencies"`
}

type pyprojectToolSection struct {
	Poetry pyprojectPoetrySection `toml:"poetry"`
	UV     pyprojectUVSection     `toml:"uv"`
}

type pyprojectPoetrySection struct {
	Name            string                             `toml:"name"`
	Dependencies    map[string]any                     `toml:"dependencies"`
	DevDependencies map[string]any                     `toml:"dev-dependencies"`
	Group           map[string]pyprojectPoetryDepGroup `toml:"group"`
}

type pyprojectPoetryDepGroup struct {
	Dependencies map[string]any `toml:"dependencies"`
}

type pyprojectUVSection struct {
	Sources map[string]any `toml:"sources"`
}

type gradleParsed struct {
	rootProjectName string
	groupID         string
	includeBuilds   []string
	projectDirs     []string
	mavenCoords     []gradleMavenCoord
	projectRefs     []string
}

type gradleMavenCoord struct {
	groupID    string
	artifactID string
	raw        string
}

type dotnetProjParsed struct {
	PackageID         string
	AssemblyName      string
	ProjectStem       string
	ProjectReferences []string
	PackageReferences []string
}

type dotnetProjXML struct {
	PropertyGroups []dotnetPropertyGroupXML `xml:"PropertyGroup"`
	ItemGroups     []dotnetItemGroupXML     `xml:"ItemGroup"`
}

type dotnetPropertyGroupXML struct {
	PackageID    string `xml:"PackageId"`
	AssemblyName string `xml:"AssemblyName"`
}

type dotnetItemGroupXML struct {
	ProjectReferences []dotnetIncludeRefXML `xml:"ProjectReference"`
	PackageReferences []dotnetIncludeRefXML `xml:"PackageReference"`
}

type dotnetIncludeRefXML struct {
	Include string `xml:"Include,attr"`
}

// walkProjectManifests 递归扫描单个工作区子项目内部的全部标准多语言构建清单，
// 自动跳过隐藏目录、依赖目录、构建产物目录以及其他工作区子项目的边界目录，且不追踪目录符号链接以防死循环。
func walkProjectManifests(info *projectManifestInfo, projectByAbsRoot map[string]string) {
	if info == nil || strings.TrimSpace(info.absRoot) == "" {
		return
	}
	cleanRoot := filepath.Clean(info.absRoot)
	ownID := strings.TrimSpace(info.project.ID)

	_ = filepath.WalkDir(cleanRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			cleanPath := filepath.Clean(path)
			if cleanPath == cleanRoot {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || manifestWalkSkippedDirs[strings.ToLower(name)] {
				return filepath.SkipDir
			}
			if otherID, ok := projectByAbsRoot[cleanPath]; ok && otherID != ownID {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}

		name := entry.Name()
		lower := strings.ToLower(name)
		dir := filepath.Dir(path)

		switch lower {
		case "go.mod":
			if content, readErr := os.ReadFile(path); readErr == nil {
				info.goMods = append(info.goMods, goModEntry{dir: dir, data: parseGoMod(string(content))})
			}
		case "package.json":
			if content, readErr := os.ReadFile(path); readErr == nil {
				var parsed packageJSONParsed
				if json.Unmarshal(content, &parsed) == nil {
					info.packageJSONs = append(info.packageJSONs, packageJSONEntry{dir: dir, data: parsed})
				}
			}
		case "cargo.toml":
			if content, readErr := os.ReadFile(path); readErr == nil {
				var parsed cargoTomlParsed
				if toml.Unmarshal(content, &parsed) == nil {
					info.cargoTomls = append(info.cargoTomls, cargoTomlEntry{dir: dir, data: parsed})
				}
			}
		case "pom.xml":
			if content, readErr := os.ReadFile(path); readErr == nil {
				var parsed pomXMLParsed
				if xml.Unmarshal(content, &parsed) == nil {
					info.pomXMLs = append(info.pomXMLs, pomXMLEntry{dir: dir, data: parsed})
				}
			}
		case "pyproject.toml":
			if content, readErr := os.ReadFile(path); readErr == nil {
				var parsed pyprojectParsed
				if toml.Unmarshal(content, &parsed) == nil {
					info.pyprojects = append(info.pyprojects, pyprojectEntry{dir: dir, data: parsed})
				}
			}
		case "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts":
			if content, readErr := os.ReadFile(path); readErr == nil {
				info.gradles = append(info.gradles, gradleEntry{
					dir:      dir,
					fileName: name,
					data:     parseGradleManifest(string(content)),
				})
			}
		default:
			if strings.HasSuffix(lower, ".csproj") || strings.HasSuffix(lower, ".fsproj") || strings.HasSuffix(lower, ".vbproj") {
				if content, readErr := os.ReadFile(path); readErr == nil {
					if parsed, ok := parseDotnetProject(name, content); ok {
						info.dotnetProjs = append(info.dotnetProjs, dotnetProjEntry{
							dir:      dir,
							fileName: name,
							data:     parsed,
						})
					}
				}
			}
		}
		return nil
	})
}

var (
	pep503SepRegexp         = regexp.MustCompile(`[-_.]+`)
	gradleBlockCommentRe    = regexp.MustCompile(`(?s)/\*.*?\*/`)
	gradleLineCommentRe     = regexp.MustCompile(`(?m)//.*$`)
	gradleRootProjectNameRe = regexp.MustCompile(`rootProject\.name\s*=\s*["']([^"']+)["']`)
	gradleGroupAssignRe     = regexp.MustCompile(`(?m)^\s*group\s*(?:=|\s)\s*["']([^"']+)["']`)
	gradleIncludeBuildRe    = regexp.MustCompile(`includeBuild\s*\(?\s*["']([^"']+)["']\s*\)?`)
	gradleProjectDirFileRe  = regexp.MustCompile(`\.projectDir\s*=\s*file\s*\(\s*["']([^"']+)["']\s*\)`)
	gradleProjectRefRe      = regexp.MustCompile(`project\s*\(\s*["']([^"']+)["']\s*\)`)
	gradleDepCoordStringRe  = regexp.MustCompile(`(?m)\b(?:implementation|api|compileOnly|runtimeOnly|testImplementation|testCompileOnly|testRuntimeOnly|annotationProcessor|kapt|ksp)\s*\(?\s*["']([^"':\s]+):([^"':\s]+)(?::[^"'\s]*)?["']`)
	gradleDepMapNamedRe     = regexp.MustCompile(`(?m)\b(?:implementation|api|compileOnly|runtimeOnly|testImplementation|testCompileOnly|testRuntimeOnly|annotationProcessor|kapt|ksp)\s*\(?[^\n]*\bgroup\s*[:=]\s*["']([^"']+)["'][^\n]*\bname\s*[:=]\s*["']([^"']+)["']`)
)

// normalizePythonPackageName 遵循 PEP 503 对 Python 包名做归一化（小写并将连续 -/_/. 折叠为 -）。
func normalizePythonPackageName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	return pep503SepRegexp.ReplaceAllString(strings.ToLower(trimmed), "-")
}

// parsePEP508Dependency 从 PEP 508 依赖声明中提取包名及可选的本地路径目标。
func parsePEP508Dependency(raw string) (pkgName string, localPath string) {
	spec := strings.TrimSpace(raw)
	if spec == "" {
		return "", ""
	}
	// 去除环境标记分号之后的部分。
	if semi := strings.IndexByte(spec, ';'); semi >= 0 {
		spec = strings.TrimSpace(spec[:semi])
	}
	if atIdx := strings.IndexByte(spec, '@'); atIdx >= 0 {
		left := strings.TrimSpace(spec[:atIdx])
		right := strings.TrimSpace(spec[atIdx+1:])
		pkgName = extractPEP508LeadingName(left)
		localPath = extractPythonLocalPath(right)
		return pkgName, localPath
	}
	return extractPEP508LeadingName(spec), ""
}

func extractPEP508LeadingName(spec string) string {
	spec = strings.TrimSpace(spec)
	end := len(spec)
	for i, r := range spec {
		if r == '[' || r == '<' || r == '>' || r == '=' || r == '!' || r == '~' || r == ' ' || r == '\t' || r == ';' || r == '@' {
			end = i
			break
		}
	}
	return normalizePythonPackageName(spec[:end])
}

func extractPythonLocalPath(target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	// 兼容 file:///${PROJECT_ROOT}/../pkg、file://../pkg、file:///abs/path 及相对路径 ./ ../。
	if strings.HasPrefix(target, "file://") {
		rest := strings.TrimPrefix(target, "file://")
		for _, placeholder := range []string{"/${PROJECT_ROOT}/", "${PROJECT_ROOT}/", "/{root:uri}/", "{root:uri}/"} {
			if strings.HasPrefix(rest, placeholder) {
				return strings.TrimPrefix(rest, placeholder)
			}
		}
		return rest
	}
	if strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") {
		return target
	}
	return ""
}

func extractUVSourcePaths(raw any) []string {
	var paths []string
	switch v := raw.(type) {
	case map[string]any:
		if p, ok := v["path"].(string); ok && strings.TrimSpace(p) != "" {
			paths = append(paths, strings.TrimSpace(p))
		}
	case []any:
		for _, item := range v {
			paths = append(paths, extractUVSourcePaths(item)...)
		}
	}
	return paths
}

func parseGradleManifest(content string) gradleParsed {
	cleaned := gradleBlockCommentRe.ReplaceAllString(content, "")
	cleaned = gradleLineCommentRe.ReplaceAllString(cleaned, "")

	var parsed gradleParsed
	if m := gradleRootProjectNameRe.FindStringSubmatch(cleaned); len(m) >= 2 {
		parsed.rootProjectName = strings.TrimSpace(m[1])
	}
	if m := gradleGroupAssignRe.FindStringSubmatch(cleaned); len(m) >= 2 {
		parsed.groupID = strings.TrimSpace(m[1])
	}
	for _, m := range gradleIncludeBuildRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			parsed.includeBuilds = append(parsed.includeBuilds, strings.TrimSpace(m[1]))
		}
	}
	for _, m := range gradleProjectDirFileRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			parsed.projectDirs = append(parsed.projectDirs, strings.TrimSpace(m[1]))
		}
	}
	for _, m := range gradleProjectRefRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			parsed.projectRefs = append(parsed.projectRefs, strings.TrimSpace(m[1]))
		}
	}
	for _, m := range gradleDepCoordStringRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 3 {
			g, a := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			if a != "" {
				parsed.mavenCoords = append(parsed.mavenCoords, gradleMavenCoord{
					groupID:    g,
					artifactID: a,
					raw:        g + ":" + a,
				})
			}
		}
	}
	for _, m := range gradleDepMapNamedRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 3 {
			g, a := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			if a != "" {
				parsed.mavenCoords = append(parsed.mavenCoords, gradleMavenCoord{
					groupID:    g,
					artifactID: a,
					raw:        g + ":" + a,
				})
			}
		}
	}
	parsed.includeBuilds = cleanStrings(parsed.includeBuilds)
	parsed.projectDirs = cleanStrings(parsed.projectDirs)
	parsed.projectRefs = cleanStrings(parsed.projectRefs)
	return parsed
}

func parseDotnetProject(fileName string, content []byte) (dotnetProjParsed, bool) {
	var raw dotnetProjXML
	if err := xml.Unmarshal(content, &raw); err != nil {
		return dotnetProjParsed{}, false
	}
	stem := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	parsed := dotnetProjParsed{
		ProjectStem: strings.TrimSpace(stem),
	}
	for _, pg := range raw.PropertyGroups {
		if parsed.PackageID == "" && strings.TrimSpace(pg.PackageID) != "" {
			parsed.PackageID = strings.TrimSpace(pg.PackageID)
		}
		if parsed.AssemblyName == "" && strings.TrimSpace(pg.AssemblyName) != "" {
			parsed.AssemblyName = strings.TrimSpace(pg.AssemblyName)
		}
	}
	for _, ig := range raw.ItemGroups {
		for _, pr := range ig.ProjectReferences {
			inc := strings.TrimSpace(pr.Include)
			if inc != "" {
				parsed.ProjectReferences = append(parsed.ProjectReferences, inc)
			}
		}
		for _, pkg := range ig.PackageReferences {
			inc := strings.TrimSpace(pkg.Include)
			if inc != "" {
				parsed.PackageReferences = append(parsed.PackageReferences, inc)
			}
		}
	}
	parsed.ProjectReferences = cleanStrings(parsed.ProjectReferences)
	parsed.PackageReferences = cleanStrings(parsed.PackageReferences)
	return parsed, true
}
