package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// setupTestConfig 创建测试用临时配置仓储。
func setupTestConfig(t *testing.T) *Repository {
	t.Helper()
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	return repo
}

func TestNewRepository(t *testing.T) {
	t.Run("creates config directory and file", func(t *testing.T) {
		seedPath := t.TempDir()
		configPath := filepath.Join(seedPath, "config.yaml")

		// 确认配置文件初始不存在。
		_, err := os.Stat(configPath)
		require.True(t, os.IsNotExist(err))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)
		require.NotNil(t, repo)

		// 确认配置文件已创建。
		_, err = os.Stat(configPath)
		assert.NoError(t, err, "config file should be created")
	})

	t.Run("generated config omits legacy agent and output fields", func(t *testing.T) {
		seedPath := t.TempDir()
		configPath := filepath.Join(seedPath, "config.yaml")

		_, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)

		content, err := os.ReadFile(configPath)
		require.NoError(t, err)

		assert.NotContains(t, string(content), "\n  command:")
		assert.NotContains(t, string(content), "claude_command:")
		assert.NotContains(t, string(content), "codex_command:")
		assert.NotContains(t, string(content), "skills_path:")
		assert.NotContains(t, string(content), "output:")
		assert.NotContains(t, string(content), "skills_provider:")
		assert.NotContains(t, string(content), "skills_paths:")
		assert.NotContains(t, string(content), "\nanalysis:")
		assert.NotContains(t, string(content), "ai_file_selector:")
		assert.NotContains(t, string(content), "\n  max_commits:")
		assert.NotContains(t, string(content), "\n  batch_size:")
		assert.NotContains(t, string(content), "\nagent:")
		assert.NotContains(t, string(content), "commands:")
		assert.NotContains(t, string(content), "max_turns:")
		assert.NotContains(t, string(content), "allow_user_plugins:")
		assert.Contains(t, string(content), "llm:")
		assert.Contains(t, string(content), "provider:")
		assert.Contains(t, string(content), "api_key_env:")
		assert.Contains(t, string(content), "skills:")
		assert.Contains(t, string(content), `dir: ".agents/skills"`)
		assert.Contains(t, string(content), "links: []")
		assert.NotContains(t, string(content), "\n  target:")
		skillsSection := string(content)[strings.Index(string(content), "\nskills:"):strings.Index(string(content), "\nlogging:")]
		assert.NotContains(t, skillsSection, "\n  paths:")
	})

	t.Run("generated config uses preceding comments", func(t *testing.T) {
		seedPath := t.TempDir()
		configPath := filepath.Join(seedPath, "config.yaml")

		_, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)

		content, err := os.ReadFile(configPath)
		require.NoError(t, err)
		text := string(content)

		require.Contains(t, text, "########################################################################\n# 基础信息\n# 当前配置文件所属项目或工作区的身份信息\n########################################################################\nprofile:")
		require.NotContains(t, text, "\nproject:")
		require.Contains(t, text, "########################################################################\n# 工作区\n# 仅 workspace 模式生效，普通 project 子仓通常不需要配置\n########################################################################\nworkspace:")
		require.Contains(t, text, "# 项目名称，init 时自动填充\n  name: \"\"")
		require.Contains(t, text, "# 子项目列表，例如 [{id: \"project-a\", path: \"project-a\", type: \"application\", language: \"primary-language\"}]\n  projects: []")
		require.NotContains(t, text, `shared:`)
		require.NotContains(t, text, `contracts:`)
		require.NotContains(t, text, `infra:`)
		require.Contains(t, text, "# 学习策略均以高精准率准入：fast 缩小探索范围；normal 为默认；deep 扩大证据探索范围但不降低准入标准\n    mode: \"normal\"")
		require.NotContains(t, text, "scope:")
		require.NotContains(t, text, "max_focuses_per_call")
		require.NotContains(t, text, "select_relevant_files")
		require.NotContains(t, text, "structural:")
		require.Contains(t, text, "semantic:")
		require.Contains(t, text, "min_exported_delta: 1")
		require.Contains(t, text, "# 全局排除\n# 控制学习、预览、结构化分析等命令共享的文件边界\n########################################################################\nexclude:")
		require.Contains(t, text, "# 是否排除 Git ignore 命中的文件\n  gitignore: true")
		require.Contains(t, text, "# 需要排除的相对路径或 glob；初始化时写入默认静态排除规则\n  paths:")
		require.NotContains(t, text, "\nfile_filter:")
		assertTopLevelModuleBannersHaveBlankLineBefore(t, text)
		assertCommentLinesDoNotEndWithFullStops(t, text)
		require.NotContains(t, text, `name: ""                   #`)
		require.NotContains(t, text, `projects: []               #`)
		require.NotContains(t, text, `enabled: false            #`)
		require.NotContains(t, text, `exclude:                     #`)
		require.NotContains(t, text, `- ".*"                     #`)
	})

	t.Run("returns error for invalid path", func(t *testing.T) {
		// 使用不可写路径触发错误。
		repo, err := NewRepository("/proc/nonexistent/path/that/cannot/be/created", "zh-CN")
		assert.Error(t, err)
		assert.Nil(t, repo)
	})
}

func TestRepository_Get(t *testing.T) {
	repo := setupTestConfig(t)
	cfg := repo.Get()

	require.NotNil(t, cfg, "Get() should return non-nil config")

	// 校验来自嵌入模板或硬编码后备配置的默认值。
	assert.Empty(t, cfg.Project.Language)
	assert.Equal(t, "zh-CN", cfg.Project.Locale)
	assert.Equal(t, "en-US", cfg.Skills.Locale)
	assert.Empty(t, cfg.LLM.Provider)
	assert.Empty(t, cfg.LLM.BaseURL)
	assert.Empty(t, cfg.LLM.Model)
	assert.Empty(t, cfg.LLM.APIKeyEnv)
	assert.Equal(t, DefaultLLMTimeout, cfg.LLM.Timeout)
	assert.Equal(t, LearningModeNormal, cfg.Learning.Current.Mode)
	assert.Equal(t, DefaultSkillsDir, cfg.Skills.Dir)
	assert.Empty(t, cfg.Skills.Links)
	assert.Equal(t, "en-US", cfg.Skills.Locale)
	assert.Equal(t, "DEBUG", cfg.Logging.Level)
	assert.Equal(t, "runtime/logs", cfg.Logging.LogsPath)
	assert.True(t, cfg.Exclude.GitIgnore)
	assert.NotEmpty(t, cfg.Project.InitializedAt, "initialized_at should be set")
}

func TestRepository_GetProjectConfig(t *testing.T) {
	repo := setupTestConfig(t)
	projectCfg := repo.GetProjectConfig()

	assert.Empty(t, projectCfg.Language)
	assert.Equal(t, "zh-CN", projectCfg.Locale)
	assert.NotEmpty(t, projectCfg.InitializedAt)
}

func TestRepository_CodeGraphRuntime(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "auto", repo.GetCodeGraphConfig().EffectiveRuntime())
	cfg := repo.Get()
	cfg.CodeGraph.Runtime = "external"
	require.NoError(t, repo.Update(cfg))
	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "external", reloaded.GetCodeGraphConfig().EffectiveRuntime())
}

func TestRepository_EffectiveGetterDefaults(t *testing.T) {
	repo := setupTestConfig(t)

	assert.Equal(t, "zh-CN", repo.GetToolLocale())
	assert.Equal(t, "en-US", repo.GetSkillsLocale())
	assert.Empty(t, repo.GetEffectiveLLMProvider())
	assert.Equal(t, DefaultSkillsTarget, repo.GetEffectiveSkillsTarget())
	assert.Equal(t, DefaultSkillsDir, repo.GetEffectiveSkillsDir())
	assert.Empty(t, repo.GetEffectiveSkillsLinks())
	assert.Equal(t, ".agents/skills/skills-seed-skills", repo.GetEffectiveSkillsPath())
	assert.Empty(t, repo.GetProjectConfig().Language)
	assert.Empty(t, repo.GetWorkspaceProjects())
}

func TestRepository_NormalizesMissingSkillsLocaleToEnglish(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
llm:
  provider: "openai"
learning:
  current:
    mode: "normal"
skills:
  name: "demo"
  dir: ".agents/skills"
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	assert.Equal(t, "zh-CN", repo.GetToolLocale())
	assert.Equal(t, "en-US", repo.GetSkillsLocale())
	assert.Equal(t, "en-US", repo.GetSkillsConfig().Locale)
	assert.Equal(t, ".agents/skills/demo", repo.GetEffectiveSkillsPath())
}

func TestRepository_UpdatePersistsWorkspaceConfig(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := repo.Get()
	cfg.Project.Mode = "workspace"
	cfg.Workspace.Projects = []WorkspaceProjectConfig{
		{ID: "frontend", Path: "frontend", Type: "frontend", Language: "typescript"},
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	content, err := os.ReadFile(filepath.Join(seedPath, "config.yaml"))
	require.NoError(t, err)
	contentText := string(content)
	require.Contains(t, contentText, "\nprofile:")
	require.NotContains(t, contentText, "\nproject:")
	require.Contains(t, contentText, "# 工作区\n# 仅 workspace 模式生效，普通 project 子仓通常不需要配置")
	require.NotContains(t, contentText, `child_skill_policy`)
	require.NotContains(t, contentText, `init_children:`)
	require.Contains(t, contentText, `id: "frontend"`)
	require.NotContains(t, contentText, `shared:`)
	require.NotContains(t, contentText, `contracts:`)
	require.NotContains(t, contentText, `infra:`)
	assertTopLevelModuleBannersHaveBlankLineBefore(t, contentText)
	require.NotContains(t, contentText, `generation:`)
	require.NotContains(t, contentText, `'**/*.pb.go'`)

	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Len(t, reloaded.GetWorkspaceConfig().Projects, 2)
	require.Equal(t, "backend", reloaded.GetWorkspaceConfig().Projects[1].ID)
}

func TestRepository_RenderWorkspaceConfigPreservesTemplateStyle(t *testing.T) {
	templateData, err := embedfs.FS.ReadFile("templates/config/config.yaml.zh-CN.tmpl")
	require.NoError(t, err)

	repo := &Repository{}
	cfg := &Config{
		Project: ProjectConfig{
			Name:          "demo-workspace",
			Mode:          "workspace",
			Language:      "go",
			Locale:        "zh-CN",
			InitializedAt: "2026-05-26 12:00:00",
		},
		Workspace: WorkspaceConfig{
			Projects: []WorkspaceProjectConfig{
				{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
			},
		},
		LLM: LLMConfig{
			Provider: "openai",
			Timeout:  1800,
		},
		Learning: defaultLearningConfig(),
		Skills:   SkillsConfig{Dir: DefaultSkillsDir, Locale: "en-US"},
		Logging:  LoggingConfig{Level: "DEBUG", LogsPath: "runtime/logs", MaxLogFiles: 30},
		Exclude: ExcludeConfig{
			GitIgnore: true,
			Paths:     []string{"dist/**", "*.log"},
		},
	}

	repo.normalizeConfig(cfg)
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal(templateData, &root))
	applyConfigNodeValues(&root, cfg)
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	require.NoError(t, encoder.Encode(&root))
	require.NoError(t, encoder.Close())
	content := formatTopLevelModuleSpacing(buf.String())
	var parsed Config
	require.NoError(t, yaml.Unmarshal([]byte(content), &parsed), content)
	require.Contains(t, content, "\nprofile:")
	require.NotContains(t, content, "\nproject:")
	require.Contains(t, content, "# 工作区\n# 仅 workspace 模式生效，普通 project 子仓通常不需要配置")
	require.NotContains(t, content, `child_skill_policy`)
	require.NotContains(t, content, `init_children:`)
	require.Contains(t, content, `id: "backend"`)
	require.NotContains(t, content, `shared:`)
	require.NotContains(t, content, `contracts:`)
	require.NotContains(t, content, `infra:`)
	require.NotContains(t, content, `- "**/*.pb.go"`)
	require.NotContains(t, content, `- "**/*.gen.go"`)
	require.Contains(t, content, `- "dist/**"`)
	require.Contains(t, content, `- "*.log"`)
	require.NotContains(t, content, "\nanalysis:")
	require.NotContains(t, content, `ai_file_selector:`)
	require.NotContains(t, content, "select_relevant_files")
	require.NotContains(t, content, "structural:")
	require.Contains(t, content, "semantic:")
	require.Contains(t, content, "min_exported_delta: 1")
	require.NotContains(t, content, "cleanup_before_reanalysis:")
	require.Contains(t, content, "# 全局排除\n# 控制学习、预览、结构化分析等命令共享的文件边界")
	require.Contains(t, content, "# 是否排除 Git ignore 命中的文件\n  gitignore: true")
	require.Contains(t, content, "# 项目名称，init 时自动填充\n  name: \"demo-workspace\"")
	require.Contains(t, content, "# 子项目列表，例如 [{id: \"project-a\", path: \"project-a\", type: \"application\", language: \"primary-language\"}]\n  projects:")
	require.Contains(t, content, "# 需要排除的相对路径或 glob；初始化时写入默认静态排除规则\n  paths:")
	assertTopLevelModuleBannersHaveBlankLineBefore(t, content)
	assertCommentLinesDoNotEndWithFullStops(t, content)
	require.NotContains(t, content, `name: "demo-workspace" #`)
	require.NotContains(t, content, "\nanalysis:")
	require.NotContains(t, content, `enabled: false #`)
	require.NotContains(t, content, `exclude: #`)
	require.NotContains(t, content, `- "dist/**" #`)
	require.NotContains(t, content, `generation:`)
}

func TestGeneratedConfigCommentLinesDoNotEndWithFullStops(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			seedPath := t.TempDir()
			configPath := filepath.Join(seedPath, "config.yaml")

			_, err := NewRepository(seedPath, locale)
			require.NoError(t, err)

			content, err := os.ReadFile(configPath)
			require.NoError(t, err)
			assertCommentLinesDoNotEndWithFullStops(t, string(content))
		})
	}
}

func assertCommentLinesDoNotEndWithFullStops(t *testing.T, text string) {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		require.Falsef(t, strings.HasSuffix(trimmed, "。") || strings.HasSuffix(trimmed, "."),
			"comment line must not end with a full stop: %q", line)
	}
}

func assertTopLevelModuleBannersHaveBlankLineBefore(t *testing.T, text string) {
	t.Helper()
	banner := strings.Repeat("#", 72)
	lines := strings.Split(text, "\n")
	bannerCount := 0
	for i, line := range lines {
		if line != banner {
			continue
		}
		if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "# ") {
			continue
		}
		bannerCount++
		if bannerCount == 1 {
			continue
		}
		require.Greater(t, i, 0, "module banner should not be first line after first banner")
		require.Equalf(t, "", lines[i-1], "module banner should have one blank line before it at line %d", i+1)
	}
	require.GreaterOrEqual(t, bannerCount, 2, "expected multiple module banners")
}

func TestRepository_UpdatePreservesExistingComments(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`# 自定义项目注释
profile:
  name: "old-name" # 自定义项目名称注释
  mode: "project"
  language: "go"
  locale: "zh-CN"
  git_remote: ""
  root_path: ""
  initialized_at: "2026-05-26 12:00:00"

# 自定义工作区注释
workspace:
  projects: [] # 自定义子项目注释

agent:
  engine: "claude"
  commands:
    claude: "claude"
    codex: "codex"
  timeout: 1800
  allow_user_plugins: false
  parallelism: 0
  model: ""

learning:
  current:
    select_relevant_files: true
    select_relevant_files_min_candidates: 25
    structural:
      enabled: true # 自定义结构化上下文注释
      max_symbols: 30
      max_file_size: 512


skills:
  target: "claude"
  locale: "en-US"
  paths:
    claude: ".claude/skills/skills-seed-skills"
    codex: ".agents/skills/skills-seed-skills"

logging:
  level: "DEBUG"
  logs_path: "runtime/logs"
  max_log_files: 30

exclude:
  gitignore: true
  paths:
    - ".env.*" # 保留点号文件注释
    - "*.log"
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := repo.Get()
	cfg.Project.Name = "new-name"
	cfg.Project.Mode = "workspace"
	cfg.Workspace.Projects = []WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	cfg.Exclude.GitIgnore = false
	cfg.Exclude.Paths = []string{".env.*", "dist/**"}
	require.NoError(t, repo.Update(cfg))

	content, err := os.ReadFile(configPath)
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "# 自定义项目注释")
	require.Contains(t, text, "# 自定义项目名称注释\n  name: \"new-name\"")
	require.Contains(t, text, "# 自定义工作区注释")
	require.Contains(t, text, "# 自定义子项目注释\n  projects:")
	require.NotContains(t, text, "structural:")
	require.NotContains(t, text, "max_focuses_per_call")
	require.NotContains(t, text, "select_relevant_files")
	require.Contains(t, text, "exclude:\n  gitignore: false")
	require.Contains(t, text, "# 保留点号文件注释\n    - \".env.*\"")
	require.NotContains(t, text, "\nfile_filter:")
	require.NotContains(t, text, `name: "new-name" # 自定义项目名称注释`)
	require.NotContains(t, text, `projects: # 自定义子项目注释`)
	require.NotContains(t, text, `shared:`)
	require.NotContains(t, text, `contracts:`)
	require.NotContains(t, text, `infra:`)
	require.NotContains(t, text, "\nanalysis:")
	require.NotContains(t, text, `enabled: false # 自定义结构化分析注释`)
	require.NotContains(t, text, `- ".env.*" # 保留点号文件注释`)

	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "new-name", reloaded.GetProjectConfig().Name)
	require.Equal(t, "workspace", reloaded.GetProjectConfig().Mode)
	require.Equal(t, LearningModeNormal, reloaded.GetCurrentLearningConfig().Mode)
	require.Equal(t, SemanticModeOff, reloaded.GetSemanticConfig().EffectiveMode())
	require.Equal(t, 1, reloaded.GetSemanticConfig().EffectiveMinExportedDelta())
	require.False(t, reloaded.GetExcludeConfig().GitIgnore)
	require.Len(t, reloaded.GetWorkspaceConfig().Projects, 1)
	require.Equal(t, []string{".env.*", "dist/**"}, reloaded.GetExclude())
}

func TestNewRepositoryUsesDefaultExcludePatterns(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".skills-seed"), 0755))

	repo, err := NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	require.Equal(t, DefaultExcludePatterns(), repo.GetExclude())

	content, err := os.ReadFile(filepath.Join(projectRoot, ".skills-seed", "config.yaml"))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, `- "vendor/**"`)
	require.Contains(t, text, `- "*.log"`)
	require.Contains(t, text, `gitignore: true`)
	require.Contains(t, text, `paths:`)
}

func TestRepository_NormalizeExcludeDefaults(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
learning:
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.True(t, repo.GetExcludeConfig().GitIgnore)
}

func TestRepository_PreservesExplicitGitIgnoreDisabled(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
learning:
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  gitignore: false
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.False(t, repo.GetExcludeConfig().GitIgnore)
}

func TestRepository_RejectsLegacyExcludeList(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
learning:
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.Error(t, err)
	require.Nil(t, repo)
}

func TestRepository_RejectsDeprecatedFileFilter(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
file_filter:
  apply_git_ignore: false
learning:
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.Error(t, err)
	require.Nil(t, repo)
}

func TestRepository_NormalizeCurrentLearningDefaults(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
learning:
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	require.Equal(t, LearningModeNormal, repo.GetCurrentLearningConfig().Mode)
}

func TestRepository_IgnoresLegacyDeprecatedYAMLKeysWithoutError(t *testing.T) {
	seedPath := t.TempDir()
	configPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.MkdirAll(seedPath, 0755))
	// 覆盖现有工作区/子仓 config.yaml 遗留的旧键，确保反序列化与二次保存 100% 向后兼容不报错。
	require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  name: "ca-workspace"
  mode: "workspace"
  language: "go"
  locale: "zh-CN"
semantic:
  mode: "off"
  min_exported_delta: 1
  agent_review: true
agent:
  engine: "claude"
learning:
  current:
    mode: "deep"
    select_relevant_files: false
    select_relevant_files_min_candidates: 50
    pattern_admission:
      min_confidence: 0.62
      min_single_evidence_confidence: 0.79
    structural:
      enabled: false
      provider: "treesitter"
      max_symbols: 12
      max_file_size: 256
runtime:
  cleanup_before_reanalysis: true
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, LearningModeDeep, repo.GetCurrentLearningConfig().Mode)
	require.Equal(t, SemanticModeOff, repo.GetSemanticConfig().EffectiveMode())

	// 更新配置时能平滑清理废弃键且不报错。
	require.NoError(t, repo.Update(repo.Get()))
	saved, err := os.ReadFile(configPath)
	require.NoError(t, err)
	text := string(saved)
	require.NotContains(t, text, "agent_review:")
	require.NotContains(t, text, "pattern_admission:")
	require.NotContains(t, text, "structural:")
	require.NotContains(t, text, "cleanup_before_reanalysis:")
}

func TestRepository_NormalizesCurrentLearningMode(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want LearningMode
	}{
		{name: "fast", raw: "fast", want: LearningModeFast},
		{name: "normal", raw: "normal", want: LearningModeNormal},
		{name: "deep", raw: "deep", want: LearningModeDeep},
		{name: "invalid", raw: "maximum", want: LearningModeNormal},
		{name: "blank", raw: "", want: LearningModeNormal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seedPath := t.TempDir()
			configPath := filepath.Join(seedPath, "config.yaml")
			require.NoError(t, os.MkdirAll(seedPath, 0755))
			require.NoError(t, os.WriteFile(configPath, []byte(`
profile:
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
learning:
  current:
    mode: "`+tt.raw+`"
    structural:
      enabled: true
skills:
  paths: {}
logging:
  level: "DEBUG"
exclude:
  paths: []
`), 0644))

			repo, err := NewRepository(seedPath, "zh-CN")
			require.NoError(t, err)
			require.Equal(t, tt.want, repo.GetCurrentLearningConfig().Mode)
		})
	}
}

func TestRepository_GetLLMConfig(t *testing.T) {
	repo := setupTestConfig(t)
	llmCfg := repo.GetLLMConfig()

	assert.Empty(t, llmCfg.Provider)
	assert.Empty(t, llmCfg.BaseURL)
	assert.Empty(t, llmCfg.Model)
	assert.Empty(t, llmCfg.APIKeyEnv)
	assert.Equal(t, DefaultLLMTimeout, llmCfg.Timeout)
}

func TestEffectiveSkillsPath(t *testing.T) {
	assert.Equal(t, DefaultSkillsTarget, EffectiveSkillsTarget(SkillsConfig{}))
	assert.Equal(t, DefaultSkillsDir, EffectiveSkillsDir(SkillsConfig{}))
	assert.Equal(t, ".agents/skills/demo-dev", EffectiveSkillsOutputPath(ProjectConfig{Name: "demo"}, SkillsConfig{}))
	assert.Equal(t, ".custom/skills/my-skill", EffectiveSkillsOutputPath(ProjectConfig{Name: "demo"}, SkillsConfig{
		Dir:  ".custom/skills",
		Name: "my-skill",
	}))
	assert.Equal(t, []string{".claude/skills", ".cursor/skills"}, EffectiveSkillsLinks(SkillsConfig{
		Dir:   ".agents/skills",
		Links: []string{".claude/skills", ".agents/skills", ".cursor/skills", ".claude/skills"},
	}))
}

func TestRepository_GetLearningConfig(t *testing.T) {
	repo := setupTestConfig(t)
	learningCfg := repo.GetLearningConfig()

	assert.Equal(t, LearningModeNormal, learningCfg.Current.Mode)
	assert.Equal(t, learningCfg.Current, repo.GetCurrentLearningConfig())
}

func TestRepository_SetProjectName(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	err = repo.SetProjectName("my-test-project")
	require.NoError(t, err)

	// 校验内存中的值。
	assert.Equal(t, "my-test-project", repo.Get().Project.Name)

	// 重新读取磁盘，校验已持久化。
	repo2, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	assert.Equal(t, "my-test-project", repo2.Get().Project.Name)
}

func TestRepository_SetLocale(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	err = repo.SetLocale("en-US")
	require.NoError(t, err)

	// 校验内存中的值。
	assert.Equal(t, "en-US", repo.Get().Project.Locale)

	// 重新读取磁盘，校验已持久化。
	repo2, err := NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	assert.Equal(t, "en-US", repo2.Get().Project.Locale)
}

func TestRepository_GetSkillsConfig(t *testing.T) {
	repo := setupTestConfig(t)
	skillsCfg := repo.GetSkillsConfig()

	assert.Equal(t, "en-US", skillsCfg.Locale)
	assert.Equal(t, DefaultSkillsDir, skillsCfg.Dir)
	assert.Empty(t, skillsCfg.Links)
}

func TestRepository_GetLoggingConfig(t *testing.T) {
	repo := setupTestConfig(t)
	loggingCfg := repo.GetLoggingConfig()

	assert.False(t, loggingCfg.Enabled)
	assert.Equal(t, "DEBUG", loggingCfg.Level)
	assert.Equal(t, "runtime/logs", loggingCfg.LogsPath)
	assert.Equal(t, 30, loggingCfg.MaxLogFiles)
}

func TestRepository_GetExclude(t *testing.T) {
	repo := setupTestConfig(t)
	exclude := repo.GetExclude()

	assert.NotEmpty(t, exclude, "exclude list should not be empty")
	for _, pattern := range DefaultExcludePatterns() {
		assert.Contains(t, exclude, pattern)
	}
	assert.NotContains(t, exclude, "**/*.pb.go")
	assert.NotContains(t, exclude, "**/*.gen.go")
	assert.NotContains(t, exclude, "**/mocks/**")
	assert.NotContains(t, exclude, "**/testdata/**")
}

func TestRepository_Update(t *testing.T) {
	repo := setupTestConfig(t)

	cfg := repo.Get()
	cfg.LLM.Timeout = 3600

	err := repo.Update(cfg)
	require.NoError(t, err)

	updated := repo.Get()
	assert.Equal(t, 3600, updated.LLM.Timeout)
}

func TestRepository_SetProjectLanguage(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	err = repo.SetProjectLanguage("python")
	require.NoError(t, err)

	assert.Equal(t, "python", repo.Get().Project.Language)
}

func TestRepository_SetGitRemote(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	err = repo.SetGitRemote("https://github.com/test/repo.git")
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/test/repo.git", repo.Get().Project.GitRemote)

	// 明文 PAT/密码凭据必须在落盘前清除。
	err = repo.SetGitRemote("https://oauth2:glpat-secret-token@gitlab.example.com/org/repo.git")
	require.NoError(t, err)
	assert.Equal(t, "https://gitlab.example.com/org/repo.git", repo.Get().Project.GitRemote)

	raw, readErr := os.ReadFile(filepath.Join(seedPath, "config.yaml"))
	require.NoError(t, readErr)
	assert.NotContains(t, string(raw), "glpat-secret-token")
	assert.NotContains(t, string(raw), "oauth2")

	// SCP 风格 SSH 远程地址保持不变。
	assert.Equal(t, "git@github.com:org/repo.git", SanitizeGitRemote("git@github.com:org/repo.git"))
	assert.Equal(t, "https://github.com/org/repo.git", SanitizeGitRemote("https://token-only@github.com/org/repo.git"))

	// 凭据包含未转义特殊字符（%、@、[、]、^、空格）时 url.Parse 会失败，仍须剥离 authority 段至最后一个 "@" 的 userinfo。
	assert.Equal(t, "https://gitlab.example.com/org/repo.git", SanitizeGitRemote("https://user:100%pass@gitlab.example.com/org/repo.git"))
	assert.Equal(t, "https://gitlab.example.com:8443/org/repo.git?ref=main#top", SanitizeGitRemote("https://user:p@ss [1]^2@gitlab.example.com:8443/org/repo.git?ref=main#top"))
	assert.Equal(t, "ssh://github.com/org/repo.git", SanitizeGitRemote("ssh://git:sec%ret@github.com/org/repo.git"))
	assert.Equal(t, "https://gitlab.example.com/org/@team/repo.git", SanitizeGitRemote("https://gitlab.example.com/org/@team/repo.git"))

	// normalizeProjectConfig / repo.Update 与存量配置加载均应自动脱敏 GitRemote。
	cfg := repo.Get()
	cfg.Project.GitRemote = "https://alice:100%secret@gitlab.example.com/team/app.git"
	require.NoError(t, repo.Update(cfg))
	assert.Equal(t, "https://gitlab.example.com/team/app.git", repo.Get().Project.GitRemote)
	raw, readErr = os.ReadFile(filepath.Join(seedPath, "config.yaml"))
	require.NoError(t, readErr)
	assert.NotContains(t, string(raw), "100%secret")
	assert.NotContains(t, string(raw), "alice")

	// 存量 config.yaml 含明文凭据，经 NewRepository 加载后内存中应脱敏。
	legacySeed := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(legacySeed, "config.yaml"), []byte(`
profile:
  name: "legacy"
  git_remote: "https://bob:p@ss%word@example.com/org/repo.git"
  locale: "zh-CN"
`), 0o644))
	legacyRepo, err := NewRepository(legacySeed, "zh-CN")
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/org/repo.git", legacyRepo.Get().Project.GitRemote)
}

func TestNewRepositoryDoesNotOverwriteUnreadableOrLoopConfig(t *testing.T) {
	t.Run("symlink loop ELOOP returns error without overwriting", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX symlink loop semantics differ on Windows")
		}
		seedPath := t.TempDir()
		cfgPath := filepath.Join(seedPath, "config.yaml")
		require.NoError(t, os.Symlink(cfgPath, cfgPath))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.Error(t, err)
		require.Nil(t, repo)

		info, lstatErr := os.Lstat(cfgPath)
		require.NoError(t, lstatErr)
		require.NotZero(t, info.Mode()&os.ModeSymlink, "existing symlink must not be overwritten with default config")
	})

	t.Run("dangling config.yaml symlink returns error without overwriting", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on Windows")
		}
		seedPath := t.TempDir()
		cfgPath := filepath.Join(seedPath, "config.yaml")
		require.NoError(t, os.Symlink(filepath.Join(seedPath, "nonexistent-target.yaml"), cfgPath))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.Error(t, err)
		require.Nil(t, repo)

		info, lstatErr := os.Lstat(cfgPath)
		require.NoError(t, lstatErr)
		require.NotZero(t, info.Mode()&os.ModeSymlink, "dangling config.yaml symlink must not be overwritten")
	})

	t.Run("dangling logs_path symlink returns error without overwriting existing config.yaml", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on Windows")
		}
		seedPath := t.TempDir()
		cfgPath := filepath.Join(seedPath, "config.yaml")
		sentinel := "profile:\n  name: \"precious-dangling-logs-config\"\n  locale: \"zh-CN\"\nlogging:\n  enabled: true\n  logs_path: \"link-logs\"\n"
		require.NoError(t, os.WriteFile(cfgPath, []byte(sentinel), 0o600))
		require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "does-not-exist"), filepath.Join(seedPath, "link-logs")))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.Error(t, err)
		require.Nil(t, repo)

		after, readErr := os.ReadFile(cfgPath)
		require.NoError(t, readErr)
		require.Equal(t, sentinel, string(after), "existing config.yaml must never be overwritten when logs_path is a dangling symlink")
	})

	t.Run("unreadable config file returns error without overwriting", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX chmod 0000 does not block file reads on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses file read permission checks")
		}
		seedPath := t.TempDir()
		cfgPath := filepath.Join(seedPath, "config.yaml")
		sentinel := "profile:\n  name: \"precious-user-config\"\n"
		require.NoError(t, os.WriteFile(cfgPath, []byte(sentinel), 0o600))
		require.NoError(t, os.Chmod(cfgPath, 0o000))
		t.Cleanup(func() { _ = os.Chmod(cfgPath, 0o600) })

		repo, err := NewRepository(seedPath, "zh-CN")
		require.Error(t, err)
		require.Nil(t, repo)

		require.NoError(t, os.Chmod(cfgPath, 0o600))
		after, readErr := os.ReadFile(cfgPath)
		require.NoError(t, readErr)
		require.Equal(t, sentinel, string(after))
	})
}

func TestNewRepositoryRejectsEscapingLogsPathAndOverridesRootPath(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside")
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))

	// 1. 越界 logging.logs_path 必须被拒绝。
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "zh-CN"
logging:
  enabled: true
  logs_path: "../../outside"
`), 0o644))
	_, err := NewRepository(seedPath, "zh-CN")
	require.Error(t, err)

	// 1b. logs_path 指向 "." / "runtime/.." 或 seedPath 为软链均必须被拒绝。
	for _, badLogsPath := range []string{".", "runtime/.."} {
		require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "zh-CN"
logging:
  enabled: true
  logs_path: "`+badLogsPath+`"
`), 0o644))
		_, err = NewRepository(seedPath, "zh-CN")
		require.Error(t, err, "logs_path=%q must be rejected", badLogsPath)
	}
	if runtime.GOOS != "windows" {
		symlinkSeedParent := filepath.Join(parent, "repo-symlink-seed")
		require.NoError(t, os.MkdirAll(symlinkSeedParent, 0o755))
		symlinkSeed := filepath.Join(symlinkSeedParent, ".skills-seed")
		require.NoError(t, os.Symlink(outside, symlinkSeed))
		require.NoError(t, os.WriteFile(filepath.Join(outside, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "zh-CN"
logging:
  enabled: true
  logs_path: "runtime/logs"
`), 0o644))
		_, err = NewRepository(symlinkSeed, "zh-CN")
		require.Error(t, err, "symlinked seedPath must be rejected")
	}

	// 2. 符号链接逃逸的 logging.logs_path 必须被拒绝。
	require.NoError(t, os.Symlink(outside, filepath.Join(seedPath, "link-logs")))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "zh-CN"
logging:
  enabled: true
  logs_path: "link-logs"
`), 0o644))
	_, err = NewRepository(seedPath, "zh-CN")
	require.Error(t, err)

	// 3. 合法配置中恶意 profile.root_path 必须被强制覆写为 filepath.Dir(seedPath)。
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  root_path: "../.."
  locale: "zh-CN"
logging:
  enabled: false
  logs_path: "runtime/logs"
`), 0o644))
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, filepath.Clean(projectRoot), repo.GetProjectConfig().RootPath)
}

func TestRepository_SetRootPath(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	err = repo.SetRootPath("/home/user/project")
	require.NoError(t, err)

	assert.Equal(t, "/home/user/project", repo.Get().Project.RootPath)
}

func TestNewRepository_DefaultLocale(t *testing.T) {
	seedPath := t.TempDir()
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")
	repo, err := NewRepository(seedPath, "")
	require.NoError(t, err)
	require.NotNil(t, repo)

	cfg := repo.Get()
	assert.Equal(t, "zh-CN", cfg.Project.Locale)
	assert.Equal(t, "en-US", cfg.Skills.Locale)
}

func TestNormalizeLocaleDefaultsToChinese(t *testing.T) {
	assert.Equal(t, "zh-CN", normalizeLocale(""))
	assert.Equal(t, "zh-CN", normalizeLocale("en_US.UTF-8"))
}

func TestNormalizeLocalePreservesExplicitEnglish(t *testing.T) {
	assert.Equal(t, "en-US", normalizeLocale("en-US"))
}

func TestNewRepository_EnUSLocale(t *testing.T) {
	seedPath := t.TempDir()
	repo, err := NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	require.NotNil(t, repo)

	cfg := repo.Get()
	assert.Equal(t, "en-US", cfg.Project.Locale)
	assert.Equal(t, "en-US", cfg.Skills.Locale)
}
