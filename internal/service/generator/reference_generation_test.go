package generator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateSkillsDoesNotSkipWhenReferenceOutputIsIncomplete(t *testing.T) {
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
				ProjectName:  "test",
				Language:     "go",
				Architecture: "Layered service",
				GeneratedAt:  "2026-05-19 12:00:00",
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

	missingPath := filepath.Join(outputPath, "references", "reference.md")
	require.FileExists(t, missingPath)
	require.NoError(t, os.Remove(missingPath))

	require.NoError(t, svc.GenerateSkills(ctx, outputPath))
	require.FileExists(t, missingPath)
}

func TestGenerateSkillsDoesNotRequireAIProjectProfile(t *testing.T) {
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return nil, profilestore.ErrProfileNotFound
		},
	}

	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)

	err := svc.GenerateSkills(context.Background(), t.TempDir())
	assert.NoError(t, err)
}

func TestGenerateSkills_InlinesProfilePositioningAndCleansLegacyOverview(t *testing.T) {
	pattern := domain.NewPattern("p1", "Error Wrapping", domain.CategoryError)
	pattern.Confidence = 0.9
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:  "test",
				Language:     "go",
				Summary:      "Handles order lifecycle and billing orchestration",
				Architecture: "Layered service",
				GeneratedAt:  "2026-05-19 12:00:00",
			}, nil
		},
	}

	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)

	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmpDir, "references"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("<!-- generated-by: skills-seed v1.0.1 -->\n# Old generated skill\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "references", "project-overview.md"), []byte("# test 项目概览\n\nold overview\n"), 0644))

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.Contains(t, skill, "Handles order lifecycle and billing orchestration")
	assert.Contains(t, skill, "Layered service")
	// 旧版 project-overview.md 已被自动回收，不再残留。
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "project-overview.md"))
	refDoc := readGeneratedFile(t, tmpDir, "references", "reference.md")
	assert.Contains(t, refDoc, "Layered service")
}

func TestGenerateSkills_ConvergesSingleRepoOutputToCompactFiles(t *testing.T) {
	pattern := domain.NewPattern("p1", "Business Flow", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("Use the existing business flow")
	pattern.SetRule("Reuse the documented flow")
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:  "test",
				Language:     "go",
				Summary:      "Certificate issuance and lifecycle engine",
				Architecture: "Layered service",
				GeneratedAt:  "2026-05-19 12:00:00",
				KeyModules: []domain.ModuleInfo{
					{
						Name:             "certificate-service",
						Path:             "internal/service/certificate",
						Description:      "certificate business orchestration",
						Responsibilities: []string{"issue certificates"},
						Dependencies:     []string{"domain", "repository"},
						Dependents:       []string{"api"},
						KeyMethods:       []string{"IssueCertificate"},
					},
				},
				BusinessMethods: []domain.BusinessMethod{
					{
						Name:          "IssueCertificate",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/certificate/service.go:42"},
						Description:   "issues a certificate after validating request state",
						Function:      "func (s *Service) IssueCertificate(ctx context.Context, req *IssueRequest) error",
						Usage:         "certificate issuance flow",
						Type:          "domain",
						Prerequisites: "initialized service and valid request",
						Returns:       "error when validation or persistence fails",
					},
				},
				CommonUtils: []domain.UtilityFunction{
					{
						Name:        "NormalizeSerial",
						File:        "internal/shared/serial.go",
						Signature:   "func NormalizeSerial(serial string) string",
						Description: "normalizes certificate serial values",
						Usage:       "before serial comparison",
					},
				},
			}, nil
		},
	}

	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)

	tmpDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.Contains(t, skill, "Certificate issuance and lifecycle engine")
	assert.Contains(t, skill, "internal/service/certificate")
	assert.Contains(t, skill, "IssueCertificate")
	assert.Contains(t, skill, "internal/service/certificate/service.go:42")
	assert.Contains(t, skill, "./references/reference.md")
	assert.NotContains(t, skill, "./references/common-utils.md")
	assert.NotContains(t, skill, "./references/business-methods.md")
	assert.NotContains(t, skill, "./references/modules.md")
	assert.NotContains(t, skill, "./references/code-navigation.md")

	refDoc := readGeneratedFile(t, tmpDir, "references", "reference.md")
	assert.Contains(t, refDoc, "func (s *Service) IssueCertificate(ctx context.Context, req *IssueRequest) error")
	assert.Contains(t, refDoc, "certificate-service")
	assert.Contains(t, refDoc, "internal/service/certificate")

	// 所有旧碎片页均不再生成，仅收敛为 SKILL.md + references/reference.md。
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "project-overview.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "project-spec.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "business-methods.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "modules.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "common-utils.md"))
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "patterns"))
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "modules"))
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "business-methods"))

	assertNoBrokenMarkdownLinks(t, tmpDir)
	assertNoExcessiveBlankLines(t, tmpDir)
}

func TestGenerateSkillsRendersCompactedPatternView(t *testing.T) {
	first := domain.NewPattern("auth-error-wrap", "Error Wrapping", domain.CategoryError)
	first.Confidence = 0.8
	first.SetDescription("Repository errors are wrapped with operation context before returning.")
	first.SetRule("When repository calls fail, keep operation context in returned errors.")
	first.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/auth/repo.go", Line: 10, Symbol: "LoadAuth", Kind: "func"}}

	second := domain.NewPattern("order-error-wrap", "Error Wrapping", domain.CategoryError)
	second.Confidence = 0.9
	second.SetDescription("Repository errors are wrapped with operation context before returning.")
	second.SetRule("When repository calls fail, keep operation context in returned errors.")
	second.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/order/repo.go", Line: 20, Symbol: "LoadOrder", Kind: "func"}}

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*first, *second}, nil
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

	tmpDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.Equal(t, 1, strings.Count(skill, "**Error Wrapping**"))
	assert.Contains(t, skill, "internal/auth/repo.go:10")
	assert.Contains(t, skill, "internal/order/repo.go:20")
}

func TestGenerateSkills_RendersEvidenceScopedGuidance(t *testing.T) {
	apiPattern := domain.NewPattern("api", "JZero Code Generation Convention", domain.CategoryAPI)
	apiPattern.Confidence = 0.95
	apiPattern.Frequency = 2
	apiPattern.SetDescription("jzero generates handlers and types from .api files")
	apiPattern.SetRule("Do not hand-edit generated handlers or types")
	apiPattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/gen/api.go", Line: 10, Symbol: "GenerateAPI", Kind: "function", Confidence: 0.9}}
	businessPattern := domain.NewPattern("business", "Plan Lifecycle State Machine", domain.CategoryBusiness)
	businessPattern.Confidence = 0.95
	businessPattern.Frequency = 2
	businessPattern.SetDescription("Only one plan can be active")
	businessPattern.SetRule("Deactivate existing active plans before creating or activating a plan")
	businessPattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/application/vocab/service.go", Line: 1, Symbol: "ActivatePlan", Kind: "method", Confidence: 0.9}}
	concurrencyPattern := domain.NewPattern("concurrency", "Mutex Guarded In-Memory Store", domain.CategoryConcurrency)
	concurrencyPattern.Confidence = 0.95
	concurrencyPattern.SetDescription("The service uses mutex protected maps")
	concurrencyPattern.SetRule("Public methods lock and Locked helpers assume caller holds lock")
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*apiPattern, *businessPattern, *concurrencyPattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:       "backend",
				Language:          "go",
				Summary:           "Word Weave backend",
				Frameworks:        []string{"jzero", "go-zero", "gRPC"},
				FrameworkPatterns: []string{"jzero gen generates handlers, types, routes, and swagger from desc/api .api files"},
				ConfigPatterns:    []string{"YAML config with hot reload"},
				KeyModules: []domain.ModuleInfo{
					{Name: "vocab", Path: "internal/application/vocab", Description: "business service"},
					{Name: "mapper", Path: "internal/logic/mapper", Description: "API response mapping"},
					{Name: "rpcclient", Path: "internal/rpcclient", Description: "typed gRPC wrappers"},
				},
				BusinessMethods: []domain.BusinessMethod{{
					Name:          "ActivatePlan",
					CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/application/vocab/service.go:1"},
					Description:   "activates a plan",
					Function:      "func ActivatePlan()",
					Usage:         "plan activation",
					Prerequisites: "loaded plan",
					Returns:       "error",
					Type:          "domain",
				}},
			}, nil
		},
	}
	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "backend", Language: "go"},
	}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)
	tmpDir := t.TempDir()

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.NotContains(t, skill, "## 常用工作流")
	assert.NotContains(t, skill, "`jzero gen`")
	assert.NotContains(t, skill, "`go test ./...`")
	assert.NotContains(t, skill, "references/project-spec.md")
	assert.Contains(t, skill, "jzero generates handlers and types from .api files")
	assert.NotContains(t, skill, "Do not hand-edit generated handlers or types")
	assert.Contains(t, skill, "Only one plan can be active")
	assert.NotContains(t, skill, "Deactivate existing active plans before creating or activating a plan")
	assert.Contains(t, skill, "ActivatePlan")
	assert.Contains(t, skill, "显式权威规则优先于代码观察")
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "project-spec.md"))
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "patterns"))
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "modules"))
	assertNoBrokenMarkdownLinks(t, tmpDir)
}

func TestGenerateSkills_DisambiguatesDuplicateModuleHeadings(t *testing.T) {
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			pattern := domain.NewPattern("p1", "Business Flow", domain.CategoryBusiness)
			pattern.Confidence = 0.9
			pattern.Frequency = 2
			return []domain.Pattern{*pattern}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "demo",
				Language:    "go",
				KeyModules: []domain.ModuleInfo{
					{Name: "home", Path: "internal/handler/home", Description: "handler layer"},
					{Name: "home", Path: "internal/logic/home", Description: "logic layer"},
				},
			}, nil
		},
	}

	loader := skills.NewLoader("zh-CN")
	cfg := &mocks.MockConfigReader{ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"}}
	svc := newGeneratorService(mockPattern, mockProfile, loader, cfg)
	tmpDir := t.TempDir()

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	refDoc := readGeneratedFile(t, tmpDir, "references", "reference.md")
	assert.Contains(t, refDoc, "**home (handler/home)**")
	assert.Contains(t, refDoc, "**home (logic/home)**")
	assert.Contains(t, refDoc, "`internal/handler/home`")
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "modules.md"))
}

func TestGenerateSkills_FiltersMissingEvidencePaths(t *testing.T) {
	existingPath := "internal/service/existing.go"
	missingPath := "internal/logic/missing.go"
	pattern := domain.NewPattern("p1", "Node Metrics", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("Collects metrics")
	pattern.SetRule("Use existing metrics flow")
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: existingPath, Line: 12, Symbol: "Existing", Kind: "function", Confidence: 0.9},
		{Path: missingPath, Line: 33, Symbol: "Missing", Kind: "function", Confidence: 0.9},
	}
	pattern.SetBusinessMethod(&domain.BusinessMethod{
		Name:         "Metrics",
		CodeLocation: domain.CodeLocation{CurrentLocation: missingPath + ":33"},
		Description:  "missing metrics method",
		Function:     "func Metrics()",
		Type:         "domain",
	})
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "internal/service"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, existingPath), []byte("package service\n\nfunc Existing() {}\n"), 0644))
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "backend",
				Language:    "go",
				BusinessMethods: []domain.BusinessMethod{{
					Name:         "Metrics",
					CodeLocation: domain.CodeLocation{CurrentLocation: missingPath + ":33"},
					Description:  "missing metrics method",
					Function:     "func Metrics()",
					Type:         "domain",
				}},
				KeyModules: []domain.ModuleInfo{{
					Name: "missing",
					Path: missingPath,
				}},
			}, nil
		},
	}
	svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader("en-US"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "backend", Language: "go", RootPath: projectRoot},
	})
	tmpDir := filepath.Join(projectRoot, ".agents", "skills", "backend-dev")

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	require.NotContains(t, skill, "Node Metrics", "incomplete semantic evidence must not be projected")
	require.NotContains(t, skill, "Metrics")
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "reference.md"))
}

func TestGenerateSkillsProjectsEngineeringRulesAndReusableMethodsIntoFlattenedOutput(t *testing.T) {
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "demo",
				Language:    "go",
				EngineeringRules: []domain.EngineeringRule{
					{
						Title:    "禁止直接改生成代码",
						Rule:     "严禁手改 *_gen.go 文件，必须通过代码生成器重新生成。",
						Source:   "AGENTS.md",
						Section:  "Rules",
						Evidence: []string{"AGENTS.md"},
					},
				},
				BusinessMethods: []domain.BusinessMethod{
					{
						Name:          "Login",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/auth/login.go:2"},
						Description:   "authenticates user credentials",
						Usage:         "user sign-in",
						Function:      "func Login() error",
						Prerequisites: "valid credentials",
						Returns:       "error on failure",
					},
					{
						Name:          "Charge",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/billing/charge.go:2"},
						Description:   "charges customer invoice",
						Usage:         "invoice settlement",
						Function:      "func Charge() error",
						Prerequisites: "verified order",
						Returns:       "error on failure",
					},
				},
			}, nil
		},
	}

	svc := newGeneratorService(&mocks.MockPatternRepository{}, mockProfile, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"},
	})
	outDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

	skillMD := readGeneratedFile(t, outDir, "SKILL.md")
	require.Contains(t, skillMD, "Login")
	require.Contains(t, skillMD, "internal/auth/login.go:2")
	require.Contains(t, skillMD, "Charge")
	require.Contains(t, skillMD, "禁止直接改生成代码")
	require.Contains(t, skillMD, "./references/reference.md")

	refMD := readGeneratedFile(t, outDir, "references", "reference.md")
	require.Contains(t, refMD, "严禁手改 *_gen.go 文件")
	require.Contains(t, refMD, "func Login() error")
	require.Contains(t, refMD, "func Charge() error")
	require.NoFileExists(t, filepath.Join(outDir, "references", "project-spec.md"))
	require.NoFileExists(t, filepath.Join(outDir, "references", "business-methods.md"))
	assertNoBrokenMarkdownLinks(t, outDir)
}
