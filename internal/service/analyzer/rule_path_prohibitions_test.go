package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/stretchr/testify/require"
)

func TestParseRuleForbiddenPathsRespectsClausesAndMarkdownLists(t *testing.T) {
	md := `
# 代码边界规范

1. 严禁手工修改 ` + "`internal/dao_gen/`" + ` 或 ` + "`pkg/proto_gen/**/*.go`" + `，业务扩展请放在 ` + "`internal/custom/`" + `。
2. Do not edit ` + "`generated/client/`" + ` manually; instead use ` + "`src/adapters/`" + `.
3. Never use ` + "`internal/legacy_gen/`" + ` for new business features.
4. 禁止直接运行 ` + "`go test ./...`" + ` 跳过校验。

### 禁止手动修改的目录
- ` + "`api/v1/auto/`" + `
- ` + "`vendor_gen/bindings/`" + `

` + "```markdown\n" + `
严禁修改 ` + "`docs/example_in_fence/`" + `
` + "```" + `
`
	rules := parseRuleForbiddenPaths(md)
	got := make([]string, 0, len(rules))
	for _, r := range rules {
		got = append(got, r.prefix)
	}
	require.Equal(t, []string{
		"api/v1/auto",
		"generated/client",
		"internal/dao_gen",
		"internal/legacy_gen",
		"pkg/proto_gen",
		"vendor_gen/bindings",
	}, got)
}

func TestCurrentPatternValidatorEnforcesRulePathProhibitionsAndBlocksGoMain(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	// 本地 rules/*.md + 工作区上下文注入规则双来源（故意用普通文件名 user_model.go，验证规则禁令独立于 _gen.go 后缀生效）。
	write("rules/codegen-boundary.md", "严禁手工修改 `internal/dao_gen/` 下的生成代码，业务扩展请放在 `internal/custom/`。\n")
	write("internal/dao_gen/user_model.go", "package dao_gen\nfunc QueryUser(id string) error { return nil }\n")
	write("internal/custom/user_ext.go", "package custom\nfunc EnrichUser(id string) error { return nil }\n")
	write("cmd/app/main.go", "package main\nfunc main() { Start() }\nfunc Start() error { return nil }\n")
	write("web/entry.ts", "export function main(req: string): string { return req; }\n")

	ctx := maintained.WithScopedRules(context.Background(), []domain.Rule{
		{
			ID:      "ws-readonly-pb",
			Name:    "Read-only protobuf output",
			Content: "Do not edit `pkg/pb_out/` manually.",
		},
	})
	write("pkg/pb_out/order.go", "package pb_out\nfunc EncodeOrder() []byte { return nil }\n")

	// 1. 冲突条目：把受禁目录推为“可复用手写扩展点” -> 必须被拦截。
	conflictExt := domain.NewPattern("conflict-ext", "DAO Custom Extension Point", domain.CategoryBusiness)
	conflictExt.Rule = "Add custom queries in internal/dao_gen/user_model.go as a reusable extension point."
	conflictExt.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}
	conflictExt.BusinessMethod = &domain.BusinessMethod{
		Name:         "QueryUser",
		CodeLocation: domain.CodeLocation{CurrentLocation: "internal/dao_gen/user_model.go:2"},
		Function:     "func QueryUser(id string) error",
	}

	// 2. 冲突条目：工作区规则受禁目录 `pkg/pb_out/` 被推为手写扩展 -> 必须被拦截。
	wsConflict := domain.NewPattern("ws-conflict", "Protobuf Helper", domain.CategoryBusiness)
	wsConflict.Rule = "Extend EncodeOrder in pkg/pb_out/order.go for custom fields."
	wsConflict.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "pkg/pb_out/order.go", Line: 2, Symbol: "EncodeOrder", Kind: "function"}}

	// 3. 合法条目：允许目录 `internal/custom/`，但错误挂了受禁目录 BusinessMethod -> 保留模式、剥离受禁 BusinessMethod。
	mixedAllowed := domain.NewPattern("custom-enrich", "Custom User Enrichment", domain.CategoryBusiness)
	mixedAllowed.Rule = "Enrich user metadata inside internal/custom/user_ext.go."
	mixedAllowed.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/custom/user_ext.go", Line: 2, Symbol: "EnrichUser", Kind: "function"}}
	mixedAllowed.BusinessMethod = &domain.BusinessMethod{
		Name:         "QueryUser",
		CodeLocation: domain.CodeLocation{CurrentLocation: "internal/dao_gen/user_model.go:2"},
		Function:     "func QueryUser(id string) error",
	}

	// 4. 警示条目（中英文 + 转折允许目录）：含前置否定词或把扩展指向允许目录时必须完整保留，绝不误杀。
	warningKeep := domain.NewPattern("readonly-warning", "Generated DAO Read-Only Boundary", domain.CategoryStructure)
	warningKeep.Rule = "Never manually edit auto-generated files under internal/dao_gen/; regenerate via codegen."
	warningKeep.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	zhWarningKeep := domain.NewPattern("zh-readonly-warning", "生成目录只读约束", domain.CategoryStructure)
	zhWarningKeep.Rule = "严禁手工修改 internal/dao_gen/ 下的生成代码。"
	zhWarningKeep.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	zhContrastKeep := domain.NewPattern("zh-contrast-warning", "扩展落点指引", domain.CategoryStructure)
	zhContrastKeep.Rule = "禁止直接修改 internal/dao_gen/，手写扩展请放在 internal/custom/。"
	zhContrastKeep.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	enContrastKeep := domain.NewPattern("en-contrast-warning", "Extension Placement Rule", domain.CategoryStructure)
	enContrastKeep.Rule = "Do not edit internal/dao_gen/ directly; add custom extensions in internal/custom/."
	enContrastKeep.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	// 4b. 表面带免责前半句但后半句明确推广修改受禁目录的违规条目，必须按子句精准拦截。
	sneakyConflict := domain.NewPattern("sneaky-conflict", "Hook Override", domain.CategoryBusiness)
	sneakyConflict.Rule = "Never edit internal/dao_gen/ by hand; however, edit internal/dao_gen/user_model.go directly to add custom hooks."
	sneakyConflict.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	zhPromoteConflict := domain.NewPattern("zh-promote-conflict", "受禁目录推广冲突", domain.CategoryBusiness)
	zhPromoteConflict.Rule = "可直接修改 internal/dao_gen/user_model.go 作为可复用扩展点。"
	zhPromoteConflict.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	// 4c. 无空格中文直接拼接受禁路径的违规推广，以及无空格中文指向允许目录的合规警示。
	zhNoSpaceConflict := domain.NewPattern("zh-nospace-conflict", "无空格违规推广", domain.CategoryBusiness)
	zhNoSpaceConflict.Rule = "可直接修改internal/dao_gen/user_model.go作为可复用扩展点。"
	zhNoSpaceConflict.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	zhNoSpaceContrastKeep := domain.NewPattern("zh-nospace-contrast", "无空格合规落点指引", domain.CategoryStructure)
	zhNoSpaceContrastKeep.Rule = "禁止直接修改internal/dao_gen/，手写扩展请放在internal/custom/。"
	zhNoSpaceContrastKeep.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/dao_gen/user_model.go", Line: 2, Symbol: "QueryUser", Kind: "function"}}

	// 5. Go func main() 证据符号必须被拦截，TS export function main() 必须放行。
	goMainPattern := domain.NewPattern("go-main-ev", "Go Main Entry", domain.CategoryBusiness)
	goMainPattern.Rule = "Boot application via main."
	goMainPattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "cmd/app/main.go", Line: 2, Symbol: "main", Kind: "function"}}

	tsMainPattern := domain.NewPattern("ts-main-ev", "TS Exported Main Flow", domain.CategoryBusiness)
	tsMainPattern.Rule = "Process frontend payload through exported main handler."
	tsMainPattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "web/entry.ts", Line: 1, Symbol: "main", Kind: "function"}}

	all := []domain.Pattern{
		*conflictExt, *wsConflict, *mixedAllowed,
		*warningKeep, *zhWarningKeep, *zhContrastKeep, *enContrastKeep, *zhNoSpaceContrastKeep,
		*sneakyConflict, *zhPromoteConflict, *zhNoSpaceConflict,
		*goMainPattern, *tsMainPattern,
	}
	validator, err := newCurrentPatternValidator(ctx, root, all, sourcecode.NewResolver("embedded"))
	require.NoError(t, err)
	validated := validator.validatePatterns(all)

	byID := make(map[string]domain.Pattern, len(validated))
	for _, p := range validated {
		byID[p.ID] = p
	}
	require.NotContains(t, byID, "conflict-ext", "promoting forbidden directory as extension point must be blocked")
	require.NotContains(t, byID, "ws-conflict", "workspace-scoped forbidden directory must be blocked")
	require.NotContains(t, byID, "sneaky-conflict", "mixed disclaimer + promotion of forbidden file must be blocked")
	require.NotContains(t, byID, "zh-promote-conflict", "Chinese direct promotion of forbidden directory must be blocked")
	require.NotContains(t, byID, "zh-nospace-conflict", "no-space Chinese promotion of forbidden directory must be blocked")
	require.NotContains(t, byID, "go-main-ev", "Go func main() must be excluded from pattern evidence symbols")

	require.Contains(t, byID, "custom-enrich", "allowed directory pattern must survive")
	require.Nil(t, byID["custom-enrich"].BusinessMethod, "forbidden BusinessMethod must be stripped")
	require.Contains(t, byID, "readonly-warning", "prohibition-framed read-only warning must be preserved")
	require.Contains(t, byID, "zh-readonly-warning", "Chinese prohibition warning containing 手工修改 must not be false-killed")
	require.Contains(t, byID, "zh-contrast-warning", "Chinese prohibition + contrast allowed dir must not be false-killed")
	require.Contains(t, byID, "zh-nospace-contrast", "no-space Chinese prohibition + allowed dir must not be false-killed")
	require.Contains(t, byID, "en-contrast-warning", "English prohibition + contrast allowed dir must not be false-killed")
	require.Contains(t, byID, "ts-main-ev", "TS export function main() must remain allowed")
}
