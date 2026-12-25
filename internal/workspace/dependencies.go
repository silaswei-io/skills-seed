package workspace

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

type projectManifestInfo struct {
	project           domain.WorkspaceProject
	absRoot           string
	primaryDirs       map[string]bool
	localOverrideDirs map[string]bool
	goMods            []goModEntry
	packageJSONs      []packageJSONEntry
	cargoTomls        []cargoTomlEntry
	pomXMLs           []pomXMLEntry
	pyprojects        []pyprojectEntry
	gradles           []gradleEntry
	dotnetProjs       []dotnetProjEntry
}

func (p *projectManifestInfo) isPrimaryDir(dir string) bool {
	if p == nil {
		return false
	}
	clean := filepath.Clean(dir)
	if p.primaryDirs[clean] {
		return true
	}
	if realDir, err := filepath.EvalSymlinks(clean); err == nil {
		return p.primaryDirs[filepath.Clean(realDir)]
	}
	return false
}

func (p *projectManifestInfo) isLocalOverrideDir(dir string) bool {
	if p == nil || len(p.localOverrideDirs) == 0 {
		return false
	}
	checkAncestors := func(start, stopRoot string) bool {
		current := filepath.Clean(start)
		stop := filepath.Clean(stopRoot)
		for {
			if p.localOverrideDirs[current] {
				return true
			}
			if current == stop {
				return false
			}
			parent := filepath.Dir(current)
			if parent == current {
				return false
			}
			current = parent
		}
	}
	cleanRoot := filepath.Clean(p.absRoot)
	if checkAncestors(dir, cleanRoot) {
		return true
	}
	realDir := evalSymlinksOrClean(dir)
	realRoot := evalSymlinksOrClean(cleanRoot)
	if realDir != filepath.Clean(dir) || realRoot != cleanRoot {
		return checkAncestors(realDir, realRoot)
	}
	return false
}

type goModParsed struct {
	modulePath string
	requires   []string
	replaces   []goModReplace
}

type goModReplace struct {
	oldPath string
	newPath string
	isLocal bool
}

type packageJSONParsed struct {
	Name                 string            `json:"name"`
	Workspaces           any               `json:"workspaces"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	Overrides            any               `json:"overrides"`
	Resolutions          map[string]string `json:"resolutions"`
}

type cargoTomlParsed struct {
	Package           cargoPackageSection               `toml:"package"`
	Workspace         cargoWorkspaceSection             `toml:"workspace"`
	Dependencies      map[string]any                    `toml:"dependencies"`
	DevDependencies   map[string]any                    `toml:"dev-dependencies"`
	BuildDependencies map[string]any                    `toml:"build-dependencies"`
	Target            map[string]cargoTargetDepsSection `toml:"target"`
	Patch             map[string]map[string]any         `toml:"patch"`
}

type cargoWorkspaceSection struct {
	Members      []string       `toml:"members"`
	Exclude      []string       `toml:"exclude"`
	Dependencies map[string]any `toml:"dependencies"`
}

type cargoPackageSection struct {
	Name string `toml:"name"`
}

type cargoTargetDepsSection struct {
	Dependencies      map[string]any `toml:"dependencies"`
	DevDependencies   map[string]any `toml:"dev-dependencies"`
	BuildDependencies map[string]any `toml:"build-dependencies"`
}

type pomXMLParsed struct {
	GroupID      string          `xml:"groupId"`
	ArtifactID   string          `xml:"artifactId"`
	Parent       pomParent       `xml:"parent"`
	Modules      []string        `xml:"modules>module"`
	Dependencies []pomDependency `xml:"dependencies>dependency"`
}

type pomParent struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
}

type pomDependency struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
}

// EnrichProfileWithStaticDependencies 扫描各子仓构建清单，自动刷新跨子项目依赖与多方被依赖的 Shared 标记，
// 先清除旧画像中由静态清单生成的过期依赖边及过期静态多消费方 Shared，再写入本轮最新扫描结果并保留非清单/手工配置。
func EnrichProfileWithStaticDependencies(profile *domain.WorkspaceProfile, locale string) {
	if profile == nil || strings.TrimSpace(profile.RootPath) == "" || len(profile.Projects) == 0 {
		return
	}
	manualDeps := filterManualWorkspaceDependencies(profile.Dependencies)
	manualShared := filterManualWorkspaceSharedPaths(profile.Shared, profile.Projects, locale)
	scannedDeps, _ := ScanStaticDependencies(profile.RootPath, profile.Projects, locale)
	profile.Dependencies = mergeWorkspaceDependencies(manualDeps, scannedDeps)
	multiShared := deriveMultiConsumerSharedPaths(profile.RootPath, profile.Projects, profile.Dependencies, locale)
	profile.Shared = cleanWorkspacePaths(append(manualShared, multiShared...))
}

func filterManualWorkspaceDependencies(deps []domain.WorkspaceDependency) []domain.WorkspaceDependency {
	out := make([]domain.WorkspaceDependency, 0, len(deps))
	for _, dep := range cleanWorkspaceDependencies(deps) {
		if isStaticManifestDependency(dep) {
			continue
		}
		out = append(out, dep)
	}
	return out
}

func isStaticManifestDependency(dep domain.WorkspaceDependency) bool {
	if dep.To.Kind != domain.WorkspaceReferenceProject {
		return false
	}
	reason := strings.TrimSpace(dep.Reason)
	if reason == "" {
		return false
	}
	parts := strings.Split(reason, ";")
	hasSegment := false
	for _, part := range parts {
		seg := strings.TrimSpace(part)
		if seg == "" {
			continue
		}
		hasSegment = true
		if !isStaticManifestReasonSegment(seg) {
			return false
		}
	}
	return hasSegment
}

func isStaticManifestReasonSegment(seg string) bool {
	lower := strings.ToLower(strings.TrimSpace(seg))
	if lower == "" {
		return false
	}
	for _, prefix := range []string{
		"go.mod require ",
		"go.mod replace ",
		"package.json dependencies ",
		"package.json devdependencies ",
		"package.json peerdependencies ",
		"package.json optionaldependencies ",
		"cargo.toml ",
		"pom.xml ",
		"pyproject.toml ",
		"build.gradle ",
		"build.gradle.kts ",
		"settings.gradle ",
		"settings.gradle.kts ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	// .NET 项目文件格式：<file>.(csproj|fsproj|vbproj) (ProjectReference|PackageReference) <target>
	fields := strings.Fields(lower)
	if len(fields) >= 3 {
		fileToken := fields[0]
		refKind := fields[1]
		if (strings.HasSuffix(fileToken, ".csproj") || strings.HasSuffix(fileToken, ".fsproj") || strings.HasSuffix(fileToken, ".vbproj")) &&
			(refKind == "projectreference" || refKind == "packagereference") {
			return true
		}
	}
	return false
}

func filterManualWorkspaceSharedPaths(items []domain.WorkspacePath, projects []domain.WorkspaceProject, locale string) []domain.WorkspacePath {
	if len(items) == 0 {
		return nil
	}
	projectByPath := make(map[string]domain.WorkspaceProject, len(projects))
	for _, p := range projects {
		rel := cleanRelativePath(p.Path)
		if rel != "" && rel != "." {
			projectByPath[rel] = p
		}
	}
	out := make([]domain.WorkspacePath, 0, len(items))
	for _, item := range items {
		if isAutoDerivedMultiConsumerSharedPath(item, projectByPath, locale) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func isAutoDerivedMultiConsumerSharedPath(item domain.WorkspacePath, projectByPath map[string]domain.WorkspaceProject, locale string) bool {
	rel := cleanRelativePath(item.Path)
	project, ok := projectByPath[rel]
	if !ok {
		return false
	}
	producers := cleanStrings(item.Producers)
	projectID := strings.TrimSpace(project.ID)
	if len(producers) > 0 && (len(producers) != 1 || producers[0] != projectID) {
		return false
	}
	desc := strings.TrimSpace(item.Description)
	if desc == "" {
		return false
	}
	knownAutoDescriptions := []string{
		"被多个子项目静态依赖的共享子项目",
		"Shared child project statically depended on by multiple sibling projects",
		"WorkspaceSharedMultiConsumerDescription",
		strings.TrimSpace(i18n.GetForLocale(i18n.LocaleChinese, "WorkspaceSharedMultiConsumerDescription")),
		strings.TrimSpace(i18n.GetForLocale(i18n.LocaleEnglish, "WorkspaceSharedMultiConsumerDescription")),
	}
	if strings.TrimSpace(locale) != "" {
		knownAutoDescriptions = append(knownAutoDescriptions, strings.TrimSpace(i18n.GetForLocale(locale, "WorkspaceSharedMultiConsumerDescription")))
	}
	for _, candidate := range knownAutoDescriptions {
		if candidate != "" && desc == candidate {
			return true
		}
	}
	return false
}

// ScanStaticDependencies 零 Agent 递归解析工作区各子项目内部的全部标准多语言构建清单
// （go.mod、package.json、Cargo.toml、pom.xml、pyproject.toml、build.gradle[.kts]/settings.gradle[.kts]、*.csproj 等），
// 提取确定性跨子项目依赖与多方共享模块。
func ScanStaticDependencies(root string, projects []domain.WorkspaceProject, locale string) ([]domain.WorkspaceDependency, []domain.WorkspacePath) {
	root = strings.TrimSpace(root)
	if root == "" || len(projects) < 2 {
		return nil, nil
	}
	absWorkspaceRoot, err := filepath.Abs(root)
	if err != nil {
		absWorkspaceRoot = filepath.Clean(root)
	}

	infos := make([]projectManifestInfo, 0, len(projects))
	projectOrder := make(map[string]int, len(projects))
	projectByAbsRoot := make(map[string]string, len(projects)*2)
	goModuleIndex := newTieredOwnerIndex(len(projects))
	goModuleTrimGitIndex := newTieredOwnerIndex(len(projects))
	npmPackageIndex := newTieredOwnerIndex(len(projects))
	cargoCrateIndex := newTieredOwnerIndex(len(projects))
	mavenGAIndex := newTieredOwnerIndex(len(projects))
	mavenArtifactIndex := newTieredOwnerIndex(len(projects))
	pythonPkgIndex := newTieredOwnerIndex(len(projects))
	gradleProjectIndex := newTieredOwnerIndex(len(projects))
	dotnetPkgIndex := newTieredOwnerIndex(len(projects))

	// 先建立全部子项目绝对路径索引，避免递归扫描时越界进入嵌套的另一个工作区子项目。
	for idx, project := range projects {
		id := strings.TrimSpace(project.ID)
		relPath := cleanRelativePath(project.Path)
		if id == "" || relPath == "" || relPath == "." {
			continue
		}
		projectOrder[id] = idx
		childAbs := filepath.Clean(filepath.Join(absWorkspaceRoot, filepath.FromSlash(relPath)))
		projectByAbsRoot[childAbs] = id
		if realChild, evalErr := filepath.EvalSymlinks(childAbs); evalErr == nil {
			projectByAbsRoot[filepath.Clean(realChild)] = id
		}
		infos = append(infos, projectManifestInfo{
			project: project,
			absRoot: childAbs,
		})
	}

	for i := range infos {
		info := &infos[i]
		id := strings.TrimSpace(info.project.ID)
		walkProjectManifests(info, projectByAbsRoot)

		for _, entry := range info.goMods {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if mod := strings.TrimSpace(entry.data.modulePath); mod != "" {
				goModuleIndex.add(mod, id, isPrimary)
				goModuleTrimGitIndex.add(strings.TrimSuffix(mod, ".git"), id, isPrimary)
			}
		}
		for _, entry := range info.packageJSONs {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if name := strings.TrimSpace(entry.data.Name); name != "" {
				npmPackageIndex.add(name, id, isPrimary)
			}
		}
		for _, entry := range info.cargoTomls {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if name := strings.TrimSpace(entry.data.Package.Name); name != "" {
				cargoCrateIndex.add(name, id, isPrimary)
			}
		}
		for _, entry := range info.pomXMLs {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			groupID := effectivePomGroupID(entry.data)
			artifactID := strings.TrimSpace(entry.data.ArtifactID)
			if artifactID != "" {
				if groupID != "" {
					mavenGAIndex.add(groupID+":"+artifactID, id, isPrimary)
				}
				mavenArtifactIndex.add(artifactID, id, isPrimary)
			}
		}
		for _, entry := range info.pyprojects {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if norm := normalizePythonPackageName(entry.data.Project.Name); norm != "" {
				pythonPkgIndex.add(norm, id, isPrimary)
			}
			if norm := normalizePythonPackageName(entry.data.Tool.Poetry.Name); norm != "" {
				pythonPkgIndex.add(norm, id, isPrimary)
			}
		}
		// 同一目录下 settings.gradle* 的 rootProject.name 与 build.gradle* 的 group 可组合成 Maven/Gradle 坐标。
		gradleRootNameByDir := make(map[string]string)
		for _, entry := range info.gradles {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if entry.data.rootProjectName != "" {
				gradleRootNameByDir[entry.dir] = entry.data.rootProjectName
				gradleProjectIndex.add(entry.data.rootProjectName, id, isPrimary)
				mavenArtifactIndex.add(entry.data.rootProjectName, id, isPrimary)
			}
		}
		for _, entry := range info.gradles {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if entry.data.groupID != "" {
				artifact := gradleRootNameByDir[entry.dir]
				if artifact == "" {
					artifact = filepath.Base(entry.dir)
				}
				if artifact != "" && artifact != "." {
					mavenGAIndex.add(entry.data.groupID+":"+artifact, id, isPrimary)
					mavenArtifactIndex.add(artifact, id, isPrimary)
				}
			}
		}
		for _, entry := range info.dotnetProjs {
			if info.isLocalOverrideDir(entry.dir) {
				continue
			}
			isPrimary := info.isPrimaryDir(entry.dir)
			if entry.data.PackageID != "" {
				dotnetPkgIndex.add(strings.ToLower(entry.data.PackageID), id, isPrimary)
			}
			if entry.data.AssemblyName != "" {
				dotnetPkgIndex.add(strings.ToLower(entry.data.AssemblyName), id, isPrimary)
			}
			if entry.data.ProjectStem != "" {
				dotnetPkgIndex.add(strings.ToLower(entry.data.ProjectStem), id, isPrimary)
			}
		}
	}

	resolveGoModule := func(mod string) (string, bool) {
		mod = strings.TrimSpace(mod)
		if mod == "" {
			return "", false
		}
		if id, ok := goModuleIndex.lookup(mod); ok {
			return id, true
		}
		if id, ok := goModuleTrimGitIndex.lookup(strings.TrimSuffix(mod, ".git")); ok {
			return id, true
		}
		return "", false
	}

	resolveLocalDirToProject := func(baseDir, relOrPath string) (string, bool) {
		relOrPath = strings.TrimSpace(relOrPath)
		if relOrPath == "" {
			return "", false
		}
		normalized := strings.ReplaceAll(relOrPath, "\\", "/")
		var candidate string
		if filepath.IsAbs(normalized) {
			candidate = filepath.Clean(normalized)
		} else {
			candidate = filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(normalized)))
		}
		if id, ok := resolvePathOwnerProject(candidate, projectByAbsRoot, absWorkspaceRoot); ok {
			return id, true
		}
		if realCandidate, evalErr := filepath.EvalSymlinks(candidate); evalErr == nil {
			if id, ok := resolvePathOwnerProject(filepath.Clean(realCandidate), projectByAbsRoot, absWorkspaceRoot); ok {
				return id, true
			}
		}
		return "", false
	}

	type edgeKey struct {
		from string
		to   string
	}
	reasonsByEdge := make(map[edgeKey][]string)
	addEdge := func(fromID, toID, reason string) {
		if fromID == "" || toID == "" || fromID == toID {
			return
		}
		if _, ok := projectOrder[toID]; !ok {
			return
		}
		key := edgeKey{from: fromID, to: toID}
		reasonsByEdge[key] = cleanStrings(append(reasonsByEdge[key], reason))
	}

	for _, info := range infos {
		fromID := strings.TrimSpace(info.project.ID)

		for _, entry := range info.goMods {
			for _, reqMod := range entry.data.requires {
				if toID, ok := resolveGoModule(reqMod); ok {
					addEdge(fromID, toID, "go.mod require "+reqMod)
				}
			}
			for _, rep := range entry.data.replaces {
				if rep.isLocal {
					if toID, ok := resolveLocalDirToProject(entry.dir, rep.newPath); ok && toID != fromID {
						addEdge(fromID, toID, "go.mod replace "+rep.oldPath+" => "+rep.newPath)
						continue
					}
				} else if toID, ok := resolveGoModule(rep.newPath); ok && toID != fromID {
					addEdge(fromID, toID, "go.mod replace "+rep.oldPath+" => "+rep.newPath)
					continue
				}
				if toID, ok := resolveGoModule(rep.oldPath); ok && toID != fromID {
					addEdge(fromID, toID, "go.mod replace "+rep.oldPath)
				}
			}
		}

		for _, entry := range info.packageJSONs {
			scanNPMSection := func(section string, deps map[string]string) {
				for _, depName := range sortedMapKeys(deps) {
					spec := strings.TrimSpace(deps[depName])
					if localTarget, ok := extractNPMLocalPath(spec); ok {
						if toID, matched := resolveLocalDirToProject(entry.dir, localTarget); matched && toID != fromID {
							addEdge(fromID, toID, "package.json "+section+" "+depName+" ("+spec+")")
							continue
						}
					}
					if toID, ok := npmPackageIndex.lookup(depName); ok && toID != fromID {
						addEdge(fromID, toID, "package.json "+section+" "+depName)
					}
				}
			}
			scanNPMSection("dependencies", entry.data.Dependencies)
			scanNPMSection("devDependencies", entry.data.DevDependencies)
			scanNPMSection("peerDependencies", entry.data.PeerDependencies)
			scanNPMSection("optionalDependencies", entry.data.OptionalDependencies)
		}

		for _, entry := range info.cargoTomls {
			scanCargoSection := func(deps map[string]any) {
				for _, depKey := range sortedAnyMapKeys(deps) {
					raw := deps[depKey]
					crateName := depKey
					localPath := ""
					if table, ok := raw.(map[string]any); ok {
						if pkg, ok := table["package"].(string); ok && strings.TrimSpace(pkg) != "" {
							crateName = strings.TrimSpace(pkg)
						}
						if p, ok := table["path"].(string); ok && strings.TrimSpace(p) != "" {
							localPath = strings.TrimSpace(p)
						}
					}
					if localPath != "" {
						if toID, ok := resolveLocalDirToProject(entry.dir, localPath); ok && toID != fromID {
							addEdge(fromID, toID, "Cargo.toml "+depKey+" (path "+localPath+")")
							continue
						}
					}
					if toID, ok := cargoCrateIndex.lookup(crateName); ok && toID != fromID {
						addEdge(fromID, toID, "Cargo.toml "+crateName)
					}
				}
			}
			scanCargoSection(entry.data.Dependencies)
			scanCargoSection(entry.data.DevDependencies)
			scanCargoSection(entry.data.BuildDependencies)
			scanCargoSection(entry.data.Workspace.Dependencies)
			for _, targetKey := range sortedTargetKeys(entry.data.Target) {
				targetDeps := entry.data.Target[targetKey]
				scanCargoSection(targetDeps.Dependencies)
				scanCargoSection(targetDeps.DevDependencies)
				scanCargoSection(targetDeps.BuildDependencies)
			}
		}

		for _, entry := range info.pomXMLs {
			ownGroup := effectivePomGroupID(entry.data)
			for _, dep := range entry.data.Dependencies {
				depGroup := resolvePomGroupPlaceholder(strings.TrimSpace(dep.GroupID), ownGroup)
				depArtifact := strings.TrimSpace(dep.ArtifactID)
				if depArtifact == "" {
					continue
				}
				if depGroup != "" {
					if toID, ok := mavenGAIndex.lookup(depGroup + ":" + depArtifact); ok && toID != fromID {
						addEdge(fromID, toID, "pom.xml "+depGroup+":"+depArtifact)
						continue
					}
				}
				if depGroup == "" || strings.Contains(depGroup, "${") {
					if toID, ok := mavenArtifactIndex.lookup(depArtifact); ok && toID != fromID {
						addEdge(fromID, toID, "pom.xml "+depArtifact)
					}
				}
			}
		}

		for _, entry := range info.pyprojects {
			scanPEP508List := func(specs []string) {
				for _, spec := range specs {
					pkgName, localPath := parsePEP508Dependency(spec)
					if localPath != "" {
						if toID, ok := resolveLocalDirToProject(entry.dir, localPath); ok && toID != fromID {
							addEdge(fromID, toID, "pyproject.toml "+strings.TrimSpace(spec))
							continue
						}
					}
					if pkgName != "" {
						if toID, ok := pythonPkgIndex.lookup(pkgName); ok && toID != fromID {
							addEdge(fromID, toID, "pyproject.toml "+pkgName)
						}
					}
				}
			}
			scanPEP508List(entry.data.Project.Dependencies)
			for _, groupName := range sortedStringSliceMapKeys(entry.data.Project.OptionalDependencies) {
				scanPEP508List(entry.data.Project.OptionalDependencies[groupName])
			}
			for _, groupName := range sortedAnySliceMapKeys(entry.data.DependencyGroups) {
				var specs []string
				for _, item := range entry.data.DependencyGroups[groupName] {
					if s, ok := item.(string); ok {
						specs = append(specs, s)
					}
				}
				scanPEP508List(specs)
			}

			scanPoetrySection := func(deps map[string]any) {
				for _, depKey := range sortedAnyMapKeys(deps) {
					if strings.EqualFold(strings.TrimSpace(depKey), "python") {
						continue
					}
					raw := deps[depKey]
					localPath := ""
					if table, ok := raw.(map[string]any); ok {
						if p, ok := table["path"].(string); ok && strings.TrimSpace(p) != "" {
							localPath = strings.TrimSpace(p)
						}
					}
					if localPath != "" {
						if toID, ok := resolveLocalDirToProject(entry.dir, localPath); ok && toID != fromID {
							addEdge(fromID, toID, "pyproject.toml "+depKey+" (path "+localPath+")")
							continue
						}
					}
					if norm := normalizePythonPackageName(depKey); norm != "" {
						if toID, ok := pythonPkgIndex.lookup(norm); ok && toID != fromID {
							addEdge(fromID, toID, "pyproject.toml "+norm)
						}
					}
				}
			}
			scanPoetrySection(entry.data.Tool.Poetry.Dependencies)
			scanPoetrySection(entry.data.Tool.Poetry.DevDependencies)
			for _, grpName := range sortedPoetryGroupKeys(entry.data.Tool.Poetry.Group) {
				scanPoetrySection(entry.data.Tool.Poetry.Group[grpName].Dependencies)
			}

			for _, depKey := range sortedAnyMapKeys(entry.data.Tool.UV.Sources) {
				for _, localPath := range extractUVSourcePaths(entry.data.Tool.UV.Sources[depKey]) {
					if toID, ok := resolveLocalDirToProject(entry.dir, localPath); ok && toID != fromID {
						addEdge(fromID, toID, "pyproject.toml uv source "+depKey+" (path "+localPath+")")
					}
				}
			}
		}

		for _, entry := range info.gradles {
			for _, inc := range entry.data.includeBuilds {
				if toID, ok := resolveLocalDirToProject(entry.dir, inc); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" includeBuild "+inc)
				}
			}
			for _, projDir := range entry.data.projectDirs {
				if toID, ok := resolveLocalDirToProject(entry.dir, projDir); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" projectDir "+projDir)
				}
			}
			for _, coord := range entry.data.mavenCoords {
				if coord.groupID != "" && !strings.Contains(coord.groupID, "$") {
					if toID, ok := mavenGAIndex.lookup(coord.groupID + ":" + coord.artifactID); ok && toID != fromID {
						addEdge(fromID, toID, entry.fileName+" "+coord.raw)
						continue
					}
				}
				if coord.groupID == "" || strings.Contains(coord.groupID, "$") {
					if toID, ok := mavenArtifactIndex.lookup(coord.artifactID); ok && toID != fromID {
						addEdge(fromID, toID, entry.fileName+" "+coord.artifactID)
					}
				}
			}
			for _, ref := range entry.data.projectRefs {
				parts := strings.Split(strings.Trim(ref, ":"), ":")
				leaf := strings.TrimSpace(parts[len(parts)-1])
				if leaf == "" {
					continue
				}
				if toID, ok := gradleProjectIndex.lookup(leaf); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" project("+ref+")")
					continue
				}
				if toID, ok := mavenArtifactIndex.lookup(leaf); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" project("+ref+")")
				}
			}
		}

		for _, entry := range info.dotnetProjs {
			for _, refPath := range entry.data.ProjectReferences {
				if toID, ok := resolveLocalDirToProject(entry.dir, refPath); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" ProjectReference "+strings.ReplaceAll(refPath, "\\", "/"))
				}
			}
			for _, pkgName := range entry.data.PackageReferences {
				if toID, ok := dotnetPkgIndex.lookup(strings.ToLower(pkgName)); ok && toID != fromID {
					addEdge(fromID, toID, entry.fileName+" PackageReference "+pkgName)
				}
			}
		}
	}

	dependencies := make([]domain.WorkspaceDependency, 0, len(reasonsByEdge))
	for _, fromProj := range projects {
		fromID := strings.TrimSpace(fromProj.ID)
		for _, toProj := range projects {
			toID := strings.TrimSpace(toProj.ID)
			if fromID == "" || toID == "" || fromID == toID {
				continue
			}
			reasons := reasonsByEdge[edgeKey{from: fromID, to: toID}]
			if len(reasons) == 0 {
				continue
			}
			dependencies = append(dependencies, domain.WorkspaceDependency{
				FromProjectID: fromID,
				To: domain.WorkspaceReference{
					Kind:  domain.WorkspaceReferenceProject,
					Value: toID,
				},
				Reason: strings.Join(reasons, "; "),
			})
		}
	}

	shared := deriveMultiConsumerSharedPaths(root, projects, dependencies, locale)
	return dependencies, shared
}

func deriveMultiConsumerSharedPaths(root string, projects []domain.WorkspaceProject, dependencies []domain.WorkspaceDependency, locale string) []domain.WorkspacePath {
	if len(projects) == 0 || len(dependencies) == 0 {
		return nil
	}
	projectByID := make(map[string]domain.WorkspaceProject, len(projects))
	for _, project := range projects {
		id := strings.TrimSpace(project.ID)
		if id != "" {
			projectByID[id] = project
		}
	}

	consumersByTarget := make(map[string][]string)
	for _, dep := range dependencies {
		if dep.To.Kind != domain.WorkspaceReferenceProject {
			continue
		}
		fromID := strings.TrimSpace(dep.FromProjectID)
		toID := strings.TrimSpace(dep.To.Value)
		if fromID == "" || toID == "" || fromID == toID {
			continue
		}
		if _, ok := projectByID[fromID]; !ok {
			continue
		}
		if _, ok := projectByID[toID]; !ok {
			continue
		}
		consumersByTarget[toID] = cleanStrings(append(consumersByTarget[toID], fromID))
	}

	description := i18n.GetForLocale(locale, "WorkspaceSharedMultiConsumerDescription")
	shared := make([]domain.WorkspacePath, 0)
	for _, project := range projects {
		id := strings.TrimSpace(project.ID)
		consumers := consumersByTarget[id]
		if len(consumers) < 2 {
			continue
		}
		relPath := cleanRelativePath(project.Path)
		if relPath == "" || relPath == "." {
			continue
		}
		if strings.TrimSpace(root) != "" {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relPath))); err != nil {
				continue
			}
		}
		affected := cleanStrings(append([]string{id}, consumers...))
		shared = append(shared, domain.WorkspacePath{
			Path:             relPath,
			Description:      description,
			Producers:        []string{id},
			Consumers:        consumers,
			AffectedProjects: affected,
		})
	}
	return cleanWorkspacePaths(shared)
}

// MergeStoredWorkspaceProfile 将已持久化的手工/历史工作区画像安全合并进当前基础画像，自动剔除已不存在的子项目或路径引用。
func MergeStoredWorkspaceProfile(base, stored *domain.WorkspaceProfile) *domain.WorkspaceProfile {
	if base == nil {
		return nil
	}
	if stored == nil {
		return base
	}
	knownProjects := make(map[string]bool, len(base.Projects))
	for _, p := range base.Projects {
		if id := strings.TrimSpace(p.ID); id != "" {
			knownProjects[id] = true
		}
	}
	storedByID := make(map[string]domain.WorkspaceProject, len(stored.Projects))
	for _, p := range stored.Projects {
		if id := strings.TrimSpace(p.ID); id != "" {
			storedByID[id] = p
		}
	}

	mergedProjects := make([]domain.WorkspaceProject, len(base.Projects))
	copy(mergedProjects, base.Projects)
	for i := range mergedProjects {
		if prev, ok := storedByID[mergedProjects[i].ID]; ok {
			mergedProjects[i].Responsibility = stringx.FirstNonEmpty(strings.TrimSpace(prev.Responsibility), strings.TrimSpace(mergedProjects[i].Responsibility))
			if len(prev.Frameworks) > 0 {
				mergedProjects[i].Frameworks = cleanStrings(append(append([]string(nil), prev.Frameworks...), mergedProjects[i].Frameworks...))
			}
		}
	}

	filterPathGroup := func(items []domain.WorkspacePath) []domain.WorkspacePath {
		valid := make([]domain.WorkspacePath, 0, len(items))
		for _, item := range items {
			rel, ok := safeRelativePath(item.Path)
			if !ok || strings.ContainsAny(rel, "*?[") {
				continue
			}
			if _, err := os.Stat(filepath.Join(base.RootPath, filepath.FromSlash(rel))); err != nil {
				continue
			}
			item.Path = rel
			item.Consumers = filterKnownProjectIDs(item.Consumers, knownProjects)
			item.Producers = filterKnownProjectIDs(item.Producers, knownProjects)
			item.AffectedProjects = filterKnownProjectIDs(item.AffectedProjects, knownProjects)
			valid = append(valid, item)
		}
		return valid
	}

	storedManualShared := filterManualWorkspaceSharedPaths(stored.Shared, mergedProjects, "")
	shared := cleanWorkspacePaths(append(filterPathGroup(storedManualShared), base.Shared...))
	contracts := cleanWorkspacePaths(append(filterPathGroup(stored.Contracts), base.Contracts...))
	infra := cleanWorkspacePaths(append(filterPathGroup(stored.Infra), base.Infra...))

	declaredPaths := make(map[string]bool, len(shared)+len(contracts)+len(infra))
	for _, p := range shared {
		declaredPaths[p.Path] = true
	}
	for _, p := range contracts {
		declaredPaths[p.Path] = true
	}
	for _, p := range infra {
		declaredPaths[p.Path] = true
	}

	validStoredDeps := make([]domain.WorkspaceDependency, 0, len(stored.Dependencies))
	for _, dep := range filterManualWorkspaceDependencies(stored.Dependencies) {
		if !knownProjects[dep.FromProjectID] {
			continue
		}
		switch dep.To.Kind {
		case domain.WorkspaceReferenceProject:
			if !knownProjects[dep.To.Value] || dep.To.Value == dep.FromProjectID {
				continue
			}
		case domain.WorkspaceReferencePath:
			if !declaredPaths[dep.To.Value] {
				continue
			}
		default:
			continue
		}
		validStoredDeps = append(validStoredDeps, dep)
	}

	mergedDeps := mergeWorkspaceDependencies(validStoredDeps, base.Dependencies)
	multiShared := deriveMultiConsumerSharedPaths(base.RootPath, mergedProjects, mergedDeps, "")
	shared = cleanWorkspacePaths(append(shared, multiShared...))

	validStoredRoutes := filterValidStoredRoutes(base.RootPath, stored.ImpactRoutes, knownProjects)

	return &domain.WorkspaceProfile{
		Name:         base.Name,
		RootPath:     base.RootPath,
		Summary:      stringx.FirstNonEmpty(strings.TrimSpace(stored.Summary), strings.TrimSpace(base.Summary)),
		Projects:     mergedProjects,
		Shared:       shared,
		Contracts:    contracts,
		Infra:        infra,
		Dependencies: mergedDeps,
		ImpactRoutes: mergeRoutes(validStoredRoutes, base.ImpactRoutes),
		GeneratedAt:  base.GeneratedAt,
	}
}

// MergeStoredWorkspaceSpec 将已持久化的合法自定义跨项目规范与当前画像规范合并。
func MergeStoredWorkspaceSpec(base, stored *domain.WorkspaceSpec, profile *domain.WorkspaceProfile) *domain.WorkspaceSpec {
	if base == nil {
		base = &domain.WorkspaceSpec{}
	}
	if stored == nil || profile == nil {
		return base
	}
	knownProjects := make(map[string]domain.WorkspaceProject, len(profile.Projects))
	knownIDs := make(map[string]bool, len(profile.Projects))
	for _, p := range profile.Projects {
		knownProjects[p.ID] = p
		knownIDs[p.ID] = true
	}
	roles := projectRoles(knownProjects)
	paths := declaredWorkspacePaths(profile)

	validRoutes := filterValidStoredRoutes(profile.RootPath, stored.Routing, knownIDs)
	validRules := make([]domain.WorkspaceRule, 0, len(stored.Rules))
	for _, rule := range cleanWorkspaceRules(stored.Rules) {
		issues := &validationIssues{}
		for j, ref := range rule.AppliesTo {
			validateReference(ref, knownProjects, roles, paths, profile.RootPath, true, "applies_to", issues)
			_ = j
		}
		auth := ruleAuthority(rule.Source, profile.RootPath, true, true, "rule", rule.Evidence, issues)
		if issues.err() != nil {
			continue
		}
		rule.Authority = auth
		validRules = append(validRules, rule)
	}

	validParallel := make([]domain.WorkspaceParallelGuidance, 0, len(stored.ParallelAgentGuidance))
	for _, item := range cleanParallelGuidance(stored.ParallelAgentGuidance) {
		issues := &validationIssues{}
		validateReference(item.Scope, knownProjects, roles, paths, profile.RootPath, true, "scope", issues)
		if issues.err() == nil {
			validParallel = append(validParallel, item)
		}
	}

	validLoadMultiple := make([]domain.WorkspaceLoadMultipleSkill, 0, len(stored.LoadMultipleSkillsWhen))
	for _, item := range cleanLoadMultiple(stored.LoadMultipleSkillsWhen) {
		item.ProjectIDs = filterKnownProjectIDs(item.ProjectIDs, knownIDs)
		if len(item.ProjectIDs) > 0 && item.Condition != "" {
			validLoadMultiple = append(validLoadMultiple, item)
		}
	}

	validChangeOrder := make([]string, 0, len(stored.ChangeOrder))
	for _, step := range cleanStrings(stored.ChangeOrder) {
		if !hasListPrefix(step) {
			validChangeOrder = append(validChangeOrder, step)
		}
	}

	return &domain.WorkspaceSpec{
		Routing:                mergeRoutes(base.Routing, validRoutes),
		Rules:                  mergeRules(base.Rules, validRules),
		ChangeOrder:            validChangeOrder,
		ParallelAgentGuidance:  validParallel,
		LoadMultipleSkillsWhen: validLoadMultiple,
		GeneratedAt:            base.GeneratedAt,
	}
}

func filterKnownProjectIDs(ids []string, known map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for _, id := range cleanStrings(ids) {
		if known[id] {
			out = append(out, id)
		}
	}
	return out
}

func filterValidStoredRoutes(root string, routes []domain.WorkspaceRoute, known map[string]bool) []domain.WorkspaceRoute {
	out := make([]domain.WorkspaceRoute, 0, len(routes))
	for _, route := range cleanWorkspaceRoutes(routes) {
		route.ProjectIDs = filterKnownProjectIDs(route.ProjectIDs, known)
		if len(route.ProjectIDs) == 0 {
			continue
		}
		issues := &validationIssues{}
		validateExistingPathPattern(root, route.PathPattern, "path_pattern", issues)
		if issues.err() == nil {
			out = append(out, route)
		}
	}
	return out
}

func resolvePathOwnerProject(candidateAbs string, projectByAbsRoot map[string]string, workspaceAbs string) (string, bool) {
	current := filepath.Clean(candidateAbs)
	workspaceAbs = filepath.Clean(workspaceAbs)
	for {
		if id, ok := projectByAbsRoot[current]; ok {
			return id, true
		}
		if current == workspaceAbs {
			return "", false
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

func parseGoMod(content string) goModParsed {
	var parsed goModParsed
	inBlock := ""
	for _, rawLine := range strings.Split(content, "\n") {
		line, comment := splitGoModComment(rawLine)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if inBlock != "" {
			if line == ")" {
				inBlock = ""
				continue
			}
			switch inBlock {
			case "require":
				if !isIndirectComment(comment) {
					if mod := parseGoModRequireSpec(line); mod != "" {
						parsed.requires = append(parsed.requires, mod)
					}
				}
			case "replace":
				if rep, ok := parseGoModReplaceSpec(line); ok {
					parsed.replaces = append(parsed.replaces, rep)
				}
			}
			continue
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "module":
			if len(fields) >= 2 {
				parsed.modulePath = unquoteGoModToken(fields[1])
			}
		case "require":
			rest := strings.TrimSpace(strings.TrimPrefix(line, "require"))
			if rest == "(" {
				inBlock = "require"
				continue
			}
			if !isIndirectComment(comment) {
				if mod := parseGoModRequireSpec(rest); mod != "" {
					parsed.requires = append(parsed.requires, mod)
				}
			}
		case "replace":
			rest := strings.TrimSpace(strings.TrimPrefix(line, "replace"))
			if rest == "(" {
				inBlock = "replace"
				continue
			}
			if rep, ok := parseGoModReplaceSpec(rest); ok {
				parsed.replaces = append(parsed.replaces, rep)
			}
		}
	}
	parsed.requires = cleanStrings(parsed.requires)
	return parsed
}

func splitGoModComment(line string) (string, string) {
	inQuotes := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' || line[i] == '`' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && i+1 < len(line) && line[i] == '/' && line[i+1] == '/' {
			return line[:i], line[i+2:]
		}
	}
	return line, ""
}

func isIndirectComment(comment string) bool {
	comment = strings.TrimSpace(comment)
	return comment == "indirect" || strings.HasPrefix(comment, "indirect ")
}

func parseGoModRequireSpec(spec string) string {
	fields := strings.Fields(spec)
	if len(fields) == 0 {
		return ""
	}
	return unquoteGoModToken(fields[0])
}

func parseGoModReplaceSpec(spec string) (goModReplace, bool) {
	arrow := strings.Index(spec, "=>")
	if arrow < 0 {
		return goModReplace{}, false
	}
	leftFields := strings.Fields(strings.TrimSpace(spec[:arrow]))
	rightFields := strings.Fields(strings.TrimSpace(spec[arrow+2:]))
	if len(leftFields) == 0 || len(rightFields) == 0 {
		return goModReplace{}, false
	}
	oldPath := unquoteGoModToken(leftFields[0])
	newTarget := unquoteGoModToken(rightFields[0])
	if oldPath == "" || newTarget == "" {
		return goModReplace{}, false
	}
	isLocal := len(rightFields) == 1 ||
		strings.HasPrefix(newTarget, "./") ||
		strings.HasPrefix(newTarget, "../") ||
		strings.HasPrefix(newTarget, "/") ||
		newTarget == "." ||
		newTarget == ".."
	return goModReplace{
		oldPath: oldPath,
		newPath: newTarget,
		isLocal: isLocal,
	}, true
}

func unquoteGoModToken(token string) string {
	token = strings.TrimSpace(token)
	if len(token) >= 2 && ((token[0] == '"' && token[len(token)-1] == '"') || (token[0] == '`' && token[len(token)-1] == '`')) {
		return token[1 : len(token)-1]
	}
	return token
}

func sortedStringSliceMapKeys(m map[string][]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func sortedAnySliceMapKeys(m map[string][]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func sortedPoetryGroupKeys(m map[string]pyprojectPoetryDepGroup) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func extractNPMLocalPath(spec string) (string, bool) {
	for _, prefix := range []string{"file:", "link:", "portal:"} {
		if strings.HasPrefix(spec, prefix) {
			target := strings.TrimSpace(strings.TrimPrefix(spec, prefix))
			if target != "" {
				return target, true
			}
		}
	}
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		return spec, true
	}
	return "", false
}

func effectivePomGroupID(pom pomXMLParsed) string {
	if g := strings.TrimSpace(pom.GroupID); g != "" {
		return g
	}
	return strings.TrimSpace(pom.Parent.GroupID)
}

func resolvePomGroupPlaceholder(groupID, ownGroup string) string {
	switch groupID {
	case "${project.groupId}", "${pom.groupId}", "${project.parent.groupId}":
		return ownGroup
	default:
		return groupID
	}
}

func sortedMapKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func sortedAnyMapKeys(m map[string]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func sortedTargetKeys(m map[string]cargoTargetDepsSection) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
