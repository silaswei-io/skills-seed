package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/llm"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	rulestore "github.com/silaswei-io/skills-seed/internal/infra/storage/rule"
	statestore "github.com/silaswei-io/skills-seed/internal/infra/storage/state"
	workflowstore "github.com/silaswei-io/skills-seed/internal/infra/storage/workflow"
	workspacestore "github.com/silaswei-io/skills-seed/internal/infra/storage/workspace"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	rulesvc "github.com/silaswei-io/skills-seed/internal/service/rule"
	workflowsvc "github.com/silaswei-io/skills-seed/internal/service/workflow"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	bberrors "go.etcd.io/bbolt/errors"
)

// Container 应用容器
type Container struct {
	SeedPath              string // .skills-seed 目录的路径
	Config                *config.Config
	ConfigRepo            *config.Repository
	PatternRepo           patternStore
	PatternReader         domain.PatternRepository
	FileTracker           domain.FileAnalysisTracker
	PatternStats          domain.PatternStatsRepository
	ProfileRepo           *profilestore.Repository
	StateRepo             *statestore.Repository
	WorkspaceProfileRepo  *workspacestore.ProfileRepository
	WorkspaceSpecRepo     *workspacestore.SpecRepository
	WorkflowRepo          *workflowstore.Repository
	RuleRepo              *rulestore.Repository
	Agent                 agent.Agent
	AnalyzerSvc           *analyzer.AnalyzerService
	GeneratorSvc          *generator.GeneratorService
	WorkspaceGeneratorSvc *ws.WorkspaceGenerator
	WorkflowSvc           *workflowsvc.Service
	RuleSvc               *rulesvc.Service
	PatternNormSvc        *patternnorm.Service
	PromptLoader          *promptloader.Loader
	SkillsLoader          *skills.Loader
}

// AgentFactoryOptions 是创建指定 LLM Provider Agent 所需的运行配置。
type AgentFactoryOptions struct {
	LLM    config.ResolvedLLMConfig
	Loader *promptloader.Loader
}

// AgentFactory 创建指定 provider 的 Agent
type AgentFactory func(opts AgentFactoryOptions) agent.Agent

var (
	agentFactoriesMu sync.RWMutex
	agentFactories   = map[string]AgentFactory{
		config.ProviderOpenAI: func(opts AgentFactoryOptions) agent.Agent {
			return llm.New(opts.LLM, opts.Loader)
		},
		config.ProviderAnthropic: func(opts AgentFactoryOptions) agent.Agent {
			return llm.New(opts.LLM, opts.Loader)
		},
		config.ProviderGemini: func(opts AgentFactoryOptions) agent.Agent {
			return llm.New(opts.LLM, opts.Loader)
		},
	}
)

// RegisterAgentFactoryForTest 注册测试 Agent 工厂，并返回清理函数。
func RegisterAgentFactoryForTest(engine string, factory AgentFactory) func() {
	if engine == "" || factory == nil {
		return func() {}
	}
	agentFactoriesMu.Lock()
	previous, existed := agentFactories[engine]
	agentFactories[engine] = factory
	agentFactoriesMu.Unlock()

	return func() {
		agentFactoriesMu.Lock()
		defer agentFactoriesMu.Unlock()
		if existed {
			agentFactories[engine] = previous
			return
		}
		delete(agentFactories, engine)
	}
}

// Options 控制应用容器初始化的运行契约。
type Options struct {
	ReadOnly bool // 只读运行模式：禁止自动创建默认 config.yaml、跳过删除旧缓存快照等任何磁盘写副作用
}

// NewContainer 创建默认读写模式的应用容器。
func NewContainer(ctx context.Context, seedPath string) (*Container, error) {
	return NewContainerWithOptions(ctx, seedPath, Options{})
}

// NewContainerWithOptions 按显式运行选项（读写/只读）创建应用容器。
func NewContainerWithOptions(ctx context.Context, seedPath string, opts Options) (*Container, error) {
	// 1. 加载配置（只读模式下严禁自动创建默认 config.yaml）
	var (
		configRepo *config.Repository
		err        error
	)
	if opts.ReadOnly {
		configRepo, err = config.OpenReadOnlyRepository(seedPath, "")
	} else {
		configRepo, err = config.NewRepository(seedPath, "")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("ContainerLoadConfigFailed"), err)
	}
	projectRoot, err := projectpath.ProjectRootFromSeedPath(seedPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("ContainerLoadConfigFailed"), err)
	}
	// 旧版本保存的完整源码快照不再使用；仅读写模式在安全校验后移除该缓存副本，只读模式绝不删除磁盘文件。
	if !opts.ReadOnly {
		if err := removeObsoleteSourceSnapshots(projectRoot, seedPath); err != nil {
			return nil, fmt.Errorf("remove obsolete source snapshots: %w", err)
		}
	}
	cfg := configRepo.Get()
	// 运行时权威 projectRoot 一律从 filepath.Dir(seedPath) 规范推导，不再信任配置内 profile.root_path。
	cfg.Project.RootPath = projectRoot

	// 2. 初始化 i18n
	if err := i18n.Init(configRepo.GetToolLocale()); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("ContainerI18nInitFailed"), err)
	}

	// 3. 创建 BoltDB 仓储
	dbPath := layout.New(seedPath).ProjectDB()
	patternRepo := newLazyPatternStore(dbPath)

	profileRepo := profilestore.NewRepository(seedPath)
	stateRepo := statestore.NewRepository(seedPath)
	workspaceProfileRepo := workspacestore.NewProfileRepository(seedPath)
	workspaceSpecRepo := workspacestore.NewSpecRepository(seedPath)
	workflowRepo := workflowstore.NewRepository(seedPath)
	ruleRepo := rulestore.NewRepository(seedPath)

	// 5. 解析三层 LLM 配置并创建加载器
	resolvedLLM, err := config.ResolveCurrentLLMConfig(cfg.LLM)
	if err != nil {
		_ = patternRepo.Close()
		return nil, fmt.Errorf("%s: %w", i18n.Get("ContainerLoadConfigFailed"), err)
	}
	promptLoader := promptloader.New(resolvedLLM.Provider, configRepo.GetSkillsLocale(), seedPath)
	skillsLoader := skills.NewLoaderForAgent(configRepo.GetEffectiveSkillsTarget(), configRepo.GetSkillsLocale())

	// 6. 创建 Agent
	agentImpl, err := createAgent(resolvedLLM, promptLoader)
	if err != nil {
		_ = patternRepo.Close()
		return nil, err
	}

	// 7. 创建服务
	maintainedGuidance := maintained.New(ruleRepo, workflowRepo)
	analyzerSvc := analyzer.NewAnalyzerService(agentImpl, configRepo, maintainedGuidance)
	patternNormSvc := patternnorm.NewServiceWithNormalizer(patternRepo, agentImpl).WithMaintainedGuidance(maintainedGuidance)

	projectContext := agent.ProjectContext{
		Name:     cfg.Project.Name,
		RootPath: cfg.Project.RootPath,
		Language: cfg.Project.Language,
		Mode:     cfg.Project.Mode,
	}
	workflowSvc := workflowsvc.NewService(workflowRepo, agentImpl, projectContext)
	ruleSvc := rulesvc.NewService(ruleRepo, agentImpl, projectContext)
	generatorSvc := generator.NewGeneratorService(patternRepo, patternRepo, profileRepo, skillsLoader, configRepo, workflowRepo, ruleRepo)
	workspaceGeneratorSvc := ws.NewWorkspaceGenerator(skillsLoader, configRepo, workspaceProfileRepo, workspaceSpecRepo, workflowRepo, ruleRepo)

	return &Container{
		SeedPath:              seedPath,
		Config:                cfg,
		ConfigRepo:            configRepo,
		PatternRepo:           patternRepo,
		PatternReader:         patternRepo,
		FileTracker:           patternRepo,
		PatternStats:          patternRepo,
		ProfileRepo:           profileRepo,
		StateRepo:             stateRepo,
		WorkspaceProfileRepo:  workspaceProfileRepo,
		WorkspaceSpecRepo:     workspaceSpecRepo,
		WorkflowRepo:          workflowRepo,
		RuleRepo:              ruleRepo,
		Agent:                 agentImpl,
		AnalyzerSvc:           analyzerSvc,
		GeneratorSvc:          generatorSvc,
		WorkspaceGeneratorSvc: workspaceGeneratorSvc,
		WorkflowSvc:           workflowSvc,
		RuleSvc:               ruleSvc,
		PatternNormSvc:        patternNormSvc,
		PromptLoader:          promptLoader,
		SkillsLoader:          skillsLoader,
	}, nil
}

func createAgent(resolved config.ResolvedLLMConfig, promptLoader *promptloader.Loader) (agent.Agent, error) {
	provider := resolved.Provider
	if provider == "" {
		// 尚未配置任何 LLM 凭据时仍允许零 LLM 命令（status、默认 sync、codegraph）正常打开容器；
		// 真正需要调用 LLM 的命令会在 RequireAgentAvailable / InvokeStructured 阶段清晰提示配置 auth。
		return llm.New(resolved, promptLoader), nil
	}

	agentFactoriesMu.RLock()
	factory, ok := agentFactories[provider]
	agentFactoriesMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%s", i18n.GetWithParams("AgentProviderUnsupported", map[string]interface{}{"Provider": provider}))
	}

	return factory(AgentFactoryOptions{
		LLM:    resolved,
		Loader: promptLoader,
	}), nil
}

func patternRepositoryError(err error) error {
	if errors.Is(err, bberrors.ErrTimeout) {
		return fmt.Errorf("%s: %w. %s", i18n.Get("ContainerCreatePatternRepoFailed"), err, i18n.Get("ContainerPatternDBLockedHint"))
	}
	return fmt.Errorf("%s: %w", i18n.Get("ContainerCreatePatternRepoFailed"), err)
}

// Close 关闭容器
func (c *Container) Close() error {
	if c.PatternRepo != nil {
		return c.PatternRepo.Close()
	}
	return nil
}

// GetLoggingConfig 获取日志配置
func (c *Container) GetLoggingConfig() config.LoggingConfig {
	return c.ConfigRepo.GetLoggingConfig()
}

func removeObsoleteSourceSnapshots(projectRoot, seedPath string) error {
	absSeed, err := filepath.Abs(seedPath)
	if err != nil {
		return err
	}
	absSeed = filepath.Clean(absSeed)
	if info, err := os.Lstat(absSeed); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to remove snapshots inside symlinked seed directory %q", absSeed)
		}
	} else if os.IsNotExist(err) {
		return nil
	} else {
		return err
	}
	cacheDir := layout.New(absSeed).Cache()
	if info, err := os.Lstat(cacheDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to remove snapshots inside symlinked cache directory %q", cacheDir)
		}
	} else if os.IsNotExist(err) {
		return nil
	} else {
		return err
	}
	snapshotsPath := layout.New(absSeed).Cache("snapshots")
	if info, err := os.Lstat(snapshotsPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to remove symlinked snapshots directory %q", snapshotsPath)
		}
	} else if os.IsNotExist(err) {
		return nil
	} else {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(absSeed, snapshotsPath); err != nil {
		return err
	}
	canonicalSnapshots, err := projectpath.CanonicalWithinRoot(projectRoot, snapshotsPath)
	if err != nil {
		return err
	}
	return os.RemoveAll(canonicalSnapshots)
}
