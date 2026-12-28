package generator

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	workflowstore "github.com/silaswei-io/skills-seed/internal/infra/storage/workflow"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestService(mockPattern *mocks.MockPatternRepository) *GeneratorService {
	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	return newGeneratorService(mockPattern, &mocks.MockProjectProfileRepository{}, loader, cfg)
}

func newGeneratorService(
	patternRepo domain.PatternRepository,
	profileRepo domain.ProjectProfileRepository,
	loader *skills.Loader,
	cfg config.Reader,
) *GeneratorService {
	return NewGeneratorService(patternRepo, nil, profileRepo, loader, cfg, nil, nil)
}

func TestGenerateSkills_NoPatterns(t *testing.T) {
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{}, nil
		},
	}

	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	err := svc.GenerateSkills(context.Background(), tmpDir)
	assert.NoError(t, err)
}

func TestGenerateSkillsUsesConfiguredName(t *testing.T) {
	for _, target := range []string{"claude", "codex"} {
		t.Run(target, func(t *testing.T) {
			root := t.TempDir()
			repo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
			require.NoError(t, err)
			cfg := repo.Get()
			cfg.Project = config.ProjectConfig{Name: "actual-project", RootPath: root}
			cfg.Skills = config.SkillsConfig{Name: "team-guide", Target: target}
			require.NoError(t, repo.Update(cfg))
			repo, err = config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
			require.NoError(t, err)
			profileRepo := &mocks.MockProjectProfileRepository{GetFn: func(context.Context) (*domain.ProjectProfile, error) {
				return &domain.ProjectProfile{ProjectName: "actual-project", Language: "go"}, nil
			}}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoaderForAgent(target, "en-US"), repo)
			output, err := projectpath.ConfiguredSkillOutput(root, repo)
			require.NoError(t, err)
			require.NoError(t, svc.GenerateSkills(context.Background(), output))
			content := readGeneratedFile(t, output, "SKILL.md")
			require.Contains(t, content, "\nname: \"team-guide\"\n")
			require.Contains(t, content, "actual-project")
			require.Equal(t, "team-guide", filepath.Base(output))
		})
	}
}

func TestGenerateSkillsProjectsAuthoritativeCommandPolicyAndCoverage(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Commands\nOnly describe validation commands.\n"), 0o644))
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "demo",
				Language:    "go",
				EngineeringRules: []domain.EngineeringRule{{
					Title:         "Command execution",
					Rule:          "Only describe validation commands unless the user explicitly authorizes execution in the current turn.",
					Source:        "AGENTS.md",
					Section:       "Commands",
					AppliesTo:     []string{"build", "test", "validation"},
					CommandPolicy: domain.CommandPolicyRequiresAuthorization,
					Evidence:      []string{"AGENTS.md"},
				}},
				AuthorityCoverage: []domain.AuthorityCoverage{{Source: "AGENTS.md", Sections: []string{"Commands"}}},
			}, nil
		},
	}
	svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go", RootPath: root},
	})
	outputPath := filepath.Join(root, ".agents", "skills", "demo-dev")

	require.NoError(t, svc.GenerateSkills(context.Background(), outputPath))
	nav := readGeneratedFile(t, outputPath, "references", "code-navigation.md")
	require.Contains(t, nav, "AGENTS.md")
	require.Contains(t, nav, "直接阅读")
	require.NoFileExists(t, filepath.Join(outputPath, "references", "validation.md"))

}

func TestGenerateSkillsBuildsProjectSpecFromCurrentPatterns(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "internal", "app"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "internal", "app", "service.go"), []byte("package app\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "internal", "app", "handler.go"), []byte("package app\n"), 0o644))

	current := domain.Pattern{
		ID:          "current-boundary",
		Name:        "Keep application boundary",
		Category:    domain.CategoryStructure,
		Description: "Application orchestration stays outside handlers.",
		Rule:        "Keep application orchestration outside handlers.",
		Confidence:  0.95,
		Frequency:   2,
		Source:      domain.SourceUserDefined,
		Status:      domain.PatternStatusActive,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "internal/app/service.go", Kind: "file"},
			{Path: "internal/app/handler.go", Kind: "file"},
		},
	}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{ProjectName: "demo", Language: "go", GeneratedAt: "2026-01-01 00:00:00"}, nil
		},
	}
	svc := newGeneratorService(&mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) { return []domain.Pattern{current}, nil },
	}, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go", RootPath: root},
	})
	outputPath := filepath.Join(root, ".agents", "skills", "demo-dev")

	require.NoError(t, svc.GenerateSkills(context.Background(), outputPath))
	require.NoFileExists(t, filepath.Join(outputPath, "references", "project-spec.md"))
	skill := readGeneratedFile(t, outputPath, "SKILL.md")
	require.NotContains(t, skill, "references/project-spec.md")
	structure := readGeneratedFile(t, outputPath, "references", "patterns", "structure.md")
	require.Contains(t, structure, "Keep application boundary")
}

func TestGenerateSkillsWritesReproducibleOutputManifest(t *testing.T) {
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	patternRepo := &mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) { return nil, nil },
	}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{ProjectName: "demo", Language: "go", GeneratedAt: "2026-01-01 00:00:00"}, nil
		},
	}
	svc := newGeneratorService(patternRepo, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go", RootPath: projectRoot},
		SkillsCfg:  config.SkillsConfig{Target: "codex"},
	})

	require.NoError(t, svc.GenerateSkills(context.Background(), outputPath))
	manifestPath := filepath.Join(projectRoot, ".skills-seed", "cache", "generated-skills", "codex", "manifest.json")
	first, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(outputPath, ".skills-seed-manifest.json"))
	require.NoError(t, svc.GenerateSkills(context.Background(), outputPath))
	second, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Contains(t, readGeneratedFile(t, outputPath, "SKILL.md"), "2026-01-01 00:00:00")
	require.Contains(t, string(second), "\"target_agent\": \"codex\"")
	require.Contains(t, string(second), "\"output_path\": \".agents/skills/demo-dev\"")
	require.Contains(t, string(second), "\"knowledge_snapshot_hash\"")
}

func TestGenerateSkillsResourceOnlySkipsEmptyKnowledgeTemplates(t *testing.T) {
	ctx := context.Background()
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return nil, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return nil, profilestore.ErrProfileNotFound
		},
	}
	seedPath := t.TempDir()
	workflowRepo := workflowstore.NewRepository(seedPath)
	require.NoError(t, workflowRepo.Save(domain.Workflow{
		ID:      "test_flow",
		Name:    "部署到195测试环境",
		Content: "# 部署到195测试环境\n\n## 适用场景\n部署 cipher_machine 到 195 测试环境。\n",
	}))
	svc := NewGeneratorService(mockPattern, nil, mockProfile, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "hsmwebapi", Language: "go"},
	}, workflowRepo, nil)
	outputPath := t.TempDir()

	require.NoError(t, svc.GenerateSkills(ctx, outputPath))

	skill := readGeneratedFile(t, outputPath, "SKILL.md")
	require.Contains(t, skill, "## 用户工作流")
	require.Contains(t, skill, "./workflows/test_flow.md")
	require.Contains(t, skill, "这是项目资源入口 skill")
	require.NotContains(t, skill, "## 参考入口")
	require.NotContains(t, skill, "## 执行原则")
	require.NotContains(t, skill, "## 模式统计")
	require.NoDirExists(t, filepath.Join(outputPath, "references"))
	workflow := readGeneratedFile(t, outputPath, "workflows", "test_flow.md")
	require.Contains(t, workflow, "部署 cipher_machine 到 195 测试环境")
	assertNoBrokenMarkdownLinks(t, outputPath)
}

func TestGenerateSkills_RepoError(t *testing.T) {
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return nil, errors.New("db error")
		},
	}

	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	err := svc.GenerateSkills(context.Background(), tmpDir)
	assert.Error(t, err)
}

func TestGenerateSkillsRendersSourceBackedDescriptionWithoutLearnedRule(t *testing.T) {
	pattern := domain.NewPattern("error-wrap", "Error Wrap", domain.CategoryError)
	pattern.Confidence = 0.9
	pattern.SetDescription("Wrap config load errors")
	pattern.SetRule("Wrap config errors with path context")
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/service/config.go", Line: 42, Symbol: "LoadConfig", Kind: "function", Description: "wraps config errors", Confidence: 0.88},
	}

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}

	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))
	content := readGeneratedFile(t, tmpDir, "references", "patterns", "error.md")
	require.Contains(t, content, "Error Wrap")
	require.Contains(t, content, "可复用解决方案")
	require.Contains(t, content, "Wrap config load errors")
	require.NotContains(t, content, "Wrap config errors with path context")
}

func TestGenerateSkills_FillsMissingCategorySummaries(t *testing.T) {
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	pattern.SetDescription("Wrap errors with context")
	pattern.SetRule("Use fmt.Errorf with %w")
	pattern.SetExamples("return fmt.Errorf(\"load: %w\", err)", "return err")
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}

	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	err := svc.GenerateSkills(context.Background(), tmpDir)
	assert.NoError(t, err)

	_, err = os.Stat(filepath.Join(tmpDir, "references", "patterns", "error.md"))
	assert.NoError(t, err)
}

func TestGenerateSkillsExcludesCacheKnowledgeFromRenderedReferences(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "internal", "app"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "internal", "app", "service.go"), []byte("package app\n\nfunc Run() error { return nil }\n"), 0o644))

	cacheRoot := filepath.Join(root, ".test", "quality", "cache", "go-mod", "dependency")
	require.NoError(t, os.MkdirAll(cacheRoot, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(cacheRoot, "service.go"), []byte("package dependency\n\nfunc Run() error { return nil }\n"), 0o644))

	current := domain.NewPattern("project-run", "Project Run", domain.CategoryBusiness)
	current.Confidence = 0.9
	current.SetDescription("The application service owns the runnable project flow.")
	current.SetRule("Inspect the current application entry before changing the run flow.")
	current.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/app/service.go", Kind: "file"}}
	hash, err := sourcecode.EvidenceDigest(root, "internal/app/service.go")
	require.NoError(t, err)
	current.EvidenceLocations[0].ContentHash = hash
	cached := domain.NewPattern("cache-run", "Cached Run", domain.CategoryBusiness)
	cached.Confidence = 0.9
	cached.SetDescription("Cached dependency behavior.")
	cached.SetRule("Do not use cached dependency behavior.")
	cached.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: ".test/quality/cache/go-mod/dependency/service.go", Kind: "file"}}

	patternRepo := &mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*current, *cached}, nil
		},
	}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "project",
				Language:    "go",
				KeyModules: []domain.ModuleInfo{
					{Name: "app", Path: "internal/app"},
					{Name: "cache", Path: ".test/quality/cache/go-mod/dependency"},
				},
			}, nil
		},
	}
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "project", Language: "go", RootPath: root},
		Exclude:    config.DefaultExcludePatterns(),
	}
	svc := newGeneratorService(patternRepo, profileRepo, skills.NewLoader("zh-CN"), cfg)
	outputPath := filepath.Join(root, ".agents", "skills", "project-dev")

	require.NoError(t, svc.GenerateSkills(context.Background(), outputPath))

	for _, path := range []string{
		"SKILL.md",
		"references/patterns/business.md",
	} {
		assert.NotContains(t, readGeneratedFile(t, outputPath, strings.Split(path, "/")...), ".test/quality/cache")
	}
	require.NoFileExists(t, filepath.Join(outputPath, "references/project-spec.md"))
	require.NoFileExists(t, filepath.Join(outputPath, "references/project-overview.md"))
	assertNoBrokenMarkdownLinks(t, outputPath)
}

func TestResolveOutputPathRejectsPathsOutsideProjectRoot(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	require.NoError(t, os.MkdirAll(projectRoot, 0755))
	svc := newGeneratorService(&mocks.MockPatternRepository{}, &mocks.MockProjectProfileRepository{}, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{RootPath: projectRoot},
	})

	inside, err := svc.resolveOutputPath(context.Background(), ".agents/skills/demo")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(projectRoot, ".agents", "skills", "demo"), inside)

	_, err = svc.resolveOutputPath(context.Background(), "../outside")
	require.Error(t, err)
}

func TestGenerateSkillsResolvesRelativeOutputWithUnconfiguredProjectRoot(t *testing.T) {
	projectRoot := t.TempDir()
	ctx := runtimecontext.WithSeedPath(context.Background(), filepath.Join(projectRoot, ".skills-seed"))
	svc := newTestService(&mocks.MockPatternRepository{})
	output := filepath.Join(".agents", "skills", "test-dev")

	require.NoError(t, svc.GenerateSkills(ctx, output))
	require.FileExists(t, filepath.Join(projectRoot, output, "SKILL.md"))
}

func TestGenerateSkillsWithOptionsReportsProjectSteps(t *testing.T) {
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	pattern.SetDescription("Wrap errors with context")
	pattern.SetRule("Use fmt.Errorf with %w")
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "test",
				Language:    "go",
				Summary:     "Profile-backed project overview",
				GeneratedAt: "2026-05-19 12:00:00",
			}, nil
		},
	}
	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)

	var started []string
	var updated []string
	var completed []string
	err := svc.GenerateSkillsWithOptions(context.Background(), t.TempDir(), GenerateOptions{Progress: GenerateProgressHooks{
		OnStepStart: func(label string) {
			started = append(started, label)
		},
		OnStepUpdate: func(label string) {
			updated = append(updated, label)
		},
		OnStepComplete: func(label string) {
			completed = append(completed, label)
		},
	}})

	require.NoError(t, err)
	require.Equal(t, []string{
		i18n.Get("ProgressGenerateResolveOutput"),
		i18n.Get("ProgressGenerateLoadPatterns"),
		i18n.Get("ProgressGenerateLoadProfile"),
		i18n.Get("ProgressGenerateSummary"),
		i18n.Get("ProgressGenerateWriteSkills"),
	}, started)
	require.Equal(t, []string{i18n.Get("ProgressGenerateAuditReadiness")}, updated)
	require.Equal(t, started, completed)
}

func TestGenerateSkillsRebuildsWhenInputFingerprintUnchanged(t *testing.T) {
	ctx := context.Background()
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	pattern.SetDescription("Wrap errors with context")
	pattern.SetRule("Use fmt.Errorf with %w")

	dbPath := filepath.Join(t.TempDir(), "project.db")
	patternRepo, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)
	defer patternRepo.Close()
	require.NoError(t, patternRepo.Save(ctx, pattern))

	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "test",
				Language:    "go",
				Summary:     "Profile-backed project overview",
				GeneratedAt: "2026-05-19 12:00:00",
			}, nil
		},
	}
	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(patternRepo, mockProfile, loader, cfg)
	outputPath := t.TempDir()

	require.NoError(t, svc.GenerateSkills(ctx, outputPath))
	require.NoError(t, svc.GenerateSkills(ctx, outputPath))
	require.FileExists(t, filepath.Join(outputPath, "SKILL.md"))
}

func TestGenerateSkillsRebuildsGeneratedOutputWithoutReadingExistingSkill(t *testing.T) {
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	pattern.SetDescription("Wrap errors with context")
	pattern.SetRule("Use fmt.Errorf with %w")
	pattern.SetExamples("const secretGoodExample = true", "const secretBadExample = true")

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}

	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, &mocks.MockProjectProfileRepository{}, loader, cfg)
	tmpDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("<!-- generated-by: skills-seed v0.0.4 -->\nconst secretExistingSkillContent = true"), 0644))

	err := svc.GenerateSkills(context.Background(), tmpDir)

	require.NoError(t, err)
	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.NotContains(t, skill, "secretExistingSkillContent")
	assert.NotContains(t, skill, "secretGoodExample")
	assert.NotContains(t, skill, "secretBadExample")
}

func TestGenerateSkills_OverwritesExistingUnmarkedSkill(t *testing.T) {
	pattern := domain.NewPattern("p1", "Manual Rule", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("existing skill rule")
	pattern.SetRule("replace existing skill output")

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("# Existing Skill\n"), 0644))

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))
	require.NotEqual(t, "# Existing Skill\n", readGeneratedFile(t, tmpDir, "SKILL.md"))
	require.FileExists(t, filepath.Join(tmpDir, "references", "patterns", "business.md"))
}

func TestGenerateSkills_OverwritesGeneratedSkill(t *testing.T) {
	pattern := domain.NewPattern("p1", "Generated Rule", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("generated skill rule")
	pattern.SetRule("overwrite generated skill")

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("<!-- generated-by: skills-seed v0.0.4 -->\nold generated skill\n"), 0644))

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	businessPattern := readGeneratedFile(t, tmpDir, "references", "patterns", "business.md")
	assert.Contains(t, businessPattern, "Generated Rule")
	assert.NotContains(t, businessPattern, "#### ✅ 代码证据")
	assert.NotContains(t, businessPattern, "```go")
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "patterns", "business", "generated-rule.md"))
	assert.NotContains(t, readGeneratedFile(t, tmpDir, "SKILL.md"), "old generated skill")
}

func TestGenerateSkills_CodexWritesOpenAIMetadata(t *testing.T) {
	pattern := domain.NewPattern("p1", "Business Flow", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("Use the existing business flow")
	pattern.SetRule("Reuse the documented flow")

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
		SkillsCfg:  config.SkillsConfig{Target: "codex"},
	}
	svc := newGeneratorService(mockPattern, &mocks.MockProjectProfileRepository{}, loader, cfg)

	tmpDir := t.TempDir()
	err := svc.GenerateSkills(context.Background(), tmpDir)
	assert.NoError(t, err)

	openAIPath := filepath.Join(tmpDir, "agents", "openai.yaml")
	content, err := os.ReadFile(openAIPath)
	assert.NoError(t, err)
	assert.Contains(t, string(content), "display_name")
	assert.Contains(t, string(content), "$test-dev")
}

func readGeneratedFile(t *testing.T, root string, parts ...string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(append([]string{root}, parts...)...))
	require.NoError(t, err)
	return string(content)
}

func businessPattern(id, name, description, rule, example string) domain.Pattern {
	pattern := domain.NewPattern(id, name, domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.Frequency = 1
	pattern.SetDescription(description)
	pattern.SetRule(rule)
	pattern.SetExamples(example, "")
	return *pattern
}

func businessPatternWithLocation(id, name, description, rule, example, location string) domain.Pattern {
	pattern := businessPattern(id, name, description, rule, example)
	pattern.SetBusinessMethod(&domain.BusinessMethod{
		Name:         name,
		CodeLocation: domain.CodeLocation{CurrentLocation: location},
		Description:  description,
		Type:         "domain",
		Function:     strings.Split(example, "{")[0],
	})
	return pattern
}

func assertNoBrokenMarkdownLinks(t *testing.T, root string) {
	t.Helper()
	linkPattern := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		require.NoError(t, walkErr)
		if entry.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}

		content, err := os.ReadFile(path)
		require.NoError(t, err)

		for _, match := range linkPattern.FindAllStringSubmatch(string(content), -1) {
			target := strings.TrimSpace(match[1])
			if target == "" || strings.HasPrefix(target, "#") || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if fragmentIndex := strings.Index(target, "#"); fragmentIndex >= 0 {
				target = target[:fragmentIndex]
			}
			if target == "" {
				continue
			}

			targetPath := filepath.Clean(filepath.Join(filepath.Dir(path), target))
			_, err := os.Stat(targetPath)
			assert.NoErrorf(t, err, "broken link in %s: %s", path, match[1])
		}
		return nil
	})
	require.NoError(t, err)
}

func assertNoExcessiveBlankLines(t *testing.T, root string) {
	t.Helper()

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		require.NoError(t, walkErr)
		if entry.IsDir() || filepath.Ext(path) != ".md" {
			return nil
		}

		content, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotContainsf(t, string(content), "\n\n\n", "excessive blank lines in %s", path)
		return nil
	})
	require.NoError(t, err)
}
