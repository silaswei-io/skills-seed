package codegraph

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestCodeGraphSubcommandsHaveDistinctBilingualHelpAndArgValidation(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			require.NoError(t, i18n.Init(locale))
			cmd := Cmd(nil)
			require.Equal(t, "codegraph", cmd.Use)
			require.NotNil(t, cmd.PersistentFlags().Lookup("project"))

			shorts := make(map[string]string)
			expectedArgs := map[string]int{
				"query":   1,
				"node":    1,
				"callers": 1,
				"callees": 1,
				"impact":  1,
				"trace":   2,
			}

			for _, sub := range cmd.Commands() {
				name := sub.Name()
				count, ok := expectedArgs[name]
				if !ok {
					continue
				}
				delete(expectedArgs, name)
				require.NotEmpty(t, sub.Short)
				require.NotEmpty(t, sub.Long)
				require.NotEmpty(t, sub.Example)
				require.NotEqual(t, cmd.Short, sub.Short, "subcommand %s should have its own Short help", name)
				for prevName, prevShort := range shorts {
					require.NotEqual(t, prevShort, sub.Short, "subcommands %s and %s must have distinct Short descriptions", prevName, name)
				}
				shorts[name] = sub.Short

				require.Error(t, sub.Args(sub, nil))
				validArgs := make([]string, count)
				for i := range validArgs {
					validArgs[i] = "sym"
				}
				require.NoError(t, sub.Args(sub, validArgs))
				require.Error(t, sub.Args(sub, append(validArgs, "extra")))
			}
			require.Empty(t, expectedArgs, "all 6 subcommands must be registered")
		})
	}
}

func TestCodeGraphUninitializedAndInvalidProjectFlag(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	uninitCmd := Cmd(nil)
	uninitCmd.SetArgs([]string{"query", "Run"})
	err := uninitCmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), i18n.Get("ErrNotInitialized"))

	// 单项目模式下传 --project 应明确报错。
	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "single-app"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{SeedPath: seedPath, Config: cfgRepo.Get(), ConfigRepo: cfgRepo}
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"query", "Run", "--project", "api"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), i18n.Get("CodeGraphProjectRequiresWorkspace"))
	require.NoDirExists(t, filepath.Join(root, ".codegraph"))
}

func TestCodeGraphWorkspaceRequiresProjectAndNeverCreatesRootDB(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	wsRoot := t.TempDir()
	seedPath := filepath.Join(wsRoot, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	// 1. 空工作区未配置子项目。
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo-ws"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = wsRoot
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{SeedPath: seedPath, Config: cfgRepo.Get(), ConfigRepo: cfgRepo}
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"query", "Login"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), i18n.Get("WorkspaceProjectsMissing"))
	require.NoDirExists(t, filepath.Join(wsRoot, ".codegraph"))

	// 2. 配置多个子项目但未传 --project：应提示可选子项目且不在根目录建 .codegraph。
	cfg = cfgRepo.Get()
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Type: "backend", Language: "go"},
		{ID: "web", Path: "apps/web", Type: "frontend", Language: "typescript"},
	}
	require.NoError(t, cfgRepo.Update(cfg))
	cont.Config = cfgRepo.Get()

	cmd = Cmd(cont)
	cmd.SetArgs([]string{"query", "Login"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), "--project")
	require.Contains(t, err.Error(), "api, web")
	require.NoDirExists(t, filepath.Join(wsRoot, ".codegraph"))

	// 3. 传入不存在的子项目 ID：提示未找到与可选列表。
	cmd = Cmd(cont)
	cmd.SetArgs([]string{"--project", "unknown-svc", "query", "Login"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown-svc")
	require.Contains(t, err.Error(), "api, web")
	require.NoDirExists(t, filepath.Join(wsRoot, ".codegraph"))
}

func TestCodeGraphQueriesProjectAndWorkspaceChildEndToEnd(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	wsRoot := t.TempDir()
	apiRoot := filepath.Join(wsRoot, "services", "api")
	require.NoError(t, os.MkdirAll(apiRoot, 0o755))
	source := `package api

func ValidateCredentials(user string) bool {
	return user != ""
}

func HandleLogin(user string) bool {
	return ValidateCredentials(user)
}
`
	require.NoError(t, os.WriteFile(filepath.Join(apiRoot, "auth.go"), []byte(source), 0o644))

	childCfgRepo, err := config.NewRepository(filepath.Join(apiRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	childCfg := childCfgRepo.Get()
	childCfg.Project.Name = "api"
	childCfg.Project.Mode = domain.ModeProject
	childCfg.Project.RootPath = apiRoot
	childCfg.Project.Language = "go"
	require.NoError(t, childCfgRepo.Update(childCfg))

	wsSeedPath := filepath.Join(wsRoot, ".skills-seed")
	wsCfgRepo, err := config.NewRepository(wsSeedPath, "en-US")
	require.NoError(t, err)
	wsCfg := wsCfgRepo.Get()
	wsCfg.Project.Name = "demo-ws"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Type: "backend", Language: "go"},
	}
	require.NoError(t, wsCfgRepo.Update(wsCfg))

	wsCont, err := container.NewContainer(context.Background(), wsSeedPath)
	require.NoError(t, err)
	defer wsCont.Close()

	// 在工作区通过 --project api 查询子项目符号，确认只在子项目下生成 .codegraph。
	var out bytes.Buffer
	cmd := Cmd(wsCont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--project", "api", "query", "HandleLogin"})
	require.NoError(t, cmd.Execute())
	require.NoDirExists(t, filepath.Join(wsRoot, ".codegraph"))
	require.DirExists(t, filepath.Join(apiRoot, ".codegraph"))

	var queryPayload any
	require.NoError(t, json.Unmarshal(out.Bytes(), &queryPayload))
	require.Contains(t, out.String(), "HandleLogin")

	// 单项目容器下覆盖 node / callers / callees / impact / trace 其余 5 个子命令执行链路。
	childCont, err := container.NewContainer(context.Background(), filepath.Join(apiRoot, ".skills-seed"))
	require.NoError(t, err)
	defer childCont.Close()

	for _, argv := range [][]string{
		{"node", "HandleLogin"},
		{"callers", "ValidateCredentials"},
		{"callees", "HandleLogin"},
		{"impact", "ValidateCredentials"},
		{"trace", "HandleLogin", "ValidateCredentials"},
	} {
		out.Reset()
		subCmd := Cmd(childCont)
		subCmd.SetOut(&out)
		subCmd.SetArgs(argv)
		require.NoError(t, subCmd.Execute(), "subcommand %v should succeed", argv)
		require.NotContains(t, out.String(), "\033[", "codegraph stdout must never contain ANSI escapes")
		var decoded any
		require.NoError(t, json.Unmarshal(out.Bytes(), &decoded), "subcommand %v output must be valid JSON", argv)
	}
}
