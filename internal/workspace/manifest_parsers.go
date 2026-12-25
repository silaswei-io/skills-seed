package workspace

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/silaswei-io/skills-seed/internal/infra/gitignore"
)

// manifestWalkSkippedDirs 是递归扫描嵌套包清单时必须跳过的依赖、缓存、构建产物与通用临时/测试/示例目录。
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
	"tmp":              true,
	"temp":             true,
	"test":             true,
	"tests":            true,
	"testing":          true,
	"e2e":              true,
	"example":          true,
	"examples":         true,
	"demo":             true,
	"demos":            true,
	"sample":           true,
	"samples":          true,
	"fixture":          true,
	"fixtures":         true,
	"mock":             true,
	"mocks":            true,
	"scratch":          true,
	"sandbox":          true,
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

// tieredOwnerIndex 实现两级归属索引：
// 第一级（primary）仅收录项目根清单及显式工作区成员，绝对优先于第二级（secondary）普通嵌套子清单；
// 任意嵌套子清单绝不能撞毁或污染另一子项目的根级归属。
type tieredOwnerIndex struct {
	primary   *uniqueOwnerIndex
	secondary *uniqueOwnerIndex
}

func newTieredOwnerIndex(capacity int) *tieredOwnerIndex {
	return &tieredOwnerIndex{
		primary:   newUniqueOwnerIndex(capacity),
		secondary: newUniqueOwnerIndex(capacity),
	}
}

func (t *tieredOwnerIndex) add(key, projectID string, isPrimary bool) {
	if t == nil {
		return
	}
	if isPrimary {
		t.primary.add(key, projectID)
		return
	}
	t.secondary.add(key, projectID)
}

func (t *tieredOwnerIndex) lookup(key string) (string, bool) {
	if t == nil {
		return "", false
	}
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return "", false
	}
	if t.primary.ambiguous[trimmed] {
		return "", false
	}
	if id, ok := t.primary.lookup(trimmed); ok {
		return id, true
	}
	return t.secondary.lookup(trimmed)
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
	Sources   map[string]any              `toml:"sources"`
	Workspace pyprojectUVWorkspaceSection `toml:"workspace"`
}

type pyprojectUVWorkspaceSection struct {
	Members []string `toml:"members"`
	Exclude []string `toml:"exclude"`
}

type gradleParsed struct {
	rootProjectName string
	groupID         string
	includeBuilds   []string
	projectDirs     []string
	includedModules []string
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
// 自动跳过隐藏目录、依赖目录、构建产物、通用临时/测试/示例目录、.gitignore 命中路径以及其他工作区子项目的边界目录，
// 且不追踪目录符号链接以防死循环。
func walkProjectManifests(info *projectManifestInfo, projectByAbsRoot map[string]string) {
	if info == nil || strings.TrimSpace(info.absRoot) == "" {
		return
	}
	cleanRoot := filepath.Clean(info.absRoot)
	ownID := strings.TrimSpace(info.project.ID)

	info.primaryDirs = collectExplicitWorkspaceMemberDirs(cleanRoot)

	var gitMatcher *gitignore.Matcher
	if hasGitAncestor(cleanRoot) {
		if m, err := gitignore.NewMatcher(context.Background(), cleanRoot); err == nil {
			gitMatcher = m
		}
	}
	var localIgnore *localGitIgnoreMatcher
	if gitMatcher == nil {
		localIgnore = newLocalGitIgnoreMatcher(cleanRoot)
	}

	isIgnored := func(absPath string, isDir bool) bool {
		rel, err := filepath.Rel(cleanRoot, absPath)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return false
		}
		relSlash := filepath.ToSlash(rel)
		if gitMatcher != nil {
			if isDir && gitMatcher.Match(relSlash+"/") {
				return true
			}
			return gitMatcher.Match(relSlash)
		}
		return localIgnore.match(relSlash, isDir)
	}

	_ = filepath.WalkDir(cleanRoot, func(walkPath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			cleanPath := filepath.Clean(walkPath)
			if cleanPath == cleanRoot {
				localIgnore.loadDir(cleanPath, "")
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || manifestWalkSkippedDirs[strings.ToLower(name)] {
				return filepath.SkipDir
			}
			if otherID, ok := projectByAbsRoot[cleanPath]; ok && otherID != ownID {
				return filepath.SkipDir
			}
			if isIgnored(cleanPath, true) {
				return filepath.SkipDir
			}
			if relDir, relErr := filepath.Rel(cleanRoot, cleanPath); relErr == nil && relDir != "." && !strings.HasPrefix(relDir, "..") {
				localIgnore.loadDir(cleanPath, filepath.ToSlash(relDir))
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if isIgnored(walkPath, false) {
			return nil
		}

		name := entry.Name()
		lower := strings.ToLower(name)
		dir := filepath.Dir(walkPath)

		switch lower {
		case "go.mod":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				info.goMods = append(info.goMods, goModEntry{dir: dir, data: parseGoMod(string(content))})
			}
		case "package.json":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				var parsed packageJSONParsed
				if json.Unmarshal(content, &parsed) == nil {
					info.packageJSONs = append(info.packageJSONs, packageJSONEntry{dir: dir, data: parsed})
				}
			}
		case "cargo.toml":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				var parsed cargoTomlParsed
				if toml.Unmarshal(content, &parsed) == nil {
					info.cargoTomls = append(info.cargoTomls, cargoTomlEntry{dir: dir, data: parsed})
				}
			}
		case "pom.xml":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				var parsed pomXMLParsed
				if xml.Unmarshal(content, &parsed) == nil {
					info.pomXMLs = append(info.pomXMLs, pomXMLEntry{dir: dir, data: parsed})
				}
			}
		case "pyproject.toml":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				var parsed pyprojectParsed
				if toml.Unmarshal(content, &parsed) == nil {
					info.pyprojects = append(info.pyprojects, pyprojectEntry{dir: dir, data: parsed})
				}
			}
		case "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts":
			if content, readErr := os.ReadFile(walkPath); readErr == nil {
				info.gradles = append(info.gradles, gradleEntry{
					dir:      dir,
					fileName: name,
					data:     parseGradleManifest(string(content)),
				})
			}
		default:
			if strings.HasSuffix(lower, ".csproj") || strings.HasSuffix(lower, ".fsproj") || strings.HasSuffix(lower, ".vbproj") {
				if content, readErr := os.ReadFile(walkPath); readErr == nil {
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

	info.localOverrideDirs = collectLocalOverrideDirs(info)
}

var (
	pep503SepRegexp         = regexp.MustCompile(`[-_.]+`)
	gradleBlockCommentRe    = regexp.MustCompile(`(?s)/\*.*?\*/`)
	gradleLineCommentRe     = regexp.MustCompile(`(?m)//.*$`)
	gradleRootProjectNameRe = regexp.MustCompile(`rootProject\.name\s*=\s*["']([^"']+)["']`)
	gradleGroupAssignRe     = regexp.MustCompile(`(?m)^\s*group\s*(?:=|\s)\s*["']([^"']+)["']`)
	gradleIncludeBuildRe    = regexp.MustCompile(`includeBuild\s*\(?\s*["']([^"']+)["']\s*\)?`)
	gradleIncludeCallRe     = regexp.MustCompile(`(?m)\binclude\s*\(?([^\n\)]+)\)?`)
	gradleQuotedStringRe    = regexp.MustCompile(`["']([^"']+)["']`)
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
	for _, m := range gradleIncludeCallRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 2 {
			for _, q := range gradleQuotedStringRe.FindAllStringSubmatch(m[1], -1) {
				if len(q) >= 2 {
					mod := strings.Trim(strings.TrimSpace(q[1]), ":")
					if mod != "" {
						parsed.includedModules = append(parsed.includedModules, strings.ReplaceAll(mod, ":", "/"))
					}
				}
			}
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
	parsed.includedModules = cleanStrings(parsed.includedModules)
	parsed.projectDirs = cleanStrings(parsed.projectDirs)
	parsed.projectRefs = cleanStrings(parsed.projectRefs)
	return parsed
}

// hasGitAncestor 检查目录或其祖先是否包含 .git 元数据。
func hasGitAncestor(dir string) bool {
	current := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(current, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}

type localGitIgnoreRule struct {
	baseDir  string // 相对于项目根的路径（根目录为空字符串）
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	hasSlash bool
}

type localGitIgnoreMatcher struct {
	root  string
	rules []localGitIgnoreRule
}

func newLocalGitIgnoreMatcher(root string) *localGitIgnoreMatcher {
	return &localGitIgnoreMatcher{root: filepath.Clean(root)}
}

func (m *localGitIgnoreMatcher) loadDir(absDir, relBase string) {
	if m == nil {
		return
	}
	content, err := os.ReadFile(filepath.Join(absDir, ".gitignore"))
	if err != nil {
		return
	}
	for _, rawLine := range strings.Split(string(content), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		negated := false
		if strings.HasPrefix(trimmed, "!") {
			negated = true
			trimmed = strings.TrimPrefix(trimmed, "!")
		}
		dirOnly := strings.HasSuffix(trimmed, "/")
		trimmed = strings.TrimSuffix(trimmed, "/")
		anchored := strings.HasPrefix(trimmed, "/")
		trimmed = strings.TrimPrefix(trimmed, "/")
		if trimmed == "" {
			continue
		}
		m.rules = append(m.rules, localGitIgnoreRule{
			baseDir:  relBase,
			pattern:  trimmed,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			hasSlash: strings.Contains(trimmed, "/"),
		})
	}
}

func (m *localGitIgnoreMatcher) match(relPath string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	relPath = strings.Trim(filepath.ToSlash(relPath), "/")
	if relPath == "" {
		return false
	}
	ignored := false
	for _, rule := range m.rules {
		candidate := relPath
		if rule.baseDir != "" {
			if !strings.HasPrefix(relPath, rule.baseDir+"/") {
				continue
			}
			candidate = strings.TrimPrefix(relPath, rule.baseDir+"/")
		}
		if rule.dirOnly && !isDir {
			// 若路径的某一段父目录命中仅目录规则，文件同样被忽略。
			parts := strings.Split(candidate, "/")
			matchedParent := false
			for i := 1; i < len(parts); i++ {
				if matchGitIgnorePattern(rule, strings.Join(parts[:i], "/")) {
					matchedParent = true
					break
				}
			}
			if matchedParent {
				ignored = !rule.negated
			}
			continue
		}
		if matchGitIgnorePattern(rule, candidate) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func matchGitIgnorePattern(rule localGitIgnoreRule, candidate string) bool {
	if rule.anchored || rule.hasSlash {
		return globMatchPath(rule.pattern, candidate)
	}
	if globMatchPath(rule.pattern, path.Base(candidate)) {
		return true
	}
	return globMatchPath(rule.pattern, candidate)
}

func globMatchPath(pattern, value string) bool {
	if !strings.Contains(pattern, "**") {
		matched, err := path.Match(pattern, value)
		return err == nil && matched
	}
	// 支持常见 ** 通配符（如 **/tmp、a/**/b、dir/**）。
	pSegs := strings.Split(pattern, "/")
	vSegs := strings.Split(value, "/")
	return matchPathSegments(pSegs, vSegs)
}

func matchPathSegments(pSegs, vSegs []string) bool {
	if len(pSegs) == 0 {
		return len(vSegs) == 0
	}
	if pSegs[0] == "**" {
		if matchPathSegments(pSegs[1:], vSegs) {
			return true
		}
		if len(vSegs) > 0 {
			return matchPathSegments(pSegs, vSegs[1:])
		}
		return false
	}
	if len(vSegs) == 0 {
		return false
	}
	matched, err := path.Match(pSegs[0], vSegs[0])
	if err != nil || !matched {
		return false
	}
	return matchPathSegments(pSegs[1:], vSegs[1:])
}

// collectExplicitWorkspaceMemberDirs 解析项目根目录的显式多包工作区声明（go.work、package.json workspaces、
// pnpm-workspace.yaml、Cargo.toml [workspace].members、pom.xml <modules>、settings.gradle[.kts] include、
// pyproject.toml [tool.uv.workspace].members、*.sln），返回第一级高优先级归属目录集合（恒包含 cleanRoot）。
func collectExplicitWorkspaceMemberDirs(cleanRoot string) map[string]bool {
	primary := make(map[string]bool)
	realRoot := evalSymlinksOrClean(cleanRoot)
	addDir := func(absDir string) {
		clean := filepath.Clean(absDir)
		realDir := evalSymlinksOrClean(clean)
		inClean := isSameOrSubpathOf(clean, cleanRoot)
		inReal := isSameOrSubpathOf(realDir, realRoot)
		if !inClean && !inReal {
			return
		}
		if inClean {
			primary[clean] = true
		}
		if inReal {
			primary[realDir] = true
		}
	}
	addDir(cleanRoot)

	// 两阶段扫描：先收集全部排除项（显式 excludes 与 ! 否定模式，并归一化软链路径），再展开正向模式跳过命中项。
	addGlobPatterns := func(patterns, excludes []string) {
		excluded := make(map[string]bool)
		markExcluded := func(rawPat string) {
			for _, match := range expandWorkspaceMemberPattern(cleanRoot, rawPat) {
				excluded[filepath.Clean(match)] = true
				excluded[evalSymlinksOrClean(match)] = true
			}
		}
		for _, pat := range excludes {
			markExcluded(pat)
		}
		positive := make([]string, 0, len(patterns))
		for _, raw := range patterns {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "!") {
				markExcluded(strings.TrimPrefix(trimmed, "!"))
				continue
			}
			positive = append(positive, trimmed)
		}
		for _, pat := range positive {
			for _, match := range expandWorkspaceMemberPattern(cleanRoot, pat) {
				if excluded[filepath.Clean(match)] || excluded[evalSymlinksOrClean(match)] {
					continue
				}
				addDir(match)
			}
		}
	}

	// 1. Go: go.work
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "go.work")); err == nil {
		for _, rel := range parseGoWorkUseDirs(string(data)) {
			addDir(resolveRelativeClean(cleanRoot, rel))
		}
	}

	// 2. Node/TS: package.json workspaces & pnpm-workspace.yaml
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "package.json")); err == nil {
		var parsed packageJSONParsed
		if json.Unmarshal(data, &parsed) == nil {
			addGlobPatterns(extractPackageJSONWorkspaces(parsed.Workspaces), nil)
		}
	}
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "pnpm-workspace.yaml")); err == nil {
		addGlobPatterns(parsePNPMWorkspacePackages(string(data)), nil)
	}

	// 3. Rust: Cargo.toml [workspace].members
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "Cargo.toml")); err == nil {
		var parsed cargoTomlParsed
		if toml.Unmarshal(data, &parsed) == nil {
			addGlobPatterns(parsed.Workspace.Members, parsed.Workspace.Exclude)
		}
	}

	// 4. Maven: pom.xml <modules>
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "pom.xml")); err == nil {
		var parsed pomXMLParsed
		if xml.Unmarshal(data, &parsed) == nil {
			for _, mod := range parsed.Modules {
				if rel := strings.TrimSpace(mod); rel != "" {
					addDir(resolveRelativeClean(cleanRoot, rel))
				}
			}
		}
	}

	// 5. Gradle: settings.gradle / settings.gradle.kts
	for _, name := range []string{"settings.gradle", "settings.gradle.kts"} {
		if data, err := os.ReadFile(filepath.Join(cleanRoot, name)); err == nil {
			parsed := parseGradleManifest(string(data))
			for _, rel := range parsed.includedModules {
				addDir(resolveRelativeClean(cleanRoot, rel))
			}
			for _, rel := range parsed.projectDirs {
				addDir(resolveRelativeClean(cleanRoot, rel))
			}
		}
	}

	// 6. Python: pyproject.toml [tool.uv.workspace].members
	if data, err := os.ReadFile(filepath.Join(cleanRoot, "pyproject.toml")); err == nil {
		var parsed pyprojectParsed
		if toml.Unmarshal(data, &parsed) == nil {
			addGlobPatterns(parsed.Tool.UV.Workspace.Members, parsed.Tool.UV.Workspace.Exclude)
		}
	}

	// 7. .NET: *.sln at root
	if entries, err := os.ReadDir(cleanRoot); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".sln") {
				if data, readErr := os.ReadFile(filepath.Join(cleanRoot, entry.Name())); readErr == nil {
					for _, rel := range parseDotnetSlnProjectDirs(string(data)) {
						addDir(resolveRelativeClean(cleanRoot, rel))
					}
				}
			}
		}
	}

	return primary
}

func expandWorkspaceMemberPattern(cleanRoot, pattern string) []string {
	pat := strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/"))
	pat = strings.TrimPrefix(pat, "./")
	pat = strings.TrimSuffix(pat, "/")
	if pat == "" || pat == "." || strings.HasPrefix(pat, "..") {
		return nil
	}
	absPattern := filepath.Join(cleanRoot, filepath.FromSlash(pat))
	matches, err := filepath.Glob(absPattern)
	if err != nil || len(matches) == 0 {
		if stat, statErr := os.Stat(absPattern); statErr == nil && stat.IsDir() {
			return []string{filepath.Clean(absPattern)}
		}
		return nil
	}
	dirs := make([]string, 0, len(matches))
	for _, match := range matches {
		if stat, statErr := os.Stat(match); statErr == nil && stat.IsDir() {
			dirs = append(dirs, filepath.Clean(match))
		}
	}
	return dirs
}

func parseGoWorkUseDirs(content string) []string {
	var dirs []string
	inUseBlock := false
	for _, rawLine := range strings.Split(content, "\n") {
		line, _ := splitGoModComment(rawLine)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if inUseBlock {
			if line == ")" {
				inUseBlock = false
				continue
			}
			fields := strings.Fields(line)
			if len(fields) > 0 {
				dirs = append(dirs, unquoteGoModToken(fields[0]))
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "use" {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "use"))
		if rest == "(" {
			inUseBlock = true
			continue
		}
		if rest != "" {
			tok := strings.Fields(rest)[0]
			dirs = append(dirs, unquoteGoModToken(tok))
		}
	}
	return cleanStrings(dirs)
}

func extractPackageJSONWorkspaces(raw any) []string {
	var patterns []string
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				patterns = append(patterns, strings.TrimSpace(s))
			}
		}
	case map[string]any:
		if pkgs, ok := v["packages"]; ok {
			patterns = append(patterns, extractPackageJSONWorkspaces(pkgs)...)
		}
	}
	return patterns
}

func parsePNPMWorkspacePackages(content string) []string {
	var patterns []string
	inPackages := false
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			inPackages = strings.HasPrefix(trimmed, "packages:")
			continue
		}
		if !inPackages {
			continue
		}
		if strings.HasPrefix(trimmed, "-") {
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if idx := strings.Index(item, " #"); idx >= 0 {
				item = strings.TrimSpace(item[:idx])
			}
			item = strings.Trim(item, `"' `)
			if item != "" {
				patterns = append(patterns, item)
			}
		}
	}
	return patterns
}

var dotnetSlnProjectRe = regexp.MustCompile(`(?m)^\s*Project\([^)]*\)\s*=\s*"[^"]*"\s*,\s*"([^"]+\.(?:csproj|fsproj|vbproj))"`)

func parseDotnetSlnProjectDirs(content string) []string {
	var dirs []string
	for _, m := range dotnetSlnProjectRe.FindAllStringSubmatch(content, -1) {
		if len(m) >= 2 {
			rel := strings.ReplaceAll(strings.TrimSpace(m[1]), "\\", "/")
			if dir := path.Dir(rel); dir != "" && dir != "." {
				dirs = append(dirs, dir)
			}
		}
	}
	return cleanStrings(dirs)
}

func resolveRelativeClean(baseDir, rawTarget string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(rawTarget), "\\", "/")
	if normalized == "" {
		return ""
	}
	if filepath.IsAbs(normalized) {
		return filepath.Clean(normalized)
	}
	return filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(normalized)))
}

func isSameOrSubpathOf(candidate, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func isStrictSubpathOf(candidate, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func evalSymlinksOrClean(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	return clean
}

// collectLocalOverrideDirs 解析本仓清单中的本地覆写目标目录（Go replace、package.json file:/link:/portal:/overrides、
// Cargo [patch]/path、pyproject.toml file:/path/uv.sources、Gradle includeBuild），
// 指向当前仓内部的子目录标记为 localOverrideDir，禁止作为 Provider 注册进全局归属索引。
func collectLocalOverrideDirs(info *projectManifestInfo) map[string]bool {
	if info == nil || strings.TrimSpace(info.absRoot) == "" {
		return nil
	}
	cleanRoot := filepath.Clean(info.absRoot)
	realRoot := evalSymlinksOrClean(cleanRoot)
	overrides := make(map[string]bool)

	mark := func(baseDir, rawTarget string, preservePrimaryMember bool) {
		target := resolveRelativeClean(baseDir, rawTarget)
		if target == "" {
			return
		}
		realTarget := evalSymlinksOrClean(target)
		inClean := isStrictSubpathOf(target, cleanRoot)
		inReal := isStrictSubpathOf(realTarget, realRoot)
		if !inClean && !inReal {
			return
		}
		if preservePrimaryMember && info.isPrimaryDir(target) {
			return
		}
		if inClean {
			overrides[target] = true
		}
		if inReal {
			overrides[realTarget] = true
		}
	}

	// 1. Go: go.mod local replace（保留显式 go.work 一级成员，非 go.work 的本地 fork 仍严格标为 localOverrideDir）
	for _, entry := range info.goMods {
		for _, rep := range entry.data.replaces {
			if rep.isLocal {
				mark(entry.dir, rep.newPath, true)
			}
		}
	}

	// 2. Node/TS: package.json file:/link:/portal: dependencies & overrides/resolutions
	scanNPMLocalMap := func(baseDir string, deps map[string]string, preservePrimary bool) {
		for _, spec := range deps {
			if localTarget, ok := extractNPMLocalPath(strings.TrimSpace(spec)); ok {
				mark(baseDir, localTarget, preservePrimary)
			}
		}
	}
	var scanNPMOverrides func(baseDir string, raw any)
	scanNPMOverrides = func(baseDir string, raw any) {
		switch v := raw.(type) {
		case string:
			if localTarget, ok := extractNPMLocalPath(strings.TrimSpace(v)); ok {
				mark(baseDir, localTarget, false)
			}
		case map[string]any:
			for _, child := range v {
				scanNPMOverrides(baseDir, child)
			}
		}
	}
	for _, entry := range info.packageJSONs {
		scanNPMLocalMap(entry.dir, entry.data.Dependencies, true)
		scanNPMLocalMap(entry.dir, entry.data.DevDependencies, true)
		scanNPMLocalMap(entry.dir, entry.data.PeerDependencies, true)
		scanNPMLocalMap(entry.dir, entry.data.OptionalDependencies, true)
		scanNPMLocalMap(entry.dir, entry.data.Resolutions, false)
		scanNPMOverrides(entry.dir, entry.data.Overrides)
	}

	// 3. Rust: Cargo.toml [patch] & path dependencies
	scanCargoPathMap := func(baseDir string, deps map[string]any, preservePrimary bool) {
		for _, raw := range deps {
			if table, ok := raw.(map[string]any); ok {
				if p, ok := table["path"].(string); ok && strings.TrimSpace(p) != "" {
					mark(baseDir, p, preservePrimary)
				}
			}
		}
	}
	for _, entry := range info.cargoTomls {
		for _, patchTable := range entry.data.Patch {
			scanCargoPathMap(entry.dir, patchTable, false)
		}
		scanCargoPathMap(entry.dir, entry.data.Dependencies, true)
		scanCargoPathMap(entry.dir, entry.data.DevDependencies, true)
		scanCargoPathMap(entry.dir, entry.data.BuildDependencies, true)
		scanCargoPathMap(entry.dir, entry.data.Workspace.Dependencies, true)
		for _, targetDeps := range entry.data.Target {
			scanCargoPathMap(entry.dir, targetDeps.Dependencies, true)
			scanCargoPathMap(entry.dir, targetDeps.DevDependencies, true)
			scanCargoPathMap(entry.dir, targetDeps.BuildDependencies, true)
		}
	}

	// 4. Python: pyproject.toml PEP 508 local path, Poetry path, uv.sources path
	for _, entry := range info.pyprojects {
		for _, spec := range entry.data.Project.Dependencies {
			if _, localPath := parsePEP508Dependency(spec); localPath != "" {
				mark(entry.dir, localPath, true)
			}
		}
		for _, specs := range entry.data.Project.OptionalDependencies {
			for _, spec := range specs {
				if _, localPath := parsePEP508Dependency(spec); localPath != "" {
					mark(entry.dir, localPath, true)
				}
			}
		}
		for _, items := range entry.data.DependencyGroups {
			for _, item := range items {
				if s, ok := item.(string); ok {
					if _, localPath := parsePEP508Dependency(s); localPath != "" {
						mark(entry.dir, localPath, true)
					}
				}
			}
		}
		scanPoetryLocal := func(deps map[string]any) {
			for _, raw := range deps {
				if table, ok := raw.(map[string]any); ok {
					if p, ok := table["path"].(string); ok && strings.TrimSpace(p) != "" {
						mark(entry.dir, p, true)
					}
				}
			}
		}
		scanPoetryLocal(entry.data.Tool.Poetry.Dependencies)
		scanPoetryLocal(entry.data.Tool.Poetry.DevDependencies)
		for _, grp := range entry.data.Tool.Poetry.Group {
			scanPoetryLocal(grp.Dependencies)
		}
		for _, src := range entry.data.Tool.UV.Sources {
			for _, p := range extractUVSourcePaths(src) {
				mark(entry.dir, p, false)
			}
		}
	}

	// 5. Gradle: includeBuild pointing inside the same project
	for _, entry := range info.gradles {
		for _, inc := range entry.data.includeBuilds {
			mark(entry.dir, inc, true)
		}
	}

	return overrides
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
