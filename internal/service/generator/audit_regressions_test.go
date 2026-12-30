package generator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

// P1-3: BusinessMethod.Description 与超 140 字符的完整 Usage 在分层 business-methods 详情页中 100% 保留。
func TestAuditP13_BusinessMethodDescriptionAndFullUsageZeroLossInLayeredDocs(t *testing.T) {
	longUsage := "生成技能或切换工作区输出路径前统一调用该入口解析目标，严禁手拼 .agents/skills 路径或绕过工作区命名规则，" +
		"并在多仓调度场景下配合 GeneratedWorkspaceSkillName 与 ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism 使用以防止配置漂移。"

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			methods := make([]domain.BusinessMethod, 0, 4)
			for i := 0; i < 4; i++ {
				usage := "reuse this capability directly"
				if i == 0 {
					usage = longUsage
				}
				methods = append(methods, domain.BusinessMethod{
					Name:          "ResolveTarget" + string(rune('A'+i)),
					CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/resolve.go:10"},
					Description:   "核心功能说明_" + string(rune('A'+i)) + "：执行目标路径规范化与权限边界校验",
					Usage:         usage,
					Function:      "func ResolveTarget" + string(rune('A'+i)) + "(root string) (string, error)",
					Prerequisites: "non-empty root",
					Returns:       "canonical path or error",
					Type:          "domain",
				})
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "demo",
						Language:        "go",
						BusinessMethods: methods,
					}, nil
				},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			detailMD := readGeneratedFile(t, outDir, "references", "business-methods", "internal-service.md")
			for _, m := range methods {
				require.Contains(t, detailMD, m.Description, "BusinessMethod.Description must be 100%% preserved")
			}
			require.Contains(t, detailMD, "GeneratedWorkspaceSkillName", "full >140 rune Usage tail symbol must be preserved")
			require.Contains(t, detailMD, "ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

// P1-9: .Function 与硬约束 .BadExample 内嵌反引号与 [a](b) 时通过 CommonMark mdCode / mdCodeBlock 安全输出且通过 AuditReadiness。
func TestAuditP19_MdCodeProtectsEmbeddedBackticksInLayeredTemplates(t *testing.T) {
	hardErrPat := domain.NewPattern("p-bt-err", "Avoid Raw Backtick Injection", domain.CategoryError)
	hardErrPat.Source = domain.SourceUserDefined
	hardErrPat.Confidence = 0.95
	hardErrPat.SetDescription("Raw struct tag or template literals with backticks must not break markdown code spans.")
	hardErrPat.SetRule("Always escape backtick sequences when rendering code spans.")
	hardErrPat.SetExamples("mdCode(val)", "bad := `prefix` + \"[broken](missing-anti.md)\"")
	hardErrPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/templates/skills/loader.go", Line: 260, Symbol: "markdownInlineCode", Kind: "function"},
	}

	hardBizPat := domain.NewPattern("p-bt-biz", "Safe Signal Rendering", domain.CategoryBusiness)
	hardBizPat.Source = domain.SourceUserDefined
	hardBizPat.Confidence = 0.95
	hardBizPat.ScopePath = "internal/templates/skills"
	hardBizPat.SetDescription("Module business pattern with embedded backticks in anti-pattern.")
	hardBizPat.SetRule("Always wrap anti-patterns with mdCode.")
	hardBizPat.SetExamples("mdCode(x)", "raw := `x` + \"[bad](missing-biz.md)\"")
	hardBizPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/templates/skills/loader.go", Line: 270, Symbol: "markdownCodeBlock", Kind: "function"},
	}

	method := domain.BusinessMethod{
		Name:          "ParseTagged",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/templates/skills/loader.go:260"},
		Description:   "parses struct with raw backtick tags safely",
		Usage:         "call before rendering markdown",
		Function:      "func ParseTagged(v struct{ Tag string `json:\"t\" doc:\"[broken](missing-fn.md)\"` }) error\n```\n[broken](missing-fence.md)\n```",
		Prerequisites: "valid input",
		Returns:       "error on invalid tag",
		Type:          "domain",
	}

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*hardErrPat, *hardBizPat}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:     "mdcode-demo",
				Language:        "go",
				BusinessMethods: []domain.BusinessMethod{method},
				KeyModules: []domain.ModuleInfo{
					{
						Name:       "skills",
						Path:       "internal/templates/skills",
						KeyMethods: []string{"ParseTagged(`tag` + \"[bad](missing-mod.md)\")"},
					},
				},
			}, nil
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "mdcode-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir), "AuditReadiness must pass when .Function, KeyMethods, and .BadExample contain backticks + [a](b)")

			errMD := readGeneratedFile(t, outDir, "references", "patterns", "error.md")
			require.Contains(t, errMD, "missing-anti.md")
			require.Contains(t, errMD, "``")

			modBizMD := readGeneratedFile(t, outDir, "references", "modules", "internal-templates-skills.md")
			require.Contains(t, modBizMD, "missing-biz.md")
			require.Contains(t, modBizMD, "``")

			modulesMD := readGeneratedFile(t, outDir, "references", "modules.md")
			require.Contains(t, modulesMD, "missing-mod.md")
			require.Contains(t, modulesMD, "``")

			audit := skilloutput.AuditGeneratedQuality(outDir, nil, []domain.Pattern{*hardErrPat, *hardBizPat})
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

// R2-P1-3: 多行 DataFlow / DependencyGraph 自带 ``` / ```mermaid 围栏与 [bad](missing.md) 时，
// project-overview.md 通过 mdCodeBlock 动态多反引号围栏安全包裹，不破坏后续章节且完整通过 AuditReadiness。
func TestAuditR2P13_FencedDataFlowAndDependencyGraphPassReadinessInProjectOverview(t *testing.T) {
	fencedFlow := "```mermaid\ngraph LR\n  Client --> API\n  %% [bad](missing-flow.md)\n```"
	fencedDep := "````text\ncmd -> service\n[bad](missing-dep.md)\n````"

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "fenced-demo",
						Language:        "go",
						DataFlow:        fencedFlow,
						DependencyGraph: fencedDep,
						Frameworks:      []string{"cobra"},
						Layers: []domain.ArchitectureLayer{
							{Name: "api", Description: "HTTP layer", Responsibilities: []string{"routing"}, Files: []string{"api.go"}},
						},
					}, nil
				},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "fenced-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			overviewMD := readGeneratedFile(t, outDir, "references", "project-overview.md")
			require.Contains(t, overviewMD, "````text\n```mermaid")
			require.Contains(t, overviewMD, "`````text\n````text")
			require.Contains(t, overviewMD, "cobra", "subsequent sections after fenced DataFlow must remain outside code block")
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

// 验证新版外层 SKILL.md 的「模块知识直达检索表 + 3 条条件触发规则 + 紧凑分层参考书架 + 2 行 codegraph 提示」，
// 并校验管道符、反引号与对抗性链接片段在检索信号摘要中被安全净化。
func TestOuterSkillRAGModuleTableConditionalRulesAndSignalSanitization(t *testing.T) {
	require.NotContains(t, sanitizeModuleSignalTerm("x | `y` [bad](missing-link.md)"), "[bad](missing-link.md)")
	require.NotContains(t, sanitizeModuleSignalTerm("x | `y`"), "|")
	require.NotContains(t, sanitizeModuleSignalTerm("x | `y`"), "`")

	riskPat := domain.NewPattern("p-risk", "路径沙箱校验 | 禁止逃逸 `root`", domain.CategoryBusiness)
	riskPat.Source = domain.SourceLearned
	riskPat.Confidence = 0.92
	riskPat.ScopePath = "internal/projectpath"
	riskPat.KnowledgeFlags = []string{domain.KnowledgeFlagOperationalRisk}
	riskPat.SetDescription("所有输出路径必须严格限制在项目根内")
	riskPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/projectpath/projectpath.go", Line: 210, Symbol: "ResolveCanonicalOutput", Kind: "function"},
	}

	wsPat := domain.NewPattern("p-ws", "子项目 Skill 目标解析与命名契约", domain.CategoryBusiness)
	wsPat.Source = domain.SourceLearned
	wsPat.Confidence = 0.9
	wsPat.ScopePath = "internal/workspace"
	wsPat.SetDescription("统一通过 ResolveChildSkillTarget 解析子仓目标")
	wsPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/workspace/skill_target.go", Line: 22, Symbol: "ResolveChildSkillTarget", Kind: "function"},
	}

	errPat := domain.NewPattern("p-err", "统一结构化错误包装", domain.CategoryError)
	errPat.Source = domain.SourceLearned
	errPat.Confidence = 0.9
	errPat.SetDescription("错误输出携带结构化原因与建议")
	errPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/service/skilloutput/readiness.go", Line: 49, Symbol: "ReadinessError", Kind: "type"},
	}

	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "rag-demo",
				Language:    "go",
				BusinessMethods: []domain.BusinessMethod{
					{
						Name:          "ResolveChildSkillTarget",
						CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/workspace/skill_target.go:22"},
						Description:   "resolves child skill target path",
						Usage:         "use when resolving child skill paths",
						Type:          "domain",
						Function:      "func ResolveChildSkillTarget() error",
						Prerequisites: "valid workspace root",
						Returns:       "resolved target or error",
					},
				},
			}, nil
		},
	}

	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/projectpath/projectpath.go", Language: "go"},
			{Path: "internal/workspace/skill_target.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Kind: "function", Name: "ResolveCanonicalOutput", Path: "internal/projectpath/projectpath.go", Line: 2, EndLine: 2, Signature: "func ResolveCanonicalOutput()", Exported: true},
			{ID: "n2", Kind: "function", Name: "ResolveChildSkillTarget", Path: "internal/workspace/skill_target.go", Line: 2, EndLine: 2, Signature: "func ResolveChildSkillTarget() error", Exported: true},
		},
		AuthorityPaths: []string{"AGENTS.md"},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			projectRoot := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "AGENTS.md"), []byte("# Rules\n"), 0o644))
			require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "internal", "projectpath"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "internal", "workspace"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "internal", "service", "skilloutput"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "internal", "projectpath", "projectpath.go"), []byte("package projectpath\nfunc ResolveCanonicalOutput() {}\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "internal", "workspace", "skill_target.go"), []byte("package workspace\nfunc ResolveChildSkillTarget() error { return nil }\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "internal", "service", "skilloutput", "readiness.go"), []byte("package skilloutput\ntype ReadinessError struct{}\n"), 0o644))

			h1, err := sourcecode.EvidenceDigest(projectRoot, "internal/projectpath/projectpath.go")
			require.NoError(t, err)
			h2, err := sourcecode.EvidenceDigest(projectRoot, "internal/workspace/skill_target.go")
			require.NoError(t, err)
			h3, err := sourcecode.EvidenceDigest(projectRoot, "internal/service/skilloutput/readiness.go")
			require.NoError(t, err)
			p1 := *riskPat
			p1.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/projectpath/projectpath.go", Line: 2, Symbol: "ResolveCanonicalOutput", Kind: "function", ContentHash: h1}}
			p2 := *wsPat
			p2.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/workspace/skill_target.go", Line: 2, Symbol: "ResolveChildSkillTarget", Kind: "function", ContentHash: h2}}
			p2.BusinessMethod = &domain.BusinessMethod{
				Name:          "ResolveChildSkillTarget",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/workspace/skill_target.go:2"},
				Description:   "resolves child skill target path",
				Usage:         "use when resolving child skill paths",
				Type:          "domain",
				Function:      "func ResolveChildSkillTarget() error",
				Prerequisites: "valid workspace root",
				Returns:       "resolved target or error",
			}
			p3 := *errPat
			p3.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/service/skilloutput/readiness.go", Line: 2, Symbol: "ReadinessError", Kind: "type", ContentHash: h3}}
			localeMockPattern := &mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) {
					return []domain.Pattern{p1, p2, p3}, nil
				},
			}

			svc := newGeneratorService(localeMockPattern, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "rag-demo", Language: "go", RootPath: projectRoot},
			})
			outDir := filepath.Join(projectRoot, ".agents", "skills", "rag-demo-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: nav,
				NavigationHash:  "nav-rag",
			}))

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			// 2 跳直达模块检索表 + 分层参考书架 + 实时代码图提示 + 权威原文入口
			require.Contains(t, skillMD, "`AGENTS.md`")
			require.Contains(t, skillMD, "`internal/projectpath`")
			require.Contains(t, skillMD, "(./references/modules/internal-projectpath.md)")
			require.Contains(t, skillMD, "`internal/workspace`")
			require.Contains(t, skillMD, "(./references/modules/internal-workspace.md)")
			require.Contains(t, skillMD, "./references/business-methods.md")
			require.Contains(t, skillMD, "./references/patterns/business.md")
			require.Contains(t, skillMD, "./references/patterns/error.md")
			require.Contains(t, skillMD, "./references/code-navigation.md")
			require.Contains(t, skillMD, `skills-seed codegraph query`)
			require.NotContains(t, skillMD, "禁止逃逸 `root`", "backticks in pattern title must be stripped in retrieval signal cell")

			// 不再生成已废弃的扁平参考文件
			require.NoFileExists(t, filepath.Join(outDir, "references", "entries.md"))
			require.NoFileExists(t, filepath.Join(outDir, "references", "constraints.md"))
			require.NoFileExists(t, filepath.Join(outDir, "references", "architecture.md"))
			require.FileExists(t, filepath.Join(outDir, "references", "modules", "internal-projectpath.md"))
			require.FileExists(t, filepath.Join(outDir, "references", "modules", "internal-workspace.md"))

			if locale == "zh-CN" {
				require.Contains(t, skillMD, "## 按需读取规则")
				require.Contains(t, skillMD, "## 模块知识直达检索表")
				require.Contains(t, skillMD, "**[高风险]**")
				require.Contains(t, skillMD, "## 分层参考书架")
			} else {
				require.Contains(t, skillMD, "## On-Demand Read Rules")
				require.Contains(t, skillMD, "## Module Knowledge Retrieval Table")
				require.Contains(t, skillMD, "**[high-risk]**")
				require.Contains(t, skillMD, "## Reference Shelf")
			}

			audit := skilloutput.AuditGeneratedQuality(outDir, nil, []domain.Pattern{*riskPat, *wsPat, *errPat})
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

// 盲审 P1-1: ScopePath / EvidenceLocation / BusinessMethod / KeyModule 含反引号、竖线及反引号+链接片段时，
// SKILL.md 模块检索表、business.md、modules/*.md、business-methods*.md、modules.md 全链路通过 CommonMark mdCode/mdCell/mdLinkText 安全渲染且 0 断链。
func TestAuditBlindReviewP11_BacktickPipeAndLinkInScopePathAndEvidenceLocation(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			patSimple := domain.NewPattern("p-bt-simple", "Handle `Backtick`", domain.CategoryBusiness)
			patSimple.Source = domain.SourceUserDefined
			patSimple.Confidence = 0.95
			patSimple.ScopePath = "pkg/a`b"
			patSimple.SetDescription("Handles paths containing a single backtick.")
			patSimple.SetRule("Always escape backticks with mdCode.")
			patSimple.EvidenceLocations = []domain.PatternEvidenceLocation{
				{Path: "pkg/a`b/handler.go", Line: 10, Symbol: "HandleBacktick", Kind: "function"},
			}

			patScopeAttack := domain.NewPattern("p-bt-scope", "See [Docs](https://example.com) Rule", domain.CategoryBusiness)
			patScopeAttack.Source = domain.SourceUserDefined
			patScopeAttack.Confidence = 0.95
			patScopeAttack.ScopePath = "pkg/a`[evil](missing-skill.md)`b/sub"
			patScopeAttack.SetDescription("Protects SKILL.md module table and business-index link labels.")
			patScopeAttack.SetRule("Escape nested links and code spans.")
			patScopeAttack.EvidenceLocations = []domain.PatternEvidenceLocation{
				{Path: "internal/clean.go", Line: 10, Symbol: "CleanHandler", Kind: "function"},
			}

			evilPipePath := "pkg/a|b`[evil](missing-biz.md)`c/sub"
			evilFileLoc := evilPipePath + "/handler.go:10"
			patPipeAttack := domain.NewPattern("p-bt-pipe", "Pipe And Backtick Boundary", domain.CategoryBusiness)
			patPipeAttack.Source = domain.SourceUserDefined
			patPipeAttack.Confidence = 0.95
			patPipeAttack.ScopePath = evilPipePath
			patPipeAttack.SetDescription("Protects table pipes and raw backtick links across all layered templates.")
			patPipeAttack.SetRule("Never emit bare single backticks around dynamic paths.")
			patPipeAttack.EvidenceLocations = []domain.PatternEvidenceLocation{
				{Path: evilPipePath + "/handler.go", Line: 10, Symbol: "HandlePipe", Kind: "function"},
			}
			patPipeAttack.BusinessMethod = &domain.BusinessMethod{
				Name:          "HandlePipe",
				CodeLocation:  domain.CodeLocation{CurrentLocation: evilFileLoc},
				Description:   "handles pipe and backtick paths safely",
				Usage:         "call for special path normalization",
				Type:          "domain",
				Function:      "func HandlePipe(p string) error",
				Prerequisites: "non-empty path",
				Returns:       "error",
			}

			mockPattern := &mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) {
					return []domain.Pattern{*patSimple, *patScopeAttack, *patPipeAttack}, nil
				},
			}
			mockProfile := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "escape-demo",
						Language:        "go",
						BusinessMethods: []domain.BusinessMethod{*patPipeAttack.BusinessMethod},
						KeyModules: []domain.ModuleInfo{
							{Name: "pipe-mod", Path: evilPipePath, Description: "special path module"},
						},
					}, nil
				},
			}

			svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "escape-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir), "AuditReadiness must pass with backticks, pipes, and link fragments in ScopePath/EvidenceLocation")

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, "``pkg/a`b``")
			require.Contains(t, skillMD, `\|`)

			bizIndex := readGeneratedFile(t, outDir, "references", "patterns", "business.md")
			require.Contains(t, bizIndex, `See \[Docs\](https://example.com) Rule`, "nested markdown link in pattern name must be escaped so outer module link stays intact")
			require.Contains(t, bizIndex, "``pkg/a`b/handler.go:10``")

			bmIndex := readGeneratedFile(t, outDir, "references", "business-methods.md")
			require.Contains(t, bmIndex, "``"+evilFileLoc+"``")

			modulesMD := readGeneratedFile(t, outDir, "references", "modules.md")
			require.Contains(t, modulesMD, "``"+evilPipePath+"``")

			audit := skilloutput.AuditGeneratedQuality(outDir, nil, []domain.Pattern{*patSimple, *patScopeAttack, *patPipeAttack})
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}

// 盲审 P1-2: 无 AuthorityPaths（无 AGENTS.md）仓库与 0 符号仓库生成的 references/code-navigation.md
// 均自然稳定 >= 13 非空行且不触发 IsMicroReferenceMarkdown，微文件率保持 0.0%。
func TestAuditBlindReviewP12_CodeNavigationWithoutAuthorityPathsNeverMicroFile(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run("indexed-no-authority/"+locale, func(t *testing.T) {
			projectRoot := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "main.go"), []byte("package main\nfunc Serve() {}\n"), 0o644))
			nav := &codegraph.Index{
				Files: []codegraph.File{{Path: "main.go", Language: "go"}},
				Nodes: []codegraph.Node{{ID: "n1", Kind: "function", Name: "Serve", Path: "main.go", Line: 2, EndLine: 2, Exported: true}},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "no-agents", Language: "go", RootPath: projectRoot},
			})
			outDir := filepath.Join(projectRoot, ".agents", "skills", "no-agents-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: nav,
				NavigationHash:  "nav-no-agents",
			}))

			navBytes := []byte(readGeneratedFile(t, outDir, "references", "code-navigation.md"))
			require.False(t, skilloutput.IsMicroReferenceMarkdown(navBytes), "code-navigation.md without AuthorityPaths must not be classified as micro-file")
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.MicroFiles)
			require.Zero(t, audit.BrokenLinks)
		})

		t.Run("unindexed-zero-symbols-no-authority/"+locale, func(t *testing.T) {
			projectRoot := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "notes.txt"), []byte("hello\n"), 0o644))
			nav := &codegraph.Index{
				Unindexed: []string{"notes.txt"},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, &mocks.MockProjectProfileRepository{}, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "zero-sym", Language: "unknown", RootPath: projectRoot},
			})
			outDir := filepath.Join(projectRoot, ".agents", "skills", "zero-sym-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: nav,
				NavigationHash:  "nav-zero-sym",
			}))

			navText := readGeneratedFile(t, outDir, "references", "code-navigation.md")
			require.NotContains(t, navText, "skills-seed codegraph query")
			require.NotContains(t, navText, "skills-seed codegraph callers")
			require.False(t, skilloutput.IsMicroReferenceMarkdown([]byte(navText)), "unindexed code-navigation.md without AuthorityPaths must not be classified as micro-file")
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.MicroFiles)
			require.Zero(t, audit.BrokenLinks)
		})
	}
}

// 盲审 P2: 纯资源项目无重复文案、truncateDisplayWidth 严格按 ASCII 词边界回退不半词断字。
func TestAuditBlindReviewP2_ResourceOnlyNoDuplicateTextAndWordBoundaryTruncation(t *testing.T) {
	// 1. ASCII 词边界回退：前缀宽度 < 8（如 "初始化 " 宽 7）仍须完整回退，绝不产出 ".skills-see…"。
	got := truncateDisplayWidth("初始化 .skills-seed 的前置校验与失败回滚", 20)
	require.NotContains(t, got, ".skills-see")
	require.Equal(t, "初始化…", got)

	got22 := truncateDisplayWidth("初始化 .skills-seed 的前置校验与失败回滚", 22)
	require.Contains(t, got22, ".skills-seed")
	require.NotContains(t, got22, ".skills-see…")

	// 2. 纯资源项目（无学习模式、无工作流）SKILL.md 绝不连续重复两段 "不要补造项目事实" / "do not invent project facts"。
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			rule := domain.Rule{ID: "r1", Name: "No Direct Push", Content: "Never push directly to main."}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return nil, profilestore.ErrProfileNotFound
				},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "rules-only", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				ProjectedRules: []domain.Rule{rule},
			}))

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			if locale == "zh-CN" {
				require.Equal(t, 1, strings.Count(skillMD, "不要补造项目事实"))
			} else {
				require.Equal(t, 1, strings.Count(skillMD, "do not invent project facts"))
			}
		})
	}
}

// 二轮扫尾回归: 非业务模式（如 error 类别）及 project-spec / project-docs / modules
// 在 ScopePath、EvidenceLocation、Source、AuthorityPaths 含反引号+链接片段时，
// 均通过 CommonMark mdCode / mdLinkText 安全转义且 AuditReadiness 0 断链 0 断锚。
func TestAuditBlindReviewR2_NonBusinessScopePathAndFullTemplateBacktickSafety(t *testing.T) {
	const (
		evilErrScope  = "pkg/err`[evil](missing-err.md)`x/sub"
		evilErrFile   = "pkg/err`[evil](missing-loc.md)`x/handler.go"
		evilSpecScope = "internal/spec`[evil](missing-spec.md)`/sub"
		evilSpecSrc   = "docs/spec`[evil](missing-src.md)`.md"
		evilAuthPath  = "AGENTS`[evil](missing-auth.md)`.md"
	)

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			errPat := domain.NewPattern("p-err-bt", "Structured Error Envelope", domain.CategoryError)
			errPat.Source = domain.SourceUserDefined
			errPat.Confidence = 0.95
			errPat.ScopePath = evilErrScope
			errPat.SetDescription("Always wrap domain errors with structured codes.")
			errPat.SetRule("Never leak raw internal errors across boundaries.")
			errPat.BadExample = "return fmt.Errorf(`raw` [evil](missing-bad.md))"
			errPat.EvidenceLocations = []domain.PatternEvidenceLocation{
				{Path: evilErrFile, Line: 42, Symbol: "WrapDomainError", Kind: "function"},
			}

			mockPattern := &mocks.MockPatternRepository{
				GetAllFn: func(context.Context) ([]domain.Pattern, error) {
					return []domain.Pattern{*errPat}, nil
				},
			}
			mockProfile := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName: "r2-escape-demo",
						Language:    "go",
						KeyModules: []domain.ModuleInfo{
							{Name: "err [Module](missing-mod.md)", Path: evilErrScope, Description: "error handling module"},
						},
						Layers: []domain.ArchitectureLayer{
							{Name: "domain", Description: "domain layer", Files: []string{evilErrFile}},
						},
						EngineeringRules: []domain.EngineeringRule{
							{
								Title:         "Structured Error Policy",
								Rule:          "Use structured error wrapping",
								Source:        evilSpecSrc,
								AppliesTo:     []string{evilSpecScope},
								CommandPolicy: domain.CommandPolicyForbidden,
							},
						},
						AuthorityCoverage: []domain.AuthorityCoverage{
							{Source: evilAuthPath, Sections: []string{"Error Policy"}},
						},
					}, nil
				},
			}

			svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "r2-escape-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: &codegraph.Index{
					AuthorityPaths: []string{evilAuthPath},
				},
				NavigationHash: "nav-r2",
			}), "AuditReadiness must pass when non-business ScopePath and ProjectSpec fields contain backticks and link fragments")

			errorPatternMD := readGeneratedFile(t, outDir, "references", "patterns", "error.md")
			require.Contains(t, errorPatternMD, "``"+evilErrScope+"``")
			require.Contains(t, errorPatternMD, "``"+evilErrFile+":42 - WrapDomainError``")
			require.Contains(t, errorPatternMD, "``return fmt.Errorf(`raw` [evil](missing-bad.md))``")

			specMD := readGeneratedFile(t, outDir, "references", "project-spec.md")
			require.Contains(t, specMD, "``"+evilSpecSrc+"``")
			require.Contains(t, specMD, "``"+evilAuthPath+"``")

			overviewMD := readGeneratedFile(t, outDir, "references", "project-overview.md")
			require.Contains(t, overviewMD, "``"+evilErrFile+"``")

			modulesMD := readGeneratedFile(t, outDir, "references", "modules.md")
			require.Contains(t, modulesMD, `err \[Module\](missing-mod.md)`)
			require.Contains(t, modulesMD, "``"+evilErrScope+"``")

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, "``"+evilSpecSrc+"``")
			require.Contains(t, skillMD, "``"+evilSpecScope+"``")

			audit := skilloutput.AuditGeneratedQuality(outDir, nil, []domain.Pattern{*errPat})
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
		})
	}
}
