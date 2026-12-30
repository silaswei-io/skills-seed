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
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

// P1-3: BusinessMethod.Description 与超 140 字符的完整 Usage 在独立页与内联页均 100% 保留。
func TestAuditP13_BusinessMethodDescriptionAndFullUsageZeroLoss(t *testing.T) {
	longUsage := "生成技能或切换工作区输出路径前统一调用该入口解析目标，严禁手拼 .agents/skills 路径或绕过工作区命名规则，" +
		"并在多仓调度场景下配合 GeneratedWorkspaceSkillName 与 ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism 使用以防止配置漂移。"

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run("standalone/"+locale, func(t *testing.T) {
			methods := make([]domain.BusinessMethod, 0, 6)
			for i := 0; i < 6; i++ {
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

			entriesMD := readGeneratedFile(t, outDir, "references", "entries.md")
			for _, m := range methods {
				require.Contains(t, entriesMD, m.Description, "BusinessMethod.Description must be 100%% preserved")
			}
			require.Contains(t, entriesMD, "GeneratedWorkspaceSkillName", "full >140 rune Usage tail symbol must be preserved")
			require.Contains(t, entriesMD, "ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism")
			require.Zero(t, skilloutput.AuditGeneratedQuality(outDir, nil, nil).MicroFiles)
			assertNoBrokenMarkdownLinks(t, outDir)
		})

		t.Run("inlined/"+locale, func(t *testing.T) {
			method := domain.BusinessMethod{
				Name:          "ResolveOnlyOne",
				CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/resolve.go:10"},
				Description:   "单入口功能说明：保证零信息丢失内联",
				Usage:         longUsage,
				Function:      "func ResolveOnlyOne(root string) (string, error)",
				Prerequisites: "non-empty root",
				Returns:       "canonical path or error",
				Type:          "domain",
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "demo",
						Language:        "go",
						BusinessMethods: []domain.BusinessMethod{method},
					}, nil
				},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			require.NoFileExists(t, filepath.Join(outDir, "references", "entries.md"))
			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, method.Description)
			require.Contains(t, skillMD, "ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism")
			require.Zero(t, skilloutput.AuditGeneratedQuality(outDir, nil, nil).MicroFiles)
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

// P1-4: 单 .proto 文件经真实 MergeContractIndex 索引后走统一 ReferenceDoc 管线无损内联，0 微文件且不遗留死链。
func TestAuditP14_MicroIDLContractInlinedWithoutMicroFiles(t *testing.T) {
	projectRoot := t.TempDir()
	protoPath := filepath.Join(projectRoot, "proto", "health.proto")
	require.NoError(t, os.MkdirAll(filepath.Dir(protoPath), 0o755))
	require.NoError(t, os.WriteFile(protoPath, []byte(`syntax = "proto3";
package health.v1;

service HealthService {
  rpc Check(HealthReq) returns (HealthResp);
}
`), 0o644))

	nav := &codegraph.Index{
		Unindexed: []string{"proto/health.proto"},
	}
	codegraph.MergeContractIndex(projectRoot, nav)

	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName: "proto-demo",
				Language:    "go",
			}, nil
		},
	}
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "proto-demo", Language: "go", RootPath: projectRoot},
	}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoader("zh-CN"), cfg, nil, nil)
	outDir := filepath.Join(projectRoot, ".agents", "skills", "proto-demo-dev")
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
		NavigationIndex: nav,
		NavigationHash:  "nav-proto",
	}))

	require.NoFileExists(t, filepath.Join(outDir, "references", "idl-contracts.md"))
	skillMD := readGeneratedFile(t, outDir, "SKILL.md")
	require.NotContains(t, skillMD, "./references/idl-contracts.md")
	require.Contains(t, skillMD, "HealthService")
	require.Contains(t, skillMD, "Check")
	audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
	require.Zero(t, audit.MicroFiles)
	require.Zero(t, audit.BrokenLinks)
	assertNoBrokenMarkdownLinks(t, outDir)
}

// P1-5: InlineArchitecture 复用单一 architecture 模板，完整保留 Layer.Responsibilities、全部 Layer.Files、ModuleInfo 全字段与多行 DataFlow。
func TestAuditP15_InlineArchitecturePreservesResponsibilitiesAllFilesAndStructuredFlow(t *testing.T) {
	t.Run("micro architecture inlines full Layer.Responsibilities and all Layer.Files", func(t *testing.T) {
		profileRepo := &mocks.MockProjectProfileRepository{
			GetFn: func(context.Context) (*domain.ProjectProfile, error) {
				return &domain.ProjectProfile{
					ProjectName: "arch-demo",
					Language:    "go",
					Layers: []domain.ArchitectureLayer{
						{
							Name:             "service",
							Description:      "核心业务编排层",
							Responsibilities: []string{"知识校验", "计划构建"},
							Files:            []string{"internal/service/a.go", "internal/service/b.go", "internal/service/c.go"},
						},
					},
					KeyModules: []domain.ModuleInfo{
						{
							Name:             "generator",
							Path:             "internal/service/generator",
							Description:      "技能生成引擎",
							Responsibilities: []string{"参考页管线", "微文件内联"},
							KeyMethods:       []string{"GenerateSkills", "Build"},
							Dependencies:     []string{"skilloutput"},
							Dependents:       []string{"sync"},
						},
					},
				}, nil
			},
		}
		svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
			ProjectCfg: config.ProjectConfig{Name: "arch-demo", Language: "go"},
		})
		outDir := t.TempDir()
		require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

		// 体量小应自动内联进 SKILL.md，且全部细节零丢失。
		require.NoFileExists(t, filepath.Join(outDir, "references", "architecture.md"))
		skillMD := readGeneratedFile(t, outDir, "SKILL.md")
		require.Contains(t, skillMD, "知识校验")
		require.Contains(t, skillMD, "计划构建")
		require.Contains(t, skillMD, "internal/service/a.go")
		require.Contains(t, skillMD, "internal/service/b.go")
		require.Contains(t, skillMD, "internal/service/c.go")
		require.Contains(t, skillMD, "参考页管线")
		require.Contains(t, skillMD, "GenerateSkills")
		require.Contains(t, skillMD, "sync")
		require.Contains(t, skillMD, "### 架构分层", "inlined architecture subsections must stay at H3 without skipping from H2 to H4")
		require.Contains(t, skillMD, "### 关键模块")
		require.NotContains(t, skillMD, "#### 架构分层")
		require.Zero(t, skilloutput.AuditGeneratedQuality(outDir, nil, nil).MicroFiles)
		assertNoBrokenMarkdownLinks(t, outDir)
	})

	t.Run("multiline DataFlow and DependencyGraph keep line breaks without flattening", func(t *testing.T) {
		profileRepo := &mocks.MockProjectProfileRepository{
			GetFn: func(context.Context) (*domain.ProjectProfile, error) {
				return &domain.ProjectProfile{
					ProjectName:     "flow-demo",
					Language:        "go",
					DataFlow:        "CLI Input\n  -> Planner\n  -> Renderer",
					DependencyGraph: "cmd\n  -> service\n  -> infra",
					Layers: []domain.ArchitectureLayer{
						{Name: "service", Description: "编排层", Responsibilities: []string{"编排"}, Files: []string{"a.go", "b.go"}},
					},
				}, nil
			},
		}
		svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
			ProjectCfg: config.ProjectConfig{Name: "flow-demo", Language: "go"},
		})
		outDir := t.TempDir()
		require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

		archMD := readGeneratedFile(t, outDir, "references", "architecture.md")
		require.Contains(t, archMD, "CLI Input\n  -> Planner\n  -> Renderer")
		require.Contains(t, archMD, "cmd\n  -> service\n  -> infra")
		require.Zero(t, skilloutput.AuditGeneratedQuality(outDir, nil, nil).MicroFiles)
	})
}

// P1-9: .Function 与 .BadExample 内嵌反引号与 [a](b) 时通过 CommonMark mdCode 安全输出且通过 AuditReadiness。
func TestAuditP19_MdCodeProtectsEmbeddedBackticksInFunctionAndBadExample(t *testing.T) {
	hardPat := domain.NewPattern("p-bt", "Avoid Raw Backtick Injection", domain.CategoryError)
	hardPat.Source = domain.SourceUserDefined
	hardPat.Confidence = 0.95
	hardPat.SetDescription("Raw struct tag or template literals with backticks must not break markdown code spans.")
	hardPat.SetRule("Always escape backtick sequences when rendering code spans.")
	hardPat.SetExamples("mdCode(val)", "bad := `prefix` + \"[broken](missing-anti.md)\"")
	hardPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/templates/skills/loader.go", Line: 260, Symbol: "markdownInlineCode", Kind: "function"},
	}

	method := domain.BusinessMethod{
		Name:          "ParseTagged",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/templates/skills/loader.go:260"},
		Description:   "parses struct with raw backtick tags safely",
		Usage:         "call before rendering markdown",
		Function:      "func ParseTagged(v struct{ Tag string `json:\"t\" doc:\"[broken](missing-fn.md)\"` }) error",
		Prerequisites: "valid input",
		Returns:       "error on invalid tag",
		Type:          "domain",
	}

	mockPattern := &mocks.MockPatternRepository{
		GetAllFn: func(context.Context) ([]domain.Pattern, error) {
			return []domain.Pattern{*hardPat}, nil
		},
	}
	mockProfile := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{
				ProjectName:     "mdcode-demo",
				Language:        "go",
				BusinessMethods: []domain.BusinessMethod{method},
			}, nil
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			svc := newGeneratorService(mockPattern, mockProfile, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "mdcode-demo", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir), "AuditReadiness must pass when .Function and .BadExample contain backticks + [a](b)")

			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, "missing-fn.md")
			require.Contains(t, skillMD, "missing-anti.md")
			require.Contains(t, skillMD, "``")
			// 使用真实 CommonMark AST 校验（AuditReadiness + AuditGeneratedQuality）验证多反引号定界内无断链泄漏。
			require.NoError(t, skilloutput.AuditReadiness(outDir, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md"},
			}))
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, []domain.Pattern{*hardPat})
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
			require.Zero(t, audit.MicroFiles)
		})
	}
}

// P2 Flatten: 硬约束同时保留 Rule 与 Description、解除 4 锚截断、目录摘要截断带省略号、非命令规则不重复渲染。
func TestAuditP2_FlattenPreservesHardConstraintDescriptionAllAnchorsAndEllipsis(t *testing.T) {
	hardPat := domain.NewPattern("p-hard-full", "Atomic Write Contract", domain.CategoryError)
	hardPat.Source = domain.SourceUserDefined
	hardPat.Confidence = 0.95
	hardPat.SetDescription("Explains why partial writes corrupt staged skill directories on crash.")
	hardPat.SetRule("Always stage files in a temp directory and atomically swap.")
	hardPat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/a.go", Line: 10, Symbol: "StageA", Kind: "func"},
		{Path: "internal/b.go", Line: 20, Symbol: "StageB", Kind: "func"},
		{Path: "internal/c.go", Line: 30, Symbol: "StageC", Kind: "func"},
		{Path: "internal/d.go", Line: 40, Symbol: "StageD", Kind: "func"},
		{Path: "internal/e.go", Line: 50, Symbol: "StageE", Kind: "func"},
		{Path: "internal/f.go", Line: 60, Symbol: "StageF", Kind: "func"},
	}

	_, expanded, groups, _ := selectConstraintsAndPatterns([]domain.Pattern{*hardPat}, nil, nil, "zh-CN", false)
	require.Len(t, expanded, 1)
	require.Equal(t, "Explains why partial writes corrupt staged skill directories on crash.", expanded[0].Description)
	require.Len(t, expanded[0].Anchors, 6, "must not truncate anchors at 4")
	require.Equal(t, "StageF", expanded[0].Anchors[5].Symbol)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Items[0].Locations, 6)

	// 目录摘要超长时使用带省略号的语义截断，不出现裸断字。
	longDesc := strings.Repeat("服务编排与权限校验逻辑负责协调多个核心模块状态机并维护事务边界", 4)
	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/app.go", Language: "go"},
		},
	}
	profile := &domain.ProjectProfile{
		KeyModules: []domain.ModuleInfo{
			{Name: "internal", Path: "internal", Description: longDesc},
		},
	}
	rows, _ := buildDirectoryOverview(nav, profile, nil, nil, "zh-CN")
	require.Len(t, rows, 1)
	require.True(t, strings.HasSuffix(rows[0].Summary, "…"), "overlong directory summary should end with ellipsis, got %q", rows[0].Summary)
}

// R2-P1-3: 多行 DataFlow / DependencyGraph 自带 ``` / ```mermaid 围栏与 [bad](missing.md) 时，
// 模板通过 mdCodeBlock 动态多反引号围栏安全包裹，不破坏后续章节且完整通过 AuditReadiness。
func TestAuditR2P13_FencedDataFlowAndDependencyGraphPassReadiness(t *testing.T) {
	fencedFlow := "```mermaid\ngraph LR\n  Client --> API\n  %% [bad](missing-flow.md)\n```"
	fencedDep := "````text\ncmd -> service\n[bad](missing-dep.md)\n````"

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run("standalone/"+locale, func(t *testing.T) {
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "fenced-demo",
						Language:        "go",
						DataFlow:        fencedFlow,
						DependencyGraph: fencedDep,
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

			archMD := readGeneratedFile(t, outDir, "references", "architecture.md")
			require.Contains(t, archMD, "````text\n```mermaid")
			require.Contains(t, archMD, "`````text\n````text")
			require.Contains(t, archMD, "HTTP layer", "subsequent sections after fenced DataFlow must remain outside code block")
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
			require.Zero(t, audit.MicroFiles)
		})

		t.Run("inlined/"+locale, func(t *testing.T) {
			methods := make([]domain.BusinessMethod, 0, 6)
			for i := 0; i < 6; i++ {
				methods = append(methods, domain.BusinessMethod{
					Name:          "HandleOp" + string(rune('A'+i)),
					CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/op.go:10"},
					Description:   "核心业务入口说明_" + string(rune('A'+i)) + "：执行完整状态机校验、事务边界保护与幂等落盘",
					Usage:         "Call before writing state to ensure invariants hold across all callers and background tasks",
					Function:      "func HandleOp" + string(rune('A'+i)) + "(ctx context.Context, req OpRequest) (OpResult, error)",
					Prerequisites: "non-empty request with validated tenant scope",
					Returns:       "persisted result or domain validation error",
					Type:          "domain",
				})
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:     "inline-fenced",
						Language:        "go",
						DataFlow:        "```\nClient -> API\n[bad](missing-inline.md)\n```",
						BusinessMethods: methods,
					}, nil
				},
			}
			svc := newGeneratorService(&mocks.MockPatternRepository{}, profileRepo, skills.NewLoader(locale), &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "inline-fenced", Language: "go"},
			})
			outDir := t.TempDir()
			require.NoError(t, svc.GenerateSkills(context.Background(), outDir))

			require.NoFileExists(t, filepath.Join(outDir, "references", "architecture.md"))
			require.FileExists(t, filepath.Join(outDir, "references", "entries.md"))
			skillMD := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillMD, "````text\n```")
			require.Contains(t, skillMD, "./references/entries.md", "following SKILL.md references section must not be swallowed by fence")
			// P2-1: 内联架构二级标题下不吞后续章节且无多余跳级。
			if locale == "zh-CN" {
				require.Contains(t, skillMD, "## 架构、权威规范与工程文档")
				require.Contains(t, skillMD, "## 按需参考")
			} else {
				require.Contains(t, skillMD, "## Architecture, Authoritative Rules & Engineering Docs")
				require.Contains(t, skillMD, "## On-Demand References")
			}
			audit := skilloutput.AuditGeneratedQuality(outDir, nil, nil)
			require.Zero(t, audit.BrokenLinks)
			require.Zero(t, audit.BrokenAnchors)
			require.Zero(t, audit.MicroFiles)
		})
	}
}
