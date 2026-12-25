package sourcecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/stretchr/testify/require"
)

func TestCompatibleKindUsesCanonicalTagFamilies(t *testing.T) {
	tests := []struct {
		requested string
		actual    string
		want      bool
	}{
		{requested: "function", actual: "func", want: true},
		{requested: "method", actual: "func", want: true},
		{requested: "function", actual: "component", want: true},
		{requested: "type", actual: "struct", want: true},
		{requested: "type", actual: "type_alias", want: true},
		{requested: "type", actual: "class", want: true},
		{requested: "type", actual: "interface", want: true},
		{requested: "type", actual: "func", want: false},
		{requested: "file", actual: "struct", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.requested+"-"+tt.actual, func(t *testing.T) {
			require.Equal(t, tt.want, compatibleKind(tt.requested, tt.actual))
		})
	}
}

func TestSimpleSymbolNameKeepsQualifiedReceiverMethods(t *testing.T) {
	tests := map[string]string{
		"component.Check":          "Check",
		"(*component.Worker).Run":  "Run",
		"component::Worker::Start": "Start",
		"component.Worker::Start":  "Start",
		"func Invalid()":           "",
	}

	for input, expected := range tests {
		t.Run(input, func(t *testing.T) {
			require.Equal(t, expected, simpleSymbolName(input))
		})
	}
}

func TestNodesToSymbolsExtractsDeclarationSignaturesWithoutBody(t *testing.T) {
	src := []byte("package service\n\nfunc Start(\n\tctx string,\n) error {\n\treturn nil\n}\n")
	nodes := []codegraph.Node{
		{Name: "service.go", Kind: "file", Path: "service.go", Line: 1, EndLine: 7},
		{Name: "Start", Kind: "function", Path: "service.go", Line: 3, EndLine: 7, Signature: "(ctx string) error"},
	}

	symbols := nodesToSymbols(nodes, src)
	require.Len(t, symbols, 1)
	require.Equal(t, "Start", symbols[0].Name)
	require.Equal(t, "function", symbols[0].Kind)
	require.Equal(t, 3, symbols[0].Line)
	require.Equal(t, "func Start(ctx string) error", symbols[0].Signature)
}

func TestIsEligibleBusinessMethodSymbolExcludesCrossLanguageProcessEntrypoints(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		symbol Symbol
		want   bool
	}{
		{name: "go main excluded", path: "cmd/app/main.go", symbol: Symbol{Name: "main", Kind: "function", Signature: "func main()", Exported: false}, want: false},
		{name: "go init excluded", path: "internal/boot/init.go", symbol: Symbol{Name: "init", Kind: "function", Signature: "func init()", Exported: false}, want: false},
		{name: "go method Main allowed", path: "internal/svc/svc.go", symbol: Symbol{Name: "Main", Kind: "method", Signature: "func (s *Svc) Main()", Exported: true}, want: true},
		{name: "go exported business func allowed", path: "internal/orders/service.go", symbol: Symbol{Name: "CreateOrder", Kind: "function", Exported: true}, want: true},
		{name: "c main excluded", path: "src/main.c", symbol: Symbol{Name: "main", Kind: "function", Exported: true}, want: false},
		{name: "cpp WinMain excluded", path: "src/app.cpp", symbol: Symbol{Name: "WinMain", Kind: "function", Exported: true}, want: false},
		{name: "rust main excluded", path: "src/main.rs", symbol: Symbol{Name: "main", Kind: "function", Exported: false}, want: false},
		{name: "rust impl method main allowed", path: "src/domain.rs", symbol: Symbol{Name: "main", Kind: "method", Exported: true}, want: true},
		{name: "rust pub business fn allowed", path: "src/orders.rs", symbol: Symbol{Name: "process_order", Kind: "function", Exported: true}, want: true},
		{name: "java static void main excluded", path: "src/App.java", symbol: Symbol{Name: "main", Kind: "method", Signature: "public static void main(String[] args)", Exported: true}, want: false},
		{name: "java business method main allowed", path: "jvm/OrderDomain.java", symbol: Symbol{Name: "main", Kind: "method", Signature: "public String main(String orderId)", Exported: true}, want: true},
		{name: "java business method allowed", path: "src/OrderService.java", symbol: Symbol{Name: "submitOrder", Kind: "method", Exported: true}, want: true},
		{name: "kotlin top-level main excluded", path: "src/Main.kt", symbol: Symbol{Name: "main", Kind: "function", Exported: true}, want: false},
		{name: "kotlin class method main allowed", path: "src/OrderSvc.kt", symbol: Symbol{Name: "main", Kind: "method", Signature: "fun main(id: String): String", Exported: true}, want: true},
		{name: "csharp static void Main excluded", path: "src/Program.cs", symbol: Symbol{Name: "Main", Kind: "method", Signature: "public static void Main(string[] args)", Exported: true}, want: false},
		{name: "csharp static async Task Main excluded", path: "src/Program.cs", symbol: Symbol{Name: "Main", Kind: "method", Signature: "static async Task<int> Main(string[] args)", Exported: true}, want: false},
		{name: "csharp business instance Main allowed", path: "dotnet/BillingService.cs", symbol: Symbol{Name: "Main", Kind: "method", Signature: "public string Main(string invoiceId)", Exported: true}, want: true},
		{name: "csharp lowercase main allowed", path: "dotnet/BillingService.cs", symbol: Symbol{Name: "main", Kind: "method", Signature: "public static void main()", Exported: true}, want: true},
		{name: "python def main CLI excluded", path: "cli/runner.py", symbol: Symbol{Name: "main", Kind: "function", Signature: "def main():", Exported: true}, want: false},
		{name: "python def main business param allowed", path: "services/orders.py", symbol: Symbol{Name: "main", Kind: "function", Signature: "def main(order_id: str) -> dict:", Exported: true}, want: true},
		{name: "python class method main allowed", path: "services/orders.py", symbol: Symbol{Name: "main", Kind: "method", Signature: "def main(self):", Exported: true}, want: true},
		{name: "python __main__ guard excluded", path: "cli/runner.py", symbol: Symbol{Name: "__main__", Kind: "function", Signature: `if __name__ == "__main__":`, Exported: true}, want: false},
		{name: "python business func allowed", path: "services/billing.py", symbol: Symbol{Name: "charge_invoice", Kind: "function", Exported: true}, want: true},
		{name: "ts export function main allowed", path: "web/flow.ts", symbol: Symbol{Name: "main", Kind: "function", Signature: "export function main(req: string): string", Exported: true}, want: true},
		{name: "js export function main allowed", path: "web/flow.js", symbol: Symbol{Name: "main", Kind: "function", Signature: "export function main(req)", Exported: true}, want: true},
		{name: "ts exported handler allowed", path: "web/src/api/orders.ts", symbol: Symbol{Name: "fetchOrders", Kind: "function", Exported: true}, want: true},
		{name: "vue component allowed", path: "web/src/views/Orders.vue", symbol: Symbol{Name: "Orders", Kind: "component", Exported: true}, want: true},
		{name: "route always allowed", path: "contracts/openapi.yaml", symbol: Symbol{Name: "listOrders", Kind: "route", Exported: true}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, IsEligibleBusinessMethodSymbol(tt.path, tt.symbol))
		})
	}
}

func TestResolverParsesProtoGraphQLAndOpenAPIContractSymbolsDirectly(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	write("contracts/order.proto", "syntax = \"proto3\";\npackage acme.v1;\nservice OrderService {\n  rpc Submit(SubmitReq) returns (SubmitResp);\n}\nmessage SubmitReq { string id = 1; }\n")
	write("contracts/order.graphql", "type Order { id: ID! }\ninput OrderInput { amount: Int! }\n")
	write("contracts/openapi.yaml", `openapi: 3.0.3
paths:
  /v1/orders:
    post:
      operationId: createOrder
components:
  schemas:
    OrderPayload:
      type: object
      properties:
        status:
          type: string
          enum:
            - PENDING
            - PAID
`)

	catalog, err := NewResolver("embedded").Resolve(context.Background(), root, []Reference{
		{Path: "contracts/order.proto", Name: "Submit", Kind: "rpc", Line: 4},
		{Path: "contracts/order.graphql", Name: "OrderInput", Kind: "input", Line: 2},
		{Path: "contracts/openapi.yaml", Name: "createOrder", Kind: "route", Line: 4},
		{Path: "contracts/openapi.yaml", Name: "OrderPayload", Kind: "schema", Line: 8},
	})
	require.NoError(t, err)

	submitSym, ok := FindSymbol(catalog["contracts/order.proto"], "Submit", "rpc", 4)
	require.True(t, ok)
	require.Equal(t, "rpc Submit(SubmitReq) returns (SubmitResp)", submitSym.Signature)

	inputSym, ok := FindSymbol(catalog["contracts/order.graphql"], "OrderInput", "input", 2)
	require.True(t, ok)
	require.Equal(t, "struct", inputSym.Kind)

	routeSym, ok := FindSymbol(catalog["contracts/openapi.yaml"], "createOrder", "route", 4)
	require.True(t, ok)
	require.Equal(t, "POST /v1/orders (createOrder)", routeSym.Signature)

	// 对象 Schema 含嵌套 enum 属性时必须保持 struct/schema 身份，Verifier 绝不丢弃合法证据。
	schemaSym, ok := FindSymbol(catalog["contracts/openapi.yaml"], "OrderPayload", "schema", 8)
	require.True(t, ok)
	require.Equal(t, "struct", schemaSym.Kind)
	require.Equal(t, "schema OrderPayload", schemaSym.Signature)
}

func TestIsEligibleBusinessMethodSymbolInterceptsNonGoStandaloneScriptsAndGoMain(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		symbol Symbol
		want   bool
	}{
		{
			name:   "go top-level main blocked",
			path:   "cmd/worker/main.go",
			symbol: Symbol{Name: "main", Kind: "function", Signature: "func main()", Exported: false},
			want:   false,
		},
		{
			name:   "js unexported top-level self-invoked 0-indegree script blocked",
			path:   "scripts/sync.js",
			symbol: Symbol{Name: "runSync", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			want:   false,
		},
		{
			name:   "ts unexported top-level self-invoked 0-indegree script blocked",
			path:   "scripts/migrate.ts",
			symbol: Symbol{Name: "migrate", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			want:   false,
		},
		{
			name:   "python unexported top-level self-invoked 0-indegree script blocked",
			path:   "tools/seed.py",
			symbol: Symbol{Name: "_seed_db", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			want:   false,
		},
		{
			name:   "python non-underscore standalone script without external importers blocked",
			path:   "tools/run_job.py",
			symbol: Symbol{Name: "run_job", Kind: "function", Exported: true, TopLevelSelfInvoked: true, CrossFileInDegree: 0, FileHasExternalImporters: false},
			want:   false,
		},
		{
			name:   "python imported module with top-level init allowed",
			path:   "pkg/shared.py",
			symbol: Symbol{Name: "init_registry", Kind: "function", Exported: true, TopLevelSelfInvoked: true, CrossFileInDegree: 0, FileHasExternalImporters: true},
			want:   true,
		},
		{
			name:   "js indirect helper called by async main.catch blocked",
			path:   "scripts/reload.js",
			symbol: Symbol{Name: "reloadRoutes", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			want:   false,
		},
		{
			name:   "ts exported main allowed",
			path:   "src/entry.ts",
			symbol: Symbol{Name: "main", Kind: "function", Signature: "export function main(req: string): string", Exported: true, TopLevelSelfInvoked: false, CrossFileInDegree: 0},
			want:   true,
		},
		{
			name:   "ts exported self-invoked function still allowed",
			path:   "src/boot.ts",
			symbol: Symbol{Name: "bootstrap", Kind: "function", Exported: true, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			want:   true,
		},
		{
			name:   "js unexported self-invoked function with cross-file callers allowed",
			path:   "src/runner.js",
			symbol: Symbol{Name: "execute", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 2},
			want:   true,
		},
		{
			name:   "js non-self-invoked function allowed",
			path:   "src/helper.js",
			symbol: Symbol{Name: "formatAmount", Kind: "function", Exported: false, TopLevelSelfInvoked: false, CrossFileInDegree: 0},
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, IsEligibleBusinessMethodSymbol(tt.path, tt.symbol))
		})
	}
}
