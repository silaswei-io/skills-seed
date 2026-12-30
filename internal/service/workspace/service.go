package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	workspacestore "github.com/silaswei-io/skills-seed/internal/infra/storage/workspace"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

type WorkspaceGenerator struct {
	configRepo           config.Reader
	skillsLoader         *skills.Loader
	renderer             *skillgen.Renderer
	workspaceProfileRepo domain.WorkspaceProfileRepository
	workspaceSpecRepo    domain.WorkspaceSpecRepository
	workflowRepo         domain.WorkflowRepository
	ruleRepo             domain.RuleRepository
}

func NewWorkspaceGenerator(
	skillsLoader *skills.Loader,
	configRepo config.Reader,
	workspaceProfileRepo domain.WorkspaceProfileRepository,
	workspaceSpecRepo domain.WorkspaceSpecRepository,
	workflowRepo domain.WorkflowRepository,
	ruleRepo domain.RuleRepository,
) *WorkspaceGenerator {
	return &WorkspaceGenerator{
		skillsLoader:         skillsLoader,
		renderer:             skillgen.NewRenderer(skillsLoader),
		configRepo:           configRepo,
		workspaceProfileRepo: workspaceProfileRepo,
		workspaceSpecRepo:    workspaceSpecRepo,
		workflowRepo:         workflowRepo,
		ruleRepo:             ruleRepo,
	}
}

// GenerateProjectStepTotal 复用单项目生成流程的步骤总数。
const GenerateProjectStepTotal = generator.GenerateProjectStepTotal

// GenerateWorkspaceSkills 只生成工作区根 skill，子项目 skill 由各子仓自己生成
func (g *WorkspaceGenerator) GenerateWorkspaceSkills(ctx context.Context) error {
	return g.GenerateWorkspaceSkillsWithOptions(ctx, WorkspaceGenerateOptions{})
}

// GenerateWorkspaceSkillsWithOptions 按指定选项生成工作区根 skill。
func (g *WorkspaceGenerator) GenerateWorkspaceSkillsWithOptions(ctx context.Context, opts WorkspaceGenerateOptions) error {
	return g.generateWorkspaceSkills(ctx, opts)
}

// ResolveWorkspaceRootOutputPath 解析工作区根 skill 最终输出目录。
func (g *WorkspaceGenerator) ResolveWorkspaceRootOutputPath(opts WorkspaceGenerateOptions) (string, error) {
	projectConfig := g.configRepo.GetProjectConfig()
	return g.resolveWorkspaceRootOutputPath(projectConfig.RootPath, projectConfig.Name, opts)
}

// CleanupChildSymlinks 清理工作区根技能目录中全部已登记的受管子仓软链并回写 manifest。
// 专用于移除最后一个子项目（workspace.projects 为空）等无法重建根技能的场景，避免最后一个子项目软链残留。
func (g *WorkspaceGenerator) CleanupChildSymlinks(ctx context.Context) error {
	if g == nil || g.configRepo == nil {
		return nil
	}
	projectConfig := g.configRepo.GetProjectConfig()
	projectRoot := g.projectRoot(ctx)
	if projectRoot == "" {
		projectRoot = projectConfig.RootPath
	}
	if strings.TrimSpace(projectRoot) == "" {
		return nil
	}
	outputPath, err := g.resolveWorkspaceRootOutputPath(projectRoot, projectConfig.Name, WorkspaceGenerateOptions{})
	if err != nil {
		return err
	}
	linkDirs := g.configRepo.GetEffectiveSkillsLinks()
	targetAgent := g.effectiveWorkspaceTargetAgent()
	manifestOutputPath := workspaceManifestOutputPath(projectRoot, outputPath)
	manifestPath := workspaceRootManifestPath(projectRoot, targetAgent, manifestOutputPath, WorkspaceGenerateOptions{})
	prevManifest, _ := skilloutput.ReadManifest(manifestPath)
	prevChildSymlinks := skilloutput.ReadManagedChildSymlinks(manifestPath)
	if len(prevChildSymlinks) == 0 && (prevManifest == nil || len(prevManifest.DegradedChildSymlinks) == 0) {
		return nil
	}
	res, err := skilloutput.SyncManagedChildSymlinks(projectRoot, outputPath, linkDirs, false, nil, prevChildSymlinks)
	if err != nil {
		return err
	}
	for _, warn := range res.Warnings {
		msg := warn.Message
		if name := strings.TrimSpace(projectConfig.Name); name != "" {
			msg = fmt.Sprintf("[%s] %s", name, msg)
		}
		logger.Warn(msg)
	}
	if manifestPath != "" && prevManifest != nil {
		prevManifest.ManagedChildSymlinks = nil
		prevManifest.DegradedChildSymlinks = nil
		if err := skilloutput.WriteManifestWithFiles(manifestPath, *prevManifest, prevManifest.OutputFiles); err != nil {
			return err
		}
	}
	return nil
}

type workspaceConfigWriter interface {
	SetWorkspaceConfig(config.WorkspaceConfig) error
}

func (g *WorkspaceGenerator) projectRoot(ctx context.Context) string {
	if seedPath := runtimecontext.SeedPath(ctx); seedPath != "" {
		if root, err := projectpath.ProjectRootFromSeedPath(seedPath); err == nil && root != "" {
			return root
		}
	}
	if g.configRepo != nil {
		return g.configRepo.GetProjectConfig().RootPath
	}
	return ""
}

func (g *WorkspaceGenerator) generateWorkspaceSkills(ctx context.Context, opts WorkspaceGenerateOptions) error {
	startedAt := time.Now()
	projectConfig := g.configRepo.GetProjectConfig()
	projectRoot := g.projectRoot(ctx)
	projectConfig.RootPath = projectRoot
	workspaceConfig := g.configRepo.GetWorkspaceConfig()
	if len(workspaceConfig.Projects) == 0 {
		return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}

	var err error
	workspaceConfig, err = g.healWorkspaceProjectLanguages(ctx, projectRoot, workspaceConfig)
	if err != nil {
		return err
	}
	rootOutputPath, err := g.resolveWorkspaceRootOutputPath(projectRoot, projectConfig.Name, opts)
	if err != nil {
		return err
	}
	profile, spec, err := g.analyzeWorkspaceForGenerate(ctx, projectConfig, workspaceConfig)
	if err != nil {
		return err
	}
	if err := g.writeWorkspaceRootSkill(ctx, rootOutputPath, projectConfig, workspaceConfig, profile, spec, opts); err != nil {
		return err
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.generate_workspace_skills",
		"duration", time.Since(startedAt),
		"projects_count", len(workspaceConfig.Projects),
	)
	return nil
}

// healWorkspaceProjectLanguages 自愈根工作区配置与已持久化工作区画像中陈旧的空/"unknown" 语言字段。
func (g *WorkspaceGenerator) healWorkspaceProjectLanguages(ctx context.Context, projectRoot string, workspaceConfig config.WorkspaceConfig) (config.WorkspaceConfig, error) {
	healedProjects, changed := workspacediscovery.HealWorkspaceProjectsLanguage(projectRoot, workspaceConfig.Projects, g.configRepo, nil)
	if !changed {
		return workspaceConfig, nil
	}
	workspaceConfig.Projects = healedProjects
	if writer, ok := g.configRepo.(workspaceConfigWriter); ok {
		if err := writer.SetWorkspaceConfig(workspaceConfig); err != nil {
			return workspaceConfig, err
		}
	}
	if g.workspaceProfileRepo != nil {
		if storedProfile, err := g.workspaceProfileRepo.Get(ctx); err == nil && storedProfile != nil {
			healedByID := make(map[string]string, len(healedProjects))
			for _, p := range healedProjects {
				healedByID[p.ID] = p.Language
			}
			profileChanged := false
			for i := range storedProfile.Projects {
				if workspacediscovery.IsUnknownLanguage(storedProfile.Projects[i].Language) {
					if lang := healedByID[storedProfile.Projects[i].ID]; !workspacediscovery.IsUnknownLanguage(lang) {
						storedProfile.Projects[i].Language = lang
						profileChanged = true
					}
				}
			}
			if profileChanged {
				if err := g.workspaceProfileRepo.Save(ctx, storedProfile); err != nil {
					return workspaceConfig, err
				}
			}
		}
	}
	return workspaceConfig, nil
}

func (g *WorkspaceGenerator) resolveWorkspaceRootOutputPath(projectRoot, workspaceName string, opts WorkspaceGenerateOptions) (string, error) {
	if strings.TrimSpace(opts.RootOutputPath) != "" {
		return projectpath.ResolveOutput(projectRoot, opts.RootOutputPath)
	}
	return g.workspaceRootOutputPath(projectRoot, workspaceName)
}

func (g *WorkspaceGenerator) analyzeWorkspaceForGenerate(ctx context.Context, projectConfig config.ProjectConfig, workspaceConfig config.WorkspaceConfig) (*domain.WorkspaceProfile, *domain.WorkspaceSpec, error) {
	workspaceName := workspaceNameOrDefault(projectConfig.Name)
	projectRoot := g.projectRoot(ctx)
	if projectRoot == "" {
		projectRoot = projectConfig.RootPath
	}
	locale := g.skillsLoader.GetLocale()
	if profile, spec, ok, err := g.loadPersistedWorkspaceArtifacts(ctx, workspaceName, projectRoot, workspaceConfig); err != nil {
		return nil, nil, err
	} else if ok {
		return profile, spec, nil
	}

	profile := workspacediscovery.ProfileFromConfig(workspaceName, projectRoot, workspaceConfig)
	workspacediscovery.EnrichProfileWithStaticDependencies(profile, locale)
	spec := workspacediscovery.SpecFromProfile(profile, locale)
	return profile, spec, nil
}

func (g *WorkspaceGenerator) loadPersistedWorkspaceArtifacts(ctx context.Context, workspaceName, projectRoot string, workspaceConfig config.WorkspaceConfig) (*domain.WorkspaceProfile, *domain.WorkspaceSpec, bool, error) {
	if g.workspaceProfileRepo == nil && g.workspaceSpecRepo == nil {
		return nil, nil, false, nil
	}

	locale := g.skillsLoader.GetLocale()
	baseProfile := workspacediscovery.ProfileFromConfig(workspaceName, projectRoot, workspaceConfig)
	workspacediscovery.EnrichProfileWithStaticDependencies(baseProfile, locale)

	var profile *domain.WorkspaceProfile
	var spec *domain.WorkspaceSpec
	loaded := false
	if g.workspaceProfileRepo != nil {
		storedProfile, err := g.workspaceProfileRepo.Get(ctx)
		if err != nil {
			if !isWorkspaceArtifactNotFound(err) {
				return nil, nil, false, err
			}
		} else {
			profile, err = workspacediscovery.ReconcileProfile(baseProfile, storedProfile)
			if err != nil {
				return nil, nil, false, err
			}
			loaded = true
		}
	}
	if profile == nil {
		profile = baseProfile
	}
	if g.workspaceSpecRepo != nil {
		storedSpec, err := g.workspaceSpecRepo.Get(ctx)
		if err != nil {
			if !isWorkspaceArtifactNotFound(err) {
				return nil, nil, false, err
			}
		} else {
			spec, err = workspacediscovery.ReconcileSpec(
				workspacediscovery.SpecFromProfile(profile, locale),
				storedSpec,
				profile,
				workspacediscovery.ValidationOptions{RootPath: projectRoot},
			)
			if err != nil {
				return nil, nil, false, err
			}
			loaded = true
		}
	}
	if spec == nil {
		spec = workspacediscovery.SpecFromProfile(profile, locale)
	}
	return profile, spec, loaded, nil
}

func isWorkspaceArtifactNotFound(err error) bool {
	return errors.Is(err, workspacestore.ErrProfileNotFound) || errors.Is(err, workspacestore.ErrSpecNotFound)
}

func workspaceNameOrDefault(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "workspace"
	}
	return name
}

func (g *WorkspaceGenerator) writeWorkspaceRootSkill(ctx context.Context, outputPath string, projectConfig config.ProjectConfig, workspaceConfig config.WorkspaceConfig, profile *domain.WorkspaceProfile, spec *domain.WorkspaceSpec, opts WorkspaceGenerateOptions) error {
	if root := g.projectRoot(ctx); root != "" {
		projectConfig.RootPath = root
	}
	var linkDirs []string
	if g.configRepo != nil {
		linkDirs = g.configRepo.GetEffectiveSkillsLinks()
	}
	if err := skilloutput.ValidateLinkDirs(projectConfig.RootPath, linkDirs); err != nil {
		return err
	}
	data, err := g.workspaceTemplateDataWithOutput(ctx, outputPath, projectConfig, workspaceConfig, profile, spec, opts)
	if err != nil {
		return err
	}
	targetAgent := g.effectiveWorkspaceTargetAgent()
	manifestOutputPath := workspaceManifestOutputPath(projectConfig.RootPath, outputPath)
	manifestPath := workspaceRootManifestPath(projectConfig.RootPath, targetAgent, manifestOutputPath, opts)
	prevManagedSymlinks := skilloutput.ReadManagedSymlinks(manifestPath)
	prevManagedChildSymlinks := skilloutput.ReadManagedChildSymlinks(manifestPath)
	var stagedFiles []skilloutput.ManifestFile
	if err := skilloutput.SyncWithinRoot(projectConfig.RootPath, outputPath, manifestPath, func(staging string) error {
		rules, err := g.loadRules()
		if err != nil {
			return err
		}
		if err := ruleoutput.Write(rules, staging); err != nil {
			return err
		}
		if err := generator.WriteWorkflowOutputs(g.workflowRepo, staging, g.skillsLoader.GetLocale()); err != nil {
			return err
		}
		p := skillgen.NewPlan(staging)
		p.AddFile("SKILL.md", skillgen.CatalogTemplate, "workspace-skill", data)
		p.AddFile("references/workspace-overview.md", skillgen.CatalogTemplate, "workspace-reference-overview", data)
		if data.HasCrossProjectRules {
			p.AddFile("references/cross-project-rules.md", skillgen.CatalogTemplate, "workspace-reference-cross-project-rules", data)
		}
		if err := g.renderer.Render(ctx, p); err != nil {
			return err
		}
		requirements := skilloutput.ReadinessRequirements{}
		for _, file := range p.Files {
			requirements.ExpectedFiles = append(requirements.ExpectedFiles, file.Path)
		}
		if err := skilloutput.AuditReadiness(staging, requirements); err != nil {
			return err
		}
		if manifestPath == "" {
			return nil
		}
		stagedFiles, err = skilloutput.CollectOutputFiles(staging)
		return err
	}); err != nil {
		return err
	}

	childSpecs := make([]skilloutput.ChildSymlinkSpec, 0, len(workspaceConfig.Projects))
	for _, project := range workspaceConfig.Projects {
		target, resolveErr := workspacediscovery.ResolveChildSkillTarget(projectConfig.RootPath, project, g.configRepo)
		if resolveErr != nil {
			return resolveErr
		}
		childSpecs = append(childSpecs, skilloutput.ChildSymlinkSpec{
			SkillName:  target.SkillName,
			TargetPath: target.OutputPath,
		})
	}
	logSymlinkWarnings := func(warnings []skilloutput.SymlinkWarning) {
		for _, warn := range warnings {
			msg := warn.Message
			if name := strings.TrimSpace(projectConfig.Name); name != "" {
				msg = fmt.Sprintf("[%s] %s", name, msg)
			}
			logger.Warn(msg)
		}
	}
	// 两阶段受管软链同步：
	// Phase 1 统一清理两类过期受管软链（根技能镜像 + 子仓暴露软链），消除双向改名互换时的首轮冲突；
	// Phase 2 统一创建/更新当前期望的两类受管相对软链。
	remainingRootPrev, _, rootPruneWarns, err := skilloutput.PruneStaleManagedSymlinks(
		projectConfig.RootPath,
		outputPath,
		linkDirs,
		prevManagedSymlinks,
	)
	if err != nil {
		return err
	}
	logSymlinkWarnings(rootPruneWarns)
	remainingChildPrev, _, childPruneWarns, err := skilloutput.PruneStaleManagedChildSymlinks(
		projectConfig.RootPath,
		outputPath,
		linkDirs,
		workspaceConfig.ExposeChildSkills,
		childSpecs,
		prevManagedChildSymlinks,
	)
	if err != nil {
		return err
	}
	logSymlinkWarnings(childPruneWarns)

	childSymResult, err := skilloutput.SyncManagedChildSymlinks(
		projectConfig.RootPath,
		outputPath,
		linkDirs,
		workspaceConfig.ExposeChildSkills,
		childSpecs,
		remainingChildPrev,
	)
	if err != nil {
		return err
	}
	logSymlinkWarnings(childSymResult.Warnings)
	symResult, err := skilloutput.SyncManagedSymlinks(projectConfig.RootPath, outputPath, linkDirs, remainingRootPrev)
	if err != nil {
		return err
	}
	logSymlinkWarnings(symResult.Warnings)
	if manifestPath == "" {
		return nil
	}
	return skilloutput.WriteManifestWithFiles(manifestPath, skilloutput.Manifest{
		KnowledgeSnapshotHash: workspaceKnowledgeSnapshotHash(data),
		ProgramVersion:        data.ProgramVersion,
		TargetAgent:           targetAgent,
		OutputPath:            manifestOutputPath,
		TemplatesHash:         data.SkillsTemplatesHash,
		ManagedSymlinks:       symResult.Managed,
		DegradedSymlinks:      symResult.Degraded,
		ManagedChildSymlinks:  childSymResult.Managed,
		DegradedChildSymlinks: childSymResult.Degraded,
	}, stagedFiles)
}

func (g *WorkspaceGenerator) effectiveWorkspaceTargetAgent() string {
	if g.configRepo != nil {
		if target := strings.TrimSpace(g.configRepo.GetEffectiveSkillsTarget()); target != "" {
			return target
		}
	}
	return config.DefaultSkillsTarget
}

func workspaceRootManifestPath(projectRoot, targetAgent, manifestOutputPath string, opts WorkspaceGenerateOptions) string {
	if strings.TrimSpace(projectRoot) == "" {
		return ""
	}
	manifestTarget := targetAgent
	if strings.TrimSpace(opts.RootOutputPath) != "" && manifestOutputPath != "" {
		manifestTarget = targetAgent + "-" + manifestOutputPath
	}
	return skilloutput.ManifestPath(filepath.Join(projectRoot, ".skills-seed"), manifestTarget)
}

func workspaceManifestOutputPath(projectRoot, outputPath string) string {
	if strings.TrimSpace(projectRoot) == "" {
		return ""
	}
	relative, err := filepath.Rel(projectRoot, outputPath)
	if err != nil || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || relative == ".." {
		return ""
	}
	return filepath.ToSlash(relative)
}

func workspaceKnowledgeSnapshotHash(data workspaceSkillTemplateData) string {
	payload, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (g *WorkspaceGenerator) workspaceTemplateData(ctx context.Context, projectConfig config.ProjectConfig, workspaceConfig config.WorkspaceConfig, profile *domain.WorkspaceProfile, spec *domain.WorkspaceSpec, opts WorkspaceGenerateOptions) (workspaceSkillTemplateData, error) {
	if root := g.projectRoot(ctx); root != "" {
		projectConfig.RootPath = root
	}
	outputPath, _ := g.resolveWorkspaceRootOutputPath(projectConfig.RootPath, projectConfig.Name, opts)
	return g.workspaceTemplateDataWithOutput(ctx, outputPath, projectConfig, workspaceConfig, profile, spec, opts)
}

func (g *WorkspaceGenerator) workspaceTemplateDataWithOutput(ctx context.Context, outputPath string, projectConfig config.ProjectConfig, workspaceConfig config.WorkspaceConfig, profile *domain.WorkspaceProfile, spec *domain.WorkspaceSpec, opts WorkspaceGenerateOptions) (workspaceSkillTemplateData, error) {
	if root := g.projectRoot(ctx); root != "" {
		projectConfig.RootPath = root
	}
	name := workspaceNameOrDefault(projectConfig.Name)
	projects := make([]workspaceProjectTemplateData, 0, len(workspaceConfig.Projects))
	for _, project := range workspaceConfig.Projects {
		target, err := workspacediscovery.ResolveChildSkillTarget(projectConfig.RootPath, project, g.configRepo)
		if err != nil {
			return workspaceSkillTemplateData{}, err
		}
		profileProject := workspaceProjectByID(profile, project.ID)
		childSkillDir := relativeWorkspacePath(projectConfig.RootPath, target.OutputPath)
		skillPath := filepath.ToSlash(filepath.Join(childSkillDir, "SKILL.md"))
		referencePaths := discoverChildReferencePaths(target.OutputPath, childSkillDir)
		selfManagedConfigPath := filepath.ToSlash(filepath.Join(project.Path, ".skills-seed", "config.yaml"))
		projects = append(projects, workspaceProjectTemplateData{
			WorkspaceProjectConfig: project,
			SkillName:              target.SkillName,
			SkillPath:              skillPath,
			ReferencePaths:         referencePaths,
			HasReferences:          len(referencePaths) > 0,
			SkillSummary:           childSkillSummary(filepath.Join(target.OutputPath, "SKILL.md")),
			Responsibility:         profileProject.Responsibility,
			Frameworks:             profileProject.Frameworks,
			SelfManaged:            target.UsesChildConfig,
			SelfManagedConfigPath:  selfManagedConfigPath,
			UsesChildConfig:        target.UsesChildConfig,
			HasFrameworks:          len(profileProject.Frameworks) > 0,
		})
	}
	projectsWithNotes := make([]workspaceProjectTemplateData, 0, len(projects))
	for _, item := range projects {
		if strings.TrimSpace(item.Responsibility) != "" || item.HasFrameworks {
			projectsWithNotes = append(projectsWithNotes, item)
		}
	}
	var shared []domain.WorkspacePath
	var contracts []domain.WorkspacePath
	var infra []domain.WorkspacePath
	var dependencies []domain.WorkspaceDependency
	var impactRoutes []domain.WorkspaceRoute
	if profile != nil {
		shared = profile.Shared
		contracts = profile.Contracts
		infra = profile.Infra
		dependencies = profile.Dependencies
		impactRoutes = profile.ImpactRoutes
	}
	var routing []domain.WorkspaceRoute
	var specRules []domain.WorkspaceRule
	var guidance []domain.WorkspaceRule
	var changeOrder []string
	var parallelGuidance []domain.WorkspaceParallelGuidance
	var loadMultipleWhen []domain.WorkspaceLoadMultipleSkill
	if spec != nil {
		routing = filterCrossProjectRoutes(spec.Routing, workspaceConfig.Projects)
		for _, rule := range spec.Rules {
			if rule.Authority == domain.WorkspaceRuleAuthorityInferred {
				guidance = append(guidance, rule)
				continue
			}
			if isDefaultWorkspaceBoundaryRule(rule) {
				continue
			}
			specRules = append(specRules, rule)
		}
		changeOrder = spec.ChangeOrder
		parallelGuidance = spec.ParallelAgentGuidance
		loadMultipleWhen = spec.LoadMultipleSkillsWhen
	}
	workflowReferences, err := generator.LoadWorkflowReferences(g.workflowRepo, g.skillsLoader.GetLocale())
	if err != nil {
		return workspaceSkillTemplateData{}, err
	}
	userRules, err := g.loadRules()
	if err != nil {
		return workspaceSkillTemplateData{}, err
	}
	ruleReferences := generator.RuleReferences(userRules)
	var extraSiblingDirs []string
	if g.configRepo != nil {
		extraSiblingDirs = g.configRepo.GetEffectiveSkillsLinks()
	}
	siblingSkills := workspacediscovery.DiscoverSiblingRootSkills(projectConfig.RootPath, outputPath, extraSiblingDirs...)
	summary := ""
	if profile != nil {
		summary = profile.Summary
	}
	// cross-project-rules.md 仅渲染以下字段（ImpactRoutes 由 workspace-overview.md 渲染，不计入此条件），
	// 随后通过统一 ReferenceDoc 管线预渲染并执行 IsMicroReferenceMarkdown 护栏，不足独立成页时同源无损内联。
	hasCrossProjectRulesCandidate := len(specRules) > 0 ||
		len(guidance) > 0 ||
		len(routing) > 0 ||
		len(dependencies) > 0 ||
		len(shared) > 0 ||
		len(contracts) > 0 ||
		len(infra) > 0 ||
		len(changeOrder) > 0 ||
		len(parallelGuidance) > 0 ||
		len(loadMultipleWhen) > 0
	data := workspaceSkillTemplateData{
		ProgramVersion:       metadata.ProgramVersion,
		SkillsTemplatesHash:  metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS)),
		SkillName:            skillgen.ConfiguredSkillName(config.ProjectConfig{Name: name, Mode: domain.ModeWorkspace}, g.configRepo.GetSkillsConfig()),
		ProjectName:          name,
		WorkspaceName:        name,
		WorkspaceFacts:       summary,
		ProjectCount:         len(projects),
		Projects:             projects,
		ProjectsWithNotes:    projectsWithNotes,
		Shared:               shared,
		Contracts:            contracts,
		Infra:                infra,
		Dependencies:         dependencies,
		ImpactRoutes:         impactRoutes,
		Routing:              routing,
		Rules:                specRules,
		Guidance:             guidance,
		ChangeOrder:          changeOrder,
		ParallelGuidance:     parallelGuidance,
		LoadMultipleWhen:     loadMultipleWhen,
		WorkflowReferences:   workflowReferences,
		RuleReferences:       ruleReferences,
		SiblingSkills:        siblingSkills,
		HasWorkspaceFacts:    summary != "",
		HasProjectNotes:      len(projectsWithNotes) > 0,
		HasCrossProjectRules: hasCrossProjectRulesCandidate,
		HasShared:            len(shared) > 0,
		HasContracts:         len(contracts) > 0,
		HasInfra:             len(infra) > 0,
		HasDependencies:      len(dependencies) > 0,
		HasImpactRoutes:      len(impactRoutes) > 0,
		HasRouting:           len(routing) > 0,
		HasRules:             len(specRules) > 0,
		HasGuidance:          len(guidance) > 0,
		HasChangeOrder:       len(changeOrder) > 0,
		HasParallelGuidance:  len(parallelGuidance) > 0,
		HasLoadMultipleWhen:  len(loadMultipleWhen) > 0,
		HasWorkflowRefs:      len(workflowReferences) > 0,
		HasRuleRefs:          len(ruleReferences) > 0,
		HasSiblingSkills:     len(siblingSkills) > 0,
	}
	if hasCrossProjectRulesCandidate && g.skillsLoader != nil {
		renderedCrossRules, renderErr := g.skillsLoader.Render("workspace-reference-cross-project-rules", data)
		if renderErr != nil {
			return workspaceSkillTemplateData{}, renderErr
		}
		decision := skilloutput.EvaluateReferenceDoc(renderedCrossRules)
		data.HasCrossProjectRules = decision.Standalone
		if !decision.Standalone {
			data.InlineCrossProjectRules = decision.InlineBody
		}
	}
	return data, nil
}

func (g *WorkspaceGenerator) loadRules() ([]domain.Rule, error) {
	if g.ruleRepo == nil {
		return nil, nil
	}
	return g.ruleRepo.List()
}

func workspaceProjectByID(profile *domain.WorkspaceProfile, id string) domain.WorkspaceProject {
	if profile == nil {
		return domain.WorkspaceProject{}
	}
	for _, project := range profile.Projects {
		if project.ID == id {
			return project
		}
	}
	return domain.WorkspaceProject{}
}

// childReferenceProbeOrder 定义工作区概览探测子仓多主题按需参考页的稳定顺序。
var childReferenceProbeOrder = []string{
	"entries.md",
	"constraints.md",
	"architecture.md",
	"idl-contracts.md",
	"bindings-summary.md",
}

func discoverChildReferencePaths(childOutputPath, childSkillDir string) []string {
	refs := make([]string, 0, len(childReferenceProbeOrder))
	for _, fileName := range childReferenceProbeOrder {
		if childReferenceFileExists(childOutputPath, fileName) {
			refs = append(refs, filepath.ToSlash(filepath.Join(childSkillDir, "references", fileName)))
		}
	}
	return refs
}

func childReferenceFileExists(childOutputPath, fileName string) bool {
	if strings.TrimSpace(childOutputPath) == "" || strings.TrimSpace(fileName) == "" {
		return false
	}
	refsDir := filepath.Join(childOutputPath, "references")
	refsInfo, err := os.Lstat(refsDir)
	if err != nil || refsInfo.Mode()&os.ModeSymlink != 0 || !refsInfo.IsDir() {
		return false
	}
	fullPath := filepath.Join(refsDir, fileName)
	info, err := os.Lstat(fullPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	_, err = projectpath.CanonicalWithinRoot(childOutputPath, fullPath)
	return err == nil
}

// WorkspaceOverviewChildReferencesDrifted 仅扫描工作区根 references/workspace-overview.md 的路由表区块，
// 检查各子仓 SKILL.md 路径与按需参考页集合是否与当前磁盘产物一致（检测子仓改名或独立 sync 增删参考页）。
func WorkspaceOverviewChildReferencesDrifted(workspaceRoot, rootOutputPath string, projects []config.WorkspaceProjectConfig, cfgReader config.Reader) bool {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(rootOutputPath) == "" || len(projects) == 0 {
		return false
	}
	overviewPath := filepath.Join(rootOutputPath, "references", "workspace-overview.md")
	data, err := os.ReadFile(overviewPath)
	overviewMissing := false
	if err != nil {
		if !os.IsNotExist(err) {
			return true
		}
		overviewMissing = true
	}
	routingSection := ""
	if !overviewMissing {
		routingSection = extractWorkspaceOverviewRoutingTableSection(string(data))
	}
	for _, project := range projects {
		target, resolveErr := workspacediscovery.ResolveChildSkillTarget(workspaceRoot, project, cfgReader)
		if resolveErr != nil {
			return true
		}
		childSkillDir := relativeWorkspacePath(workspaceRoot, target.OutputPath)
		skillRel := filepath.ToSlash(filepath.Join(childSkillDir, "SKILL.md"))
		if !overviewMissing && !strings.Contains(routingSection, "`"+skillRel+"`") {
			return true
		}
		for _, fileName := range childReferenceProbeOrder {
			refRel := filepath.ToSlash(filepath.Join(childSkillDir, "references", fileName))
			exists := childReferenceFileExists(target.OutputPath, fileName)
			if overviewMissing {
				if exists {
					return true
				}
				continue
			}
			mentioned := strings.Contains(routingSection, "`"+refRel+"`")
			if exists != mentioned {
				return true
			}
		}
	}
	return false
}

// extractWorkspaceOverviewRoutingTableSection 提取 workspace-overview.md 中 `## 路由表` / `## Routing Table` 节正文，
// 避免其他章节（如工作区事实、同级根技能等）提及同类路径干扰漂移判定。
func extractWorkspaceOverviewRoutingTableSection(overview string) string {
	lines := strings.Split(strings.ReplaceAll(overview, "\r\n", "\n"), "\n")
	inSection := false
	var section []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inSection {
			if trimmed == "## 路由表" || trimmed == "## Routing Table" {
				inSection = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "### ") {
			break
		}
		section = append(section, line)
	}
	return strings.Join(section, "\n")
}

func childSkillSummary(skillPath string) string {
	content, err := os.ReadFile(skillPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

func filterCrossProjectRoutes(routes []domain.WorkspaceRoute, projects []config.WorkspaceProjectConfig) []domain.WorkspaceRoute {
	singleChildPattern := make(map[string]string, len(projects))
	for _, project := range projects {
		rel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(project.Path))))
		if rel != "" && rel != "." {
			singleChildPattern[filepath.ToSlash(filepath.Join(rel, "**"))] = strings.TrimSpace(project.ID)
		}
	}
	out := make([]domain.WorkspaceRoute, 0, len(routes))
	for _, route := range routes {
		if len(route.ProjectIDs) == 1 && singleChildPattern[route.PathPattern] == strings.TrimSpace(route.ProjectIDs[0]) && isDefaultSingleProjectRouteReason(route.Reason) {
			continue
		}
		out = append(out, route)
	}
	return out
}

func isDefaultSingleProjectRouteReason(reason string) bool {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return true
	}
	for _, locale := range []string{"zh-CN", "en-US"} {
		if trimmed == strings.TrimSpace(i18n.GetForLocale(locale, "WorkspaceRouteProjectReason")) {
			return true
		}
	}
	return false
}

func isDefaultWorkspaceBoundaryRule(rule domain.WorkspaceRule) bool {
	if rule.Authority != domain.WorkspaceRuleAuthoritySystem && strings.TrimSpace(rule.Source) != "system" {
		return false
	}
	title := strings.TrimSpace(rule.Title)
	desc := strings.TrimSpace(rule.Description)
	for _, locale := range []string{"zh-CN", "en-US"} {
		if title == strings.TrimSpace(i18n.GetForLocale(locale, "WorkspaceRuleBoundaryTitle")) &&
			desc == strings.TrimSpace(i18n.GetForLocale(locale, "WorkspaceRuleBoundaryDescription")) {
			return true
		}
	}
	return false
}
