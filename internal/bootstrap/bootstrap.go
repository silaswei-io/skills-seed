package bootstrap

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/silaswei-io/skills-seed/embedfs"
	codegraphpkg "github.com/silaswei-io/skills-seed/internal/codegraph"
	authcmd "github.com/silaswei-io/skills-seed/internal/command/auth"
	graphcmd "github.com/silaswei-io/skills-seed/internal/command/codegraph"
	initcmd "github.com/silaswei-io/skills-seed/internal/command/init"
	rulecmd "github.com/silaswei-io/skills-seed/internal/command/rule"
	statuscmd "github.com/silaswei-io/skills-seed/internal/command/status"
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
	"github.com/silaswei-io/skills-seed/internal/service/learncurrent"
	"github.com/silaswei-io/skills-seed/internal/service/syncflow"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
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
	args := os.Args[1:]

	if err := initI18nForArgs(seedPath, hasSeedDir, args); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Get("BootstrapI18nInitWarn"), err)
	}

	ui.SetNoColor(inspectCLIArgs(args).noColor)
	if !commandNeedsProjectRuntime(args) {
		rootCmd := createRootCmd()
		registerCommands(rootCmd, nil)
		return rootCmd.ExecuteContext(ctx)
	}

	var cont *container.Container
	if hasSeedDir {
		cont, err = initContainerWithArgs(seedPath, args)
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

func initI18nForArgs(seedPath string, hasSeedDir bool, args []string) error {
	locale := getLocaleForArgs(seedPath, hasSeedDir, args)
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

func getLocaleForArgs(seedPath string, hasSeedDir bool, args []string) string {
	if hasSeedDir {
		return getLocale(seedPath, true)
	}
	if getCommandNameFromArgs(args) != "codegraph" {
		return config.DefaultToolLocale
	}
	cwd, err := os.Getwd()
	if err != nil {
		return config.DefaultToolLocale
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	link, err := codegraphpkg.ResolveWorktreeLink(ctx, cwd)
	if err != nil || link == nil {
		return config.DefaultToolLocale
	}
	// 从主仓对应子目录逐级向上至主工作树顶层查找最近的项目配置，确保子项目与 submodule 回退提示语种一致。
	_, configData, found, err := projectpath.FindReadOnlySeedConfigUpTo(link.MainRoot, link.MainTop)
	if err != nil || !found || configData == nil || configData.Project.Locale == "" {
		return config.DefaultToolLocale
	}
	return configData.Project.Locale
}

func initContainerAndLogger(seedPath string) (*container.Container, error) {
	return initContainerWithArgs(seedPath, os.Args[1:])
}

func initContainerWithArgs(seedPath string, args []string) (*container.Container, error) {
	mode := resolveCommandRuntimeMode(args)
	cont, err := container.NewContainerWithOptions(context.Background(), seedPath, container.Options{
		ReadOnly: mode == runtimeModeReadOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("InitCreateContainerFailed"), err)
	}

	// 仅读写运行模式初始化文件日志；只读模式（status / codegraph / --dry-run）严禁在 runtime/logs/ 产生任何写副作用。
	if mode != runtimeModeReadWrite {
		_ = logger.Close()
		return cont, nil
	}

	if err := initLoggerWithCommand(seedPath, cont, getCommandNameFromArgs(args)); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Get("BootstrapLoggerInitWarn"), err)
	}

	return cont, nil
}

func initLogger(seedPath string, cont *container.Container) error {
	return initLoggerWithCommand(seedPath, cont, getCommandName())
}

func initLoggerWithCommand(seedPath string, cont *container.Container, commandName string) error {
	loggingConfig := cont.GetLoggingConfig()
	if !loggingConfig.Enabled {
		return logger.Close()
	}
	logDir, err := projectpath.ResolveLogsDir(seedPath, loggingConfig.LogsPath)
	if err != nil {
		return err
	}
	logLevel := logger.ParseLevel(loggingConfig.Level)

	if err := logger.InitWithRetention(logDir, commandName, logLevel, loggingConfig.MaxLogFiles); err != nil {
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
	return getCommandNameFromArgs(os.Args[1:])
}

func getCommandNameFromArgs(args []string) string {
	info := inspectCLIArgs(args)
	if len(info.commandPath) > 0 {
		return info.commandPath[0]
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
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			if noColor, err := cmd.Flags().GetBool("no-color"); err == nil {
				ui.SetNoColor(noColor)
			}
		},
	}
	configureCobraDefaults(cmd)
	cmd.SetVersionTemplate("{{.Name}} version {{.Version}}\nprompt-templates-sha256: " + promptTemplatesHash + "\nskills-templates-sha256: " + skillsTemplatesHash + "\n")
	return cmd
}

func configureCobraDefaults(rootCmd *cobra.Command) {
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.PersistentFlags().BoolP("help", "h", false, i18n.Get("CobraFlagHelp"))
	rootCmd.PersistentFlags().Bool("no-color", false, i18n.Get("CobraFlagNoColor"))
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
	rootCmd.AddCommand(authcmd.Cmd())
	rootCmd.AddCommand(workspacecmd.Cmd(cont, workspacecmd.Dependencies{
		EnsureChildInitialized: initcmd.EnsureWorkspaceChildInitializedAt,
	}))
	rootCmd.AddCommand(synccmd.Cmd(cont, synccmd.Dependencies{
		LearnCurrent: func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts synccmd.LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			return learncurrent.RunWithStateScopeOptions(ctx, cont, req.StateScope, req.UserContext, learncurrent.CurrentRunOptions{
				FocusPaths:       req.FocusPaths,
				Force:            req.Force,
				Quiet:            opts.Quiet,
				SemanticMode:     req.SemanticMode,
				ExplicitSemantic: req.ExplicitSemantic,
				OnStepStart:      opts.OnStepStart,
				OnStepUpdate:     opts.OnStepUpdate,
				OnStepComplete:   opts.OnStepComplete,
			})
		},
		Generate:                    synccmd.RunGenerate,
		GenerateWithContext:         synccmd.RunGenerateWithContext,
		GenerateChild:               synccmd.RunGenerateChild,
		LearnWorkspaceRelationships: learncurrent.RunWorkspaceRelationships,
		GenerateWorkspaceRoot:       synccmd.RunGenerateWorkspaceRoot,
	}))
	rootCmd.AddCommand(graphcmd.Cmd(cont))
	rootCmd.AddCommand(rulecmd.Cmd(cont))
	rootCmd.AddCommand(workflowcmd.Cmd(cont))
	rootCmd.AddCommand(statuscmd.Cmd(cont))
	rootCmd.AddCommand(initcmd.ResetCmd())
	rootCmd.AddCommand(updatecmd.Cmd())
}

// runtimeMode 描述 CLI 命令对项目容器与磁盘副作用的运行契约。
type runtimeMode int

const (
	// runtimeModeNone 表示不加载项目容器（如 help/version/init/auth/reset/update）。
	runtimeModeNone runtimeMode = iota
	// runtimeModeReadOnly 表示只读加载项目容器：跳过文件日志、跳过删旧缓存快照、跳过默认配置落盘。
	runtimeModeReadOnly
	// runtimeModeReadWrite 表示完整读写模式项目容器。
	runtimeModeReadWrite
)

// resolveCommandRuntimeMode 统一判定当前 CLI 命令的运行模式（无容器 / 只读容器 / 读写容器）。
func resolveCommandRuntimeMode(args []string) runtimeMode {
	if len(args) == 0 {
		return runtimeModeNone
	}
	info := inspectCLIArgs(args)
	if info.helpOrVersion || len(info.commandPath) == 0 {
		return runtimeModeNone
	}

	command := info.commandPath[0]
	if _, excluded := projectRuntimeExcludedCommands[command]; excluded {
		return runtimeModeNone
	}
	if mode, ok := projectRuntimeCommandModes[command]; ok {
		if info.dryRun && mode == runtimeModeReadWrite {
			return runtimeModeReadOnly
		}
		return mode
	}
	if len(info.commandPath) < 2 {
		return runtimeModeNone
	}
	subcommands, ok := projectRuntimeSubcommandModes[command]
	if !ok {
		return runtimeModeNone
	}
	mode, ok := subcommands[info.commandPath[1]]
	if !ok {
		return runtimeModeNone
	}
	if info.dryRun && mode == runtimeModeReadWrite {
		return runtimeModeReadOnly
	}
	return mode
}

func commandNeedsProjectRuntime(args []string) bool {
	return resolveCommandRuntimeMode(args) != runtimeModeNone
}

func commandWritesRuntimeLogs(args []string) bool {
	return resolveCommandRuntimeMode(args) == runtimeModeReadWrite
}

var projectRuntimeExcludedCommands = map[string]struct{}{
	"auth":   {},
	"help":   {},
	"init":   {},
	"reset":  {},
	"update": {},
}

// projectRuntimeCommandModes 集中声明每个需要项目容器的一级命令的默认运行模式。
var projectRuntimeCommandModes = map[string]runtimeMode{
	"codegraph": runtimeModeReadOnly,
	"rule":      runtimeModeReadWrite,
	"status":    runtimeModeReadOnly,
	"sync":      runtimeModeReadWrite,
	"workflow":  runtimeModeReadWrite,
}

// projectRuntimeSubcommandModes 集中声明需要项目容器的二级子命令运行模式。
var projectRuntimeSubcommandModes = map[string]map[string]runtimeMode{
	"workspace": {
		"add":    runtimeModeReadWrite,
		"remove": runtimeModeReadWrite,
	},
}

type cliArgInspection struct {
	commandPath   []string
	helpOrVersion bool
	dryRun        bool
	noColor       bool
}

func inspectCLIArgs(args []string) cliArgInspection {
	var result cliArgInspection
	if len(args) == 0 {
		return result
	}

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)
	currentCmd := rootCmd
	acceptSubcommands := true

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}

		if strings.HasPrefix(arg, "--") {
			raw := strings.TrimPrefix(arg, "--")
			name := raw
			inlineVal := ""
			hasInlineVal := false
			if eq := strings.IndexByte(raw, '='); eq >= 0 {
				name = raw[:eq]
				inlineVal = raw[eq+1:]
				hasInlineVal = true
			}

			switch name {
			case "help":
				if !hasInlineVal || isTruthyBoolFlagValue(inlineVal) {
					result.helpOrVersion = true
				}
			case "version":
				if currentCmd == rootCmd && (!hasInlineVal || isTruthyBoolFlagValue(inlineVal)) {
					result.helpOrVersion = true
				}
			case "dry-run":
				if !hasInlineVal || isTruthyBoolFlagValue(inlineVal) {
					result.dryRun = true
				}
			case "no-color":
				if !hasInlineVal || isTruthyBoolFlagValue(inlineVal) {
					result.noColor = true
				}
			}

			flag := lookupCommandFlag(currentCmd, name)
			if !hasInlineVal && flag != nil && flag.NoOptDefVal == "" && i+1 < len(args) {
				i++
			}
			continue
		}

		if strings.HasPrefix(arg, "-") && arg != "-" {
			shorts := strings.TrimPrefix(arg, "-")
			for pos := 0; pos < len(shorts); pos++ {
				ch := shorts[pos]
				if ch == '=' {
					break
				}
				if ch == 'h' {
					result.helpOrVersion = true
				} else if ch == 'v' && currentCmd == rootCmd {
					result.helpOrVersion = true
				}
				flag := lookupShorthandFlag(currentCmd, string(ch))
				if flag != nil && flag.NoOptDefVal == "" {
					if pos+1 >= len(shorts) && i+1 < len(args) {
						i++
					}
					break
				}
			}
			continue
		}

		if acceptSubcommands {
			if sub := findDirectSubcommand(currentCmd, arg); sub != nil {
				currentCmd = sub
				result.commandPath = append(result.commandPath, sub.Name())
				continue
			}
			acceptSubcommands = false
		}
	}

	return result
}

func isTruthyBoolFlagValue(val string) bool {
	normalized := strings.ToLower(strings.TrimSpace(val))
	return normalized != "false" && normalized != "0"
}

func lookupCommandFlag(cmd *cobra.Command, name string) *pflag.Flag {
	if cmd == nil || name == "" {
		return nil
	}
	if f := cmd.Flags().Lookup(name); f != nil {
		return f
	}
	if f := cmd.PersistentFlags().Lookup(name); f != nil {
		return f
	}
	return cmd.InheritedFlags().Lookup(name)
}

func lookupShorthandFlag(cmd *cobra.Command, shorthand string) *pflag.Flag {
	if cmd == nil || shorthand == "" {
		return nil
	}
	if f := cmd.Flags().ShorthandLookup(shorthand); f != nil {
		return f
	}
	if f := cmd.PersistentFlags().ShorthandLookup(shorthand); f != nil {
		return f
	}
	return cmd.InheritedFlags().ShorthandLookup(shorthand)
}

func findDirectSubcommand(parent *cobra.Command, token string) *cobra.Command {
	if parent == nil || token == "" {
		return nil
	}
	for _, sub := range parent.Commands() {
		if sub.Name() == token || sub.HasAlias(token) {
			return sub
		}
	}
	return nil
}

func containsHelpOrVersionFlag(args []string) bool {
	return inspectCLIArgs(args).helpOrVersion
}
