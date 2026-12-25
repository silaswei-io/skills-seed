package sourcecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestDeterministicExcludeReasonBlocksMockDirAndMockServerFiles(t *testing.T) {
	blocked := []string{
		"mock/server.ts",
		"src/mock/orders.js",
		"mocks/repo.go",
		"web/__mocks__/client.ts",
		"mock-server.js",
		"src/mock-server.ts",
		"tools/mock_server.py",
		"src/api/orders.mock.tsx",
		"src/api/orders_mock.ts",
		"pkg/store/mock_repo.go",
		"src/mock-data.js",
	}
	for _, p := range blocked {
		require.NotEmpty(t, DeterministicExcludeReason(p), "expected mock path %s to be excluded", p)
	}
	require.True(t, IsProcedureSource("mock/server.ts"))
	require.True(t, IsProcedureSource("web/__mocks__/client.ts"))

	allowed := []string{
		"internal/orders/service.go",
		"src/views/orders.ts",
		"src/components/ServerStatus.tsx",
		"internal/mockingbird/handler.go",
	}
	for _, p := range allowed {
		require.Empty(t, DeterministicExcludeReason(p), "non-mock business path %s must not be excluded", p)
	}
}

func TestExtractNodeDeclarationHandlesMultiLineSignaturesAcrossLanguages(t *testing.T) {
	tests := []struct {
		name string
		src  string
		node codegraph.Node
		want string
	}{
		{
			name: "TS arrow function with multi-line default object and inline return object",
			src: `export const fetchCert = async (
  tenantId: string,
  opts = {
    retry: true,
    timeout: 3000,
  },
): Promise<{
  ok: boolean;
  data: string;
}> => {
  return { ok: true, data: tenantId };
};`,
			node: codegraph.Node{Name: "fetchCert", Kind: "function", Path: "web/cert.ts", Line: 1, EndLine: 12},
			want: "export const fetchCert = async (tenantId: string, opts = { retry: true, timeout: 3000 }): Promise<{ ok: boolean; data: string }>",
		},
		{
			name: "TS single-line default object arrow does not truncate at brace",
			src:  `export const buildQuery = (a: string, b = { limit: 20 }) => { return a; };`,
			node: codegraph.Node{Name: "buildQuery", Kind: "function", Path: "web/query.ts", Line: 1, EndLine: 1},
			want: "export const buildQuery = (a: string, b = { limit: 20 })",
		},
		{
			name: "TS destructured params and inline return object type",
			src: `export function formatOrder(
  { id, status = "open" }: OrderProps,
  locale = "en",
): {
  title: string;
  code: number;
} {
  return { title: id, code: 200 };
}`,
			node: codegraph.Node{Name: "formatOrder", Kind: "function", Path: "web/format.ts", Line: 1, EndLine: 9},
			want: `export function formatOrder({ id, status = "open" }: OrderProps, locale = "en"): { title: string; code: number }`,
		},
		{
			name: "TS function declaration returning a function type",
			src:  `export function makeHandler(prefix: string): (req: Request) => Response {`,
			node: codegraph.Node{Name: "makeHandler", Kind: "function", Path: "web/handler.ts", Line: 1, EndLine: 1},
			want: "export function makeHandler(prefix: string): (req: Request) => Response",
		},
		{
			name: "TS typed arrow variable skips type arrow and stops at body arrow",
			src:  `export const dispatch: (x: number) => void = (x: number) => {`,
			node: codegraph.Node{Name: "dispatch", Kind: "function", Path: "web/dispatch.ts", Line: 1, EndLine: 1},
			want: "export const dispatch: (x: number) => void = (x: number)",
		},
		{
			name: "Go multi-line receiver method with multi-line return tuple",
			src: `func (s *OrderService) CreateOrder(
	ctx context.Context, // caller context
	req *CreateOrderRequest,
) (
	*CreateOrderResponse,
	error,
) {
	return nil, nil
}`,
			node: codegraph.Node{Name: "CreateOrder", Kind: "method", Path: "internal/orders/service.go", Line: 1, EndLine: 9},
			want: "func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error)",
		},
		{
			name: "Python multi-line function with dict default and return annotation",
			src: `def compute_score(
    items: list[dict[str, int]],
    default: dict[str, int] = {"a": 1},
) -> tuple[int, str]:
    return 0, "ok"`,
			node: codegraph.Node{Name: "compute_score", Kind: "function", Path: "services/score.py", Line: 1, EndLine: 5},
			want: `def compute_score(items: list[dict[str, int]], default: dict[str, int] = {"a": 1}) -> tuple[int, str]`,
		},
		{
			name: "TS generic arrow after = with constraint object",
			src:  `export const wrap = <T extends { id: string }>(x: T): T => { return x; };`,
			node: codegraph.Node{Name: "wrap", Kind: "function", Path: "web/generic.ts", Line: 1, EndLine: 1},
			want: "export const wrap = <T extends { id: string }>(x: T): T",
		},
		{
			name: "TS async generic arrow with multi-line constraint object",
			src: `export const fetchTyped = async <
  T extends { id: string; status: string },
>(
  item: T,
): Promise<T> => {
  return item;
};`,
			node: codegraph.Node{Name: "fetchTyped", Kind: "function", Path: "web/generic.ts", Line: 1, EndLine: 7},
			want: "export const fetchTyped = async < T extends { id: string; status: string }>(item: T): Promise<T>",
		},
		{
			name: "TS higher-order arrow returning function type does not stop at return type arrow",
			src: `export const makeArrowHandler = (
  prefix: string,
): (req: Request) => Response => {
  return (req) => new Response(prefix);
};`,
			node: codegraph.Node{Name: "makeArrowHandler", Kind: "function", Path: "web/ho.ts", Line: 1, EndLine: 5},
			want: "export const makeArrowHandler = (prefix: string): (req: Request) => Response",
		},
		{
			name: "TS export default expression arrow stops at body arrow",
			src:  `export default (id: string, opts = { retry: true }): Promise<Result> => fetchItem(id, opts);`,
			node: codegraph.Node{Name: "default", Kind: "function", Path: "web/default.ts", Line: 1, EndLine: 1},
			want: "export default (id: string, opts = { retry: true }): Promise<Result>",
		},
		{
			name: "TS export default generic expression arrow",
			src:  `export default <T extends { id: string }>(item: T) => item.id;`,
			node: codegraph.Node{Name: "default", Kind: "function", Path: "web/default_gen.ts", Line: 1, EndLine: 1},
			want: "export default <T extends { id: string }>(item: T)",
		},
		{
			name: "TS multi-line custom return type after ): newline",
			src: `export function loadUser(
  id: string,
):
  UserResponse {
  return { id };
}`,
			node: codegraph.Node{Name: "loadUser", Kind: "function", Path: "web/user.ts", Line: 1, EndLine: 6},
			want: "export function loadUser(id: string): UserResponse",
		},
		{
			name: "Rust multi-line generic function with where clause",
			src: `pub async fn process_batch<T: Send>(
    items: Vec<T>,
) -> Result<usize, Error>
where
    T: Clone,
{
    Ok(items.len())
}`,
			node: codegraph.Node{Name: "process_batch", Kind: "function", Path: "src/batch.rs", Line: 1, EndLine: 8},
			want: "pub async fn process_batch<T: Send>(items: Vec<T>) -> Result<usize, Error> where T: Clone",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := splitLinesForTest(tt.src)
			got := ExtractNodeDeclaration(lines, tt.node)
			require.Equal(t, tt.want, got)
		})
	}
}

func splitLinesForTest(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func TestVerifierPreservesZeroSymbolDeclarativeAnchorsBlocksGoMainAllowsTSMain(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	write("codegen/handler.tpl", "// template header\n{{- define \"RenderHandler\" -}}\nfunc (h *{{.Name}}) Serve() {}\n{{- end -}}\n")
	write("db/schema.sql", "BEGIN;\nCREATE TABLE ledger_entries (\n  id BIGINT PRIMARY KEY,\n  tenant_id VARCHAR(64) NOT NULL\n);\nCOMMIT;\n")
	write("cmd/app/main.go", "package main\nfunc main() { Run() }\nfunc Run() error { return nil }\n")
	write("web/entry.ts", "export function main(req: string): string { return req; }\n")

	refs := []Reference{
		{Path: "codegen/handler.tpl", Line: 2, Name: "RenderHandler", Kind: "template"},
		{Path: "codegen/handler.tpl", Line: 2, Name: "GhostTemplate", Kind: "template"},
		{Path: "db/schema.sql", Line: 2, Name: "CREATE TABLE ledger_entries", Kind: "table"},
		{Path: "db/schema.sql", Line: 4, Name: "ledger_entries.tenant_id", Kind: "column"},
		{Path: "cmd/app/main.go", Line: 2, Name: "main", Kind: "function"},
		{Path: "cmd/app/main.go", Line: 3, Name: "Run", Kind: "function"},
		{Path: "web/entry.ts", Line: 1, Name: "main", Kind: "function"},
	}

	catalog, err := NewResolver("embedded").Resolve(context.Background(), root, refs)
	require.NoError(t, err)
	verifier := NewVerifier(catalog)

	// 零符号声明式文件的 CatalogSymbols 必须仍为空，确保裸文件证据兜底不被破坏。
	require.Empty(t, verifier.CatalogSymbols("codegen/handler.tpl"))
	require.Empty(t, verifier.CatalogSymbols("db/schema.sql"))

	verified := verifier.VerifyEvidenceLocations([]domain.PatternEvidenceLocation{
		{Path: "codegen/handler.tpl", Line: 2, Symbol: "RenderHandler", Kind: "template"},
		{Path: "codegen/handler.tpl", Line: 2, Symbol: "GhostTemplate", Kind: "template"},
		{Path: "db/schema.sql", Line: 2, Symbol: "CREATE TABLE ledger_entries", Kind: "table"},
		{Path: "db/schema.sql", Line: 4, Symbol: "ledger_entries.tenant_id", Kind: "column"},
		{Path: "cmd/app/main.go", Line: 2, Symbol: "main", Kind: "function"},
		{Path: "cmd/app/main.go", Line: 3, Symbol: "Run", Kind: "function"},
		{Path: "web/entry.ts", Line: 1, Symbol: "main", Kind: "function"},
	})

	gotKeys := make([]string, 0, len(verified))
	for _, loc := range verified {
		gotKeys = append(gotKeys, loc.Path+":"+loc.Symbol)
	}
	require.Equal(t, []string{
		"codegen/handler.tpl:RenderHandler",
		"db/schema.sql:CREATE TABLE ledger_entries",
		"db/schema.sql:ledger_entries.tenant_id",
		"cmd/app/main.go:Run",
		"web/entry.ts:main",
	}, gotKeys)

	// 零符号模板锚点绝不可伪装成 BusinessMethod，而 TS export function main() 放行。
	methods := verifier.VerifyBusinessMethods([]domain.BusinessMethod{
		{Name: "RenderHandler", CodeLocation: domain.CodeLocation{CurrentLocation: "codegen/handler.tpl:2"}},
		{Name: "main", CodeLocation: domain.CodeLocation{CurrentLocation: "cmd/app/main.go:2"}},
		{Name: "main", CodeLocation: domain.CodeLocation{CurrentLocation: "web/entry.ts:1"}},
	})
	require.Len(t, methods, 1)
	require.Equal(t, "web/entry.ts:1", methods[0].DisplayLocation())
}
