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
