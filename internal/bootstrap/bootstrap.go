package bootstrap

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/silaswei-io/skills-seed/embedfs"
	clearcmd "github.com/silaswei-io/skills-seed/internal/command/clear"
	cliskillscmd "github.com/silaswei-io/skills-seed/internal/command/cliskills"
	graphcmd "github.com/silaswei-io/skills-seed/internal/command/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/generate"
	"github.com/silaswei-io/skills-seed/internal/command/hook"
	initcmd "github.com/silaswei-io/skills-seed/internal/command/init"
	"github.com/silaswei-io/skills-seed/internal/command/learn"
	logcmd "github.com/silaswei-io/skills-seed/internal/command/log"
	patternscmd "github.com/silaswei-io/skills-seed/internal/command/patterns"
	previewcmd "github.com/silaswei-io/skills-seed/internal/command/preview"
	profilecmd "github.com/silaswei-io/skills-seed/internal/command/profile"
	rulecmd "github.com/silaswei-io/skills-seed/internal/command/rule"
	synccmd "github.com/silaswei-io/skills-seed/internal/command/sync"
	updatecmd "github.com/silaswei-io/skills-seed/internal/command/update"
	workflowcmd "github.com/silaswei-io/skills-seed/internal/command/workflow"
	workspacecmd "github.com/silaswei-io/skills-seed/internal/command/workspace"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/syncflow"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/spf13/cobra"
)

// Run 初始化运行时依赖并执行命令行入口
func Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	defer func() { close(done); stop() }()
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-done:
		}
	}()
	seedPath, err := projectpath.FindSeedPath()
	hasSeedDir := err == nil && seedPath != ""

	if err := initI18n(seedPath, hasSeedDir); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Get("BootstrapI18nInitWarn"), err)
	}

	args := os.Args[1:]
	if !commandNeedsProjectRuntime(args) {
		rootCmd := createRootCmd()
		registerCommands(rootCmd, nil)
		return rootCmd.ExecuteContext(ctx)
	}

	var cont *container.Container
	if hasSeedDir {
		cont, err = initContainerAndLogger(seedPath)
		if err != nil {
			return err
		}
		defer func() {
			_ = cont.Close()
			_ = logger.Close()
		}()
	}

	rootCmd := createRootCmd()
	registerCommands(rootCmd, cont)
	return rootCmd.ExecuteContext(ctx)
}

func initI18n(seedPath string, hasSeedDir bool) error {
	locale := getLocale(seedPath, hasSeedDir)
	return i18n.Init(locale)
}

func getLocale(seedPath string, hasSeedDir bool) string {
	locale := config.DefaultToolLocale
	if !hasSeedDir {
		return locale
	}

	configData, err := projectpath.LoadConfig(seedPath)
	if err != nil || configData == nil || configData.Project.Locale == "" {
		return locale
	}

	return configData.Project.Locale
}

func initContainerAndLogger(seedPath string) (*container.Container, error) {
	cont, err := container.NewContainer(context.Background(), seedPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("InitCreateContainerFailed"), err)
	}

	if err := initLogger(seedPath, cont); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Get("BootstrapLoggerInitWarn"), err)
	}

	return cont, nil
}

func initLogger(seedPath string, cont *container.Container) error {
	loggingConfig := cont.GetLoggingConfig()
	if !loggingConfig.Enabled {
		return logger.Close()
	}
	logDir := filepath.Join(seedPath, loggingConfig.LogsPath)
	logLevel := logger.ParseLevel(loggingConfig.Level)

	if err := logger.InitWithRetention(logDir, getCommandName(), logLevel, loggingConfig.MaxLogFiles); err != nil {
		return err
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "bootstrap.init_logger",
		"seed_path", seedPath,
		"log_dir", logDir,
		"log_path", logger.CurrentLogPath(),
		"configured_level", loggingConfig.Level,
		"effective_level", logger.CurrentLevel().String(),
		"max_log_files", loggingConfig.MaxLogFiles,
	)
	return nil
}

func getCommandName() string {
	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return "skills-seed"
}

func createRootCmd() *cobra.Command {
	promptTemplatesHash := metadata.HashOrUnavailable(metadata.PromptTemplatesHash(embedfs.FS))
	skillsTemplatesHash := metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS))

	cmd := &cobra.Command{
		Use:           "skills-seed",
		Short:         i18n.Get("RootShort"),
		Long:          i18n.Get("RootLong"),
		Example:       i18n.Get("RootExample"),
		Version:       metadata.ProgramVersion,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	configureCobraDefaults(cmd)
	cmd.SetVersionTemplate("{{.Name}} version {{.Version}}\nprompt-templates-sha256: " + promptTemplatesHash + "\nskills-templates-sha256: " + skillsTemplatesHash + "\n")
	return cmd
}

func configureCobraDefaults(rootCmd *cobra.Command) {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.PersistentFlags().BoolP("help", "h", false, i18n.Get("CobraFlagHelp"))
	rootCmd.Flags().BoolP("version", "v", false, i18n.Get("CobraFlagVersion"))
	rootCmd.SetHelpCommand(&cobra.Command{
		Use:   "help [command]",
		Short: i18n.Get("CobraHelpShort"),
		Long:  i18n.Get("CobraHelpLong"),
		Run: func(cmd *cobra.Command, args []string) {
			target, _, err := cmd.Root().Find(args)
			if target == nil || err != nil {
				cmd.Printf("%s %#q\n", i18n.Get("CobraHelpUnknownTopic"), args)
				cobra.CheckErr(cmd.Root().Usage())
				return
			}
			target.InitDefaultHelpFlag()
			target.InitDefaultVersionFlag()
			cobra.CheckErr(target.Help())
		},
	})
}

func registerCommands(rootCmd *cobra.Command, cont *container.Container) {
	rootCmd.AddCommand(initcmd.Cmd())
	rootCmd.AddCommand(initcmd.ResetCmd())
	rootCmd.AddCommand(cliskillscmd.Cmd())
	rootCmd.AddCommand(clearcmd.Cmd(cont))
	rootCmd.AddCommand(workspacecmd.Cmd(cont, workspacecmd.Dependencies{
		EnsureChildInitialized: initcmd.EnsureWorkspaceChildInitializedAt,
	}))
	rootCmd.AddCommand(synccmd.Cmd(cont, synccmd.Dependencies{
		LearnCurrent: func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts synccmd.LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			return learn.RunLearnCurrentWithStateScopeOptions(ctx, cont, req.StateScope, req.UserContext, learn.CurrentRunOptions{
				Force:          req.Force,
				Quiet:          opts.Quiet,
				ScopeKind:      opts.ScopeKind,
				SemanticMode:   req.SemanticMode,
				OnStepStart:    opts.OnStepStart,
				OnStepUpdate:   opts.OnStepUpdate,
				OnStepComplete: opts.OnStepComplete,
			})
		},
		Generate:            generate.RunGenerate,
		GenerateWithContext: generate.RunGenerateWithContext,
		GenerateChild: func(cont *container.Container, opts synccmd.GenerateChildOptions) error {
			loggingConfig := cont.ConfigRepo.GetLoggingConfig()
			generateChild := func(context.Context, string) error {
				return generate.RunGenerateQuietWithOptions(cont, generator.GenerateOptions{
					Progress: generator.GenerateProgressHooks{
						OnStepStart: opts.OnStepStart, OnStepUpdate: opts.OnStepUpdate, OnStepComplete: opts.OnStepComplete,
					},
					NavigationIndex: opts.NavigationIndex,
					NavigationHash:  opts.NavigationHash,
					FileChanges:     opts.FileChanges,
				})
			}
			if !loggingConfig.Enabled {
				return generateChild(context.Background(), "")
			}
			logDir := filepath.Join(cont.SeedPath, loggingConfig.LogsPath)
			return logger.WithScopedLog(context.Background(), logDir, "generate", logger.ParseLevel(loggingConfig.Level), loggingConfig.MaxLogFiles, generateChild)
		},
		LearnWorkspaceRelationships: learn.RunWorkspaceRelationships,
		GenerateWorkspaceRoot:       generate.RunGenerateWorkspaceRoot,
	}))
	rootCmd.AddCommand(workflowcmd.Cmd(cont))
	rootCmd.AddCommand(rulecmd.Cmd(cont))
	rootCmd.AddCommand(learn.Cmd(cont))
	rootCmd.AddCommand(graphcmd.Cmd(cont))
	rootCmd.AddCommand(generate.Cmd(cont))
	rootCmd.AddCommand(logcmd.Cmd())
	rootCmd.AddCommand(patternscmd.Cmd(cont))
	rootCmd.AddCommand(previewcmd.Cmd(cont))
	rootCmd.AddCommand(profilecmd.Cmd(cont))
	rootCmd.AddCommand(hook.Cmd())
	rootCmd.AddCommand(updatecmd.Cmd())
}

func commandNeedsProjectRuntime(args []string) bool {
	if len(args) == 0 {
		return false
	}

	cleaned := leadingNonHelpArgs(args)
	if len(cleaned) == 0 {
		return false
	}
	if containsHelpOrVersionFlag(args) {
		return false
	}

	command := cleaned[0]
	if _, ok := projectRuntimeExcludedCommands[command]; ok {
		return false
	}
	if _, ok := projectRuntimeCommands[command]; ok {
		return true
	}
	if len(cleaned) < 2 {
		return false
	}
	subcommands, ok := projectRuntimeSubcommands[command]
	if !ok {
		return false
	}
	_, ok = subcommands[cleaned[1]]
	return ok
}

var projectRuntimeExcludedCommands = map[string]struct{}{
	"help":       {},
	"init":       {},
	"cli-skills": {},
	"hook":       {},
	"log":        {},
	"update":     {},
}

var projectRuntimeCommands = map[string]struct{}{
	"codegraph": {},
	"add":       {},
	"reset":     {},
	"sync":      {},
	"workflow":  {},
	"rule":      {},
}

var projectRuntimeSubcommands = map[string]map[string]struct{}{
	"generate":  {"skills": {}},
	"clear":     {"runtime": {}},
	"learn":     {"current": {}},
	"patterns":  {"stats": {}, "compact": {}, "add": {}, "update": {}, "delete": {}, "remove": {}, "rm": {}, "show": {}},
	"preview":   {"files": {}},
	"profile":   {"show": {}},
	"workspace": {"add": {}},
}

func leadingNonHelpArgs(args []string) []string {
	cleaned := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		cleaned = append(cleaned, arg)
	}
	return cleaned
}

func containsHelpOrVersionFlag(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-h", "--help", "-v", "--version":
			return true
		}
	}
	return false
}
