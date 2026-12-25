package workspace

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

type projectManifestInfo struct {
	project        domain.WorkspaceProject
	absRoot        string
	goModDir       string
	goModData      goModParsed
	pkgJSONDir     string
	pkgJSONData    packageJSONParsed
	cargoDir       string
	cargoData      cargoTomlParsed
	pomDir         string
	pomData        pomXMLParsed
	hasGoMod       bool
	hasPackageJSON bool
	hasCargoToml   bool
	hasPomXML      bool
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
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

type cargoTomlParsed struct {
	Package           cargoPackageSection               `toml:"package"`
	Dependencies      map[string]any                    `toml:"dependencies"`
	DevDependencies   map[string]any                    `toml:"dev-dependencies"`
	BuildDependencies map[string]any                    `toml:"build-dependencies"`
	Target            map[string]cargoTargetDepsSection `toml:"target"`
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

// EnrichProfileWithStaticDependencies 扫描各子仓构建清单，自动补充跨子项目依赖与多方被依赖的 Shared 标记，并保留已有手工配置。
func EnrichProfileWithStaticDependencies(profile *domain.WorkspaceProfile, locale string) {
	if profile == nil || strings.TrimSpace(profile.RootPath) == "" || len(profile.Projects) == 0 {
		return
	}
	scannedDeps, _ := ScanStaticDependencies(profile.RootPath, profile.Projects, locale)
	profile.Dependencies = mergeWorkspaceDependencies(profile.Dependencies, scannedDeps)
	multiShared := deriveMultiConsumerSharedPaths(profile.RootPath, profile.Projects, profile.Dependencies, locale)
	profile.Shared = cleanWorkspacePaths(append(append([]domain.WorkspacePath(nil), profile.Shared...), multiShared...))
}

// ScanStaticDependencies 零 Agent 解析工作区子项目的 go.mod、package.json、Cargo.toml 与 pom.xml，提取确定性跨子项目依赖与多方共享模块。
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
	goModuleIndex := make(map[string]string, len(projects))
	goModuleTrimGitCounts := make(map[string]int, len(projects))
	goModuleTrimGitOwner := make(map[string]string, len(projects))
	npmPackageIndex := make(map[string]string, len(projects))
	cargoCrateIndex := make(map[string]string, len(projects))
	mavenGAIndex := make(map[string]string, len(projects))
	mavenArtifactCounts := make(map[string]int, len(projects))
	mavenArtifactOwner := make(map[string]string, len(projects))

	for idx, project := range projects {
		id := strings.TrimSpace(project.ID)
		relPath := cleanRelativePath(project.Path)
		if id == "" || relPath == "" || relPath == "." {
			continue
		}
		projectOrder[id] = idx
		childAbs := filepath.Clean(filepath.Join(absWorkspaceRoot, filepath.FromSlash(relPath)))
		projectByAbsRoot[childAbs] = id
		if realChild, err := filepath.EvalSymlinks(childAbs); err == nil {
			projectByAbsRoot[filepath.Clean(realChild)] = id
		}

		info := projectManifestInfo{
			project: project,
			absRoot: childAbs,
		}

		if dir, data, ok := loadProjectGoMod(childAbs); ok {
			info.hasGoMod = true
			info.goModDir = dir
			info.goModData = data
			if data.modulePath != "" {
				goModuleIndex[data.modulePath] = id
				trimmed := strings.TrimSuffix(data.modulePath, ".git")
				goModuleTrimGitCounts[trimmed]++
				goModuleTrimGitOwner[trimmed] = id
			}
		}
		if dir, data, ok := loadProjectPackageJSON(childAbs); ok {
			info.hasPackageJSON = true
			info.pkgJSONDir = dir
			info.pkgJSONData = data
			if name := strings.TrimSpace(data.Name); name != "" {
				npmPackageIndex[name] = id
			}
		}
		if dir, data, ok := loadProjectCargoToml(childAbs); ok {
			info.hasCargoToml = true
			info.cargoDir = dir
			info.cargoData = data
			if name := strings.TrimSpace(data.Package.Name); name != "" {
				cargoCrateIndex[name] = id
			}
		}
		if dir, data, ok := loadProjectPomXML(childAbs); ok {
			info.hasPomXML = true
			info.pomDir = dir
			info.pomData = data
			groupID := effectivePomGroupID(data)
			artifactID := strings.TrimSpace(data.ArtifactID)
			if artifactID != "" {
				if groupID != "" {
					mavenGAIndex[groupID+":"+artifactID] = id
				}
				mavenArtifactCounts[artifactID]++
				mavenArtifactOwner[artifactID] = id
			}
		}
		infos = append(infos, info)
	}

	resolveGoModule := func(mod string) (string, bool) {
		mod = strings.TrimSpace(mod)
		if mod == "" {
			return "", false
		}
		if id, ok := goModuleIndex[mod]; ok {
			return id, true
		}
		trimmed := strings.TrimSuffix(mod, ".git")
		if goModuleTrimGitCounts[trimmed] == 1 {
			return goModuleTrimGitOwner[trimmed], true
		}
		return "", false
	}

	resolveLocalDirToProject := func(baseDir, relOrPath string) (string, bool) {
		relOrPath = strings.TrimSpace(relOrPath)
		if relOrPath == "" {
			return "", false
		}
		var candidate string
		if filepath.IsAbs(relOrPath) {
			candidate = filepath.Clean(relOrPath)
		} else {
			candidate = filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(relOrPath)))
		}
		if id, ok := resolvePathOwnerProject(candidate, projectByAbsRoot, absWorkspaceRoot); ok {
			return id, true
		}
		if realCandidate, err := filepath.EvalSymlinks(candidate); err == nil {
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

		if info.hasGoMod {
			for _, reqMod := range info.goModData.requires {
				if toID, ok := resolveGoModule(reqMod); ok {
					addEdge(fromID, toID, "go.mod require "+reqMod)
				}
			}
			for _, rep := range info.goModData.replaces {
				if rep.isLocal {
					if toID, ok := resolveLocalDirToProject(info.goModDir, rep.newPath); ok && toID != fromID {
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

		if info.hasPackageJSON {
			scanNPMSection := func(section string, deps map[string]string) {
				for _, depName := range sortedMapKeys(deps) {
					spec := strings.TrimSpace(deps[depName])
					if localTarget, ok := extractNPMLocalPath(spec); ok {
						if toID, matched := resolveLocalDirToProject(info.pkgJSONDir, localTarget); matched && toID != fromID {
							addEdge(fromID, toID, "package.json "+section+" "+depName+" ("+spec+")")
							continue
						}
					}
					if toID, ok := npmPackageIndex[depName]; ok && toID != fromID {
						addEdge(fromID, toID, "package.json "+section+" "+depName)
					}
				}
			}
			scanNPMSection("dependencies", info.pkgJSONData.Dependencies)
			scanNPMSection("devDependencies", info.pkgJSONData.DevDependencies)
			scanNPMSection("peerDependencies", info.pkgJSONData.PeerDependencies)
			scanNPMSection("optionalDependencies", info.pkgJSONData.OptionalDependencies)
		}

		if info.hasCargoToml {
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
						if toID, ok := resolveLocalDirToProject(info.cargoDir, localPath); ok && toID != fromID {
							addEdge(fromID, toID, "Cargo.toml "+depKey+" (path "+localPath+")")
							continue
						}
					}
					if toID, ok := cargoCrateIndex[crateName]; ok && toID != fromID {
						addEdge(fromID, toID, "Cargo.toml "+crateName)
					}
				}
			}
			scanCargoSection(info.cargoData.Dependencies)
			scanCargoSection(info.cargoData.DevDependencies)
			scanCargoSection(info.cargoData.BuildDependencies)
			for _, targetKey := range sortedTargetKeys(info.cargoData.Target) {
				targetDeps := info.cargoData.Target[targetKey]
				scanCargoSection(targetDeps.Dependencies)
				scanCargoSection(targetDeps.DevDependencies)
				scanCargoSection(targetDeps.BuildDependencies)
			}
		}

		if info.hasPomXML {
			ownGroup := effectivePomGroupID(info.pomData)
			for _, dep := range info.pomData.Dependencies {
				depGroup := resolvePomGroupPlaceholder(strings.TrimSpace(dep.GroupID), ownGroup)
				depArtifact := strings.TrimSpace(dep.ArtifactID)
				if depArtifact == "" {
					continue
				}
				if depGroup != "" {
					if toID, ok := mavenGAIndex[depGroup+":"+depArtifact]; ok && toID != fromID {
						addEdge(fromID, toID, "pom.xml "+depGroup+":"+depArtifact)
						continue
					}
				}
				if (depGroup == "" || strings.Contains(depGroup, "${")) && mavenArtifactCounts[depArtifact] == 1 {
					if toID := mavenArtifactOwner[depArtifact]; toID != "" && toID != fromID {
						addEdge(fromID, toID, "pom.xml "+depArtifact)
					}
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

	shared := cleanWorkspacePaths(append(filterPathGroup(stored.Shared), base.Shared...))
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
	for _, dep := range cleanWorkspaceDependencies(stored.Dependencies) {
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

	validStoredRoutes := filterValidStoredRoutes(base.RootPath, stored.ImpactRoutes, knownProjects)

	return &domain.WorkspaceProfile{
		Name:         base.Name,
		RootPath:     base.RootPath,
		Summary:      stringx.FirstNonEmpty(strings.TrimSpace(stored.Summary), strings.TrimSpace(base.Summary)),
		Projects:     mergedProjects,
		Shared:       shared,
		Contracts:    contracts,
		Infra:        infra,
		Dependencies: mergeWorkspaceDependencies(validStoredDeps, base.Dependencies),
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

func findManifestPath(childAbs, fileName string) (string, string, bool) {
	direct := filepath.Join(childAbs, fileName)
	if info, err := os.Stat(direct); err == nil && !info.IsDir() {
		return childAbs, direct, true
	}
	for _, sub := range fallbackSourceSubdirs {
		subDir := filepath.Join(childAbs, sub)
		subFile := filepath.Join(subDir, fileName)
		if info, err := os.Stat(subFile); err == nil && !info.IsDir() {
			return subDir, subFile, true
		}
	}
	return "", "", false
}

func loadProjectGoMod(childAbs string) (string, goModParsed, bool) {
	dir, path, ok := findManifestPath(childAbs, "go.mod")
	if !ok {
		return "", goModParsed{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", goModParsed{}, false
	}
	return dir, parseGoMod(string(content)), true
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

func loadProjectPackageJSON(childAbs string) (string, packageJSONParsed, bool) {
	dir, path, ok := findManifestPath(childAbs, "package.json")
	if !ok {
		return "", packageJSONParsed{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", packageJSONParsed{}, false
	}
	var parsed packageJSONParsed
	if err := json.Unmarshal(content, &parsed); err != nil {
		return "", packageJSONParsed{}, false
	}
	return dir, parsed, true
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

func loadProjectCargoToml(childAbs string) (string, cargoTomlParsed, bool) {
	dir, path, ok := findManifestPath(childAbs, "Cargo.toml")
	if !ok {
		return "", cargoTomlParsed{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", cargoTomlParsed{}, false
	}
	var parsed cargoTomlParsed
	if err := toml.Unmarshal(content, &parsed); err != nil {
		return "", cargoTomlParsed{}, false
	}
	return dir, parsed, true
}

func loadProjectPomXML(childAbs string) (string, pomXMLParsed, bool) {
	dir, path, ok := findManifestPath(childAbs, "pom.xml")
	if !ok {
		return "", pomXMLParsed{}, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", pomXMLParsed{}, false
	}
	var parsed pomXMLParsed
	if err := xml.Unmarshal(content, &parsed); err != nil {
		return "", pomXMLParsed{}, false
	}
	return dir, parsed, true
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
