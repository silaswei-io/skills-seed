package bootstrap

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	codegraphpkg "github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
)

var unresolvedI18nKeyPattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*(Short|LongDesc|Example|Flag[A-Za-z0-9]*)$`)

func TestCommandHelpCoverage(t *testing.T) {
	for _, locale := range []string{"en-US", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			require.NoError(t, i18n.Init(locale))

			rootCmd := createRootCmd()
			registerCommands(rootCmd, nil)

			walkCommands(t, rootCmd, func(t *testing.T, cmd *cobra.Command) {
				if isBuiltinHelpCommand(cmd) {
					return
				}

				require.NotEmpty(t, strings.TrimSpace(cmd.Use), "command %q must define Use", commandPath(cmd))
				requireHelpText(t, "Short", commandPath(cmd), cmd.Short)
				requireHelpText(t, "Long", commandPath(cmd), cmd.Long)
				requireHelpText(t, "Example", commandPath(cmd), cmd.Example)

				cmd.LocalFlags().VisitAll(func(flag *pflag.Flag) {
					requireHelpText(t, "flag --"+flag.Name, commandPath(cmd), flag.Usage)
				})
			})
		})
	}
}

func TestRootHelpUsesConciseIntro(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)
	rootCmd.SetArgs([]string{"help"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	require.NoError(t, rootCmd.Execute())

	helpText := out.String()
	require.Contains(t, helpText, "Usage:")
	require.Contains(t, helpText, "Available Commands:")
	require.Contains(t, helpText, "init")
	require.Contains(t, helpText, "auth")
	require.Contains(t, helpText, "workspace")
	require.Contains(t, helpText, "sync")
	require.Contains(t, helpText, "codegraph")
	require.Contains(t, helpText, "rule")
	require.Contains(t, helpText, "workflow")
	require.Contains(t, helpText, "status")
	require.Contains(t, helpText, "reset")
	require.Contains(t, helpText, "update")
	require.NotContains(t, helpText, "patterns")
	require.NotContains(t, helpText, "generate")
	require.NotContains(t, helpText, "cli-skills")
	require.NotContains(t, helpText, "preview")
	require.NotContains(t, helpText, "hook")
	require.NotContains(t, helpText, "profile")
	require.Contains(t, helpText, "从代码库学习项目规范，并生成 AI Agent skills。")
	require.Contains(t, helpText, "skills-seed auth")
	require.Contains(t, helpText, "skills-seed init --mode project --locale zh-CN")
	require.NotContains(t, helpText, "此工具可集成配置的 AI Agent")
	require.NotContains(t, helpText, "初始化当前 Git 仓库")
	require.NotContains(t, helpText, "学习当前代码并生成 skills")
}

func TestRootHelpRemovesCompletionAndLocalizesBuiltins(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)
	rootCmd.SetArgs([]string{"--help"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	require.NoError(t, rootCmd.Execute())

	helpText := out.String()
	require.NotContains(t, helpText, "completion")
	require.NotContains(t, helpText, "Generate the autocompletion script")
	require.NotContains(t, helpText, "Help about any command")
	require.Contains(t, helpText, "help")
	require.Contains(t, helpText, "查看命令帮助")

	cmd, _, err := rootCmd.Find([]string{"completion"})
	require.Error(t, err)
	require.Equal(t, rootCmd, cmd)
}

func TestChineseHelpDoesNotExposeEnglishCommandDescriptions(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	tests := []struct {
		name    string
		args    []string
		want    []string
		notWant []string
	}{
		{
			name:    "status",
			args:    []string{"status", "--help"},
			want:    []string{"只读查看当前项目或工作区的状态概览"},
			notWant: []string{"Show read-only status"},
		},
		{
			name:    "sync",
			args:    []string{"sync", "--help"},
			want:    []string{"只预览本轮同步会处理的变更文件"},
			notWant: []string{"Preview files that would be synced"},
		},
		{
			name:    "reset",
			args:    []string{"reset", "--help"},
			want:    []string{"清理 .skills-seed/runtime"},
			notWant: []string{"Clear disposable runtime"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rootCmd := createRootCmd()
			registerCommands(rootCmd, nil)
			rootCmd.SetArgs(tt.args)
			var out bytes.Buffer
			rootCmd.SetOut(&out)
			rootCmd.SetErr(&out)

			require.NoError(t, rootCmd.Execute())

			helpText := out.String()
			for _, want := range tt.want {
				require.Contains(t, helpText, want)
			}
			for _, notWant := range tt.notWant {
				require.NotContains(t, helpText, notWant)
			}
		})
	}
}

func TestSubcommandHelpKeepsDetailedContent(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)
	rootCmd.SetArgs([]string{"sync", "--help"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	require.NoError(t, rootCmd.Execute())

	helpText := out.String()
	require.Contains(t, helpText, "Examples:")
	require.Contains(t, helpText, "--context string")
	require.Contains(t, helpText, "--focus stringArray")
	require.Contains(t, helpText, "--dry-run")
}

func TestRuntimeErrorsDoNotPrintUsage(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)
	rootCmd.SetArgs([]string{"sync"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	require.Error(t, rootCmd.Execute())

	output := out.String()
	require.NotContains(t, output, "Usage:")
	require.NotContains(t, output, "Flags:")
	require.NotContains(t, output, "Error:")
	require.NotContains(t, output, "错误:")
	require.True(t, rootCmd.SilenceErrors)
}

func TestProjectIndependentCommandsDoNotRequireRuntime(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "root help by empty args", args: nil, want: false},
		{name: "root help flag", args: []string{"--help"}, want: false},
		{name: "root version flag", args: []string{"--version"}, want: false},
		{name: "builtin help command", args: []string{"help"}, want: false},
		{name: "help reset", args: []string{"help", "reset"}, want: false},
		{name: "subcommand help", args: []string{"sync", "--help"}, want: false},
		{name: "init", args: []string{"init"}, want: false},
		{name: "auth", args: []string{"auth"}, want: false},
		{name: "auth status", args: []string{"auth", "status"}, want: false},
		{name: "auth set", args: []string{"auth", "set"}, want: false},
		{name: "auth clear", args: []string{"auth", "clear"}, want: false},
		{name: "reset", args: []string{"reset"}, want: false},
		{name: "reset runtime", args: []string{"reset", "--runtime"}, want: false},
		{name: "reset runtime dry-run", args: []string{"reset", "--runtime", "--dry-run"}, want: false},
		{name: "reset help flag", args: []string{"reset", "--help"}, want: false},
		{name: "status", args: []string{"status"}, want: true},
		{name: "update", args: []string{"update"}, want: false},
		{name: "unknown command", args: []string{"unknown"}, want: false},
		{name: "workspace add", args: []string{"workspace", "add", "."}, want: true},
		{name: "sync", args: []string{"sync"}, want: true},
		{name: "codegraph query", args: []string{"codegraph", "query", "Init"}, want: true},
		{name: "rule show", args: []string{"rule", "show"}, want: true},
		{name: "workflow show", args: []string{"workflow", "show"}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, commandNeedsProjectRuntime(tt.args))
		})
	}
}

func TestNoArgCommandsRejectPositionalHelpArgument(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	rootCmd := createRootCmd()
	registerCommands(rootCmd, nil)

	commandPaths := [][]string{
		{"init"},
		{"sync"},
		{"status"},
		{"update"},
	}

	for _, path := range commandPaths {
		t.Run(strings.Join(path, " "), func(t *testing.T) {
			cmd, _, err := rootCmd.Find(path)
			require.NoError(t, err)
			require.NotNil(t, cmd.Args, "command %q must reject positional args before Run/RunE", cmd.CommandPath())
			require.Error(t, cmd.Args(cmd, []string{"help"}))
		})
	}
}

func TestRunHelpDoesNotOpenLockedProjectRuntime(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.RootPath = projectRoot
	require.NoError(t, configRepo.Update(cfg))

	lockedRepo, err := boltdb.NewPatternRepository(filepath.Join(seedPath, "store", "project.db"))
	require.NoError(t, err)
	defer lockedRepo.Close()

	origDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	defer func() {
		require.NoError(t, os.Chdir(origDir))
	}()

	origArgs := os.Args
	os.Args = []string{"skills-seed", "help"}
	defer func() {
		os.Args = origArgs
	}()

	require.NoError(t, Run())
}

func TestInitContainerAndLoggerDoesNotOpenPatternDBEagerly(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.RootPath = projectRoot
	require.NoError(t, configRepo.Update(cfg))

	lockedRepo, err := boltdb.NewPatternRepository(filepath.Join(seedPath, "store", "project.db"))
	require.NoError(t, err)

	cont, err := initContainerAndLogger(seedPath)

	require.NoError(t, err)
	require.NotNil(t, cont)
	require.NotNil(t, cont.PatternRepo)
	require.NoError(t, lockedRepo.Close())
	_, err = cont.PatternRepo.Count(context.Background())
	require.NoError(t, err)
	require.NoError(t, cont.PatternRepo.Close())
}

func TestInitLoggerWritesFilesOnlyWhenEnabled(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"skills-seed", "sync"}
	defer func() { os.Args = oldArgs }()
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cont := &container.Container{ConfigRepo: configRepo}
	logDir := filepath.Join(seedPath, "runtime", "logs")

	require.NoError(t, initLogger(seedPath, cont))
	require.Empty(t, logger.CurrentLogPath())
	require.NoDirExists(t, logDir)

	cfg := configRepo.Get()
	cfg.Logging.Enabled = true
	require.NoError(t, configRepo.Update(cfg))
	require.NoError(t, initLogger(seedPath, cont))
	require.FileExists(t, logger.CurrentLogPath())
	require.NoError(t, logger.Close())
	require.Empty(t, logger.CurrentLogPath())
}

func TestRunResetRuntimeDryRunDoesNotCreateLogWhenLoggingEnabled(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0o755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.RootPath = projectRoot
	cfg.Logging.Enabled = true
	require.NoError(t, configRepo.Update(cfg))

	t.Chdir(projectRoot)
	origArgs := os.Args
	os.Args = []string{"skills-seed", "reset", "--runtime", "--dry-run"}
	defer func() { os.Args = origArgs }()

	require.NoError(t, Run())
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
}

func TestRunSyncDryRunDoesNotCreateLogWhenLoggingEnabled(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = "project"
	cfg.Project.RootPath = projectRoot
	cfg.Logging.Enabled = true
	require.NoError(t, configRepo.Update(cfg))

	t.Chdir(projectRoot)
	origArgs := os.Args
	os.Args = []string{"skills-seed", "sync", "--dry-run"}
	defer func() { os.Args = origArgs }()

	require.NoError(t, Run())
	require.Empty(t, logger.CurrentLogPath())
	require.NoDirExists(t, filepath.Join(seedPath, "runtime", "logs"))
}

func TestRunResetWorksWithCorruptedConfig(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0o755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "runtime"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("agent:\n  engine: invalid-engine\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "runtime", "stale.log"), []byte("stale"), 0o644))

	t.Chdir(projectRoot)
	origArgs := os.Args
	os.Args = []string{"skills-seed", "reset", "--runtime"}
	defer func() { os.Args = origArgs }()

	require.NoError(t, Run())
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
}

func requireHelpText(t *testing.T, fieldName, commandName, value string) {
	t.Helper()

	text := strings.TrimSpace(value)
	require.NotEmpty(t, text, "command %q must define %s help", commandName, fieldName)
	require.False(t, unresolvedI18nKeyPattern.MatchString(text), "command %q has unresolved %s i18n key", commandName, fieldName)
}

func walkCommands(t *testing.T, cmd *cobra.Command, visit func(*testing.T, *cobra.Command)) {
	t.Helper()

	visit(t, cmd)
	for _, child := range cmd.Commands() {
		walkCommands(t, child, visit)
	}
}

func commandPath(cmd *cobra.Command) string {
	if cmd.CommandPath() != "" {
		return cmd.CommandPath()
	}
	return cmd.Use
}

func isBuiltinHelpCommand(cmd *cobra.Command) bool {
	return cmd.Name() == "help"
}

func TestInspectCLIArgsHandlesFlagValuesAndDoubleDashTerminator(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		wantRuntime   bool
		wantHelpOrVer bool
		wantCmdName   string
		wantWritesLog bool
	}{
		{
			name:          "rule content equals -v is not version flag",
			args:          []string{"rule", "--name", "ver-rule", "--content", "-v"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "rule",
			wantWritesLog: true,
		},
		{
			name:          "sync context equals -h is not help flag",
			args:          []string{"sync", "--context", "-h"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "sync",
			wantWritesLog: true,
		},
		{
			name:          "workflow file equals --help is not help flag",
			args:          []string{"workflow", "--name", "wf", "--file", "--help"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "workflow",
			wantWritesLog: true,
		},
		{
			name:          "codegraph query after -- terminator treats -v and -h as literals",
			args:          []string{"codegraph", "query", "--", "-v"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "codegraph",
			wantWritesLog: false,
		},
		{
			name:          "sync context equals --dry-run does not trigger dry-run skip",
			args:          []string{"sync", "--context", "--dry-run"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "sync",
			wantWritesLog: true,
		},
		{
			name:          "workspace remove requires runtime",
			args:          []string{"workspace", "remove", "backend"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "workspace",
			wantWritesLog: true,
		},
		{
			name:          "status requires runtime but never writes file logs",
			args:          []string{"status"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "status",
			wantWritesLog: false,
		},
		{
			name:          "leading unknown flag before subcommand still resolves command name",
			args:          []string{"--unknown", "sync"},
			wantRuntime:   true,
			wantHelpOrVer: false,
			wantCmdName:   "sync",
			wantWritesLog: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.wantHelpOrVer, containsHelpOrVersionFlag(tt.args))
			require.Equal(t, tt.wantRuntime, commandNeedsProjectRuntime(tt.args))
			require.Equal(t, tt.wantCmdName, getCommandNameFromArgs(tt.args))
			require.Equal(t, tt.wantWritesLog, commandWritesRuntimeLogs(tt.args))
		})
	}
}

func TestRunStatusDoesNotCreateLogWhenLoggingEnabled(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, ".git"), 0o755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "status-ro"
	cfg.Project.Mode = "project"
	cfg.Project.RootPath = projectRoot
	cfg.Logging.Enabled = true
	require.NoError(t, configRepo.Update(cfg))

	t.Chdir(projectRoot)
	origArgs := os.Args
	os.Args = []string{"skills-seed", "status"}
	defer func() { os.Args = origArgs }()

	require.NoError(t, Run())
	require.Empty(t, logger.CurrentLogPath())
	require.NoDirExists(t, filepath.Join(seedPath, "runtime", "logs"))
}

func TestGetLocaleForArgsReadsMainWorktreeLocaleReadOnlyForCodeGraph(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-locale")
	require.NoError(t, os.MkdirAll(mainRepo, 0o755))
	runGit := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v failed: %s", args, string(out))
	}
	runGit(mainRepo, "init", "-b", "main")
	runGit(mainRepo, "config", "user.name", "Test")
	runGit(mainRepo, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(mainRepo, ".gitignore"), []byte("/.skills-seed/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(mainRepo, "main.go"), []byte("package main\n"), 0o644))
	runGit(mainRepo, "add", ".")
	runGit(mainRepo, "commit", "-m", "init")

	mainCfgRepo, err := config.NewRepository(filepath.Join(mainRepo, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := mainCfgRepo.Get()
	cfg.Project.Locale = "en-US"
	require.NoError(t, mainCfgRepo.Update(cfg))

	wtDir := filepath.Join(base, "wt-locale")
	runGit(mainRepo, "worktree", "add", "-b", "feat/locale", wtDir)
	t.Chdir(wtDir)

	require.Equal(t, "en-US", getLocaleForArgs("", false, []string{"codegraph", "query", "Foo"}))
	require.Equal(t, config.DefaultToolLocale, getLocaleForArgs("", false, []string{"status"}))
}

func TestBootstrapReadOnlyModeCodeGraphSkipsLogSnapshotAndDefaultConfig(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".git"), 0o755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	snapshotsDir := filepath.Join(seedPath, "cache", "snapshots")
	require.NoError(t, os.MkdirAll(snapshotsDir, 0o755))
	snapshotFile := filepath.Join(snapshotsDir, "old.json")
	require.NoError(t, os.WriteFile(snapshotFile, []byte(`{}`), 0o644))

	// 1. 空 .skills-seed 目录执行 codegraph 只读模式：不得自动落盘 config.yaml、不得删 snapshots、不得写日志。
	cont, err := initContainerWithArgs(seedPath, []string{"codegraph", "query", "Foo"})
	require.NoError(t, err)
	defer cont.Close()
	require.False(t, cont.ConfigRepo.HasConfigFile())
	require.NoFileExists(t, filepath.Join(seedPath, "config.yaml"))
	require.FileExists(t, snapshotFile)
	require.NoDirExists(t, filepath.Join(seedPath, "runtime", "logs"))

	// 2. 已初始化且开启 logging.enabled=true 时，codegraph 仍为只读运行模式，绝不写 runtime/logs/。
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Logging.Enabled = true
	require.NoError(t, cfgRepo.Update(cfg))

	cont2, err := initContainerWithArgs(seedPath, []string{"codegraph", "query", "Foo"})
	require.NoError(t, err)
	defer cont2.Close()
	require.Empty(t, logger.CurrentLogPath())
	require.FileExists(t, snapshotFile)
	require.NoDirExists(t, filepath.Join(seedPath, "runtime", "logs"))
}

func TestBootstrapNestedWorktreeEntersReadOnlyFallbackWithoutMutatingMain(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-repo")
	require.NoError(t, os.MkdirAll(mainRepo, 0o755))
	runGit := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v failed: %s", args, string(out))
	}
	runGit(mainRepo, "init", "-b", "main")
	runGit(mainRepo, "config", "user.name", "Test")
	runGit(mainRepo, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(mainRepo, ".gitignore"), []byte("/.skills-seed/\n/.codegraph/\n/.worktrees/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(mainRepo, "service.go"), []byte("package svc\nfunc NestedTarget() {}\n"), 0o644))
	runGit(mainRepo, "add", ".")
	runGit(mainRepo, "commit", "-m", "init")

	mainSeed := filepath.Join(mainRepo, ".skills-seed")
	mainCfgRepo, err := config.NewRepository(mainSeed, "zh-CN")
	require.NoError(t, err)
	cfg := mainCfgRepo.Get()
	cfg.Project.Name = "main-repo"
	cfg.Project.Locale = "en-US"
	cfg.CodeGraph.Runtime = "embedded"
	cfg.Logging.Enabled = true
	require.NoError(t, mainCfgRepo.Update(cfg))

	// 构建主仓 CodeGraph 索引后删除 navigation.json 与 skills-seed.lock，验证嵌套 worktree 绝不向主仓写任何文件。
	if _, scanErr := codegraphpkg.Scan(context.Background(), mainRepo, []string{"service.go"}, "embedded"); scanErr != nil {
		t.Skipf("embedded codegraph runtime unavailable: %v", scanErr)
	}
	_ = os.Remove(filepath.Join(mainRepo, codegraphpkg.IndexDir, "navigation.json"))
	_ = os.Remove(filepath.Join(mainRepo, codegraphpkg.IndexDir, "skills-seed.lock"))

	// P0-1: 在主仓目录下创建嵌套 worktree (.worktrees/feat-1)。
	nestedWT := filepath.Join(mainRepo, ".worktrees", "feat-1")
	runGit(mainRepo, "worktree", "add", "-b", "feat/nested-p0", nestedWT)
	t.Chdir(nestedWT)

	origArgs := os.Args
	os.Args = []string{"skills-seed", "codegraph", "query", "NestedTarget"}
	defer func() { os.Args = origArgs }()

	require.NoError(t, Run())

	// 验证主仓零写入（navigation.json / skills-seed.lock / runtime/logs 均未被创建），且嵌套 worktree 零建目录。
	require.NoFileExists(t, filepath.Join(mainRepo, codegraphpkg.IndexDir, "navigation.json"))
	require.NoFileExists(t, filepath.Join(mainRepo, codegraphpkg.IndexDir, "skills-seed.lock"))
	require.NoDirExists(t, filepath.Join(mainSeed, "runtime", "logs"))
	require.NoDirExists(t, filepath.Join(nestedWT, ".skills-seed"))
	require.NoDirExists(t, filepath.Join(nestedWT, codegraphpkg.IndexDir))
}
