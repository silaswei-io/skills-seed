package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseProtoContractExtractsPackageServiceRPCMessageEnumAndNested(t *testing.T) {
	protoSrc := `syntax = "proto3";
// Header comment with brace { should not confuse parser }
package platform.orders.v1;

/* Block comment with { fake service } */
service OrderSyncService {
  // Unary RPC
  rpc PushOrderStatus(PushOrderStatusRequest) returns (PushOrderStatusResponse);
  // Multi-line streaming RPC with HTTP option block
  rpc StreamOrderEvents(
    stream OrderEventRequest
  ) returns (
    stream OrderEventResponse
  ) {
    option (google.api.http) = {
      post: "/v1/orders/events"
      body: "*"
    };
  }
}

message PushOrderStatusRequest {
  string order_id = 1;
  enum DeliveryChannel {
    DELIVERY_CHANNEL_UNSPECIFIED = 0;
    DELIVERY_CHANNEL_WEBHOOK = 1;
  }
  message Metadata {
    string trace_id = 1;
  }
  DeliveryChannel channel = 2;
  Metadata meta = 3;
}

enum OrderStatus {
  ORDER_STATUS_UNSPECIFIED = 0;
  ORDER_STATUS_PAID = 1;
}
`
	fileMeta, nodes, ok := ParseContractFile("contracts/order.proto", []byte(protoSrc))
	require.True(t, ok)
	require.Equal(t, "contracts/order.proto", fileMeta.Path)
	require.Equal(t, "protobuf", fileMeta.Language)
	require.NotEmpty(t, fileMeta.Hash)

	byKey := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		require.True(t, n.Exported, "proto node %s should be exported", n.Name)
		require.Equal(t, "contracts/order.proto", n.Path)
		byKey[n.Kind+"::"+n.Parent+"::"+n.Name] = n
	}

	pkgNode, ok := byKey["namespace::::platform.orders.v1"]
	require.True(t, ok)
	require.Equal(t, 3, pkgNode.Line)
	require.Equal(t, "package platform.orders.v1", pkgNode.Signature)

	svcNode, ok := byKey["interface::::OrderSyncService"]
	require.True(t, ok)
	require.Equal(t, 6, svcNode.Line)
	require.Equal(t, 20, svcNode.EndLine)
	require.Equal(t, "service OrderSyncService", svcNode.Signature)
	require.NotEmpty(t, svcNode.DeclarationHash)

	unaryRPC, ok := byKey["method::OrderSyncService::PushOrderStatus"]
	require.True(t, ok)
	require.Equal(t, 8, unaryRPC.Line)
	require.Equal(t, "rpc PushOrderStatus(PushOrderStatusRequest) returns (PushOrderStatusResponse)", unaryRPC.Signature)

	streamRPC, ok := byKey["method::OrderSyncService::StreamOrderEvents"]
	require.True(t, ok)
	require.Equal(t, 10, streamRPC.Line)
	require.Equal(t, "rpc StreamOrderEvents(stream OrderEventRequest) returns (stream OrderEventResponse)", streamRPC.Signature)

	reqMsg, ok := byKey["struct::::PushOrderStatusRequest"]
	require.True(t, ok)
	require.Equal(t, 22, reqMsg.Line)
	require.Equal(t, 33, reqMsg.EndLine)
	require.NotEmpty(t, reqMsg.DeclarationHash)

	nestedEnum, ok := byKey["enum::PushOrderStatusRequest::DeliveryChannel"]
	require.True(t, ok)
	require.Equal(t, 24, nestedEnum.Line)
	require.Equal(t, 27, nestedEnum.EndLine)

	nestedMsg, ok := byKey["struct::PushOrderStatusRequest::Metadata"]
	require.True(t, ok)
	require.Equal(t, 28, nestedMsg.Line)
	require.Equal(t, 30, nestedMsg.EndLine)

	topEnum, ok := byKey["enum::::OrderStatus"]
	require.True(t, ok)
	require.Equal(t, 35, topEnum.Line)
	require.Equal(t, 38, topEnum.EndLine)

	// 验证 message 字段变更能被 DiffExportedSignatures 精准感知。
	protoV2 := protoSrc + "\n"
	protoV2 = replaceOnce(protoV2, "string order_id = 1;", "string order_id = 1;\n  string tenant_id = 4;")
	fileMeta2, nodes2, ok2 := ParseContractFile("contracts/order.proto", []byte(protoV2))
	require.True(t, ok2)
	diff := DiffExportedSignatures(
		&Index{Files: []File{fileMeta}, Nodes: nodes},
		&Index{Files: []File{fileMeta2}, Nodes: nodes2},
	)
	fd, exists := diff.FileDiff("contracts/order.proto")
	require.True(t, exists)
	require.True(t, fd.StructurallyChanged)
	require.Contains(t, fd.ModifiedSymbols, "PushOrderStatusRequest")
}

func TestParseGraphQLContractExtractsAllTypeSystemDefinitions(t *testing.T) {
	gqlSrc := `# Top-level GraphQL schema
"""
Block description with fake type Ignored { id: ID }
"""
scalar DateTime

interface Node {
  id: ID!
}

enum OrderStatus {
  PENDING
  SETTLED
}

type Order implements Node {
  id: ID!
  status: OrderStatus!
  createdAt: DateTime!
}

input CreateOrderInput {
  tenantId: ID!
  amount: Int!
}

union SearchResult = Order

extend type Query {
  order(id: ID!): Order
}
`
	for _, path := range []string{"schema/orders.graphql", "schema/orders.gql"} {
		fileMeta, nodes, ok := ParseContractFile(path, []byte(gqlSrc))
		require.True(t, ok)
		require.Equal(t, "graphql", fileMeta.Language)
		require.NotEmpty(t, fileMeta.Hash)

		byName := make(map[string]Node, len(nodes))
		for _, n := range nodes {
			require.True(t, n.Exported)
			byName[n.Name] = n
		}
		require.NotContains(t, byName, "Ignored", "types inside block descriptions must be ignored")

		require.Equal(t, "type_alias", byName["DateTime"].Kind)
		require.Equal(t, 5, byName["DateTime"].Line)
		require.Equal(t, "scalar DateTime", byName["DateTime"].Signature)

		require.Equal(t, "interface", byName["Node"].Kind)
		require.Equal(t, 7, byName["Node"].Line)
		require.Equal(t, 9, byName["Node"].EndLine)

		require.Equal(t, "enum", byName["OrderStatus"].Kind)
		require.Equal(t, 11, byName["OrderStatus"].Line)
		require.Equal(t, 14, byName["OrderStatus"].EndLine)

		require.Equal(t, "struct", byName["Order"].Kind)
		require.Equal(t, 16, byName["Order"].Line)
		require.Equal(t, 20, byName["Order"].EndLine)
		require.NotEmpty(t, byName["Order"].DeclarationHash)

		require.Equal(t, "struct", byName["CreateOrderInput"].Kind)
		require.Equal(t, 22, byName["CreateOrderInput"].Line)
		require.Equal(t, 25, byName["CreateOrderInput"].EndLine)

		require.Equal(t, "type_alias", byName["SearchResult"].Kind)
		require.Equal(t, 27, byName["SearchResult"].Line)
		require.Equal(t, "union SearchResult = Order", byName["SearchResult"].Signature)

		require.Equal(t, "struct", byName["Query"].Kind)
		require.Equal(t, 29, byName["Query"].Line)
		require.Equal(t, 31, byName["Query"].EndLine)
	}
}

func TestParseOpenAPIAndSwaggerContractsAndIgnorePlainConfigFiles(t *testing.T) {
	openAPIYAML := `openapi: 3.0.3
info:
  title: Orders API
  version: 1.0.0
paths:
  /v1/orders:
    get:
      operationId: listOrders
      summary: List orders
    post:
      summary: Create order
  /v1/orders/{id}:cancel:
    post:
      operationId: cancelOrder
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
    OrderState:
      type: string
      enum:
        - PENDING
        - PAID
`
	fileMeta, nodes, ok := ParseContractFile("api/openapi.yaml", []byte(openAPIYAML))
	require.True(t, ok)
	require.Equal(t, "openapi", fileMeta.Language)

	byName := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		require.True(t, n.Exported)
		byName[n.Name] = n
	}
	require.Equal(t, "route", byName["listOrders"].Kind)
	require.Equal(t, 7, byName["listOrders"].Line)
	require.Equal(t, "GET /v1/orders (listOrders)", byName["listOrders"].Signature)

	require.Equal(t, "route", byName["POST:/v1/orders"].Kind)
	require.Equal(t, 10, byName["POST:/v1/orders"].Line)
	require.Equal(t, "POST /v1/orders", byName["POST:/v1/orders"].Signature)

	require.Equal(t, "route", byName["cancelOrder"].Kind)
	require.Equal(t, "POST /v1/orders/{id}:cancel (cancelOrder)", byName["cancelOrder"].Signature)

	require.Equal(t, "struct", byName["Order"].Kind)
	require.Equal(t, 17, byName["Order"].Line)
	require.NotEmpty(t, byName["Order"].DeclarationHash)

	require.Equal(t, "enum", byName["OrderState"].Kind)
	require.Equal(t, 22, byName["OrderState"].Line)

	// OpenAPI JSON 规范解析。
	openAPIJSON := `{
  "openapi": "3.1.0",
  "info": { "title": "Billing API", "version": "1.0.0" },
  "paths": {
    "/v1/invoices": {
      "get": {
        "operationId": "listInvoices"
      }
    }
  },
  "components": {
    "schemas": {
      "Invoice": {
        "type": "object",
        "properties": { "id": { "type": "string" } }
      },
      "InvoiceState": {
        "type": "string",
        "enum": ["OPEN", "PAID"]
      }
    }
  }
}`
	jsonMeta, jsonNodes, ok := ParseContractFile("api/billing.json", []byte(openAPIJSON))
	require.True(t, ok)
	require.Equal(t, "openapi", jsonMeta.Language)
	jsonByName := make(map[string]Node, len(jsonNodes))
	for _, n := range jsonNodes {
		jsonByName[n.Name] = n
	}
	require.Equal(t, "route", jsonByName["listInvoices"].Kind)
	require.Equal(t, "struct", jsonByName["Invoice"].Kind)
	require.Equal(t, "enum", jsonByName["InvoiceState"].Kind)

	// Swagger 2.0 YAML 规范解析。
	swaggerYAML := `swagger: "2.0"
info:
  title: Legacy Inventory
  version: "2.0"
paths:
  /items:
    get:
      operationId: getItems
definitions:
  ItemRecord:
    type: object
    properties:
      sku:
        type: string
`
	swMeta, swNodes, ok := ParseContractFile("api/swagger.yml", []byte(swaggerYAML))
	require.True(t, ok)
	require.Equal(t, "openapi", swMeta.Language)
	swByName := make(map[string]Node, len(swNodes))
	for _, n := range swNodes {
		swByName[n.Name] = n
	}
	require.Equal(t, "route", swByName["getItems"].Kind)
	require.Equal(t, "struct", swByName["ItemRecord"].Kind)

	// 普通 YAML/JSON 配置文件绝不能被误判为 OpenAPI。
	_, _, okConfig := ParseContractFile("etc/config.yaml", []byte("server:\n  port: 8080\npaths:\n  data: /var/lib/app\n"))
	require.False(t, okConfig)
	_, _, okPkg := ParseContractFile("package.json", []byte(`{"name":"demo","version":"1.0.0","scripts":{"build":"vite build"}}`))
	require.False(t, okPkg)
}

func TestMergeContractIndexPromotesContractsOutOfUnindexed(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	write("contracts/order.proto", "syntax = \"proto3\";\npackage acme.v1;\nservice OrderService {\n  rpc GetOrder(GetOrderReq) returns (GetOrderResp);\n}\nmessage GetOrderReq { string id = 1; }\n")
	write("contracts/schema.graphql", "type Product { id: ID! }\nscalar Currency\n")
	write("contracts/openapi.yaml", "openapi: 3.0.0\npaths:\n  /health:\n    get:\n      operationId: healthCheck\n")
	write("etc/config.yaml", "server:\n  port: 8080\n")
	write("templates/svc.go.tpl", "package {{.Pkg}}\n")

	index := &Index{
		Files: []File{{Path: "main.go", Language: "go", Hash: "abc"}},
		Unindexed: []string{
			"contracts/order.proto",
			"contracts/schema.graphql",
			"contracts/openapi.yaml",
			"etc/config.yaml",
			"templates/svc.go.tpl",
		},
	}

	promoted := MergeContractIndex(root, index)
	require.Equal(t, 3, promoted)
	require.Equal(t, []string{"etc/config.yaml", "templates/svc.go.tpl"}, index.Unindexed)

	filePaths := make(map[string]string, len(index.Files))
	for _, f := range index.Files {
		filePaths[f.Path] = f.Language
	}
	require.Equal(t, "protobuf", filePaths["contracts/order.proto"])
	require.Equal(t, "graphql", filePaths["contracts/schema.graphql"])
	require.Equal(t, "openapi", filePaths["contracts/openapi.yaml"])
	require.NotContains(t, filePaths, "etc/config.yaml")

	nodeNames := make(map[string]bool, len(index.Nodes))
	for _, n := range index.Nodes {
		nodeNames[n.Name] = true
	}
	require.True(t, nodeNames["OrderService"])
	require.True(t, nodeNames["GetOrder"])
	require.True(t, nodeNames["GetOrderReq"])
	require.True(t, nodeNames["Product"])
	require.True(t, nodeNames["Currency"])
	require.True(t, nodeNames["healthCheck"])
}

func TestOpenAPIYAMLHierarchyPreventsNestedEnumCorruptionAndFakeParameterRoutes(t *testing.T) {
	openAPIYAML := `openapi: 3.0.3
info:
  title: Orders API
  version: 1.0.0
paths:
  /v1/orders:
    parameters:
      - name: filter
        in: query
        schema:
          type: object
          properties:
            options:
              type: string
            get:
              type: string
    get:
      operationId: listOrders
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                operationId:
                  type: string
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
          enum:
            - PENDING
            - PAID
    OrderState:
      type: string
      enum:
        - OPEN
        - CLOSED
`
	_, nodes, ok := ParseContractFile("contracts/openapi.yaml", []byte(openAPIYAML))
	require.True(t, ok)

	routes := make(map[string]Node)
	schemas := make(map[string]Node)
	for _, n := range nodes {
		if n.Kind == "route" {
			routes[n.Name] = n
		} else {
			schemas[n.Name] = n
		}
	}

	// 严禁把 parameters 下的 options/get 属性误产为伪路由，且深层 operationId 属性绝不覆盖真实路由名。
	require.Len(t, routes, 1)
	listRoute, hasList := routes["listOrders"]
	require.True(t, hasList)
	require.Equal(t, "GET /v1/orders (listOrders)", listRoute.Signature)
	require.NotContains(t, routes, "OPTIONS:/v1/orders")

	// 对象 Schema 仅含嵌套属性 enum 时必须保持 struct/schema 类型；顶层 enum Schema 仍保持 enum 类型。
	orderSchema, hasOrder := schemas["Order"]
	require.True(t, hasOrder)
	require.Equal(t, "struct", orderSchema.Kind)
	require.Equal(t, "schema Order", orderSchema.Signature)

	stateSchema, hasState := schemas["OrderState"]
	require.True(t, hasState)
	require.Equal(t, "enum", stateSchema.Kind)
	require.Equal(t, "enum OrderState", stateSchema.Signature)
}

func TestGraphQLDeclarationHashIgnoresHashCommentsAndBlockDescriptions(t *testing.T) {
	v1 := `type Invoice {
  # v1 comment: don't trigger structural diff
  """
  v1 block description
  """
  id: ID!
  amount: Int!
}
`
	v2CommentsOnly := `type Invoice {
  # v2 updated comment: shouldn't trigger structural diff either
  """
  v2 updated block description with quote \"example\"
  """
  id: ID!
  amount: Int!
}
`
	v3FieldAdded := `type Invoice {
  # v2 updated comment
  id: ID!
  amount: Int!
  currency: String!
}
`
	f1, n1, ok := ParseContractFile("schema/invoice.graphql", []byte(v1))
	require.True(t, ok)
	f2, n2, ok := ParseContractFile("schema/invoice.graphql", []byte(v2CommentsOnly))
	require.True(t, ok)
	f3, n3, ok := ParseContractFile("schema/invoice.graphql", []byte(v3FieldAdded))
	require.True(t, ok)

	require.Equal(t, n1[0].DeclarationHash, n2[0].DeclarationHash, "pure # comment and triple-quote description edits must not change GraphQL DeclarationHash")
	diffComments := DiffExportedSignatures(
		&Index{Files: []File{f1}, Nodes: n1},
		&Index{Files: []File{f2}, Nodes: n2},
	)
	require.False(t, diffComments.HasStructuralChange("schema/invoice.graphql"))

	require.NotEqual(t, n1[0].DeclarationHash, n3[0].DeclarationHash)
	diffField := DiffExportedSignatures(
		&Index{Files: []File{f1}, Nodes: n1},
		&Index{Files: []File{f3}, Nodes: n3},
	)
	require.True(t, diffField.HasStructuralChange("schema/invoice.graphql"))
	fd, _ := diffField.FileDiff("schema/invoice.graphql")
	require.Contains(t, fd.ModifiedSymbols, "Invoice")
}

func TestScanCohesivelyPromotesIDLContractsWithoutCallerGlue(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	}
	write("contracts/orders.proto", "syntax = \"proto3\";\npackage acme.v1;\nservice Orders { rpc Get(Req) returns (Resp); }\n")
	write("contracts/api.yaml", "openapi: 3.0.3\npaths:\n  /v1/orders:\n    get:\n      operationId: listOrders\n")

	idx, err := Scan(context.Background(), root, []string{"contracts/orders.proto", "contracts/api.yaml"}, "embedded")
	require.NoError(t, err)
	require.Empty(t, idx.Unindexed)

	langs := make(map[string]string, len(idx.Files))
	for _, f := range idx.Files {
		langs[f.Path] = f.Language
	}
	require.Equal(t, "protobuf", langs["contracts/orders.proto"])
	require.Equal(t, "openapi", langs["contracts/api.yaml"])
}

func replaceOnce(s, old, new string) string {
	idx := -1
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			idx = i
			break
		}
	}
	if idx < 0 {
		return s
	}
	return s[:idx] + new + s[idx+len(old):]
}
