package codegraph

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	graph "github.com/silaswei-io/skills-seed/internal/codegraph"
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
	t.Chdir(t.TempDir())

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

func runGitForCmdTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v in %s failed: %s", args, dir, string(out))
}

func initGitRepoForCmdTest(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	runGitForCmdTest(t, dir, "init", "-b", "main")
	runGitForCmdTest(t, dir, "config", "user.name", "Test User")
	runGitForCmdTest(t, dir, "config", "user.email", "test@example.com")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}
	runGitForCmdTest(t, dir, "add", ".")
	runGitForCmdTest(t, dir, "commit", "-m", "init")
}

func TestCodeGraphWorktreeFallbackAllSubcommandsStdoutJSONAndStderrI18n(t *testing.T) {
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-repo")
	source := `package auth

func ValidateCredentials(user string) bool {
	return user != ""
}

func HandleLogin(user string) bool {
	return ValidateCredentials(user)
}
`
	initGitRepoForCmdTest(t, mainRepo, map[string]string{
		".gitignore": "/.skills-seed/\n/.codegraph/\n",
		"auth.go":    source,
	})

	mainCfgRepo, err := config.NewRepository(filepath.Join(mainRepo, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	mainCfg := mainCfgRepo.Get()
	mainCfg.Project.Name = "auth-svc"
	mainCfg.Project.Mode = domain.ModeProject
	mainCfg.Project.RootPath = mainRepo
	mainCfg.Project.Language = "go"
	mainCfg.CodeGraph.Runtime = "embedded"
	require.NoError(t, mainCfgRepo.Update(mainCfg))

	// 在主仓构建 CodeGraph 索引。
	_, err = graph.Scan(context.Background(), mainRepo, []string{"auth.go"}, "embedded")
	require.NoError(t, err)
	mainDBPath := filepath.Join(mainRepo, graph.IndexDir, graph.DatabaseFileName)
	beforeDB, err := os.ReadFile(mainDBPath)
	require.NoError(t, err)
	beforeHash := sha256.Sum256(beforeDB)

	// 创建隔离普通 Git worktree（.skills-seed 与 .codegraph 均不存在）。
	wtDir := filepath.Join(base, "wt-isolated")
	runGitForCmdTest(t, mainRepo, "worktree", "add", "-b", "feat/wt-query", wtDir)
	require.NoDirExists(t, filepath.Join(wtDir, ".skills-seed"))
	require.NoDirExists(t, filepath.Join(wtDir, graph.IndexDir))

	// 1. 无本地 .skills-seed 时仍可自动只读回退主仓索引，覆盖全部 6 个子命令并严格断言 stdout 纯 JSON + stderr 提示。
	t.Chdir(wtDir)
	for _, locale := range []string{"zh-CN", "en-US"} {
		require.NoError(t, i18n.Init(locale))
		for _, argv := range [][]string{
			{"query", "HandleLogin"},
			{"node", "HandleLogin"},
			{"callers", "ValidateCredentials"},
			{"callees", "HandleLogin"},
			{"impact", "ValidateCredentials"},
			{"trace", "HandleLogin", "ValidateCredentials"},
		} {
			var out, errBuf bytes.Buffer
			cmd := Cmd(nil)
			cmd.SetOut(&out)
			cmd.SetErr(&errBuf)
			cmd.SetArgs(argv)
			require.NoError(t, cmd.Execute(), "locale=%s argv=%v", locale, argv)

			// stdout 必须为严格合法的纯 JSON，零 ANSI 且无回退提示污染。
			require.NotContains(t, out.String(), "\033[")
			require.NotContains(t, out.String(), "[codegraph]")
			var decoded any
			require.NoError(t, json.Unmarshal(out.Bytes(), &decoded), "stdout must be valid JSON")
			if argv[0] == "query" {
				require.Contains(t, out.String(), "HandleLogin")
			}

			// stderr 包含清晰的回退提示及主仓路径，干净 worktree 不误报过期。
			require.Contains(t, errBuf.String(), "[codegraph]")
			require.Contains(t, errBuf.String(), "main-repo")
			if locale == "zh-CN" {
				require.Contains(t, errBuf.String(), "已只读回退至主仓索引")
				require.NotContains(t, errBuf.String(), "结果可能过期")
			} else {
				require.Contains(t, errBuf.String(), "fell back read-only to main repository index")
				require.NotContains(t, errBuf.String(), "results may be stale")
			}
		}
	}

	// 2. 产生 HEAD 分叉 + 未提交脏文件后，stderr 必须附带过期提醒与本地刷新命令 skills-seed sync。
	require.NoError(t, os.WriteFile(filepath.Join(wtDir, "branch_only.go"), []byte("package auth\nfunc BranchOnly() {}\n"), 0o644))
	runGitForCmdTest(t, wtDir, "add", "branch_only.go")
	runGitForCmdTest(t, wtDir, "commit", "-m", "branch commit")
	require.NoError(t, os.WriteFile(filepath.Join(wtDir, "dirty.go"), []byte("package auth\nfunc Dirty() {}\n"), 0o644))

	for _, locale := range []string{"zh-CN", "en-US"} {
		require.NoError(t, i18n.Init(locale))
		var out, errBuf bytes.Buffer
		cmd := Cmd(nil)
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"query", "HandleLogin"})
		require.NoError(t, cmd.Execute())

		var decoded any
		require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
		require.NotContains(t, out.String(), "[codegraph]")
		require.Contains(t, errBuf.String(), "skills-seed sync")
		if locale == "zh-CN" {
			require.Contains(t, errBuf.String(), "HEAD 已分叉")
			require.Contains(t, errBuf.String(), "1 处未提交变更")
		} else {
			require.Contains(t, errBuf.String(), "HEAD diverged")
			require.Contains(t, errBuf.String(), "1 uncommitted change")
		}
	}

	// 验证整个回退过程既未在 worktree 建库，也未修改主仓 DB。
	require.NoDirExists(t, filepath.Join(wtDir, graph.IndexDir))
	afterDB, err := os.ReadFile(mainDBPath)
	require.NoError(t, err)
	require.Equal(t, beforeHash, sha256.Sum256(afterDB))

	// 3. 即使 worktree 具备本地 .skills-seed 容器（cont != nil）但缺本地 .codegraph，也必须只读回退主仓且不触发 navigation.Refresh。
	wtSeedPath := filepath.Join(wtDir, ".skills-seed")
	wtCfgRepo, err := config.NewRepository(wtSeedPath, "en-US")
	require.NoError(t, err)
	wtCfg := wtCfgRepo.Get()
	wtCfg.Project.Name = "auth-svc"
	wtCfg.Project.Mode = domain.ModeProject
	wtCfg.Project.RootPath = wtDir
	wtCfg.CodeGraph.Runtime = "embedded"
	require.NoError(t, wtCfgRepo.Update(wtCfg))

	wtCont, err := container.NewContainer(context.Background(), wtSeedPath)
	require.NoError(t, err)
	defer wtCont.Close()

	require.NoError(t, i18n.Init("en-US"))
	var out, errBuf bytes.Buffer
	wtCmd := Cmd(wtCont)
	wtCmd.SetOut(&out)
	wtCmd.SetErr(&errBuf)
	wtCmd.SetArgs([]string{"query", "HandleLogin"})
	require.NoError(t, wtCmd.Execute())
	var decoded any
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	require.Contains(t, out.String(), "HandleLogin")
	require.Contains(t, errBuf.String(), "fell back read-only to main repository index")
	require.NoDirExists(t, filepath.Join(wtDir, graph.IndexDir), "initialized worktree without local DB must not implicitly create local .codegraph")
}

func TestCodeGraphWorkspaceProjectSubmoduleWorktreeFallbackAndErrors(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	base := t.TempDir()

	// 准备子项目仓库与主工作区（子项目作为 git submodule 接入）。
	subOrigin := filepath.Join(base, "api-origin")
	initGitRepoForCmdTest(t, subOrigin, map[string]string{
		"handler.go": "package api\nfunc VerifySig() bool { return true }\nfunc HandleOrder() bool { return VerifySig() }\n",
	})

	mainWS := filepath.Join(base, "main-ws")
	initGitRepoForCmdTest(t, mainWS, map[string]string{
		".gitignore": "/.skills-seed/\n/.codegraph/\n",
		"README.md":  "# main workspace\n",
	})
	runGitForCmdTest(t, mainWS, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "services/api")
	runGitForCmdTest(t, mainWS, "commit", "-m", "add api submodule")

	mainAPI := filepath.Join(mainWS, "services", "api")
	_, err := graph.Scan(context.Background(), mainAPI, []string{"handler.go"}, "embedded")
	require.NoError(t, err)

	mainWSCfgRepo, err := config.NewRepository(filepath.Join(mainWS, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	wsCfg := mainWSCfgRepo.Get()
	wsCfg.Project.Name = "demo-ws"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = mainWS
	wsCfg.CodeGraph.Runtime = "embedded"
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Type: "backend", Language: "go"},
	}
	require.NoError(t, mainWSCfgRepo.Update(wsCfg))

	// 创建工作区隔离 worktree 并初始化 submodule。
	wtWS := filepath.Join(base, "wt-ws")
	runGitForCmdTest(t, mainWS, "worktree", "add", "-b", "feat/ws-wt", wtWS)
	runGitForCmdTest(t, wtWS, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
	wtAPI := filepath.Join(wtWS, "services", "api")
	require.NoDirExists(t, filepath.Join(wtAPI, graph.IndexDir))

	// 1. 工作区 worktree 无本地 .skills-seed，直接传 --project api 自动只读回退至主仓 services/api/.codegraph。
	t.Chdir(wtWS)
	var out, errBuf bytes.Buffer
	cmd := Cmd(nil)
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--project", "api", "query", "HandleOrder"})
	require.NoError(t, cmd.Execute())

	var decoded any
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	require.Contains(t, out.String(), "HandleOrder")
	require.Contains(t, errBuf.String(), "[codegraph]")
	require.Contains(t, errBuf.String(), filepath.Join("main-ws", "services", "api"))
	require.NoDirExists(t, filepath.Join(wtWS, graph.IndexDir))
	require.NoDirExists(t, filepath.Join(wtAPI, graph.IndexDir))

	// 2. 删除主仓子项目索引后，工作区 worktree 查询必须返回明确的“无主仓索引”错误，且绝不在 worktree 隐式建库。
	require.NoError(t, os.RemoveAll(filepath.Join(mainAPI, graph.IndexDir)))
	out.Reset()
	errBuf.Reset()
	cmd = Cmd(nil)
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--project", "api", "query", "HandleOrder"})
	err = cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), "也未建立 .codegraph/codegraph.db 索引")
	require.NoDirExists(t, filepath.Join(wtAPI, graph.IndexDir))

	// 3. 主仓索引被替换为符号链接时，CLI 必须拦截并返回安全错误。
	if runtime.GOOS != "windows" {
		outside := filepath.Join(base, "outside-db")
		require.NoError(t, os.MkdirAll(outside, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(outside, graph.DatabaseFileName), []byte("evil"), 0o600))
		require.NoError(t, os.Symlink(outside, filepath.Join(mainAPI, graph.IndexDir)))

		cmd = Cmd(nil)
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"--project", "api", "query", "HandleOrder"})
		err = cmd.Execute()
		require.Error(t, err)
		require.Contains(t, err.Error(), "已拦截不安全路径或非常规数据库文件")
		require.NoDirExists(t, filepath.Join(wtAPI, graph.IndexDir))
	}
}

func TestCodeGraphUninitializedWorktreeDeepSubdirFindsSubprojectConfigAndPropagatesUnsafe(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	ctx := context.Background()

	base := t.TempDir()
	mainWS := filepath.Join(base, "main-ws")
	apiDir := filepath.Join(mainWS, "services", "api")
	deepSub := filepath.Join(apiDir, "pkg", "handler")
	require.NoError(t, os.MkdirAll(deepSub, 0o755))
	runGitForCmdTest(t, mainWS, "init", "-b", "main")
	runGitForCmdTest(t, mainWS, "config", "user.name", "Test")
	runGitForCmdTest(t, mainWS, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(mainWS, ".gitignore"), []byte("/.skills-seed/\n/services/api/.skills-seed/\n/services/api/.codegraph/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(deepSub, "order.go"), []byte("package handler\nfunc DeepHandler() {}\n"), 0o644))
	runGitForCmdTest(t, mainWS, "add", ".")
	runGitForCmdTest(t, mainWS, "commit", "-m", "init")

	_, err := graph.Scan(ctx, apiDir, []string{"pkg/handler/order.go"}, "embedded")
	require.NoError(t, err)

	// 在主仓工作区与 services/api 分别写入配置（工作区不提供 --project 时进入深层子目录也应向上找到 services/api 配置）。
	wsRepo, err := config.NewRepository(filepath.Join(mainWS, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	wsCfg := wsRepo.Get()
	wsCfg.Project.Name = "ws"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = mainWS
	wsCfg.CodeGraph.Runtime = "embedded"
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Type: "backend", Language: "go"},
	}
	require.NoError(t, wsRepo.Update(wsCfg))

	apiRepo, err := config.NewRepository(filepath.Join(apiDir, ".skills-seed"), "en-US")
	require.NoError(t, err)
	apiCfg := apiRepo.Get()
	apiCfg.Project.Name = "api"
	apiCfg.Project.Mode = domain.ModeProject
	apiCfg.Project.Locale = "en-US"
	apiCfg.Project.RootPath = apiDir
	apiCfg.CodeGraph.Runtime = "embedded"
	require.NoError(t, apiRepo.Update(apiCfg))

	wtWS := filepath.Join(base, "wt-ws")
	runGitForCmdTest(t, mainWS, "worktree", "add", "-b", "feat/deep-sub", wtWS)

	// 1. 进入 <wt>/services/api/pkg/handler 深层子目录，无需传 --project 即可自动定位 services/api 并只读回退主仓索引。
	t.Chdir(filepath.Join(wtWS, "services", "api", "pkg", "handler"))
	var out, errBuf bytes.Buffer
	cmd := Cmd(nil)
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"query", "DeepHandler"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "DeepHandler")

	// 2. 若主仓子项目 .skills-seed 为指向外部的符号链接，未初始化与已初始化工作区模式均不得静默吞掉安全错误。
	if runtime.GOOS != "windows" {
		outside := filepath.Join(base, "outside-seed")
		require.NoError(t, os.MkdirAll(outside, 0o755))
		require.NoError(t, os.RemoveAll(filepath.Join(apiDir, ".skills-seed")))
		require.NoError(t, os.Symlink(outside, filepath.Join(apiDir, ".skills-seed")))

		t.Chdir(wtWS)
		cmd = Cmd(nil)
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		cmd.SetArgs([]string{"--project", "api", "query", "DeepHandler"})
		err = cmd.Execute()
		require.Error(t, err)
		require.Contains(t, err.Error(), "已拦截不安全路径或非常规数据库文件")

		initCont := &container.Container{SeedPath: filepath.Join(mainWS, ".skills-seed"), Config: wsRepo.Get(), ConfigRepo: wsRepo}
		cmdInit := Cmd(initCont)
		cmdInit.SetArgs([]string{"--project", "api", "query", "DeepHandler"})
		err = cmdInit.Execute()
		require.Error(t, err)
		require.Contains(t, err.Error(), "已拦截不安全路径或非常规数据库文件")
	}
}
