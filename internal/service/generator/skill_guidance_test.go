package generator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestSkillTriggerDescriptionCoversProjectTaskSurface(t *testing.T) {
	profile := &domain.ProjectProfile{ProjectName: "inventory", Language: "go"}

	chinese := skillTriggerDescription("fallback", "zh-CN", profile)
	require.Contains(t, chinese, "inventory")
	require.Contains(t, chinese, "需求实现")
	require.Contains(t, chinese, "问题排查")
	require.Contains(t, chinese, "业务流程")
	require.Contains(t, chinese, "接口与数据契约")
	require.Contains(t, chinese, "项目规则")
	require.Contains(t, chinese, "工作流")
	require.Contains(t, chinese, "验证边界")
	require.NotContains(t, chinese, "inventory go")

	english := skillTriggerDescription("fallback", "en-US", profile)
	require.Contains(t, english, "inventory")
	require.Contains(t, english, "requirements")
	require.Contains(t, english, "debugging")
	require.Contains(t, english, "business flows")
	require.Contains(t, english, "APIs and data contracts")
	require.Contains(t, english, "project rules")
	require.Contains(t, english, "workflows")
	require.Contains(t, english, "verification boundaries")
	require.NotContains(t, english, "inventory go")
}

func TestBuildSkillTriggerDescriptionDifferentiatesLearnedDomainsAndOpenAIMetadata(t *testing.T) {
	billingProfile := &domain.ProjectProfile{
		ProjectName: "billing-engine",
		Language:    "go",
		Frameworks:  []string{"gRPC", "PostgreSQL"},
		Summary:     "billing-engine 服务负责订阅账期结算、发票冲红与分账对账。",
		KeyModules: []domain.ModuleInfo{
			{Name: "invoice", Path: "internal/logic/invoice", Description: "发票开具与冲红"},
			{Name: "reconcile", Path: "internal/logic/reconcile", Description: "渠道流水对账"},
		},
		BusinessMethods: []domain.BusinessMethod{
			{
				Name:          "SettleBillingCycle",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/logic/settlement/cycle.go:33"},
				Description:   "executes billing cycle settlement",
				Usage:         "账期自动结算",
				Function:      "func SettleBillingCycle() error",
				Prerequisites: "open billing cycle",
				Returns:       "error on settlement failure",
			},
		},
	}
	billingPatterns := []domain.Pattern{
		*domain.NewPattern("p1", "发票幂等冲红状态机", domain.CategoryBusiness),
		*domain.NewPattern("p2", "对账差异批次补偿约定", domain.CategoryBusiness),
	}

	searchProfile := &domain.ProjectProfile{
		ProjectName: "catalog-web",
		Language:    "typescript",
		Frameworks:  []string{"Vue"},
		Summary:     "负责商品检索筛选、库存徽标展示与购物车抽屉交互。",
		KeyModules: []domain.ModuleInfo{
			{Name: "facet-search", Path: "src/modules/facet-search"},
			{Name: "cart-drawer", Path: "src/modules/cart-drawer"},
		},
	}
	searchPatterns := []domain.Pattern{
		*domain.NewPattern("s1", "多维筛选参数防抖同步", domain.CategoryBusiness),
	}

	billingDescZh := buildSkillTriggerDescription("zh-CN", skillGuidanceContext{
		ProjectName: "billing-engine",
		Language:    "go",
		Profile:     billingProfile,
		Patterns:    billingPatterns,
	})
	searchDescZh := buildSkillTriggerDescription("zh-CN", skillGuidanceContext{
		ProjectName: "catalog-web",
		Language:    "typescript",
		Profile:     searchProfile,
		Patterns:    searchPatterns,
	})

	require.NotEqual(t, billingDescZh, searchDescZh)
	require.Contains(t, billingDescZh, "订阅账期结算")
	require.Contains(t, billingDescZh, "go/gRPC/PostgreSQL")
	require.Contains(t, billingDescZh, "invoice")
	require.Contains(t, billingDescZh, "发票幂等冲红状态机")
	require.NotContains(t, billingDescZh, ": ")

	require.Contains(t, searchDescZh, "typescript/Vue")
	require.Contains(t, searchDescZh, "facet-search")
	require.Contains(t, searchDescZh, "cart-drawer")
	require.NotContains(t, searchDescZh, "invoice")

	// 验证 Codex openai.yaml 同时获得动态区分度且 YAML 合法可解析。
	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "billing-engine", Language: "go"},
		SkillsCfg:  config.SkillsConfig{Target: "codex"},
	}
	svc := newGeneratorService(&mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) { return billingPatterns, nil },
	}, &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) { return billingProfile, nil },
	}, loader, cfg)
	outDir := t.TempDir()
	require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

	rawOpenAI, err := os.ReadFile(filepath.Join(outDir, "agents", "openai.yaml"))
	require.NoError(t, err)
	var parsed map[string]any
	require.NoError(t, yaml.Unmarshal(rawOpenAI, &parsed))
	iface, ok := parsed["interface"].(map[string]any)
	require.True(t, ok)
	shortDesc, _ := iface["short_description"].(string)
	require.Contains(t, shortDesc, "billing-engine")
	require.Contains(t, shortDesc, "go/gRPC/PostgreSQL")
	require.Contains(t, shortDesc, "invoice")
}

func TestBuildSkillTriggerDescriptionHandlesTemplateAndResourceOnlyProjectsAccurately(t *testing.T) {
	tplNav := &codegraph.Index{
		Unindexed: []string{
			"templates/service/bootstrap.tpl",
			"templates/service/config.tpl",
			"templates/gateway/routes.tmpl",
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			tplDesc := buildSkillTriggerDescription(locale, skillGuidanceContext{
				ProjectName: "scaffold-templates",
				Language:    "template",
				Profile:     &domain.ProjectProfile{ProjectName: "scaffold-templates"},
				Navigation:  tplNav,
			})
			require.Contains(t, tplDesc, "scaffold-templates")
			require.Contains(t, tplDesc, ".tmpl/.tpl")
			require.Contains(t, tplDesc, "templates/service")
			if locale == "zh-CN" {
				require.Contains(t, tplDesc, "模板维护")
				require.NotContains(t, tplDesc, "业务流程、接口与数据契约")
			} else {
				require.Contains(t, tplDesc, "template maintenance")
				require.NotContains(t, tplDesc, "business flows, APIs and data contracts")
			}

			resDesc := buildSkillTriggerDescription(locale, skillGuidanceContext{
				ProjectName:  "ops-handbook",
				ResourceOnly: true,
				Profile:      &domain.ProjectProfile{ProjectName: "ops-handbook"},
				RuleReferences: []RuleReference{
					{ID: "freeze", Name: "Release Freeze Policy", RouteTerms: []string{"hotfix"}},
				},
				WorkflowReferences: []WorkflowReference{
					{ID: "canary", Name: "Canary Rollout", RouteTerms: []string{"rollout"}},
				},
			})
			require.Contains(t, resDesc, "ops-handbook")
			require.Contains(t, resDesc, "Release Freeze Policy")
			require.Contains(t, resDesc, "Canary Rollout")
			if locale == "zh-CN" {
				require.Contains(t, resDesc, "不包含源码学习模式")
				require.NotContains(t, resDesc, "业务流程、接口与数据契约")
			} else {
				require.Contains(t, resDesc, "without learned source patterns")
				require.NotContains(t, resDesc, "business flows, APIs and data contracts")
			}
		})
	}

	// 端到端验证无画像纯模板目录在 GenerateSkills 时能通过就绪审计并产出准确模板描述。
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
	}
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "templates", "worker"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "templates", "worker", "main.tpl"), []byte("package worker\n"), 0o644))
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", "zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "scaffold-templates", RootPath: root},
		SkillsCfg:  config.SkillsConfig{Target: "codex"},
	}, nil, nil)
	outDir := filepath.Join(root, ".agents", "skills", "scaffold-templates-dev")
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
		NavigationIndex: tplNav,
		NavigationHash:  "tpl-nav-hash",
	}))
	skillDoc := readGeneratedFile(t, outDir, "SKILL.md")
	require.Contains(t, skillDoc, "**语言**: template")
	require.Contains(t, skillDoc, "模板维护")
	require.NotContains(t, skillDoc, "业务流程、接口与数据契约")
}

func TestSkillFrontmatterAndPatternTOCAnchorsSurviveSpecialCharsAndMergedCollisions(t *testing.T) {
	// 覆盖 [P1-1] 端到端同名入口消歧锚点、[P1-2] 连续 ## / 引号 / 冒号 YAML 不截断、[P1-4] >5 条非业务模式 TOC 有效锚点。
	patterns := make([]domain.Pattern, 0, 7)
	for i := 1; i <= 7; i++ {
		pat := domain.NewPattern(fmt.Sprintf("db-tx-%d", i), fmt.Sprintf("账单仓储事务约定 %d", i), domain.CategoryDatabase)
		pat.Confidence = 0.91
		pat.SetDescription(fmt.Sprintf("仓储写入事务保护规则 %d", i))
		pat.EvidenceLocations = []domain.PatternEvidenceLocation{
			{Path: fmt.Sprintf("internal/store/repo_%d.go", i), Line: 10 + i, Symbol: fmt.Sprintf("SaveRecord%d", i), Kind: "function"},
		}
		patterns = append(patterns, *pat)
	}

	profile := &domain.ProjectProfile{
		ProjectName: "billing",
		Language:    "go",
		Frameworks:  []string{"gRPC", "PostgreSQL"},
		Summary:     `billing 服务负责: 账期结算 "冲红" [对账] '幂等' ## 批处理流水。`,
		KeyModules:  []domain.ModuleInfo{{Name: "invoice", Path: "internal/logic/invoice"}},
		BusinessMethods: []domain.BusinessMethod{
			{
				Name:          "Validate",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/logic/invoice/create/create.go:4"},
				Description:   "invoice create precheck",
				Usage:         "before creating invoice",
				Type:          "domain",
				Function:      "func Validate() error",
				Prerequisites: "loaded create payload",
				Returns:       "error on invalid create request",
			},
			{
				Name:          "Validate",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/logic/invoice/refund/refund.go:4"},
				Description:   "invoice refund precheck",
				Usage:         "before refunding invoice",
				Type:          "domain",
				Function:      "func Validate() error",
				Prerequisites: "loaded refund payload",
				Returns:       "error on invalid refund request",
			},
			{
				Name:          "Validate",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/logic/invoice/void/void.go:4"},
				Description:   "invoice void precheck",
				Usage:         "before voiding invoice",
				Type:          "domain",
				Function:      "func Validate() error",
				Prerequisites: "loaded void payload",
				Returns:       "error on invalid void request",
			},
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(&mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) { return patterns, nil },
			}, &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return profile, nil },
			}, skills.NewLoaderForAgent("codex", locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "billing", Language: "go"},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			})
			outDir := t.TempDir()
			// GenerateSkills 内部执行 AuditReadiness（含 frontmatter YAML 解析 + 页内/跨页 #anchor 校验）。
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			skillText := readGeneratedFile(t, outDir, "SKILL.md")
			end := strings.Index(skillText[4:], "\n---\n")
			require.Greater(t, end, 0)
			var meta map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(skillText[4:4+end]), &meta))
			desc, _ := meta["description"].(string)
			require.Contains(t, desc, "批处理流水")
			require.Contains(t, desc, "go/gRPC/PostgreSQL")
			require.Contains(t, desc, "invoice")
			require.NotContains(t, desc, " # ")

			bmIndex := readGeneratedFile(t, outDir, "references", "business-methods.md")
			require.Contains(t, bmIndex, "#validate-create)")
			require.Contains(t, bmIndex, "#validate-refund)")
			require.Contains(t, bmIndex, "#validate-void)")
		})
	}
}

func TestExtractLearnedDomainTopicsFiltersFrontendAndScaffoldNoiseAndPrioritizesBusinessDomains(t *testing.T) {
	profile := &domain.ProjectProfile{
		ProjectName: "portal-console",
		Language:    "typescript",
		Frameworks:  []string{"Vue", "Vite"},
		KeyModules: []domain.ModuleInfo{
			{Name: "widgets", Path: "src/widgets", KeyMethods: []string{"submitData", "getList", "handleSubmit"}},
			{Name: "layout", Path: "src/layout", KeyMethods: []string{"initApp", "renderView"}},
			{Name: "user-list", Path: "src/views/user-list", KeyMethods: []string{"loadData"}},
			{Name: "constant", Path: "src/constant"},
			{Name: "svc", Path: "src/svc/common/utils/index.ts"},
			{Name: "billing", Path: "src/modules/billing/widgets/Summary.vue"},
			{Name: "quota-policy", Path: "src/modules/quota-policy"},
		},
		BusinessMethods: []domain.BusinessMethod{
			{
				Name:          "submitData",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "src/views/user-list/index.ts:12"},
				Description:   "submits form data",
				Usage:         "form submission",
				Function:      "function submitData()",
				Prerequisites: "form mounted",
				Returns:       "promise",
			},
			{
				Name:          "EvaluateQuotaThreshold",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "src/modules/quota-policy/eval.ts:30"},
				Description:   "evaluates quota threshold",
				Usage:         "quota enforcement",
				Function:      "function EvaluateQuotaThreshold()",
				Prerequisites: "loaded quota rules",
				Returns:       "evaluation decision",
			},
		},
	}
	patterns := []domain.Pattern{
		*domain.NewPattern("p1", "账期配额审批状态机", domain.CategoryBusiness),
		*domain.NewPattern("p2", "main common utils convention", domain.CategoryUtils),
	}

	topics := extractLearnedDomainTopics("portal-console", "typescript", profile, patterns, 6)
	for _, noise := range []string{"widgets", "layout", "submitData", "user-list", "constant", "svc", "common", "utils", "index", "main", "getList", "handleSubmit", "loadData"} {
		require.NotContains(t, topics, noise, "generic UI/scaffold token %q must be filtered", noise)
	}
	require.Contains(t, topics, "billing")
	require.Contains(t, topics, "quota-policy")
	require.Contains(t, topics, "账期配额审批状态机")
	require.ElementsMatch(t, []string{"quota-policy", "billing", "账期配额审批状态机"}, topics[:3], "top 3 topics should be pure high-distinctiveness business domains")

	// 验证同频度下纯业务域主题优先于带 UI 壳层后缀的主题（如 invoice-table）。
	tieBreakProfile := &domain.ProjectProfile{
		ProjectName: "ops-ui",
		Language:    "typescript",
		KeyModules: []domain.ModuleInfo{
			{Path: "src/views/invoice-table"},
			{Path: "src/modules/settlement"},
		},
	}
	tieBreakTopics := extractLearnedDomainTopics("ops-ui", "typescript", tieBreakProfile, nil, 2)
	require.Equal(t, []string{"settlement", "invoice-table"}, tieBreakTopics)
}

func TestSkillGuidancePreservesCompoundVersionTermsAndFiltersLowDistinctivenessWords(t *testing.T) {
	// 1. 复合词（如 VendorDB 8s、TLS 1.3）保持整体，绝不拆成孤立的 8s / 30s / 1.3。
	tokens := extractTechnicalIdentifierTokens("支持 MySQL / PostgreSQL / VendorDB 8s 三方言迁移与 TLS 1.3 握手，超时 30s 容忍 2x 重试")
	require.Contains(t, tokens, "VendorDB 8s")
	require.Contains(t, tokens, "TLS 1.3")
	require.NotContains(t, tokens, "8s")
	require.NotContains(t, tokens, "30s")
	require.NotContains(t, tokens, "2x")
	require.NotContains(t, tokens, "1.3")

	// 2. 低区分度词（system / include / copy / 8s）不得污染最终主题词与触发描述。
	profile := &domain.ProjectProfile{
		ProjectName: "ledger-engine",
		Language:    "go",
		KeyModules: []domain.ModuleInfo{
			{Name: "system", Path: "internal/system"},
			{Name: "include", Path: "pkg/include"},
			{Name: "copy", Path: "internal/copy"},
			{Name: "ledger", Path: "internal/ledger"},
		},
	}
	patterns := []domain.Pattern{
		*domain.NewPattern("p1", "VendorDB 8s 迁移方言兼容", domain.CategoryDatabase),
		*domain.NewPattern("p2", "system include copy convention", domain.CategoryUtils),
	}

	topics := extractLearnedDomainTopics("ledger-engine", "go", profile, patterns, 6)
	for _, banned := range []string{"system", "include", "copy", "8s"} {
		require.NotContains(t, topics, banned, "low-distinctiveness or split fragment %q must be filtered", banned)
	}
	require.Contains(t, topics, "ledger")
	foundCompound := false
	for _, topic := range topics {
		if strings.Contains(topic, "VendorDB 8s") {
			foundCompound = true
			break
		}
	}
	require.True(t, foundCompound, "compound term VendorDB 8s should be preserved intact in %v", topics)
}
