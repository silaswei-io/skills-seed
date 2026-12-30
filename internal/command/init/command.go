package initcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	authcmd "github.com/silaswei-io/skills-seed/internal/command/auth"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/runtimeclean"
	statestore "github.com/silaswei-io/skills-seed/internal/infra/storage/state"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	resetknowledge "github.com/silaswei-io/skills-seed/internal/service/knowledge"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type commandOptions struct {
	locale       string
	skillsLocale string
	mode         string
	provider     string
	model        string
	baseURL      string
	skillsDir    string
	skillsLinks  []string
	skillsName   string
	workspace    bool
	yes          bool
}

// initAuthWizardOptions 允许测试在 init 中注入自定义探针与 TTY 判断。
var initAuthWizardOptions = authcmd.WizardOptions{AllowSkip: true}

// Cmd 返回 init 命令
func Cmd() *cobra.Command {
	opts := commandOptions{mode: domain.ModeProject}
	initCmd := &cobra.Command{
		Use:     "init",
		Short:   i18n.Get("InitShort"),
		Long:    i18n.Get("InitLongDesc"),
		Example: i18n.Get("InitExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInitCommand(cmd, &opts)
		},
	}

	// 添加 --locale 参数
	initCmd.Flags().StringVarP(&opts.locale, "locale", "l", "", i18n.Get("InitFlagLocale"))
	initCmd.Flags().StringVar(&opts.skillsLocale, "skills-locale", "", i18n.Get("InitFlagSkillsLocale"))
	initCmd.Flags().StringVar(&opts.mode, "mode", domain.ModeProject, i18n.Get("InitFlagMode"))
	initCmd.Flags().StringVar(&opts.provider, "provider", "", i18n.Get("InitFlagProvider"))
	initCmd.Flags().StringVar(&opts.model, "model", "", i18n.Get("InitFlagModel"))
	initCmd.Flags().StringVar(&opts.baseURL, "base-url", "", i18n.Get("InitFlagBaseURL"))
	initCmd.Flags().StringVar(&opts.skillsDir, "skills-dir", "", i18n.Get("InitFlagSkillsDir"))
	initCmd.Flags().StringSliceVar(&opts.skillsLinks, "link", nil, i18n.Get("InitFlagLink"))
	initCmd.Flags().StringVar(&opts.skillsName, "skills-name", "", i18n.Get("InitFlagSkillsName"))
	initCmd.Flags().BoolVar(&opts.workspace, "workspace", false, i18n.Get("InitFlagWorkspace"))
	initCmd.Flags().BoolVarP(&opts.yes, "yes", "y", false, i18n.Get("InitFlagYes"))

	return initCmd
}

func runInitCommand(cmd *cobra.Command, opts *commandOptions) error {
	projectRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), err)
	}
	if err := validateInitOptions(*opts); err != nil {
		return err
	}
	if err := initializeSkillWithOptions(projectRoot, opts.locale, effectiveInitMode(*opts), opts.initializeOptions()); err != nil {
		return fmt.Errorf("%s", i18n.GetWithParams("InitFailed", map[string]interface{}{"Error": err.Error()}))
	}
	return maybeSetupAuthOnInit(cmd, projectRoot, opts.yes)
}

func maybeSetupAuthOnInit(cmd *cobra.Command, projectRoot string, nonInteractive bool) error {
	var projectLLM config.LLMConfig
	if cfg, err := projectpath.LoadConfig(filepath.Join(projectRoot, ".skills-seed")); err == nil && cfg != nil {
		projectLLM = cfg.LLM
	}
	globalCfg, err := config.LoadGlobalConfig()
	if err != nil {
		return err
	}
	resolved := config.ResolveLLMConfig(projectLLM, globalCfg, os.LookupEnv)
	if resolved.HasCredentials() {
		// 环境变量或全局 ~/.skills-seed/config.yaml 已有可用 Key 时静默复用，不打扰用户。
		return nil
	}

	wizardOpts := initAuthWizardOptions
	wizardOpts.AllowSkip = true
	wizardOpts.DefaultProvider = projectLLM.Provider
	wizardOpts.DefaultBaseURL = projectLLM.BaseURL
	wizardOpts.DefaultModel = projectLLM.Model

	isTTY := wizardOpts.IsTTY
	if isTTY == nil {
		isTTY = authcmd.IsInteractiveReader
	}
	var in io.Reader = os.Stdin
	var out io.Writer = os.Stdout
	if cmd != nil {
		in = cmd.InOrStdin()
		out = cmd.OutOrStdout()
	}
	if nonInteractive || !isTTY(in) {
		p := ui.NewPalette(out)
		_, _ = fmt.Fprintf(out, "%s %s\n", p.IconDot(), p.Dim(i18n.Get("InitAuthSkippedHint")))
		return nil
	}
	ctx := context.Background()
	if cmd != nil && cmd.Context() != nil {
		ctx = cmd.Context()
	}
	configured, err := authcmd.RunInteractiveWizard(ctx, in, out, wizardOpts)
	if err != nil {
		return err
	}
	if !configured {
		p := ui.NewPalette(out)
		_, _ = fmt.Fprintf(out, "%s %s\n", p.IconDot(), p.Dim(i18n.Get("InitAuthSkippedHint")))
	}
	return nil
}

func validateInitOptions(opts commandOptions) error {
	if !isValidLocale(opts.locale) {
		return fmt.Errorf("%s", i18n.Get("InitLocaleInvalid"))
	}
	if !isValidLocale(opts.skillsLocale) {
		return fmt.Errorf("%s", i18n.Get("InitLocaleInvalid"))
	}
	if err := config.ValidateLLMProvider(opts.provider); err != nil {
		return err
	}
	if err := config.ValidateSkillsName(opts.skillsName); err != nil {
		return err
	}
	if err := config.ValidateSkillsDir(opts.skillsDir); err != nil {
		return err
	}
	return config.ValidateSkillsLinks(opts.skillsLinks)
}

func effectiveInitMode(opts commandOptions) string {
	if opts.workspace {
		return domain.ModeWorkspace
	}
	return opts.mode
}

func isValidLocale(locale string) bool {
	return config.IsSupportedLocale(locale)
}

// ResetCmd 返回 reset 命令
func ResetCmd() *cobra.Command {
	opts := commandOptions{mode: domain.ModeProject}
	runtimeFlag := false
	dryRun := false
	resetCmd := &cobra.Command{
		Use:       "reset [all|patterns|rules|workflows|runtime]...",
		Short:     i18n.Get("ResetShort"),
		Long:      i18n.Get("ResetLongDesc"),
		Example:   i18n.Get("ResetExample"),
		ValidArgs: []string{"all", "patterns", "rules", "workflows", "runtime"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if runtimeFlag || (len(args) == 1 && args[0] == "runtime") {
				if runtimeFlag && len(args) > 0 && !(len(args) == 1 && args[0] == "runtime") {
					return fmt.Errorf("%s", i18n.Get("ResetRuntimeExclusive"))
				}
				return runRuntimeReset(cmd, dryRun)
			}
			if dryRun {
				return fmt.Errorf("%s", i18n.Get("ResetKnowledgeMixedOptions"))
			}
			if len(args) > 0 {
				scope, err := parseKnowledgeResetScope(args)
				if err != nil {
					return err
				}
				return runKnowledgeReset(cmd, scope)
			}
			if !isValidLocale(opts.locale) {
				return fmt.Errorf("%s", i18n.Get("InitLocaleInvalid"))
			}
			if !isValidLocale(opts.skillsLocale) {
				return fmt.Errorf("%s", i18n.Get("InitLocaleInvalid"))
			}
			if err := config.ValidateSkillsDir(opts.skillsDir); err != nil {
				return err
			}
			if err := config.ValidateSkillsLinks(opts.skillsLinks); err != nil {
				return err
			}
			effectiveMode := opts.mode
			if opts.workspace {
				effectiveMode = domain.ModeWorkspace
			}
			if err := resetSkillWithOptions(opts.locale, effectiveMode, opts.initializeOptions()); err != nil {
				return fmt.Errorf("%s", i18n.GetWithParams("InitFailed", map[string]interface{}{"Error": err.Error()}))
			}
			return nil
		},
	}
	resetCmd.Flags().StringVarP(&opts.locale, "locale", "l", "", i18n.Get("InitFlagLocale"))
	resetCmd.Flags().StringVar(&opts.skillsLocale, "skills-locale", "", i18n.Get("InitFlagSkillsLocale"))
	resetCmd.Flags().StringVar(&opts.skillsDir, "skills-dir", "", i18n.Get("InitFlagSkillsDir"))
	resetCmd.Flags().StringSliceVar(&opts.skillsLinks, "link", nil, i18n.Get("InitFlagLink"))
	resetCmd.Flags().StringVar(&opts.mode, "mode", domain.ModeProject, i18n.Get("InitFlagMode"))
	resetCmd.Flags().BoolVar(&opts.workspace, "workspace", false, i18n.Get("InitFlagWorkspace"))
	resetCmd.Flags().BoolVar(&runtimeFlag, "runtime", false, i18n.Get("ResetFlagRuntime"))
	resetCmd.Flags().BoolVar(&dryRun, "dry-run", false, i18n.Get("ResetFlagDryRun"))
	return resetCmd
}

func runRuntimeReset(cmd *cobra.Command, dryRun bool) error {
	if cmd.Flags().Changed("locale") || cmd.Flags().Changed("skills-locale") || cmd.Flags().Changed("skills-dir") || cmd.Flags().Changed("link") || cmd.Flags().Changed("mode") || cmd.Flags().Changed("workspace") {
		return fmt.Errorf("%s", i18n.Get("ResetKnowledgeMixedOptions"))
	}
	seedPath, err := projectpath.FindSeedPath()
	if err != nil || seedPath == "" {
		return fmt.Errorf("%s", i18n.Get("ResetKnowledgeNotInitialized"))
	}
	seedPaths := append([]string{seedPath}, collectWorkspaceChildSeedPaths(seedPath, true)...)
	if dryRun {
		for _, sp := range seedPaths {
			if err := printRuntimeResetResult(cmd, "ResetRuntimeDryRun", runtimeclean.Path(sp)); err != nil {
				return err
			}
		}
		return nil
	}
	_ = logger.Close()
	for _, sp := range seedPaths {
		if err := runtimeclean.Clear(sp); err != nil {
			return err
		}
	}
	for _, sp := range seedPaths {
		if err := printRuntimeResetResult(cmd, "ResetRuntimeCompleted", runtimeclean.Path(sp)); err != nil {
			return err
		}
	}
	return nil
}

func printRuntimeResetResult(cmd *cobra.Command, key string, path string) error {
	displayPath := path
	if wd, err := os.Getwd(); err == nil {
		if rel, relErr := filepath.Rel(wd, path); relErr == nil && !strings.HasPrefix(rel, "..") {
			displayPath = rel
		}
	}
	out := cmd.OutOrStdout()
	p := ui.NewPalette(out)
	icon := p.IconOK()
	if key == "ResetRuntimeDryRun" {
		icon = p.IconDot()
	}
	_, err := fmt.Fprintf(out, "%s %s\n", icon, i18n.GetWithParams(key, map[string]interface{}{
		"Path": displayPath,
	}))
	return err
}

func parseKnowledgeResetScope(args []string) (resetknowledge.Scope, error) {
	selected := make(map[string]bool, len(args))
	for _, name := range args {
		if selected[name] {
			return resetknowledge.Scope{}, fmt.Errorf("%s", i18n.GetWithParams("ResetKnowledgeDuplicateScope", map[string]interface{}{"Scope": name}))
		}
		selected[name] = true
	}
	if selected["runtime"] {
		return resetknowledge.Scope{}, fmt.Errorf("%s", i18n.Get("ResetRuntimeExclusive"))
	}
	if selected["all"] {
		if len(selected) != 1 {
			return resetknowledge.Scope{}, fmt.Errorf("%s", i18n.Get("ResetKnowledgeAllExclusive"))
		}
		return resetknowledge.AllScope(), nil
	}

	scope := resetknowledge.Scope{}
	for _, name := range args {
		switch name {
		case "patterns":
			scope.Patterns = true
			scope.Profiles = true
			scope.Cache = true
		case "cache":
			scope.Cache = true
		case "rules":
			scope.Rules = true
		case "workflows":
			scope.Workflows = true
		default:
			return resetknowledge.Scope{}, fmt.Errorf("%s", i18n.GetWithParams("ResetKnowledgeUnknownScope", map[string]interface{}{"Scope": name}))
		}
	}
	return scope, nil
}

func runKnowledgeReset(cmd *cobra.Command, scope resetknowledge.Scope) error {
	if cmd.Flags().Changed("locale") || cmd.Flags().Changed("skills-locale") || cmd.Flags().Changed("skills-dir") || cmd.Flags().Changed("link") || cmd.Flags().Changed("mode") || cmd.Flags().Changed("workspace") {
		return fmt.Errorf("%s", i18n.Get("ResetKnowledgeMixedOptions"))
	}
	seedPath, err := projectpath.FindSeedPath()
	if err != nil || seedPath == "" {
		return fmt.Errorf("%s", i18n.Get("ResetKnowledgeNotInitialized"))
	}
	result, err := resetknowledge.Reset(seedPath, scope)
	if err != nil {
		if errors.Is(err, resetknowledge.ErrSeedNotFound) {
			return fmt.Errorf("%s", i18n.Get("ResetKnowledgeNotInitialized"))
		}
		return fmt.Errorf("%s: %w", i18n.Get("ResetKnowledgeFailed"), err)
	}

	var mergedResources []string
	seenResources := make(map[string]bool)
	var backups []string
	appendResult := func(res resetknowledge.Result) {
		if res.BackupPath != "" {
			backups = append(backups, res.BackupPath)
		}
		for _, r := range res.Resources {
			if !seenResources[r] {
				seenResources[r] = true
				mergedResources = append(mergedResources, r)
			}
		}
	}
	appendResult(result)

	// Workspace 模式下对 patterns / cache / all 级联重置全部已初始化子项目知识库。
	if scope.Patterns || scope.Cache {
		for _, childSeedPath := range collectWorkspaceChildSeedPaths(seedPath, false) {
			childResult, childErr := resetknowledge.Reset(childSeedPath, scope)
			if childErr != nil {
				if errors.Is(childErr, resetknowledge.ErrSeedNotFound) {
					continue
				}
				return fmt.Errorf("%s: %w", i18n.Get("ResetKnowledgeFailed"), childErr)
			}
			appendResult(childResult)
		}
	}

	out := cmd.OutOrStdout()
	p := ui.NewPalette(out)
	if len(mergedResources) == 0 {
		_, err = fmt.Fprintf(out, "%s %s\n", p.IconDot(), p.Dim(i18n.Get("ResetKnowledgeNothingToReset")))
		return err
	}
	_, err = fmt.Fprintf(out, "%s %s\n", p.IconOK(), i18n.GetWithParams("ResetKnowledgeCompleted", map[string]interface{}{
		"Backup":    strings.Join(backups, ", "),
		"Resources": strings.Join(localizedKnowledgeResources(mergedResources), ", "),
	}))
	return err
}

// collectWorkspaceChildSeedPaths 在工作区模式下收集所有子项目的 .skills-seed 目录路径。
// 配置损坏或非工作区模式时安全回退为空切片，不阻断单项目重置。
func collectWorkspaceChildSeedPaths(rootSeedPath string, onlyExistingSeed bool) []string {
	cfg, err := projectpath.LoadConfig(rootSeedPath)
	if err != nil || cfg == nil || len(cfg.Workspace.Projects) == 0 {
		return nil
	}
	if cfg.Project.Mode != "" && cfg.Project.Mode != domain.ModeWorkspace {
		return nil
	}
	workspaceRoot := filepath.Dir(rootSeedPath)
	seen := map[string]bool{filepath.Clean(rootSeedPath): true}
	var childSeeds []string
	for _, proj := range cfg.Workspace.Projects {
		childRoot, resolveErr := workspacediscovery.ResolveProjectRoot(workspaceRoot, proj)
		if resolveErr != nil {
			continue
		}
		childSeed := filepath.Clean(filepath.Join(childRoot, ".skills-seed"))
		if seen[childSeed] || projectpath.IsGlobalConfigDir(childSeed) {
			continue
		}
		info, lstatErr := os.Lstat(childSeed)
		if lstatErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if onlyExistingSeed && !info.IsDir() {
				continue
			}
		} else if os.IsNotExist(lstatErr) {
			if onlyExistingSeed {
				continue
			}
		} else {
			continue
		}
		if _, canonErr := projectpath.CanonicalWithinRoot(workspaceRoot, childSeed); canonErr != nil {
			continue
		}
		seen[childSeed] = true
		childSeeds = append(childSeeds, childSeed)
	}
	return childSeeds
}

func localizedKnowledgeResources(resources []string) []string {
	keys := map[string]string{
		"patterns":               "ResetKnowledgeResourcePatterns",
		"semantic-baseline":      "ResetKnowledgeResourceSemanticBaseline",
		"rules":                  "ResetKnowledgeResourceRules",
		"workflows":              "ResetKnowledgeResourceWorkflows",
		"project-profile":        "ResetKnowledgeResourceProjectProfile",
		"workspace-profile":      "ResetKnowledgeResourceWorkspaceProfile",
		"workspace-spec":         "ResetKnowledgeResourceWorkspaceSpec",
		"child-project-profiles": "ResetKnowledgeResourceChildProjectProfiles",
		"command-checkpoints":    "ResetKnowledgeResourceCommandCheckpoints",
		"navigation-cache":       "ResetKnowledgeResourceNavigationCache",
		"local-supplement":       "ResetKnowledgeResourceLocalSupplement",
	}
	localized := make([]string, 0, len(resources))
	for _, resource := range resources {
		if key, ok := keys[resource]; ok {
			localized = append(localized, i18n.Get(key))
			continue
		}
		localized = append(localized, resource)
	}
	return localized
}

func (opts commandOptions) initializeOptions() initializeSkillOptions {
	return initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     opts.provider,
		llmModel:        opts.model,
		llmBaseURL:      opts.baseURL,
		skillsDir:       opts.skillsDir,
		skillsLinks:     append([]string(nil), opts.skillsLinks...),
		skillsName:      opts.skillsName,
		skillsLocale:    opts.skillsLocale,
	}
}

type initializeSkillOptions struct {
	initLogger            bool
	showUserSummary       bool
	language              string
	llmProvider           string
	llmModel              string
	llmBaseURL            string
	skillsDir             string
	skillsLinks           []string
	skillsName            string
	skillsLocale          string
	agentTotalParallelism int
}

func initializeSkillWithOptions(projectRoot, locale, mode string, opts initializeSkillOptions) error {
	mode = normalizeInitMode(mode)
	seedPath := filepath.Join(projectRoot, ".skills-seed")

	if err := initializeI18nForInit(locale); err != nil {
		return err
	}
	if err := config.ValidateSkillsName(opts.skillsName); err != nil {
		return err
	}
	if err := config.ValidateSkillsDir(opts.skillsDir); err != nil {
		return err
	}
	if err := config.ValidateSkillsLinks(opts.skillsLinks); err != nil {
		return err
	}
	if opts.skillsDir != "" {
		if _, err := projectpath.ResolveOutput(projectRoot, opts.skillsDir); err != nil {
			return err
		}
	}
	if err := skilloutput.ValidateLinkDirs(projectRoot, opts.skillsLinks); err != nil {
		return err
	}
	if err := ensureInitProjectRoot(projectRoot, seedPath); err != nil {
		return err
	}

	seedCreated := false
	initSucceeded := false
	defer func() {
		if !initSucceeded && seedCreated {
			_ = os.RemoveAll(seedPath)
		}
	}()

	created, err := createInitSeedDirectories(seedPath)
	seedCreated = created
	if err != nil {
		return err
	}
	configRepo, err := config.NewRepository(seedPath, locale)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("InitCreateConfigFailed"), err)
	}
	if err := syncInitLocale(configRepo, locale); err != nil {
		return err
	}
	closeLogger, err := startInitLogger(seedPath, configRepo, opts.initLogger)
	if err != nil {
		return err
	}
	defer closeLogger()

	if opts.showUserSummary {
		logger.Info(i18n.Get("InitStart"))
	}

	projectName, err := configureInitializedProject(projectRoot, mode, configRepo, opts)
	if err != nil {
		return err
	}
	if err := ensureInitializedProjectContext(projectRoot, seedPath, projectName, configRepo); err != nil {
		logger.DiagnosticError(i18n.Get("InitCreateProjectContextFailed"), "error", err)
		return fmt.Errorf("%s: %w", i18n.Get("InitCreateProjectContextFailed"), err)
	}
	if mode == domain.ModeWorkspace {
		if err := configureInitializedWorkspace(projectRoot, seedPath, projectName, configRepo, opts); err != nil {
			logger.DiagnosticError(i18n.Get("InitCreateProjectContextFailed"), "error", err)
			return fmt.Errorf("%s: %w", i18n.Get("InitCreateProjectContextFailed"), err)
		}
	}
	if err := saveInitialRuntimeState(seedPath, mode); err != nil {
		return err
	}
	if mode == domain.ModeWorkspace {
		if err := initializeWorkspaceChildrenWithRepo(projectRoot, locale, configRepo); err != nil {
			return err
		}
	}

	if opts.showUserSummary {
		p := ui.NewPalette(ui.Stderr())
		logger.Info(p.IconOK() + " " + i18n.GetWithParams("InitSuccess", map[string]interface{}{"Path": relativeSeedPath(projectRoot, seedPath)}))
		logger.Info("  " + p.Dim(i18n.GetWithParams("InitDocumentation", map[string]interface{}{"URL": versionedReadmeURL()})))
	}

	initSucceeded = true
	return nil
}

func initializeI18nForInit(locale string) error {
	if locale == "" {
		return nil
	}
	if err := i18n.Init(locale); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("InitI18nInitFailed"), err)
	}
	return nil
}

func ensureInitProjectRoot(projectRoot, seedPath string) error {
	if projectpath.IsGlobalConfigDir(seedPath) {
		return fmt.Errorf("refusing to initialize project in global configuration directory %q", seedPath)
	}
	gitDir := filepath.Join(projectRoot, ".git")
	if _, err := os.Stat(gitDir); os.IsNotExist(err) {
		return fmt.Errorf("%s", i18n.GetWithParams("ErrInitNotGitRepo", map[string]interface{}{"Path": projectRoot}))
	}
	if _, err := os.Stat(seedPath); err == nil {
		return fmt.Errorf("%s", i18n.Get("ErrInitAlreadyInitialized"))
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func createInitSeedDirectories(seedPath string) (bool, error) {
	seedLayout := layout.New(seedPath)
	dirs := []string{
		seedPath,
		seedLayout.StoreDocuments(),
		seedLayout.Cache(),
	}

	seedCreated := false
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return seedCreated, fmt.Errorf("%s: %w", i18n.GetWithParams("InitCreateDirFailed", map[string]interface{}{"Path": dir}), err)
		}
		if dir == seedPath {
			seedCreated = true
		}
	}
	return seedCreated, nil
}

func syncInitLocale(configRepo *config.Repository, locale string) error {
	if locale != "" {
		if configRepo.GetToolLocale() != locale {
			if err := configRepo.SetLocale(locale); err != nil {
				return fmt.Errorf("%s: %w", i18n.Get("InitSetLocaleFailed"), err)
			}
		}
		if err := i18n.Init(locale); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("InitI18nInitFailed"), err)
		}
		return nil
	}
	if err := i18n.Init(configRepo.GetToolLocale()); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("InitI18nInitFailed"), err)
	}
	return nil
}

func startInitLogger(seedPath string, configRepo *config.Repository, enabled bool) (func(), error) {
	if !enabled || !configRepo.GetLoggingConfig().Enabled {
		return func() {}, nil
	}
	loggingConfig := configRepo.GetLoggingConfig()
	logDir, err := projectpath.ResolveLogsDir(seedPath, loggingConfig.LogsPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("InitLoggerInitFailed"), err)
	}
	logLevel := logger.ParseLevel(loggingConfig.Level)
	if err := logger.InitWithRetention(logDir, "init", logLevel, loggingConfig.MaxLogFiles); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("InitLoggerInitFailed"), err)
	}
	return func() { _ = logger.Close() }, nil
}

func configureInitializedProject(projectRoot, mode string, configRepo *config.Repository, opts initializeSkillOptions) (string, error) {
	projectName := filepath.Base(projectRoot)
	if err := configRepo.SetProjectMode(mode); err != nil {
		return "", err
	}
	if err := configRepo.SetProjectName(projectName); err != nil {
		logger.DiagnosticError(i18n.Get("InitSetProjectNameFailed"), "error", err)
		return "", fmt.Errorf("%s: %w", i18n.Get("InitSetProjectNameFailed"), err)
	}
	if err := setInitializedProjectSkillsConfig(configRepo, opts); err != nil {
		return "", err
	}
	if err := configRepo.SetRootPath(projectRoot); err != nil {
		logger.DiagnosticError(i18n.Get("InitSetRootPathFailed"), "error", err)
		return "", fmt.Errorf("%s: %w", i18n.Get("InitSetRootPathFailed"), err)
	}
	if gitRemote := gitOriginRemote(projectRoot); gitRemote != "" {
		if err := configRepo.SetGitRemote(gitRemote); err != nil {
			return "", err
		}
	}
	if err := configureInitializedProjectLanguage(projectRoot, mode, configRepo, opts.language); err != nil {
		return "", err
	}
	if err := applyInitLLMAndSkillsOptions(configRepo, opts); err != nil {
		return "", err
	}
	if err := applyInitProjectParallelism(configRepo, opts, mode); err != nil {
		return "", err
	}
	return projectName, nil
}

func configureInitializedProjectLanguage(projectRoot, mode string, configRepo *config.Repository, language string) error {
	if language != "" {
		return configRepo.SetProjectLanguage(language)
	}
	if mode == domain.ModeWorkspace {
		return configRepo.SetProjectLanguage("")
	}
	if _, detectedLanguage, ok := workspacediscovery.DetectProjectKindAndLanguage(projectRoot); ok && detectedLanguage != "" && detectedLanguage != "unknown" {
		return configRepo.SetProjectLanguage(detectedLanguage)
	}
	return nil
}

func applyInitLLMAndSkillsOptions(configRepo *config.Repository, opts initializeSkillOptions) error {
	if opts.llmProvider != "" || opts.llmModel != "" || opts.llmBaseURL != "" {
		cfg := configRepo.Get()
		if opts.llmProvider != "" {
			cfg.LLM.Provider = config.NormalizeLLMProvider(opts.llmProvider)
		}
		if opts.llmModel != "" {
			cfg.LLM.Model = strings.TrimSpace(opts.llmModel)
		}
		if opts.llmBaseURL != "" {
			cfg.LLM.BaseURL = strings.TrimSpace(opts.llmBaseURL)
		}
		if err := configRepo.Update(cfg); err != nil {
			return err
		}
	}
	if opts.skillsLocale != "" {
		return configRepo.SetSkillsLocale(opts.skillsLocale)
	}
	return nil
}

func applyInitProjectParallelism(configRepo *config.Repository, opts initializeSkillOptions, mode string) error {
	if opts.agentTotalParallelism > 0 && mode == domain.ModeProject {
		cfg := configRepo.Get()
		cfg.LLM.Parallelism = opts.agentTotalParallelism
		return configRepo.Update(cfg)
	}
	return nil
}

func ensureInitializedProjectContext(projectRoot, seedPath, projectName string, configRepo *config.Repository) error {
	projectLanguage := configRepo.Get().Project.Language
	if projectLanguage == "" {
		projectLanguage = "unknown"
	}

	analyzerSvc := analyzer.NewAnalyzerService(nil, configRepo)
	structure, _ := analyzerSvc.GetProjectStructure(projectRoot)
	mainFiles := analyzerSvc.FindMainFiles(projectRoot)

	return prompts.EnsureProjectContext(seedPath, prompts.ProjectContextData{
		ProjectName: projectName,
		Language:    projectLanguage,
		ProjectRoot: projectRoot,
		Structure:   structure,
		MainFiles:   mainFiles,
		Locale:      configRepo.GetToolLocale(),
	})
}

func configureInitializedWorkspace(projectRoot, seedPath, projectName string, configRepo *config.Repository, opts initializeSkillOptions) error {
	projects := workspacediscovery.DiscoverProjects(projectRoot)
	workspaceConfig := configRepo.GetWorkspaceConfig()
	workspaceConfig.Projects = projects
	if err := configRepo.SetWorkspaceConfig(workspaceConfig); err != nil {
		return err
	}
	if opts.agentTotalParallelism > 0 {
		workspaceParallelism := allocateWorkspaceParallelism(opts.agentTotalParallelism, len(projects))
		cfg := configRepo.Get()
		cfg.LLM.Parallelism = workspaceParallelism
		if err := configRepo.Update(cfg); err != nil {
			return err
		}
	}
	return ensureWorkspaceContextFiles(seedPath, projectRoot, projectName, configRepo)
}

func saveInitialRuntimeState(seedPath, mode string) error {
	stateRepo := statestore.NewRepository(seedPath)
	return stateRepo.Save(context.Background(), &domain.RuntimeState{
		Mode:       mode,
		ModeLocked: false,
		UpdatedAt:  time.Now().Format(time.RFC3339),
	})
}

func gitOriginRemote(projectRoot string) string {
	cmd := exec.Command("git", "remote", "get-url", "origin")
	cmd.Dir = projectRoot
	output, err := cmd.Output()
	if err == nil {
		return config.SanitizeGitRemote(strings.TrimSpace(string(output)))
	}
	return config.SanitizeGitRemote(gitOriginRemoteFromConfig(filepath.Join(projectRoot, ".git", "config")))
}

func gitOriginRemoteFromConfig(configPath string) string {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	inOrigin := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inOrigin = line == `[remote "origin"]`
			continue
		}
		if !inOrigin {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "url" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func setInitializedProjectSkillsConfig(configRepo *config.Repository, opts initializeSkillOptions) error {
	cfg := configRepo.Get()
	cfg.Skills.Name = opts.skillsName
	cfg.Skills.Dir = resolveInitSkillsDir(opts)
	cfg.Skills.Links = append([]string(nil), opts.skillsLinks...)
	return configRepo.Update(cfg)
}

func resolveInitSkillsDir(opts initializeSkillOptions) string {
	if strings.TrimSpace(opts.skillsDir) != "" {
		return config.CleanSkillsRelativePath(opts.skillsDir)
	}
	return config.DefaultSkillsDir
}

func relativeSeedPath(projectRoot, seedPath string) string {
	relPath, err := filepath.Rel(projectRoot, seedPath)
	if err != nil || relPath == "" || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || relPath == ".." || filepath.IsAbs(relPath) {
		return seedPath
	}
	return filepath.ToSlash(relPath)
}

func allocateWorkspaceParallelism(totalParallelism, projectCount int) int {
	if totalParallelism <= 0 {
		return 0
	}
	if projectCount <= 0 {
		return 0
	}
	workspaceParallelism := totalParallelism
	if workspaceParallelism > projectCount {
		workspaceParallelism = projectCount
	}
	if workspaceParallelism < 1 {
		workspaceParallelism = 1
	}
	return workspaceParallelism
}

func versionedReadmeURL() string {
	version := strings.TrimSpace(metadata.ProgramVersion)
	if version == "" {
		version = "main"
	}
	return "https://github.com/silaswei-io/skills-seed/blob/" + version + "/README.md"
}

func initializeWorkspaceChildrenWithRepo(workspaceRoot, locale string, rootConfigRepo *config.Repository) error {
	configLocale := locale
	if configLocale == "" {
		configLocale = rootConfigRepo.GetToolLocale()
	}
	if err := i18n.Init(configLocale); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("InitI18nInitFailed"), err)
	}

	if rootConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return fmt.Errorf("%s", i18n.Get("InitChildrenRequireWorkspaceMode"))
	}
	workspaceConfig := rootConfigRepo.GetWorkspaceConfig()
	if len(workspaceConfig.Projects) == 0 {
		return nil
	}

	for _, project := range workspaceConfig.Projects {
		if err := initializeWorkspaceChildAt(workspaceRoot, project, rootConfigRepo, configLocale); err != nil {
			return err
		}
	}
	logger.Info(i18n.Get("InitChildrenComplete"))
	return nil
}

// EnsureWorkspaceChildInitializedAt 初始化缺失的 workspace 子项目 seed。
// 已存在的子项目 seed 会被保留，包括配置了不同 agent 的子项目。
func EnsureWorkspaceChildInitializedAt(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfigRepo *config.Repository, locale string) error {
	return initializeWorkspaceChildAt(workspaceRoot, project, rootConfigRepo, locale)
}

func initializeWorkspaceChildAt(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfigRepo *config.Repository, locale string) error {
	projectRootPath, err := workspacediscovery.ResolveProjectRoot(workspaceRoot, project)
	if err != nil {
		return err
	}
	childSeedPath := filepath.Join(projectRootPath, ".skills-seed")
	if info, lstatErr := os.Lstat(childSeedPath); lstatErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed for child seed directory: %s", childSeedPath)
	}
	if _, err := projectpath.CanonicalWithinRoot(workspaceRoot, childSeedPath); err != nil {
		return err
	}
	childConfigPath := filepath.Join(childSeedPath, "config.yaml")

	if _, err := os.Stat(childSeedPath); err == nil {
		return reportExistingWorkspaceChild(project, childSeedPath, childConfigPath, rootConfigRepo)
	} else if !os.IsNotExist(err) {
		return err
	}

	logger.Info(i18n.GetWithParams("InitChildrenProjectInitializing", map[string]interface{}{
		"ProjectName": project.ID,
		"Path":        projectRootPath,
	}))
	if err := initializeSkillWithOptions(projectRootPath, locale, domain.ModeProject, initializeSkillOptions{
		initLogger:      false,
		showUserSummary: false,
		language:        project.Language,
		llmProvider:     rootConfigRepo.GetLLMConfig().Provider,
		llmModel:        rootConfigRepo.GetLLMConfig().Model,
		llmBaseURL:      rootConfigRepo.GetLLMConfig().BaseURL,
		skillsLocale:    rootConfigRepo.GetSkillsLocale(),
	}); err != nil {
		return err
	}
	childConfigRepo, err := config.NewRepository(childSeedPath, locale)
	if err != nil {
		return err
	}
	childConfig := childConfigRepo.Get()
	childConfig.LLM = rootConfigRepo.GetLLMConfig()
	childConfig.LLM.Parallelism = 0
	inheritWorkspaceChildSkills(childConfig, rootConfigRepo.GetSkillsConfig(), rootConfigRepo.GetSkillsLocale())
	childConfig.Learning.Current = rootConfigRepo.GetCurrentLearningConfig()
	if err := childConfigRepo.Update(childConfig); err != nil {
		return err
	}
	logger.Info(i18n.GetWithParams("InitChildrenProjectInitialized", map[string]interface{}{
		"ProjectName": project.ID,
		"Path":        projectRootPath,
	}))
	return nil
}

func inheritWorkspaceChildSkills(childConfig *config.Config, rootSkills config.SkillsConfig, rootSkillsLocale string) {
	childConfig.Skills.Dir = config.EffectiveSkillsDir(rootSkills)
	childConfig.Skills.Links = config.EffectiveSkillsLinks(rootSkills)
	childConfig.Skills.Locale = rootSkillsLocale
}

func reportExistingWorkspaceChild(project config.WorkspaceProjectConfig, childSeedPath, childConfigPath string, rootConfigRepo *config.Repository) error {
	if _, err := os.Stat(childConfigPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s", i18n.GetWithParams("InitChildrenProjectSeedWithoutConfig", map[string]interface{}{
				"ProjectName": project.ID,
				"Path":        childSeedPath,
			}))
		}
		return err
	}

	childConfigRepo, err := config.NewRepository(childSeedPath, rootConfigRepo.GetToolLocale())
	if err != nil {
		return err
	}
	rootProvider := rootConfigRepo.GetEffectiveLLMProvider()
	childProvider := childConfigRepo.GetEffectiveLLMProvider()
	if rootProvider == "" {
		rootProvider = "default"
	}
	if childProvider == "" {
		childProvider = "default"
	}
	params := map[string]interface{}{
		"ProjectName": project.ID,
		"Path":        childSeedPath,
		"RootAgent":   rootProvider,
		"ChildAgent":  childProvider,
	}
	if rootProvider == childProvider {
		logger.Info(i18n.GetWithParams("InitChildrenProjectAlreadyInitializedSameAgent", params))
		return nil
	}
	logger.Warn(i18n.GetWithParams("InitChildrenProjectAlreadyInitializedDifferentAgent", params))
	return nil
}

func resetSkillWithOptions(locale, mode string, opts initializeSkillOptions) error {
	if err := config.ValidateSkillsName(opts.skillsName); err != nil {
		return err
	}
	if err := config.ValidateSkillsDir(opts.skillsDir); err != nil {
		return err
	}
	if err := config.ValidateSkillsLinks(opts.skillsLinks); err != nil {
		return err
	}
	var projectRoot string
	if foundSeedPath, err := projectpath.FindSeedPath(); err == nil && foundSeedPath != "" {
		projectRoot = filepath.Dir(foundSeedPath)
	} else {
		var wdErr error
		projectRoot, wdErr = os.Getwd()
		if wdErr != nil {
			return fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), wdErr)
		}
	}
	if opts.skillsDir != "" {
		if _, err := projectpath.ResolveOutput(projectRoot, opts.skillsDir); err != nil {
			return err
		}
	}
	if err := skilloutput.ValidateLinkDirs(projectRoot, opts.skillsLinks); err != nil {
		return err
	}

	seedPath := filepath.Join(projectRoot, ".skills-seed")
	if projectpath.IsGlobalConfigDir(seedPath) {
		return fmt.Errorf("refusing to reset global configuration directory %q", seedPath)
	}
	if _, err := os.Stat(seedPath); err == nil {
		// 备份旧 .skills-seed 之前，依据 manifest 安全清理历史受管相对软链（绝不误删用户真实目录或其他技能）。
		projectLabel := filepath.Base(projectRoot)
		for _, warn := range skilloutput.CleanupAllManagedSymlinks(projectRoot, seedPath) {
			msg := warn.Message
			if projectLabel != "" && projectLabel != "." {
				msg = fmt.Sprintf("[%s] %s", projectLabel, msg)
			}
			logger.Warn(msg)
		}
		backupRoot := filepath.Join(projectRoot, ".skills-seed.backup")
		if err := os.MkdirAll(backupRoot, 0755); err != nil {
			return err
		}
		backupPath := filepath.Join(backupRoot, time.Now().Format("20060102-150405"))
		if err := os.Rename(seedPath, backupPath); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("ResetBackupFailed"), err)
		}
	}
	return initializeSkillWithOptions(projectRoot, locale, mode, opts)
}

func normalizeInitMode(mode string) string {
	switch mode {
	case "", domain.ModeProject:
		return domain.ModeProject
	case domain.ModeWorkspace:
		return domain.ModeWorkspace
	default:
		return domain.ModeProject
	}
}

func ensureWorkspaceContextFiles(seedPath, projectRoot, projectName string, configRepo *config.Repository) error {
	workspaceConfig := configRepo.GetWorkspaceConfig()
	projects := make([]prompts.WorkspaceContextProject, 0, len(workspaceConfig.Projects))
	for _, project := range workspaceConfig.Projects {
		projects = append(projects, prompts.WorkspaceContextProject{
			ID:       project.ID,
			Path:     project.Path,
			Type:     project.Type,
			Language: project.Language,
		})
	}

	return prompts.EnsureWorkspaceContext(seedPath, prompts.WorkspaceContextData{
		WorkspaceName: projectName,
		WorkspaceRoot: projectRoot,
		Projects:      projects,
		Locale:        configRepo.GetToolLocale(),
	})
}
