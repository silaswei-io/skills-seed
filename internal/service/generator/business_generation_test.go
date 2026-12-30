package generator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateSkillsFlattensManyBusinessRulesIntoSkillAndConstraintsReference(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			patterns := make([]domain.Pattern, 0, 32)
			for i := 0; i < 32; i++ {
				pattern := domain.NewPattern(fmt.Sprintf("rule-%02d", i), fmt.Sprintf("Rule %02d", i), domain.CategoryBusiness)
				pattern.SetDescription(fmt.Sprintf("Unique business boundary %02d: %s", i, strings.Repeat("source-backed detail ", 8)))
				pattern.SetRule(fmt.Sprintf("Reuse the verified entry for rule %02d", i))
				pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: fmt.Sprintf("internal/domain/rule_%02d.go", i), Line: 10}}
				patterns = append(patterns, *pattern)
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) { return patterns, nil },
			}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "test", Language: "go"},
			})
			output := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), output))

			// 不再生成 patterns/*.md、modules/*.md 碎片页或单文件 reference.md，业务约束收敛至 SKILL.md + references/constraints.md。
			require.NoDirExists(t, filepath.Join(output, "references", "patterns"))
			require.NoDirExists(t, filepath.Join(output, "references", "modules"))
			require.NoDirExists(t, filepath.Join(output, "references", "business-methods"))
			require.NoFileExists(t, filepath.Join(output, "references", "reference.md"))

			skillDoc := readGeneratedFile(t, output, "SKILL.md")
			constraintsDoc := readGeneratedFile(t, output, "references", "constraints.md")
			for _, pattern := range patterns {
				require.Contains(t, constraintsDoc, pattern.Name, "constraints.md must retain all learned patterns without dropping top-8 items")
			}
			require.Contains(t, skillDoc, "./references/constraints.md")
			assertNoBrokenMarkdownLinks(t, output)

			audit := skilloutput.AuditGeneratedQuality(output, nil, patterns)
			require.Zero(t, audit.MicroFiles)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

func TestGenerateSkillsInlinesReviewedBusinessRulesWithExactAnchors(t *testing.T) {
	patterns := []domain.Pattern{
		*domain.NewPattern("template-create", "证书模板创建校验", domain.CategoryBusiness),
		*domain.NewPattern("template-update", "证书模板更新保护", domain.CategoryBusiness),
		*domain.NewPattern("admin-login", "管理员登录契约", domain.CategoryBusiness),
	}
	patterns[0].EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/template/create.go", Line: 10}}
	patterns[1].EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/template/update.go", Line: 12}}
	patterns[2].EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/admin/login.go", Line: 8}}
	for i := range patterns {
		patterns[i].SetDescription(patterns[i].Name + " 的独立条件")
	}
	svc := newTestService(&mocks.MockPatternRepository{GetAllFn: func(context.Context) ([]domain.Pattern, error) {
		return patterns, nil
	}})
	output := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), output))

	skillDoc := readGeneratedFile(t, output, "SKILL.md")
	require.Contains(t, skillDoc, "证书模板创建校验")
	require.Contains(t, skillDoc, "internal/template/create.go:10")
	require.Contains(t, skillDoc, "证书模板更新保护")
	require.Contains(t, skillDoc, "管理员登录契约")
	require.Contains(t, skillDoc, "internal/admin/login.go:8")
	require.NoDirExists(t, filepath.Join(output, "references", "patterns"))
	require.NoDirExists(t, filepath.Join(output, "references", "modules"))
	assertNoBrokenMarkdownLinks(t, output)
}

func TestGenerateSkillsInlinesReviewedReusableCapabilityWithExactLocation(t *testing.T) {
	pattern := domain.NewPattern("sm9-encryption", "SM9 encryption capability", domain.CategoryUtils)
	pattern.SetDescription("Use the existing SM9 encryption entry for compatible ciphertext.")
	pattern.BusinessMethod = &domain.BusinessMethod{
		Name: "EncryptSM9", CodeLocation: domain.CodeLocation{CurrentLocation: "internal/crypto/sm9.go:20"},
		Description: "Encrypts data with the project's SM9 implementation.",
		Usage:       "SM9 加密、SM9 ciphertext、EncryptSM9",
		Type:        "common", Function: "func EncryptSM9(publicKey []byte, plaintext []byte) ([]byte, error)",
		Prerequisites: "SM9 public key", Returns: "ciphertext or an error",
	}
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/crypto/sm9.go", Line: 20, Symbol: "EncryptSM9", Kind: "function"}}
	svc := newTestService(&mocks.MockPatternRepository{GetAllFn: func(context.Context) ([]domain.Pattern, error) {
		return []domain.Pattern{*pattern}, nil
	}})
	output := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), output))

	skillDoc := readGeneratedFile(t, output, "SKILL.md")
	require.Contains(t, skillDoc, "SM9 加密")
	require.Contains(t, skillDoc, "EncryptSM9")
	require.Contains(t, skillDoc, "internal/crypto/sm9.go:20")
	// 仅 1 条入口契约不足独立成页，无损内联至 SKILL.md 以杜绝微文件。
	require.Contains(t, skillDoc, "func EncryptSM9(publicKey []byte, plaintext []byte) ([]byte, error)")
	require.Contains(t, skillDoc, "SM9 public key")
	require.NoFileExists(t, filepath.Join(output, "references", "entries.md"))
	require.NoFileExists(t, filepath.Join(output, "references", "reference.md"))
	require.NoFileExists(t, filepath.Join(output, "references", "business-methods.md"))
	assertNoBrokenMarkdownLinks(t, output)
	require.Zero(t, skilloutput.AuditGeneratedQuality(output, nil, []domain.Pattern{*pattern}).MicroFiles)
}

func TestGenerateSkillsMarksHighRiskBusinessPatternsInSkill(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			pattern := domain.NewPattern("resource-destroy", "Resource Destroy Command", domain.CategoryBusiness)
			pattern.Confidence = 0.9
			pattern.SetDescription("Destroy command deletes resource state and changes an external environment.")
			pattern.SetRule("Inspect destroy safeguards before changing this operation.")
			pattern.KnowledgeFlags = []string{domain.KnowledgeFlagOperationalRisk}
			pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{
				Path:   "tools/commands/destroy.ts",
				Line:   12,
				Symbol: "destroyResource",
				Kind:   "function",
			}}
			svc := newGeneratorService(&mocks.MockPatternRepository{
				GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
					return []domain.Pattern{*pattern}, nil
				},
			}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "ops", Language: "typescript"},
			})
			tmpDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

			skillDoc := readGeneratedFile(t, tmpDir, "SKILL.md")
			require.Contains(t, skillDoc, "Resource Destroy Command")
			require.Contains(t, skillDoc, "tools/commands/destroy.ts:12")
			if locale == "zh-CN" {
				require.Contains(t, skillDoc, "**[高风险]**")
			} else {
				require.Contains(t, skillDoc, "**[High-Risk]**")
			}
			require.NoDirExists(t, filepath.Join(tmpDir, "references", "modules"))
			assertNoBrokenMarkdownLinks(t, tmpDir)
		})
	}
}

func TestGenerateSkillsDoesNotProjectLegacyProfileUtilities(t *testing.T) {
	pattern := domain.NewPattern("sm4-gcm-encrypt-decrypt", "SM4-GCM加解密", domain.CategoryBusiness)
	pattern.Confidence = 0.92
	pattern.SetDescription("使用国密SM4算法的GCM模式进行对称加密和解密")
	pattern.SetRule("复用已学习的SM4-GCM加解密规则")
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{
		Path:   "pkg/crypto/sm4gcm/sm4gcm.go",
		Symbol: "Encrypt",
		Kind:   "function",
	}}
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
				Summary:     "profile",
				CommonUtils: []domain.UtilityFunction{
					{
						Name:        "SM4Encrypt",
						File:        "pkg/crypto/sm4gcm/sm4gcm.go",
						Signature:   "func SM4Encrypt(key []byte, plaintext []byte) ([]byte, error)",
						Description: "encrypts data",
					},
					{
						Name:        "FormatFileSize",
						File:        "pkg/utils/utils.go",
						Signature:   "func FormatFileSize(sizeBytes int) string",
						Description: "formats file size",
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

	require.NoFileExists(t, filepath.Join(tmpDir, "references", "common-utils.md"))
	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.NotContains(t, skill, "./references/common-utils.md")
	assert.NotContains(t, skill, "FormatFileSize")
	assertNoBrokenMarkdownLinks(t, tmpDir)
}

func TestGenerateSkills_SkipsEmptyBusinessMethodDetails(t *testing.T) {
	pattern := domain.NewPattern("p1", "Business Flow", domain.CategoryBusiness)
	pattern.Confidence = 0.9
	pattern.SetDescription("Use the existing business flow")
	pattern.SetRule("Reuse the documented flow")
	pattern.SetBusinessMethod(&domain.BusinessMethod{})
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*pattern}, nil
		},
	}

	svc := newTestService(mockPattern)
	tmpDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	assert.NotContains(t, skill, "## 核心复用入口")
	assert.NotContains(t, skill, "```go\n\n```")
	assertNoBrokenMarkdownLinks(t, tmpDir)
}

func TestGenerateSkills_InlinesSameNameEntriesWithDistinctSourceLocations(t *testing.T) {
	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(ctx context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*domain.NewPattern("p1", "Business Rule", domain.CategoryBusiness)}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "backend",
				Language:    "go",
				Summary:     "Profile-backed project overview",
				BusinessMethods: []domain.BusinessMethod{
					{
						Name:          "Run",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "cmd/server.go:20"},
						Description:   "starts the server",
						Usage:         "server startup",
						Function:      "func (s *Server) Run(ctx context.Context) error",
						Prerequisites: "initialized server dependencies",
						Returns:       "an error when startup fails",
						Type:          "domain",
					},
					{
						Name:          "Run",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/plugin/vpn/run.go:12"},
						Description:   "runs VPN plugin command",
						Usage:         "VPN plugin execution",
						Function:      "func (p *Plugin) Run(ctx context.Context) error",
						Prerequisites: "initialized VPN plugin",
						Returns:       "an error when plugin execution fails",
						Type:          "domain",
					},
				},
			}, nil
		},
	}
	svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "backend"},
	})
	tmpDir := t.TempDir()

	require.NoError(t, svc.GenerateSkills(context.Background(), tmpDir))

	skill := readGeneratedFile(t, tmpDir, "SKILL.md")
	combined := skill
	if entriesBytes, err := os.ReadFile(filepath.Join(tmpDir, "references", "entries.md")); err == nil {
		combined += "\n" + string(entriesBytes)
	}
	assert.Contains(t, skill, "cmd/server.go:20")
	assert.Contains(t, skill, "internal/plugin/vpn/run.go:12")
	assert.Contains(t, combined, "internal/plugin/vpn")
	assert.Contains(t, combined, "func (p *Plugin) Run(ctx context.Context) error")
	assert.Contains(t, combined, "runs VPN plugin command")
	require.NoDirExists(t, filepath.Join(tmpDir, "references", "business-methods"))
	assertNoBrokenMarkdownLinks(t, tmpDir)
	require.Zero(t, skilloutput.AuditGeneratedQuality(tmpDir, nil, nil).MicroFiles)
}

func TestGenerateSkillsSplitsSubstantialEntriesIntoEntriesReferenceWithoutMicroFiles(t *testing.T) {
	methods := make([]domain.BusinessMethod, 0, 18)
	for i := 0; i < 18; i++ {
		methods = append(methods, domain.BusinessMethod{
			Name:          fmt.Sprintf("HandleTask%02d", i),
			CodeLocation:  domain.CodeLocation{CurrentLocation: fmt.Sprintf("internal/tasks/task_%02d.go:15", i)},
			Description:   fmt.Sprintf("Executes workflow step %02d with strict validation", i),
			Usage:         fmt.Sprintf("Reuse HandleTask%02d instead of duplicating task step %02d", i, i),
			Function:      fmt.Sprintf("func HandleTask%02d(ctx context.Context, id string) error", i),
			Prerequisites: "initialized task context",
			Returns:       "error when validation or persistence fails",
			Type:          "domain",
		})
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(ctx context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:     "worker",
				Language:        "go",
				Summary:         "Task orchestration service",
				BusinessMethods: methods,
			}, nil
		},
	}
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(&mocks.MockPatternRepository{}, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "worker", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, "./references/entries.md")
			require.NotContains(t, skillMD, "./references/reference.md")

			entriesMD := readGeneratedFile(t, outDir, "references", "entries.md")
			for _, m := range methods {
				require.Contains(t, entriesMD, m.Function)
			}
			assertNoBrokenMarkdownLinks(t, outDir)
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.MicroFiles)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}
