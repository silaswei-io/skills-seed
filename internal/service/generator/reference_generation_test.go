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
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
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
				ProjectName:       "test",
				Language:          "go",
				Architecture:      "Layered service",
				Frameworks:        []string{"cobra", "viper"},
				Dependencies:      []string{"boltdb", "goldmark"},
				ConfigPatterns:    []string{"YAML config with defaults"},
				FrameworkPatterns: []string{"Command-to-service layering"},
				DataFlow:          "CLI -> service -> storage",
				DependencyGraph:   "cmd -> internal/service -> internal/infra",
				Layers: []domain.ArchitectureLayer{
					{Name: "command", Description: "CLI entrypoints", Files: []string{"internal/command/root.go"}},
					{Name: "service", Description: "Core orchestration", Files: []string{"internal/service/sync.go"}},
				},
				KeyModules: []domain.ModuleInfo{
					{Name: "generator", Path: "internal/service/generator", Description: "Skill projection engine"},
				},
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

	missingPath := filepath.Join(outputPath, "references", "architecture.md")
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
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "references", "project-overview.md"), []byte("# test 项目概览\n\n**语言**: go\n\n仅列出已保存的导航知识；修改前回到当前源码与适用权威规则确认。\n"), 0644))

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.Contains(t, skill, "Handles order lifecycle and billing orchestration")
	assert.Contains(t, skill, "Layered service")
	// 旧版 project-overview.md 已被自动回收，不再残留，且小体量架构摘要无损内联避免微文件。
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "project-overview.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "reference.md"))
	require.Zero(t, skilloutput.AuditGeneratedQuality(tmpDir, nil, []domain.Pattern{*pattern}).MicroFiles)
}

func TestGenerateSkills_SplitsTopicReferencesAndPreservesZeroMicroFiles(t *testing.T) {
	patterns := make([]domain.Pattern, 0, 10)
	for i := 0; i < 10; i++ {
		p := domain.NewPattern(
			"p-"+string(rune('a'+i)),
			"Business Boundary "+string(rune('A'+i)),
			domain.CategoryBusiness,
		)
		p.Confidence = 0.92
		p.SetDescription("Enforces verified domain invariant " + string(rune('A'+i)) + " before persistence.")
		p.SetRule("Must enforce invariant " + string(rune('A'+i)))
		p.EvidenceLocations = []domain.PatternEvidenceLocation{{
			Path:   "internal/service/certificate/service.go",
			Line:   20 + i*5,
			Symbol: "IssueCertificate",
			Kind:   "method",
		}}
		if i == 0 {
			// 标记为权威硬约束且含反例，验证即使进入 SKILL.md Top 8，其完整规则与反例仍完整保留在 references/constraints.md。
			p.Source = domain.SourceUserDefined
			p.SetExamples("IssueCertificate(ctx, req)", "db.InsertRawCertificate(req)")
			p.ScopePath = "internal/service/certificate"
		}
		patterns = append(patterns, *p)
	}
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return patterns, nil
		},
	}
	methods := make([]domain.BusinessMethod, 0, 5)
	for i := 0; i < 5; i++ {
		name := "IssueCertificate"
		if i > 0 {
			name = "RevokeCertificate" + string(rune('0'+i))
		}
		methods = append(methods, domain.BusinessMethod{
			Name:          name,
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/certificate/service.go:42"},
			Description:   "issues or revokes a certificate after validating request state",
			Function:      "func (s *Service) " + name + "(ctx context.Context, req *IssueRequest) error",
			Usage:         "certificate lifecycle flow",
			Type:          "domain",
			Prerequisites: "initialized service and valid request",
			Returns:       "error when validation or persistence fails",
		})
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:       "test",
				Language:          "go",
				Summary:           "Certificate issuance and lifecycle engine",
				Architecture:      "Layered service",
				Frameworks:        []string{"gRPC", "cobra"},
				Dependencies:      []string{"boltdb", "x509"},
				ConfigPatterns:    []string{"YAML config with strict defaults"},
				FrameworkPatterns: []string{"Layered command -> service -> repository"},
				DataFlow:          "API -> Service -> Repository",
				DependencyGraph:   "api -> service -> repository",
				GeneratedAt:       "2026-05-19 12:00:00",
				EngineeringRules: []domain.EngineeringRule{
					{
						Title:    "禁止直接改生成代码",
						Rule:     "严禁手改 *_gen.go 文件，必须通过代码生成器重新生成。",
						Source:   "AGENTS.md",
						Section:  "Rules",
						Evidence: []string{"AGENTS.md"},
					},
				},
				AuthorityCoverage: []domain.AuthorityCoverage{
					{Source: "AGENTS.md", Sections: []string{"Rules", "Testing"}},
				},
				Layers: []domain.ArchitectureLayer{
					{Name: "service", Description: "business orchestration", Responsibilities: []string{"certificate lifecycle"}, Files: []string{"internal/service/certificate/service.go"}},
					{Name: "repository", Description: "persistence layer", Responsibilities: []string{"state storage"}, Files: []string{"internal/repository/certificate.go"}},
				},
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
				BusinessMethods: methods,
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
	assert.Contains(t, skill, "./references/entries.md")
	assert.Contains(t, skill, "./references/constraints.md")
	assert.Contains(t, skill, "./references/architecture.md")
	assert.NotContains(t, skill, "./references/reference.md")
	assert.NotContains(t, skill, "./references/common-utils.md")
	assert.NotContains(t, skill, "./references/business-methods.md")
	assert.NotContains(t, skill, "./references/modules.md")
	assert.NotContains(t, skill, "./references/code-navigation.md")

	entriesDoc := readGeneratedFile(t, tmpDir, "references", "entries.md")
	assert.Contains(t, entriesDoc, "func (s *Service) IssueCertificate(ctx context.Context, req *IssueRequest) error")
	assert.Contains(t, entriesDoc, "initialized service and valid request")

	constraintsDoc := readGeneratedFile(t, tmpDir, "references", "constraints.md")
	for _, p := range patterns {
		assert.Contains(t, constraintsDoc, p.Name)
	}
	// 验证 Top 8 权威硬约束的反例与范围在 constraints.md 中零丢失。
	assert.Contains(t, constraintsDoc, "db.InsertRawCertificate(req)")
	assert.Contains(t, constraintsDoc, "internal/service/certificate")

	archDoc := readGeneratedFile(t, tmpDir, "references", "architecture.md")
	assert.Contains(t, archDoc, "严禁手改 *_gen.go 文件")
	assert.Contains(t, archDoc, "AGENTS.md")
	assert.Contains(t, archDoc, "certificate-service")
	assert.Contains(t, archDoc, "internal/service/certificate")

	// 所有旧碎片页及过渡态单文件 reference.md 均不再生成。
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "reference.md"))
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

	audit := skilloutput.AuditGeneratedQuality(tmpDir, nil, patterns)
	require.Equal(t, 4, audit.SkillFiles)
	require.Equal(t, 3, audit.ReferenceFiles)
	require.Zero(t, audit.MicroFiles)
	require.Zero(t, audit.BrokenLinks)
	require.Zero(t, audit.BrokenAnchors)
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

	// 仅 2 个模块体量不足独立成页，无损内联至 SKILL.md 且仍保留消歧后缀、0 微文件。
	skillDoc := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.Contains(t, skillDoc, "**home (handler/home)**")
	assert.Contains(t, skillDoc, "**home (logic/home)**")
	assert.Contains(t, skillDoc, "`internal/handler/home`")
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "modules.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "reference.md"))
	require.Zero(t, skilloutput.AuditGeneratedQuality(tmpDir, nil, nil).MicroFiles)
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
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "entries.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "constraints.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "architecture.md"))
	require.NoFileExists(t, filepath.Join(tmpDir, "references", "reference.md"))
}

func TestGenerateSkillsProjectsEngineeringRulesAndReusableMethodsIntoInlineOrSplitOutputWithoutMicroFiles(t *testing.T) {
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

	// 小体量仓库（仅 1 条工程规则 + 2 个入口）确保工程规则无损内联且仅呈现 1 次，全部入口描述/签名零丢失且 0 微文件。
	skillMD := readGeneratedFile(t, outDir, "SKILL.md")
	combined := skillMD
	if entriesBytes, err := os.ReadFile(filepath.Join(outDir, "references", "entries.md")); err == nil {
		combined += "\n" + string(entriesBytes)
	}
	require.Contains(t, skillMD, "Login")
	require.Contains(t, skillMD, "internal/auth/login.go:2")
	require.Contains(t, skillMD, "Charge")
	require.Contains(t, skillMD, "禁止直接改生成代码")
	require.Contains(t, skillMD, "严禁手改 *_gen.go 文件")
	require.Equal(t, 1, strings.Count(skillMD, "禁止直接改生成代码"), "inlined architecture rule must not duplicate into constraints")
	require.Contains(t, combined, "func Login() error")
	require.Contains(t, combined, "func Charge() error")
	require.Contains(t, combined, "authenticates user credentials")
	require.Contains(t, combined, "charges customer invoice")
	require.NoFileExists(t, filepath.Join(outDir, "references", "reference.md"))
	require.NoFileExists(t, filepath.Join(outDir, "references", "project-spec.md"))
	require.NoFileExists(t, filepath.Join(outDir, "references", "business-methods.md"))
	assertNoBrokenMarkdownLinks(t, outDir)
	audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
	require.Zero(t, audit.MicroFiles)
	require.Zero(t, audit.BrokenLinks)
	require.Zero(t, audit.BrokenAnchors)
}
