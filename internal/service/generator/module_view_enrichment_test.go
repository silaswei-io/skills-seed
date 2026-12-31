package generator

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestModulePageCrossCategoryReferencesAndAnchorsBilingual(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	bizPat := domain.NewPattern("biz-operatelog", "操作审计日志中间件（批量/异步写入）", domain.CategoryBusiness)
	bizPat.ScopePath = "server/middleware"
	bizPat.UpdatedAt = fixedTime
	bizPat.SetDescription("OperateLogMiddleware.Handle 拦截响应并记录审计日志。")
	bizPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/operatelogmiddleware.go", Line: 144, Symbol: "RecordLog", Kind: "method"},
	}
	bizPat.BusinessMethod = &domain.BusinessMethod{
		Name:          "RecordLog",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "server/middleware/operatelogmiddleware.go:144"},
		Description:   "records operate audit log",
		Usage:         "audit logging",
		Type:          "domain",
		Function:      "func (m *OperateLogMiddleware) RecordLog()",
		Prerequisites: "audit store ready",
		Returns:       "none",
	}

	mwAppAccess := domain.NewPattern("mw-appaccess", "开放接口 AppAccessAuth 签名校验中间件", domain.CategoryMiddleware)
	mwAppAccess.ScopePath = "server/middleware"
	mwAppAccess.UpdatedAt = fixedTime
	mwAppAccess.SetDescription("AppAccessAuthMiddleware.Handle 校验签名、防重放与 IP 白名单，这段正文不应复制到模块页。")
	mwAppAccess.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/appaccessauthmiddleware.go", Line: 48, Symbol: "Handle", Kind: "method"},
		{Path: "server/middleware/appaccessauthmiddleware.go", Line: 35, Symbol: "AppAccessAuthMiddleware", Kind: "struct"},
	}

	mwAuthX := domain.NewPattern("mw-authx", "AuthX 鉴权链（JWT+Casbin+数据权限）", domain.CategoryMiddleware)
	mwAuthX.ScopePath = "server/middleware"
	mwAuthX.UpdatedAt = fixedTime
	mwAuthX.KnowledgeFlags = []string{domain.KnowledgeFlagOperationalRisk}
	mwAuthX.SetDescription("AuthXMiddleware.Handle 校验 JWT 与 Casbin 权限。")
	mwAuthX.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/authxmiddleware.go", Line: 92, Symbol: "Handle", Kind: "method"},
		{Path: "server/middleware/authxmiddleware.go", Line: 49, Symbol: "AuthXMiddleware", Kind: "struct"},
	}

	utilPat := domain.NewPattern("util-ctx", "Middleware Context Helper", domain.CategoryUtils)
	utilPat.ScopePath = "server/middleware"
	utilPat.UpdatedAt = fixedTime
	utilPat.SetDescription("Reads request trace context helper.")
	utilPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/context_helper.go", Line: 18, Symbol: "TraceContextFromRequest", Kind: "function"},
	}

	errPat := domain.NewPattern("err-mw", "Middleware Unified Error Response", domain.CategoryError)
	errPat.ScopePath = "server/middleware"
	errPat.UpdatedAt = fixedTime
	errPat.SetDescription("Maps auth errors to unified JSON envelope.")
	errPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/error_mapper.go", Line: 22, Symbol: "WriteAuthError", Kind: "function"},
	}

	staleOther := domain.NewPattern("stale-mw", "Deprecated Legacy Filter", domain.CategoryMiddleware)
	staleOther.ScopePath = "server/middleware"
	staleOther.Status = domain.PatternStatusStale
	staleOther.StaleReason = "signature retained"
	staleOther.UpdatedAt = fixedTime
	staleOther.SetDescription("Stale non-business pattern must not be cross-referenced.")
	staleOther.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/legacy_filter.go", Line: 10, Symbol: "LegacyFilter", Kind: "function"},
	}

	differentDir := domain.NewPattern("mw-other-dir", "I18n Header Middleware", domain.CategoryMiddleware)
	differentDir.ScopePath = "server/svc/i18n"
	differentDir.UpdatedAt = fixedTime
	differentDir.SetDescription("Parses Accept-Language header.")
	differentDir.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/svc/i18n/middleware.go", Line: 12, Symbol: "I18nMiddleware", Kind: "struct"},
	}

	allPatterns := []domain.Pattern{*bizPat, *mwAppAccess, *mwAuthX, *utilPat, *errPat, *staleOther, *differentDir}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(&mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) { return allPatterns, nil },
			}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "core-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			moduleMD := readGeneratedFile(t, outDir, "references", "modules", "server-middleware.md")
			skillMD := readGeneratedFile(t, outDir, "SKILL.md")

			// 1. 主正文保留 business 模式，不复制非 business 正文描述。
			require.Contains(t, moduleMD, "### 操作审计日志中间件（批量/异步写入）")
			require.NotContains(t, moduleMD, "这段正文不应复制到模块页")

			// 2. 同目录活跃非 business 模式生成 1 行紧凑交叉引用，且跳过泛化动词 Handle 展示高区分度符号。
			require.Contains(t, moduleMD, "AppAccessAuthMiddleware")
			require.Contains(t, moduleMD, "AuthXMiddleware")
			require.Contains(t, moduleMD, "server/middleware/appaccessauthmiddleware.go:48")
			require.Contains(t, moduleMD, "server/middleware/authxmiddleware.go:92")
			require.Contains(t, moduleMD, "`[operational_risk]`")
			require.Contains(t, moduleMD, "../patterns/utils.md#middleware-context-helper")
			require.NotContains(t, moduleMD, "Deprecated Legacy Filter")
			require.NotContains(t, moduleMD, "I18n Header Middleware")

			if locale == "zh-CN" {
				require.Contains(t, moduleMD, "## 同目录其他已学模式")
				require.Contains(t, moduleMD, "../patterns/middleware.md#可复用解决方案")
				require.Contains(t, moduleMD, "../patterns/error.md#可复用解决方案")
				require.Contains(t, skillMD, "**[高风险]**")
			} else {
				require.Contains(t, moduleMD, "## Other Learned Patterns In This Directory")
				require.Contains(t, moduleMD, "../patterns/middleware.md#reusable-solutions")
				require.Contains(t, moduleMD, "../patterns/error.md#reusable-solutions")
				require.Contains(t, skillMD, "**[high-risk]**")
			}

			// 3. 外层 SKILL.md 模块检索表自然吸收跨分类高区分度信号（按高风险优先、受配额约束）。
			require.Contains(t, skillMD, "AuthXMiddleware")
			require.Contains(t, skillMD, "WriteAuthError")

			// 4. Readiness 与质量体检均为 0/0 断链断锚。
			require.NoError(t, skilloutput.AuditReadiness(outDir, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/modules/server-middleware.md", "references/patterns/middleware.md", "references/patterns/utils.md", "references/patterns/error.md"},
			}))
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, allPatterns)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

func TestModulePageCodeGraphUncoveredSubpackagesFlatFilesAndMultiLanguageSafety(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 模块 1：多直属子包模块（2 个已覆盖子包 + 12 个未覆盖子包，触发 10 行上限与 2 行省略提示；并验证独立子模块不被父模块重复列出）。
	logicBiz := domain.NewPattern("biz-hsm", "密码机设备生命周期管理入口", domain.CategoryBusiness)
	logicBiz.ScopePath = "plugins/kmc/logic"
	logicBiz.UpdatedAt = fixedTime
	logicBiz.SetDescription("hsmdevice 管理密码机上架下架。")
	logicBiz.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "plugins/kmc/logic/hsmdevice/online.go", Line: 20, Symbol: "HsmDeviceOnline", Kind: "method"},
	}

	logicRel := domain.NewPattern("api-syscert", "系统证书导入契约", domain.CategoryAPI)
	logicRel.ScopePath = "plugins/kmc/logic"
	logicRel.UpdatedAt = fixedTime
	logicRel.SetDescription("systemcert 校验系统证书导入。")
	logicRel.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "plugins/kmc/logic/systemcert/import.go", Line: 15, Symbol: "ImportIssuedCert", Kind: "method"},
	}

	// 独立子模块：应归属自己，不得在父模块 plugins/kmc/logic 中被当成未覆盖子包重复展示。
	childBiz := domain.NewPattern("biz-child", "独立子域定时同步", domain.CategoryBusiness)
	childBiz.ScopePath = "plugins/kmc/logic/dedicated"
	childBiz.UpdatedAt = fixedTime
	childBiz.SetDescription("独立子模块定时同步逻辑。")
	childBiz.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "plugins/kmc/logic/dedicated/sync.go", Line: 10, Symbol: "DedicatedSync", Kind: "function"},
	}

	// 模块 2：扁平目录模块（Go + TS + Python + Rust + Vue + 含反引号与链接注入字符的多语言未覆盖入口）。
	flatBiz := domain.NewPattern("biz-flat", "Audit Pipeline Entry", domain.CategoryBusiness)
	flatBiz.ScopePath = "server/middleware"
	flatBiz.UpdatedAt = fixedTime
	flatBiz.SetDescription("OperateLogMiddleware records audit trails.")
	flatBiz.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/operatelogmiddleware.go", Line: 30, Symbol: "OperateLogMiddleware", Kind: "struct"},
	}

	flatRel := domain.NewPattern("mw-flat", "AppAccessAuth Sign Verify", domain.CategoryMiddleware)
	flatRel.ScopePath = "server/middleware"
	flatRel.UpdatedAt = fixedTime
	flatRel.SetDescription("Validates open API signatures.")
	flatRel.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/appaccessauthmiddleware.go", Line: 35, Symbol: "AppAccessAuthMiddleware", Kind: "struct"},
	}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "plugins/kmc/logic/hsmdevice/online.go", Language: "go"},
			{Path: "plugins/kmc/logic/systemcert/import.go", Language: "go"},
			{Path: "plugins/kmc/logic/dedicated/sync.go", Language: "go"},
			{Path: "plugins/kmc/logic/dedicated/extra.go", Language: "go"},
			{Path: "plugins/kmc/logic/connverify/kmc_signature.go", Language: "go"},
			{Path: "plugins/kmc/logic/keyops/consume.go", Language: "go"},
			{Path: "plugins/kmc/logic/keyops/extend.go", Language: "go"},
			{Path: "server/middleware/operatelogmiddleware.go", Language: "go"},
			{Path: "server/middleware/appaccessauthmiddleware.go", Language: "go"},
			{Path: "server/middleware/authappmiddleware.go", Language: "go"},
			{Path: "server/middleware/authappmiddleware_test.go", Language: "go"},
			{Path: "server/middleware/generated_gen.go", Language: "go"},
			{Path: "server/middleware/token_verifier.ts", Language: "typescript"},
			{Path: "server/middleware/rate_guard.py", Language: "python"},
			{Path: "server/middleware/key_store.rs", Language: "rust"},
			{Path: "server/middleware/AuthModal.vue", Language: "vue"},
			{Path: "server/middleware/evil`[bad](missing.md)`.ts", Language: "typescript"},
		},
		Nodes: []codegraph.Node{
			// 已覆盖子包与独立子模块
			{ID: "hsm1", Kind: "struct", Name: "HsmDeviceOnline", Path: "plugins/kmc/logic/hsmdevice/online.go", Line: 10, Exported: true, CrossFileInDegree: 4},
			{ID: "sys1", Kind: "struct", Name: "ImportIssuedCert", Path: "plugins/kmc/logic/systemcert/import.go", Line: 10, Exported: true, CrossFileInDegree: 4},
			{ID: "ded1", Kind: "function", Name: "DedicatedExtra", Path: "plugins/kmc/logic/dedicated/extra.go", Line: 10, Exported: true, CrossFileInDegree: 9},
			// 高热度未覆盖子包 connverify / keyops（含同文件构造工厂与同名方法，验证折叠回本体）
			{ID: "cv-s", Kind: "struct", Name: "KmcSignature", Path: "plugins/kmc/logic/connverify/kmc_signature.go", Line: 10, Exported: true, CrossFileInDegree: 3},
			{ID: "cv-n", Kind: "function", Name: "NewKmcSignature", Path: "plugins/kmc/logic/connverify/kmc_signature.go", Line: 18, Exported: true, CrossFileInDegree: 2},
			{ID: "cv-m", Kind: "method", Name: "KmcSignature", Parent: "KmcSignature", ParentKind: "struct", Path: "plugins/kmc/logic/connverify/kmc_signature.go", Line: 25, Exported: true, CrossFileInDegree: 3},
			{ID: "ko-s", Kind: "struct", Name: "Consume", Path: "plugins/kmc/logic/keyops/consume.go", Line: 10, Exported: true, CrossFileInDegree: 5},
			{ID: "ko-n", Kind: "function", Name: "NewConsume", Path: "plugins/kmc/logic/keyops/consume.go", Line: 18, Exported: true, CrossFileInDegree: 2},
			{ID: "ko-e", Kind: "struct", Name: "Extend", Path: "plugins/kmc/logic/keyops/extend.go", Line: 10, Exported: true, CrossFileInDegree: 4},
			// 扁平目录未覆盖 Go 文件：NewAuthAppMiddleware 具有 crossFileInDegree=2，必须折叠回 AuthAppMiddleware
			{ID: "aa-s", Kind: "struct", Name: "AuthAppMiddleware", Path: "server/middleware/authappmiddleware.go", Line: 10, Exported: true},
			{ID: "aa-n", Kind: "function", Name: "NewAuthAppMiddleware", Path: "server/middleware/authappmiddleware.go", Line: 14, Exported: true, CrossFileInDegree: 2},
			{ID: "aa-h", Kind: "method", Name: "Handle", Parent: "AuthAppMiddleware", ParentKind: "struct", Path: "server/middleware/authappmiddleware.go", Line: 20, Exported: true, CrossFileInDegree: 1},
			// 测试与生成文件（应被过滤）
			{ID: "t1", Kind: "function", Name: "TestAuthApp", Path: "server/middleware/authappmiddleware_test.go", Line: 5, Exported: true, CrossFileInDegree: 10},
			{ID: "g1", Kind: "struct", Name: "GeneratedStub", Path: "server/middleware/generated_gen.go", Line: 5, Exported: true, CrossFileInDegree: 10},
			// 多语言入口 + 反引号对抗样本
			{ID: "ts-c", Kind: "class", Name: "TokenVerifier", Path: "server/middleware/token_verifier.ts", Line: 5, Exported: true},
			{ID: "ts-f", Kind: "function", Name: "createTokenVerifier", Path: "server/middleware/token_verifier.ts", Line: 20, Exported: true, CrossFileInDegree: 3},
			{ID: "py-c", Kind: "class", Name: "RateGuard", Path: "server/middleware/rate_guard.py", Line: 4, Exported: true, CrossFileInDegree: 2},
			{ID: "rs-s", Kind: "struct", Name: "KeyStore", Path: "server/middleware/key_store.rs", Line: 4, Exported: true, CrossFileInDegree: 2},
			{ID: "vue-c", Kind: "component", Name: "AuthModal", Path: "server/middleware/AuthModal.vue", Line: 1, Exported: true, CrossFileInDegree: 1},
			{ID: "ev-f", Kind: "function", Name: "Parse`[evil](missing-sym.md)`", Path: "server/middleware/evil`[bad](missing.md)`.ts", Line: 2, Exported: true, CrossFileInDegree: 1},
		},
	}

	// 再追加 10 个未覆盖子包（使未覆盖子包总数达 12 > 上限 10），验证稳定截断与省略提示。
	for i := 0; i < 10; i++ {
		sub := fmt.Sprintf("sub%02d", i)
		p := fmt.Sprintf("plugins/kmc/logic/%s/entry.go", sub)
		nav.Files = append(nav.Files, codegraph.File{Path: p, Language: "go"})
		nav.Nodes = append(nav.Nodes, codegraph.Node{
			ID:                fmt.Sprintf("sub-n-%02d", i),
			Kind:              "struct",
			Name:              fmt.Sprintf("SubEntry%02d", i),
			Path:              p,
			Line:              10,
			Exported:          true,
			CrossFileInDegree: 1,
		})
	}

	patterns := []domain.Pattern{*logicBiz, *logicRel, *childBiz, *flatBiz, *flatRel}
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			builder := newPlanBuilder(skills.NewLoader(locale))
			outDir := t.TempDir()
			snapshot := verifiedKnowledgeSnapshot{
				RenderProfile: &domain.ProjectProfile{ProjectName: "multi-demo", Language: "go"},
				Patterns:      patterns,
			}
			plan, err := builder.Build(outDir, snapshot, generationSummary{}, PlanOptions{
				ProjectName: "multi-demo",
				Language:    "go",
				Navigation:  nav,
			})
			require.NoError(t, err)
			require.NoError(t, skillgen.NewRenderer(skills.NewLoader(locale)).Render(context.Background(), plan))

			logicMD := readGeneratedFile(t, outDir, "references", "modules", "plugins-kmc-logic.md")
			flatMD := readGeneratedFile(t, outDir, "references", "modules", "server-middleware.md")
			childMD := readGeneratedFile(t, outDir, "references", "modules", "plugins-kmc-logic-dedicated.md")
			skillMD := readGeneratedFile(t, outDir, "SKILL.md")

			// 1. 多子包模式：已覆盖子包与独立子模块被排除；connverify/ 与 keyops/ 精确呈现核心符号及相对文件；超出 10 行被截断并展示省略提示。
			require.Contains(t, logicMD, "`connverify/`")
			require.Contains(t, logicMD, "`KmcSignature`")
			require.Contains(t, logicMD, "`kmc_signature.go`")
			require.NotContains(t, logicMD, "NewKmcSignature")
			require.Contains(t, logicMD, "`keyops/`")
			require.Contains(t, logicMD, "`Consume`")
			require.Contains(t, logicMD, "`Extend`")
			require.NotContains(t, logicMD, "NewConsume")
			require.NotContains(t, logicMD, "`hsmdevice/`")
			require.NotContains(t, logicMD, "`systemcert/`")
			require.NotContains(t, logicMD, "`dedicated/`")
			require.Contains(t, childMD, "`extra.go`")
			require.Contains(t, childMD, "`DedicatedExtra`")
			if locale == "zh-CN" {
				require.Contains(t, logicMD, "## 未覆盖子包与导出入口（CodeGraph）")
				require.Contains(t, logicMD, "另有 2 个未覆盖子包已省略")
				require.Contains(t, flatMD, "## 未覆盖导出入口（CodeGraph）")
			} else {
				require.Contains(t, logicMD, "## Uncovered Subpackages And Exported Entries (CodeGraph)")
				require.Contains(t, logicMD, "2 more uncovered subpackages omitted")
				require.Contains(t, flatMD, "## Uncovered Exported Entries (CodeGraph)")
			}

			// 2. 扁平目录模式：已覆盖文件去重；测试与生成文件过滤；构造工厂折叠回主类型；多语言入口与反引号安全渲染。
			require.Contains(t, flatMD, "`authappmiddleware.go` — `AuthAppMiddleware`")
			require.NotContains(t, flatMD, "NewAuthAppMiddleware")
			require.NotContains(t, flatMD, "TestAuthApp")
			require.NotContains(t, flatMD, "GeneratedStub")
			require.Contains(t, flatMD, "`token_verifier.ts` — `TokenVerifier`")
			require.NotContains(t, flatMD, "createTokenVerifier")
			require.Contains(t, flatMD, "`rate_guard.py` — `RateGuard`")
			require.Contains(t, flatMD, "`key_store.rs` — `KeyStore`")
			require.Contains(t, flatMD, "`AuthModal.vue` — `AuthModal`")
			require.Contains(t, flatMD, "``evil`[bad](missing.md)`.ts``")
			require.Contains(t, flatMD, "`` Parse`[evil](missing-sym.md)` ``")

			// 3. 外层 SKILL.md 吸收未覆盖关键子包与核心导出入口。
			require.Contains(t, skillMD, "keyops/")
			require.Contains(t, skillMD, "connverify/")
			require.Contains(t, skillMD, "TokenVerifier")

			// 4. 全目录通过 AuditReadiness 且 0/0 断链断锚。
			require.NoError(t, skilloutput.AuditReadiness(outDir, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/modules/plugins-kmc-logic.md", "references/modules/server-middleware.md"},
			}))
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, patterns)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

func TestOuterSkillModuleRetrievalWidthBudgetControl(t *testing.T) {
	module := businessModuleGroup{
		Slug:       "plugins-kmc-logic",
		Title:      "plugins/kmc/logic",
		SourcePath: "plugins/kmc/logic",
		Items: []patternRenderModel{
			{Pattern: *domain.NewPattern("b1", "密码机设备全生命周期上下架与心跳自检管理入口", domain.CategoryBusiness), HighRiskOperational: true},
			{Pattern: *domain.NewPattern("b2", "导入签发系统通信证书的多重链完整性校验流程", domain.CategoryBusiness)},
			{Pattern: *domain.NewPattern("b3", "设备初始化与硬件密码卡组件自检编排入口", domain.CategoryBusiness)},
		},
		RelatedPatterns: []moduleRelatedPattern{
			{Name: "OpenAPI Signature Auth", Category: "middleware", PrimarySymbol: "AppAccessAuthMiddleware"},
			{Name: "Tenant RBAC Guard", Category: "middleware", PrimarySymbol: "AuthXMiddleware"},
			{Name: "Third Extra Pattern", Category: "api", PrimarySymbol: "ShouldNotOverflowWidth"},
		},
		UncoveredIndex: moduleCodeGraphIndex{
			BySubpackage: true,
			Entries: []moduleCodeGraphEntry{
				{Label: "keyops/", IsSubpackage: true, SignalToken: "keyops/"},
				{Label: "connverify/", IsSubpackage: true, SignalToken: "connverify/"},
				{Label: "very_long_extra_subpackage_name/", IsSubpackage: true, SignalToken: "very_long_extra_subpackage_name/"},
			},
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			sig := summarizeModuleSignals(module, locale)
			require.NotEmpty(t, sig)
			require.NotContains(t, sig, "\n")
			require.NotContains(t, sig, "|")
			require.NotContains(t, sig, "`")

			body := strings.TrimPrefix(sig, "**[高风险]** ")
			body = strings.TrimPrefix(body, "**[high-risk]** ")
			require.LessOrEqual(t, displayWidth(body), maxModuleSignalTotalWidth+10, "signal cell width must stay tightly bounded: %q", sig)
			require.NotContains(t, sig, "ShouldNotOverflowWidth")
			require.NotContains(t, sig, "very_long_extra_subpackage_name/")
		})
	}
}

func TestModuleEnrichmentByteDeterministicAcrossRepeatedRuns(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	pBiz := domain.NewPattern("b1", "Core Middleware Audit", domain.CategoryBusiness)
	pBiz.ScopePath = "server/middleware"
	pBiz.UpdatedAt = fixedTime
	pBiz.SetDescription("Records operation audit logs.")
	pBiz.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/operatelog.go", Line: 10, Symbol: "RecordLog", Kind: "method"},
	}
	pMW1 := domain.NewPattern("m1", "AppAccessAuth Sign Verify", domain.CategoryMiddleware)
	pMW1.ScopePath = "server/middleware"
	pMW1.UpdatedAt = fixedTime
	pMW1.SetDescription("Checks API signature.")
	pMW1.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/appaccess.go", Line: 20, Symbol: "AppAccessAuthMiddleware", Kind: "struct"},
	}
	pMW2 := domain.NewPattern("m2", "AuthX Chain", domain.CategoryMiddleware)
	pMW2.ScopePath = "server/middleware"
	pMW2.UpdatedAt = fixedTime
	pMW2.SetDescription("Checks JWT and Casbin.")
	pMW2.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "server/middleware/authx.go", Line: 25, Symbol: "AuthXMiddleware", Kind: "struct"},
	}

	navA := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "server/middleware/operatelog.go", Language: "go"},
			{Path: "server/middleware/appaccess.go", Language: "go"},
			{Path: "server/middleware/authx.go", Language: "go"},
			{Path: "server/middleware/authapp.go", Language: "go"},
			{Path: "server/middleware/webcheck.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Kind: "struct", Name: "AuthAppMiddleware", Path: "server/middleware/authapp.go", Line: 10, Exported: true, CrossFileInDegree: 3},
			{ID: "n2", Kind: "struct", Name: "WebCheckMiddleware", Path: "server/middleware/webcheck.go", Line: 10, Exported: true, CrossFileInDegree: 2},
		},
	}
	// 反向打乱输入顺序验证 100% 字节级确定性。
	navB := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "server/middleware/webcheck.go", Language: "go"},
			{Path: "server/middleware/authapp.go", Language: "go"},
			{Path: "server/middleware/authx.go", Language: "go"},
			{Path: "server/middleware/appaccess.go", Language: "go"},
			{Path: "server/middleware/operatelog.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n2", Kind: "struct", Name: "WebCheckMiddleware", Path: "server/middleware/webcheck.go", Line: 10, Exported: true, CrossFileInDegree: 2},
			{ID: "n1", Kind: "struct", Name: "AuthAppMiddleware", Path: "server/middleware/authapp.go", Line: 10, Exported: true, CrossFileInDegree: 3},
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			renderAll := func(pats []domain.Pattern, nav *codegraph.Index) map[string][]byte {
				outDir := t.TempDir()
				ranked := rankPatternsForGeneration(pats, map[string]domain.PatternInsight{})
				builder := newPlanBuilder(skills.NewLoader(locale))
				snapshot := verifiedKnowledgeSnapshot{
					RenderProfile: &domain.ProjectProfile{ProjectName: "det-demo", Language: "go", GeneratedAt: "2026-06-01 12:00:00"},
					Patterns:      ranked,
				}
				plan, err := builder.Build(outDir, snapshot, generationSummary{}, PlanOptions{
					ProjectName: "det-demo",
					Language:    "go",
					Navigation:  nav,
				})
				require.NoError(t, err)
				require.NoError(t, skillgen.NewRenderer(skills.NewLoader(locale)).Render(context.Background(), plan))

				audit := skilloutput.AuditGeneratedQuality(outDir, nil, pats)
				require.Zero(t, audit.BrokenLinks)
				require.Zero(t, audit.BrokenAnchors)

				files := make(map[string][]byte)
				err = filepath.WalkDir(outDir, func(path string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil || d.IsDir() {
						return walkErr
					}
					rel, relErr := filepath.Rel(outDir, path)
					if relErr != nil {
						return relErr
					}
					raw, readErr := os.ReadFile(path)
					if readErr != nil {
						return readErr
					}
					files[filepath.ToSlash(rel)] = raw
					return nil
				})
				require.NoError(t, err)
				return files
			}

			first := renderAll([]domain.Pattern{*pBiz, *pMW1, *pMW2}, navA)
			second := renderAll([]domain.Pattern{*pMW2, *pBiz, *pMW1}, navB)
			require.Equal(t, first, second, "repeated runs with shuffled input must produce byte-identical outputs")
		})
	}
}

func TestBlindReviewP1_1_SanitizeModuleSignalTermPreventsBacktickSynthesizedLinks(t *testing.T) {
	require.Equal(t, "Tag [v1] (legacy)", sanitizeModuleSignalTerm("Tag `[v1]`(legacy)"))
	require.Equal(t, "Header [X-Auth] (optional)", sanitizeModuleSignalTerm("Header `[X-Auth]`(optional)"))
	require.Equal(t, "[bad] (missing.md)/", sanitizeModuleSignalTerm("`[bad]`(missing.md)/"))
	require.NotContains(t, sanitizeModuleSignalTerm("a]`(`b)"), "](")

	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	biz := domain.NewPattern("b-link", "Base Rule", domain.CategoryBusiness)
	biz.ScopePath = "pkg/auth"
	biz.UpdatedAt = fixedTime
	biz.SetDescription("Base auth boundary.")
	biz.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/auth/base.go", Line: 10, Symbol: "CheckBase", Kind: "function"}}

	rel := domain.NewPattern("m-link", "Tag `[v1]`(legacy)", domain.CategoryMiddleware)
	rel.ScopePath = "pkg/auth"
	rel.UpdatedAt = fixedTime
	rel.SetDescription("Cross-category pattern whose title contains backtick-separated link tokens.")
	rel.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/auth/tag.go", Line: 10, Kind: "function"}}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "pkg/auth/base.go", Language: "go"},
			{Path: "pkg/auth/tag.go", Language: "go"},
			{Path: "pkg/auth/`[bad]`(missing.md)/entry.go", Language: "go"},
			{Path: "pkg/auth/normal/entry.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Kind: "struct", Name: "BadDirEntry", Path: "pkg/auth/`[bad]`(missing.md)/entry.go", Line: 5, Exported: true, CrossFileInDegree: 4},
			{ID: "n2", Kind: "struct", Name: "NormalEntry", Path: "pkg/auth/normal/entry.go", Line: 5, Exported: true, CrossFileInDegree: 2},
		},
	}

	patterns := []domain.Pattern{*biz, *rel}
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			outDir := t.TempDir()
			builder := newPlanBuilder(skills.NewLoader(locale))
			plan, err := builder.Build(outDir, verifiedKnowledgeSnapshot{
				RenderProfile: &domain.ProjectProfile{ProjectName: "p1-1", Language: "go", GeneratedAt: "2026-06-01 12:00:00"},
				Patterns:      patterns,
			}, generationSummary{}, PlanOptions{
				ProjectName: "p1-1",
				Language:    "go",
				Navigation:  nav,
			})
			require.NoError(t, err)
			require.NoError(t, skillgen.NewRenderer(skills.NewLoader(locale)).Render(context.Background(), plan))

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.NotContains(t, skillMD, "[v1](legacy)")
			require.NotContains(t, skillMD, "[bad](missing.md)")
			require.NoError(t, skilloutput.AuditReadiness(outDir, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/modules/pkg-auth.md"},
			}))
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, patterns)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

func TestBlindReviewP1_2_PickTopExportedSymbolsStrictWeakOrderDeterminism(t *testing.T) {
	c := rankedExportedCandidate{filePath: "mod/sub/00_b.go", relPath: "00_b.go", line: 10, name: "Mango", score: 10, inDegree: 0}
	a := rankedExportedCandidate{filePath: "mod/sub/a.go", relPath: "a.go", line: 10, name: "Zebra", score: 10, inDegree: 0}
	b := rankedExportedCandidate{filePath: "mod/sub/a.go", relPath: "a.go", line: 20, name: "Apple", score: 10, inDegree: 0}

	perms := [][]rankedExportedCandidate{
		{c, a, b},
		{c, b, a},
		{a, c, b},
		{a, b, c},
		{b, c, a},
		{b, a, c},
	}

	for _, preferDistinct := range []bool{false, true} {
		var baseline []rankedExportedCandidate
		for i, perm := range perms {
			in := append([]rankedExportedCandidate(nil), perm...)
			got := pickTopExportedSymbols(in, 2, preferDistinct)
			require.Len(t, got, 2)
			require.Equal(t, "Mango", got[0].name)
			require.Equal(t, "Zebra", got[1].name)
			if i == 0 {
				baseline = got
			} else {
				require.Equal(t, baseline, got, "strict total order must produce identical picks for every input permutation")
			}
		}
	}
}

func TestBlindReviewP1_3_AccessorEntriesRetainedAndParentHeatFolded(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 场景 A：多语言纯 get*/set*/is*/has* 函数式文件不丢失，高入度保持高分，0 入度仅降权。
	flatBiz := domain.NewPattern("b-acc", "Auth Entry", domain.CategoryBusiness)
	flatBiz.ScopePath = "pkg/access"
	flatBiz.UpdatedAt = fixedTime
	flatBiz.SetDescription("Base auth module.")
	flatBiz.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/access/base.go", Line: 5, Symbol: "InitAuth", Kind: "function"}}

	// 场景 B：多子包中容器类型的 Get* 方法热度必须折叠进父类型，保证 GetCertLogic 排在低热度子包之前。
	subBiz := domain.NewPattern("b-sub", "Base Sub", domain.CategoryBusiness)
	subBiz.ScopePath = "pkg/logic"
	subBiz.UpdatedAt = fixedTime
	subBiz.SetDescription("Covered subpackage.")
	subBiz.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/logic/covered/entry.go", Line: 5, Symbol: "CoveredEntry", Kind: "struct"}}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "pkg/access/base.go", Language: "go"},
			{Path: "pkg/access/permissions.ts", Language: "typescript"},
			{Path: "pkg/access/queries.py", Language: "python"},
			{Path: "pkg/access/mixed.go", Language: "go"},
			{Path: "pkg/access/boilerplate.go", Language: "go"},
			{Path: "pkg/logic/covered/entry.go", Language: "go"},
			{Path: "pkg/logic/certquery/get_cert.go", Language: "go"},
			{Path: "pkg/logic/lowheat/helper.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "ts-1", Kind: "function", Name: "isAuthorized", Path: "pkg/access/permissions.ts", Line: 5, Exported: true, CrossFileInDegree: 20},
			{ID: "ts-2", Kind: "function", Name: "hasPermission", Path: "pkg/access/permissions.ts", Line: 15, Exported: true, CrossFileInDegree: 12},
			{ID: "py-1", Kind: "function", Name: "get_order_by_id", Path: "pkg/access/queries.py", Line: 5, Exported: true, CrossFileInDegree: 0},
			// 同文件均为 inDeg=0：非 accessor 函数应排在 accessor 函数之前。
			{ID: "mx-1", Kind: "function", Name: "GetCacheKey", Path: "pkg/access/mixed.go", Line: 5, Exported: true, CrossFileInDegree: 0},
			{ID: "mx-2", Kind: "function", Name: "VerifyToken", Path: "pkg/access/mixed.go", Line: 15, Exported: true, CrossFileInDegree: 0},
			// 未折叠裸方法：纯样板方法被过滤，有业务语义的高入度 Get* 方法保留。
			{ID: "bp-1", Kind: "method", Name: "String", Parent: "ExternalType", Path: "pkg/access/boilerplate.go", Line: 5, Exported: true, CrossFileInDegree: 9},
			{ID: "bp-2", Kind: "method", Name: "Error", Parent: "ExternalType", Path: "pkg/access/boilerplate.go", Line: 10, Exported: true, CrossFileInDegree: 9},
			{ID: "bp-3", Kind: "method", Name: "GetCertDetail", Parent: "ExternalType", Path: "pkg/access/boilerplate.go", Line: 15, Exported: true, CrossFileInDegree: 6},
			// 多子包：GetCertLogic 自身 inDeg=0，靠 GetCert(inDeg=15) 折叠热度反超 lowheat(inDeg=2)。
			{ID: "cq-s", Kind: "struct", Name: "GetCertLogic", Path: "pkg/logic/certquery/get_cert.go", Line: 5, Exported: true, CrossFileInDegree: 0},
			{ID: "cq-m", Kind: "method", Name: "GetCert", Parent: "GetCertLogic", ParentKind: "struct", Path: "pkg/logic/certquery/get_cert.go", Line: 12, Exported: true, CrossFileInDegree: 15},
			{ID: "lh-s", Kind: "struct", Name: "LowHeatSvc", Path: "pkg/logic/lowheat/helper.go", Line: 5, Exported: true, CrossFileInDegree: 2},
		},
	}

	modules := buildBusinessModuleViews([]domain.Pattern{*flatBiz, *subBiz}, nav, "zh-CN")
	require.Len(t, modules, 2)

	var accessMod, logicMod businessModuleGroup
	for _, m := range modules {
		if m.SourcePath == "pkg/access" {
			accessMod = m
		} else if m.SourcePath == "pkg/logic" {
			logicMod = m
		}
	}

	byLabel := make(map[string]moduleCodeGraphEntry)
	for _, e := range accessMod.UncoveredIndex.Entries {
		byLabel[e.Label] = e
	}
	require.Contains(t, byLabel, "permissions.ts")
	require.Equal(t, "isAuthorized", byLabel["permissions.ts"].Symbols[0].Name)
	require.Contains(t, byLabel, "queries.py")
	require.Equal(t, "get_order_by_id", byLabel["queries.py"].Symbols[0].Name)
	require.Contains(t, byLabel, "mixed.go")
	require.Equal(t, "VerifyToken", byLabel["mixed.go"].Symbols[0].Name)
	require.Contains(t, byLabel, "boilerplate.go")
	require.Len(t, byLabel["boilerplate.go"].Symbols, 1)
	require.Equal(t, "GetCertDetail", byLabel["boilerplate.go"].Symbols[0].Name)

	require.True(t, logicMod.UncoveredIndex.BySubpackage)
	require.Len(t, logicMod.UncoveredIndex.Entries, 2)
	require.Equal(t, "certquery/", logicMod.UncoveredIndex.Entries[0].Label)
	require.Equal(t, "GetCertLogic", logicMod.UncoveredIndex.Entries[0].Symbols[0].Name)
	require.Greater(t, logicMod.UncoveredIndex.Entries[0].Score, logicMod.UncoveredIndex.Entries[1].Score)
}

func TestBlindReviewP1_4_SnakeCaseFactoryFoldsIntoPascalCaseContainer(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	biz := domain.NewPattern("b-fac", "Base Rule", domain.CategoryBusiness)
	biz.ScopePath = "pkg/security"
	biz.UpdatedAt = fixedTime
	biz.SetDescription("Base security module.")
	biz.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/security/base.go", Line: 5, Symbol: "BaseCheck", Kind: "function"}}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "pkg/security/base.go", Language: "go"},
			{Path: "pkg/security/rate_guard.py", Language: "python"},
			{Path: "pkg/security/key_store.rs", Language: "rust"},
		},
		Nodes: []codegraph.Node{
			{ID: "py-c", Kind: "class", Name: "RateGuard", Path: "pkg/security/rate_guard.py", Line: 5, Exported: true, CrossFileInDegree: 0},
			{ID: "py-f", Kind: "function", Name: "create_rate_guard", Path: "pkg/security/rate_guard.py", Line: 20, Exported: true, CrossFileInDegree: 5},
			{ID: "rs-s", Kind: "struct", Name: "KeyStore", Path: "pkg/security/key_store.rs", Line: 5, Exported: true, CrossFileInDegree: 0},
			{ID: "rs-f", Kind: "function", Name: "new_key_store", Path: "pkg/security/key_store.rs", Line: 20, Exported: true, CrossFileInDegree: 6},
		},
	}

	modules := buildBusinessModuleViews([]domain.Pattern{*biz}, nav, "en-US")
	require.Len(t, modules, 1)
	require.Len(t, modules[0].UncoveredIndex.Entries, 2)

	// key_store.rs 折叠了 new_key_store(inDeg=6) 排第一，rate_guard.py 折叠了 create_rate_guard(inDeg=5) 排第二，且均不重复输出工厂函数。
	first := modules[0].UncoveredIndex.Entries[0]
	require.Equal(t, "key_store.rs", first.Label)
	require.Len(t, first.Symbols, 1)
	require.Equal(t, "KeyStore", first.Symbols[0].Name)
	require.Equal(t, "KeyStore", first.SignalToken)

	second := modules[0].UncoveredIndex.Entries[1]
	require.Equal(t, "rate_guard.py", second.Label)
	require.Len(t, second.Symbols, 1)
	require.Equal(t, "RateGuard", second.Symbols[0].Name)
	require.Equal(t, "RateGuard", second.SignalToken)
	require.True(t, isFactoryOfType("create_rate_guard", "RateGuard"))
	require.True(t, isFactoryOfType("new_key_store", "KeyStore"))
}

func TestBlindReviewP1_5_MultilineUtilsPatternNameAnchorMatchesAuditReadiness(t *testing.T) {
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	biz := domain.NewPattern("b-ml", "Core Filter", domain.CategoryBusiness)
	biz.ScopePath = "server/middleware"
	biz.UpdatedAt = fixedTime
	biz.SetDescription("Core middleware filter.")
	biz.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "server/middleware/core.go", Line: 10, Symbol: "CoreFilter", Kind: "function"}}

	u1 := domain.NewPattern("u-ml-1", "Format\nHelper", domain.CategoryUtils)
	u1.ScopePath = "server/middleware"
	u1.UpdatedAt = fixedTime
	u1.SetDescription("Formats middleware log payload.")
	u1.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "server/middleware/format.go", Line: 10, Symbol: "FormatPayload", Kind: "function"}}

	u2 := domain.NewPattern("u-ml-2", "Line1\r\nLine2", domain.CategoryUtils)
	u2.ScopePath = "server/middleware"
	u2.UpdatedAt = fixedTime
	u2.SetDescription("Normalizes multiline header.")
	u2.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "server/middleware/header.go", Line: 12, Symbol: "NormalizeHeader", Kind: "function"}}

	patterns := []domain.Pattern{*biz, *u1, *u2}
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(&mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) { return patterns, nil },
			}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "ml-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			moduleMD := readGeneratedFile(t, outDir, "references", "modules", "server-middleware.md")
			require.Contains(t, moduleMD, "../patterns/utils.md#format-helper")
			require.Contains(t, moduleMD, "../patterns/utils.md#line1-line2")
			require.NotContains(t, moduleMD, "#formathelper")

			require.NoError(t, skilloutput.AuditReadiness(outDir, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/modules/server-middleware.md", "references/patterns/utils.md"},
			}))
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, patterns)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

func TestBlindReviewP2_CleanupInvariants(t *testing.T) {
	// P2-2: “等 N 项” / “+N more” 必须紧跟在业务模式之后、跨分类信号之前。
	modForOrder := businessModuleGroup{
		Slug:       "pkg-order",
		Title:      "pkg/order",
		SourcePath: "pkg/order",
		Items: []patternRenderModel{
			{Pattern: *domain.NewPattern("b1", "订单创建校验", domain.CategoryBusiness)},
			{Pattern: *domain.NewPattern("b2", "订单取消回滚", domain.CategoryBusiness)},
			{Pattern: *domain.NewPattern("b3", "订单超时关单", domain.CategoryBusiness)},
		},
		RelatedPatterns: []moduleRelatedPattern{
			{Name: "Order Auth Guard", Category: "middleware", PrimarySymbol: "OrderAuthGuard"},
		},
	}
	zhSig := summarizeModuleSignals(modForOrder, "zh-CN")
	enSig := summarizeModuleSignals(modForOrder, "en-US")
	require.Greater(t, strings.Index(zhSig, "OrderAuthGuard"), strings.Index(zhSig, "等 3 项"), "zh count suffix must precede related signals: %q", zhSig)
	require.Greater(t, strings.Index(enSig, "OrderAuthGuard"), strings.Index(enSig, "+1 more"), "en count suffix must precede related signals: %q", enSig)

	// P2-3 & P2-4: 过滤多语言生成文件 + 统一反斜杠路径归一化 + 全部子包已覆盖仅剩根文件时 BySubpackage 退回 false。
	fixedTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	biz := domain.NewPattern("b-root", "Covered Both Subpkgs", domain.CategoryBusiness)
	biz.ScopePath = "pkg/multi"
	biz.UpdatedAt = fixedTime
	biz.SetDescription("Covers suba and subb.")
	biz.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "pkg/multi/suba/a.go", Line: 5, Symbol: "SubA", Kind: "struct"},
		{Path: "pkg/multi/subb/b.go", Line: 5, Symbol: "SubB", Kind: "struct"},
		{Path: "pkg/multi/covered_root.go", Line: 5, Symbol: "CoveredRoot", Kind: "struct"},
	}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: `pkg\multi\suba\a.go`, Language: "go"},
			{Path: `pkg\multi\subb\b.go`, Language: "go"},
			{Path: `pkg\multi\covered_root.go`, Language: "go"},
			{Path: `pkg\multi\uncovered_root.go`, Language: "go"},
			{Path: "pkg/multi/service_pb2.py", Language: "python"},
			{Path: "pkg/multi/service_pb2_grpc.py", Language: "python"},
			{Path: "pkg/multi/schema.pb.ts", Language: "typescript"},
			{Path: "pkg/multi/form.designer.cs", Language: "csharp"},
			{Path: "pkg/multi/model.g.dart", Language: "dart"},
		},
		Nodes: []codegraph.Node{
			{ID: "cr", Kind: "struct", Name: "CoveredRoot", Path: `pkg\multi\covered_root.go`, Line: 5, Exported: true, CrossFileInDegree: 5},
			{ID: "ur", Kind: "struct", Name: "UncoveredRootSvc", Path: `pkg\multi\uncovered_root.go`, Line: 5, Exported: true, CrossFileInDegree: 4},
			{ID: "gen1", Kind: "class", Name: "Pb2Stub", Path: "pkg/multi/service_pb2.py", Line: 5, Exported: true, CrossFileInDegree: 10},
			{ID: "gen2", Kind: "class", Name: "GrpcStub", Path: "pkg/multi/service_pb2_grpc.py", Line: 5, Exported: true, CrossFileInDegree: 10},
			{ID: "gen3", Kind: "class", Name: "PbTsStub", Path: "pkg/multi/schema.pb.ts", Line: 5, Exported: true, CrossFileInDegree: 10},
			{ID: "gen4", Kind: "class", Name: "DesignerStub", Path: "pkg/multi/form.designer.cs", Line: 5, Exported: true, CrossFileInDegree: 10},
			{ID: "gen5", Kind: "class", Name: "DartGenStub", Path: "pkg/multi/model.g.dart", Line: 5, Exported: true, CrossFileInDegree: 10},
		},
	}

	modules := buildBusinessModuleViews([]domain.Pattern{*biz}, nav, "zh-CN")
	require.Len(t, modules, 1)
	require.False(t, modules[0].UncoveredIndex.BySubpackage, "when all subpackages are covered and only root files remain, BySubpackage must fall back to false")
	require.Len(t, modules[0].UncoveredIndex.Entries, 1)
	require.Equal(t, "uncovered_root.go", modules[0].UncoveredIndex.Entries[0].Label)
	require.Equal(t, "UncoveredRootSvc", modules[0].UncoveredIndex.Entries[0].Symbols[0].Name)
}
