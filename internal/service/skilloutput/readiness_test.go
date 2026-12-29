package skilloutput

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/require"
	markdownast "github.com/yuin/goldmark/ast"
)

func TestMain(m *testing.M) {
	_ = i18n.Init("en-US")
	os.Exit(m.Run())
}

func TestAuditReadinessAcceptsCompleteSkill(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Spec](./references/spec.md)\n\nrequires_authorization\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "spec.md"), []byte("# Spec\n\nAGENTS.md\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{
		ExpectedFiles: []string{"SKILL.md", "references/spec.md"},
		RequiredContent: map[string][]string{
			"SKILL.md":           {"requires_authorization"},
			"references/spec.md": {"AGENTS.md"},
		},
	})

	require.NoError(t, err)
}

func TestAuditReadinessLocalizesToChineseAndProvidesUIErrorDetail(t *testing.T) {
	t.Cleanup(func() { _ = i18n.Init("en-US") })
	require.NoError(t, i18n.Init("zh-CN"))

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo\n---\n\n[Broken](./missing.md)\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "技能就绪校验")
	require.Contains(t, err.Error(), "失效链接")

	var provider interface {
		UIErrorDetail() (title, cause, diagnostics string, hints []string)
	}
	require.ErrorAs(t, err, &provider)
	title, cause, _, hints := provider.UIErrorDetail()
	require.Contains(t, title, "就绪校验失败")
	require.Contains(t, cause, "./missing.md")
	require.NotEmpty(t, hints)
}

func TestAuditReadinessRejectsBrokenLocalLink(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Missing](./references/missing.md)\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "broken link")
}

func TestAuditReadinessIgnoresCodeLikeIndexExpression(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\nctx deadline uses params[\"deadline\"](RFC3339Nano).\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessIgnoresGoGenericCall(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n调用 gobase.SetCtxValue[bool](ctx, gobase.ENABLE_BRUSH_DATA, true) 开启防刷标记。\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessIgnoresSourceCallWithEllipsisPlaceholder(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\nThe parser treats value[idx](...) as a Markdown link.\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessStillChecksRealLinkAfterEllipsisPlaceholder(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\nvalue[idx](...) and [Missing](./missing.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})
	require.ErrorContains(t, err, "broken link")
	require.ErrorContains(t, err, "./missing.md")
}

func TestAuditReadinessIgnoresExtremeCodeLikeExpressions(t *testing.T) {
	tests := []struct {
		name       string
		expression string
	}{
		{name: "single generic argument", expression: "factory.New[Client](ctx)"},
		{name: "multiple generic arguments", expression: "factory.New[Key,Value](ctx)"},
		{name: "multiple call arguments", expression: "factory.New[Client](ctx,opts)"},
		{name: "nested call argument", expression: "factory.New[Client](resolve(ctx))"},
		{name: "numeric index invocation", expression: "handlers[0](ctx)"},
		{name: "double quoted index invocation", expression: `params["deadline"](RFC3339Nano)`},
		{name: "single quoted index invocation", expression: "params['deadline'](RFC3339Nano)"},
		{name: "chained index invocation", expression: `registry.Lookup()["handler"](ctx)`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n" + test.expression + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

			require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
		})
	}
}

func TestAuditReadinessStillChecksAdjacentRealLinks(t *testing.T) {
	tests := []struct {
		name string
		link string
	}{
		{name: "word label", link: "prefix[Missing](./missing.md)"},
		{name: "generic shaped label", link: "prefix[Client](./missing.md)"},
		{name: "numeric label", link: "prefix[0](./missing.md)"},
		{name: "quoted label", link: `prefix["key"](./missing.md)`},
		{name: "formatted label", link: "prefix[*Client*](./missing.md)"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n" + test.link + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

			err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

			require.ErrorContains(t, err, "broken link")
			require.ErrorContains(t, err, "./missing.md")
		})
	}
}

func TestAuditReadinessAcceptsLinkWithTitle(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Spec](./references/spec.md \"项目规范\")\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "spec.md"), []byte("# Spec\n"), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessRejectsBrokenReferenceLink(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n查看[项目规范][spec]。\n\n[spec]: ./references/missing.md\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "broken link")
	require.ErrorContains(t, err, "./references/missing.md")
}

func TestAuditReadinessRejectsBrokenImage(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n![架构图](./references/missing.png)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "broken link")
	require.ErrorContains(t, err, "./references/missing.png")
}

func TestAuditReadinessChecksAdjacentMarkdownLink(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\nprefix[Missing](./missing.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})
	require.ErrorContains(t, err, "broken link")
}

func TestAuditReadinessIgnoresCodeSpansAndFences(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n`[Missing](./missing.md)`\n\n```go\n[Missing](./missing.md)\n```\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessRejectsMissingCriticalProjection(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{RequiredContent: map[string][]string{
		"SKILL.md": {"forbidden"},
	}})

	require.ErrorContains(t, err, "missing required projection")
}

func TestAuditReadinessRejectsMissingAuthoritativeRuleBody(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "project-spec.md"), []byte("# Project Spec\n\nCLAUDE.md\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{RequiredContent: map[string][]string{
		"references/project-spec.md": {"preserve the declared contract boundary"},
	}})

	require.ErrorContains(t, err, "missing required projection")
}

func TestAuditReadinessRejectsInvalidFrontmatter(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "missing", content: "# Demo\n", want: "must start with YAML frontmatter"},
		{name: "unclosed", content: "---\nname: demo\n", want: "frontmatter is not closed"},
		{name: "invalid yaml", content: "---\nname: [demo\n---\n", want: "invalid SKILL.md frontmatter"},
		{name: "missing name", content: "---\ndescription: Demo\n---\n", want: "requires non-empty name"},
		{name: "missing description", content: "---\nname: demo\n---\n", want: "requires non-empty description"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(test.content), 0o644))

			err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestAuditReadinessRequiresSkillAndExpectedFiles(t *testing.T) {
	root := t.TempDir()
	err := AuditReadiness(root, ReadinessRequirements{})
	require.ErrorContains(t, err, "read SKILL.md")

	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\ndescription: Demo\n---\n"), 0o644))
	err = AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"references/missing.md"}})
	require.ErrorContains(t, err, "expected file")

	require.NoError(t, os.Mkdir(filepath.Join(root, "references"), 0o755))
	err = AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"references"}})
	require.ErrorContains(t, err, "is not a regular file")
}

func TestAuditReadinessRejectsMissingRequiredProjectionFile(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo\ndescription: Demo\n---\n"), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{RequiredContent: map[string][]string{
		"references/missing.md": {"required"},
	}})

	require.ErrorContains(t, err, "read required projection")
}

func TestAuditReadinessRejectsLinkEscapingSkillRoot(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Outside](../outside.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "escapes skill root")
}

func TestAuditReadinessIgnoresNonLocalLinksAndNonMarkdownFiles(t *testing.T) {
	root := t.TempDir()
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n# Section\n\n[Anchor](#section) [Mail](mailto:dev@example.com) [Web](https://example.com)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("[Missing](./missing.md)\n"), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessValidatesInPageAndCrossPageAnchorsWithGFMDuplicateRules(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))

	detail := "# Methods\n\n## Validate\n\nfirst\n\n## Validate\n\nsecond\n\n## Validate\n\nthird\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "detail.md"), []byte(detail), 0o644))

	// GFM 重复标题锚点 #validate、#validate-1、#validate-2 全部有效。
	validSkill := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n# Overview\n\n- [Self](#overview)\n- [V0](./references/detail.md#validate)\n- [V1](./references/detail.md#validate-1)\n- [V2](./references/detail.md#validate-2)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(validSkill), 0o644))
	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md", "references/detail.md"}}))

	// 页内死锚点必须被拦截。
	deadInPage := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n# Overview\n\n[Dead](#nonexistent-heading)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(deadInPage), 0o644))
	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})
	require.ErrorContains(t, err, "broken anchor")

	// 跨文件死锚点（如超出重复次数的 #validate-3）必须被拦截。
	deadCrossPage := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n# Overview\n\n[Dead](./references/detail.md#validate-3)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(deadCrossPage), 0o644))
	err = AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md", "references/detail.md"}})
	require.ErrorContains(t, err, "broken anchor")
}

func TestAuditReadinessAcceptsLocalLinkFragment(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Spec](./references/spec.md#section)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "spec.md"), []byte("# Section\n"), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessFindsBrokenLinkAtEndOfLargeDocument(t *testing.T) {
	root := t.TempDir()
	var content strings.Builder
	content.WriteString("---\nname: demo-dev\ndescription: Demo skill\n---\n\n")
	for range 4096 {
		content.WriteString("factory.New[Client](ctx)\n")
	}
	content.WriteString("\n[Missing](./missing.md)\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content.String()), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "broken link")
	require.ErrorContains(t, err, "./missing.md")
}

func TestAuditReadinessRejectsMarkdownSymlinkEscapingSkillRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 创建符号链接需要额外权限")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("outside\n"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "outside.md")))
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Outside](./outside.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}})

	require.ErrorContains(t, err, "escapes skill root")
}

func TestAuditReadinessAcceptsMarkdownSymlinkWithinSkillRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 创建符号链接需要额外权限")
	}
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "spec.md"), []byte("# Spec\n"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(root, "references", "spec.md"), filepath.Join(root, "spec.md")))
	content := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Spec](./spec.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644))

	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestAuditReadinessReportsUnreadableMarkdownEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 创建符号链接需要额外权限")
	}
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(root, "missing-target"), filepath.Join(root, "broken.md")))

	require.Error(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md"}}))
}

func TestMarkdownLinkTargetsPreservesCommonMarkSemantics(t *testing.T) {
	content := "[Inline](inline.md) ![Image](image.png) [Reference][spec]\n\n[spec]: reference.md\n"

	require.Equal(t, []string{"inline.md", "image.png", "reference.md"}, markdownLinkTargets(content))
}

func TestAuditMarkdownLinksRejectsMissingRoot(t *testing.T) {
	err := auditMarkdownLinks(filepath.Join(t.TempDir(), "missing"))

	require.Error(t, err)
}

func TestEmbeddedSourceExpressionLinkRequiresTextLabel(t *testing.T) {
	require.False(t, isEmbeddedSourceExpressionLink(markdownast.NewLink(), nil))
}

func TestCleanAuditPaths(t *testing.T) {
	paths := cleanAuditPaths([]string{"", ".", "../outside", "references/spec.md", "references/../references/spec.md"})

	require.Equal(t, []string{"references/spec.md"}, paths)
}

func TestAuditReadinessAcceptsAllowedExternalRootAndRejectsMissingOrUnauthorizedEscape(t *testing.T) {
	wsDir := t.TempDir()
	wsRulesDir := filepath.Join(wsDir, ".agents", "skills", "suite-workspace-dev", "rules")
	require.NoError(t, os.MkdirAll(wsRulesDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(wsRulesDir, "boundary.md"), []byte("# Boundary\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(wsDir, "unauthorized.md"), []byte("# Outside\n"), 0o644))

	childSkillRoot := filepath.Join(wsDir, "apps", "billing", ".agents", "skills", "billing-dev")
	require.NoError(t, os.MkdirAll(childSkillRoot, 0o755))

	validContent := "---\nname: billing-dev\ndescription: Billing skill\n---\n\n[Boundary](../../../../../.agents/skills/suite-workspace-dev/rules/boundary.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkillRoot, "SKILL.md"), []byte(validContent), 0o644))

	require.NoError(t, AuditReadiness(childSkillRoot, ReadinessRequirements{
		ExpectedFiles:        []string{"SKILL.md"},
		AllowedExternalRoots: []string{wsRulesDir},
	}))

	// 同一受控外部目录下若目标文件缺失，必须以 broken link 拦截。
	brokenContent := "---\nname: billing-dev\ndescription: Billing skill\n---\n\n[Missing](../../../../../.agents/skills/suite-workspace-dev/rules/missing.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkillRoot, "SKILL.md"), []byte(brokenContent), 0o644))
	err := AuditReadiness(childSkillRoot, ReadinessRequirements{
		ExpectedFiles:        []string{"SKILL.md"},
		AllowedExternalRoots: []string{wsRulesDir},
	})
	require.ErrorContains(t, err, "broken link")

	// 跳出受控外部目录的链接仍必须以 escapes skill root 拦截。
	escapeContent := "---\nname: billing-dev\ndescription: Billing skill\n---\n\n[Escape](../../../../../unauthorized.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkillRoot, "SKILL.md"), []byte(escapeContent), 0o644))
	err = AuditReadiness(childSkillRoot, ReadinessRequirements{
		ExpectedFiles:        []string{"SKILL.md"},
		AllowedExternalRoots: []string{wsRulesDir},
	})
	require.ErrorContains(t, err, "escapes skill root")
}

func TestGFMHeadingAnchorStrictRules(t *testing.T) {
	cases := []struct {
		heading string
		want    string
	}{
		{heading: "Foo_Bar", want: "foo_bar"},
		{heading: "pkg.Interface", want: "pkginterface"},
		{heading: "(*Client).Call_V2", want: "clientcall_v2"},
		{heading: "Result<T>", want: "resultt"},
		{heading: "Option<Box<T>>", want: "optionboxt"},
		{heading: "Map<K, V>", want: "mapk-v"},
		{heading: "中文_标题.v1", want: "中文_标题v1"},
		{heading: "Foo - Bar", want: "foo---bar"},
		{heading: "Validate (sub/path)", want: "validate-subpath"},
		{heading: "a*b.c_d-e", want: "abc_d-e"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, GFMHeadingAnchor(tc.heading), "heading=%q", tc.heading)
	}

	// 普通重名序列：foo / foo-1 / foo-2
	used := make(map[string]bool)
	require.Equal(t, "foo_bar", AllocateGFMHeadingAnchor("Foo_Bar", used))
	require.Equal(t, "foo_bar-1", AllocateGFMHeadingAnchor("Foo_Bar", used))
	require.Equal(t, "foo_bar-2", AllocateGFMHeadingAnchor("foo_bar", used))

	// 交叉碰撞序列 A：Foo / Foo / Foo-1 -> foo / foo-1 / foo-1-1（严禁复用已被占用的 foo-1）
	usedSeqA := make(map[string]bool)
	require.Equal(t, "foo", AllocateGFMHeadingAnchor("Foo", usedSeqA))
	require.Equal(t, "foo-1", AllocateGFMHeadingAnchor("Foo", usedSeqA))
	require.Equal(t, "foo-1-1", AllocateGFMHeadingAnchor("Foo-1", usedSeqA))

	// 交叉碰撞序列 B：Foo / Foo-1 / Foo -> foo / foo-1 / foo-2（跳过已占用的 foo-1）
	usedSeqB := make(map[string]bool)
	require.Equal(t, "foo", AllocateGFMHeadingAnchor("Foo", usedSeqB))
	require.Equal(t, "foo-1", AllocateGFMHeadingAnchor("Foo-1", usedSeqB))
	require.Equal(t, "foo-2", AllocateGFMHeadingAnchor("Foo", usedSeqB))
}

func TestAuditReadinessGenericAngleBracketHeadingsAndCrossCollisionSequences(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))

	// 1. 跨语言泛型标题（含 RawHTML 形式的 <T>、嵌套泛型、带逗号泛型与反引号包裹）与 GFMHeadingAnchor 100% 一致。
	genericsDoc := strings.Join([]string{
		"# Generics",
		"",
		"## Result<T>",
		"",
		"## Option<Box<T>>",
		"",
		"## Map<K, V>",
		"",
		"## std::vector<int>",
		"",
		"## List<Foo_Bar>",
		"",
		"## `Task<TResult>`",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "generics.md"), []byte(genericsDoc), 0o644))

	// 2. Foo / Foo / Foo-1 与 Bar / Bar-1 / Bar 两种交叉碰撞序列在 AST 校验中全部无碰撞对齐。
	collisionsDoc := strings.Join([]string{
		"# Collisions",
		"",
		"## Foo",
		"",
		"## Foo",
		"",
		"## Foo-1",
		"",
		"## Bar",
		"",
		"## Bar-1",
		"",
		"## Bar",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "collisions.md"), []byte(collisionsDoc), 0o644))

	skill := strings.Join([]string{
		"---",
		"name: demo-dev",
		"description: Demo skill",
		"---",
		"",
		"- [Result](./references/generics.md#" + GFMHeadingAnchor("Result<T>") + ")",
		"- [Option](./references/generics.md#" + GFMHeadingAnchor("Option<Box<T>>") + ")",
		"- [Map](./references/generics.md#" + GFMHeadingAnchor("Map<K, V>") + ")",
		"- [Vec](./references/generics.md#" + GFMHeadingAnchor("std::vector<int>") + ")",
		"- [List](./references/generics.md#" + GFMHeadingAnchor("List<Foo_Bar>") + ")",
		"- [Task](./references/generics.md#" + GFMHeadingAnchor("Task<TResult>") + ")",
		"- [Foo0](./references/collisions.md#foo)",
		"- [Foo1](./references/collisions.md#foo-1)",
		"- [Foo2](./references/collisions.md#foo-1-1)",
		"- [Bar0](./references/collisions.md#bar)",
		"- [Bar1](./references/collisions.md#bar-1)",
		"- [Bar2](./references/collisions.md#bar-2)",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skill), 0o644))
	require.NoError(t, AuditReadiness(root, ReadinessRequirements{
		ExpectedFiles: []string{"SKILL.md", "references/generics.md", "references/collisions.md"},
	}))

	// 确认旧的丢弃 <T> 产生的 #result 锚点会被拦截。
	badSkill := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Bad](./references/generics.md#result)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(badSkill), 0o644))
	err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md", "references/generics.md"}})
	require.ErrorContains(t, err, "broken anchor")
}

func TestAuditReadinessEnforcesStrictGFMAnchorsAndRejectsLegacyHyphenSubstitutions(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))

	detail := strings.Join([]string{
		"# API",
		"",
		"## Foo_Bar",
		"",
		"first",
		"",
		"## Foo_Bar",
		"",
		"second",
		"",
		"## pkg.Interface",
		"",
		"iface",
		"",
		"## (*Client).Call_V2",
		"",
		"ptr",
		"",
		"## 中文_标题.v1",
		"",
		"cjk",
		"",
		"## `Code_Span.Name`",
		"",
		"code",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "api.md"), []byte(detail), 0o644))

	validSkill := strings.Join([]string{
		"---",
		"name: demo-dev",
		"description: Demo skill",
		"---",
		"",
		"- [Foo0](./references/api.md#foo_bar)",
		"- [Foo1](./references/api.md#foo_bar-1)",
		"- [Iface](./references/api.md#pkginterface)",
		"- [Ptr](./references/api.md#clientcall_v2)",
		"- [CJK](./references/api.md#中文_标题v1)",
		"- [Code](./references/api.md#code_spanname)",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(validSkill), 0o644))
	require.NoError(t, AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md", "references/api.md"}}))

	// 旧规则把 `_` 或 `.` 替换成 `-` 的错误锚点必须被严格拒绝。
	for _, badAnchor := range []string{"#foo-bar", "#pkg-interface", "#foo_bar-2", "#中文-标题-v1"} {
		badSkill := "---\nname: demo-dev\ndescription: Demo skill\n---\n\n[Bad](./references/api.md" + badAnchor + ")\n"
		require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(badSkill), 0o644))
		err := AuditReadiness(root, ReadinessRequirements{ExpectedFiles: []string{"SKILL.md", "references/api.md"}})
		require.ErrorContains(t, err, "broken anchor", "legacy non-GFM anchor %s must be rejected", badAnchor)
	}
}
