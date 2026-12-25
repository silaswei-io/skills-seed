package learncurrent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	"github.com/stretchr/testify/require"
)

func TestEntryBodySkeletonCoversFullSpanOfLargeMultiLanguageFunctions(t *testing.T) {
	root := t.TempDir()

	// 1. Go 340+ 行核心协议处理函数：前段含大量参数局部变量与日志样板，中段为 switch 分支，后段 L300+ 为持久化/签名与返回。
	var goBuf strings.Builder
	goBuf.WriteString("package engine\n\n// HandleProtocol dispatches request stages end-to-end.\nfunc (e *Engine) HandleProtocol(ctx Context, req *Request) (*Response, error) {\n")
	goBuf.WriteString("\tif !e.featureEnabled {\n\t\treturn nil, ErrDisabled\n\t}\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&goBuf, "\tlocalParam%d := %d\n", i, i)
		fmt.Fprintf(&goBuf, "\tlogger.Debug(\"trace param\", %d)\n", i)
	}
	goBuf.WriteString("\tswitch req.Action {\n")
	goBuf.WriteString("\tcase ActionVerify:\n")
	goBuf.WriteString("\t\tif err := e.verifier.CheckSignature(ctx, req.Payload); err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
	goBuf.WriteString("\tcase ActionIssue:\n")
	goBuf.WriteString("\t\tcert, err := e.signer.SignPayload(ctx, req.Payload)\n")
	goBuf.WriteString("\t\tif err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
	goBuf.WriteString("\t\treq.IssuedCert = cert\n")
	goBuf.WriteString("\t}\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&goBuf, "\tpadVal%d := %d\n", i, i)
	}
	goBuf.WriteString("\tif req.RequireAudit {\n")
	goBuf.WriteString("\t\tif err := e.auditStore.PersistFinalRecord(ctx, req); err != nil {\n\t\t\treturn nil, fmt.Errorf(\"audit persist: %w\", err)\n\t\t}\n")
	goBuf.WriteString("\t}\n")
	goBuf.WriteString("\tresp.Status = StatusCommitted\n")
	goBuf.WriteString("\treturn resp, nil\n")
	goBuf.WriteString("}\n")
	goSrc := goBuf.String()
	goEndLine := strings.Count(goSrc, "\n")
	require.Greater(t, goEndLine, 330)
	writeLearnFile(t, root, "internal/engine/protocol.go", goSrc)

	// 2. TypeScript 320+ 行异步编排函数：含局部变量、console.log 样板、try/catch、switch 与后段 L290+ await 调用与 throw。
	var tsBuf strings.Builder
	tsBuf.WriteString("export async function orchestrateSettlement(ctx: Context, batch: Batch): Promise<SettlementResult> {\n")
	tsBuf.WriteString("  if (!batch.items.length) {\n    throw new Error('empty batch');\n  }\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&tsBuf, "  const localStep%d = %d;\n", i, i)
		fmt.Fprintf(&tsBuf, "  console.log('step', %d);\n", i)
	}
	tsBuf.WriteString("  try {\n")
	tsBuf.WriteString("    switch (batch.mode) {\n")
	tsBuf.WriteString("      case 'REALTIME':\n")
	tsBuf.WriteString("        await this.gateway.dispatchRealtime(batch);\n")
	tsBuf.WriteString("        break;\n")
	tsBuf.WriteString("    }\n")
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&tsBuf, "    let tmpMetric%d = %d;\n", i, i)
	}
	tsBuf.WriteString("    const receipt = await this.ledgerClient.commitSettlement(batch.id);\n")
	tsBuf.WriteString("    this.state.lastReceiptId = receipt.id;\n")
	tsBuf.WriteString("    return receipt;\n")
	tsBuf.WriteString("  } catch (err) {\n")
	tsBuf.WriteString("    await this.alertBus.emitSettlementFailure(batch.id, err);\n")
	tsBuf.WriteString("    throw err;\n")
	tsBuf.WriteString("  }\n")
	tsBuf.WriteString("}\n")
	tsSrc := tsBuf.String()
	tsEndLine := strings.Count(tsSrc, "\n")
	require.Greater(t, tsEndLine, 310)
	writeLearnFile(t, root, "web/src/services/settlement.ts", tsSrc)

	// 3. Python 320+ 行缩进语法工作流函数：含装饰器、三引号 docstring、elif、match/case、async with、except/finally、await、yield 与 raise。
	var pyBuf strings.Builder
	pyBuf.WriteString("@router.post('/v1/jobs')\n")
	pyBuf.WriteString("async def run_pipeline(\n    self,\n    job: JobRequest,\n):\n")
	pyBuf.WriteString("    \"\"\"\n    Docstring line should be skipped.\n    \"\"\"\n")
	pyBuf.WriteString("    if not job.tenant_id:\n        raise ValueError('missing tenant')\n")
	pyBuf.WriteString("    elif job.priority == 'URGENT':\n        await self.scheduler.boost_priority(job.id)\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&pyBuf, "    tmp_counter_%d = %d\n", i, i)
		fmt.Fprintf(&pyBuf, "    logging.info('debug step %d')\n", i)
	}
	pyBuf.WriteString("    match job.kind:\n")
	pyBuf.WriteString("        case 'REINDEX':\n")
	pyBuf.WriteString("            async with self.lock_manager.acquire(job.id):\n")
	pyBuf.WriteString("                await self.indexer.rebuild_shard(job.shard)\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&pyBuf, "    pad_slot_%d = %d\n", i, i)
	}
	pyBuf.WriteString("    try:\n")
	pyBuf.WriteString("        yield await self.publisher.publish_checkpoint(job.id)\n")
	pyBuf.WriteString("    except TimeoutError as exc:\n")
	pyBuf.WriteString("        self.metrics.record_timeout(job.id)\n")
	pyBuf.WriteString("        raise RuntimeError('pipeline timeout') from exc\n")
	pyBuf.WriteString("    finally:\n")
	pyBuf.WriteString("        self.status = 'COMPLETED'\n")
	pyBuf.WriteString("    return job.summary\n")
	pySrc := pyBuf.String()
	pyEndLine := strings.Count(pySrc, "\n")
	require.Greater(t, pyEndLine, 310)
	writeLearnFile(t, root, "worker/pipeline.py", pySrc)

	// 4. Rust 310+ 行模式匹配函数：含 println! 样板、match 分支 arm、.await 与后段 bail! / Ok。
	var rsBuf strings.Builder
	rsBuf.WriteString("pub async fn handle_frame(&mut self, frame: Frame) -> Result<Ack, Error> {\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&rsBuf, "    let local_pad_%d = %d;\n", i, i)
		fmt.Fprintf(&rsBuf, "    tracing::debug!(\"frame pad %d\");\n", i)
	}
	rsBuf.WriteString("    match frame.kind {\n")
	rsBuf.WriteString("        FrameKind::Handshake => self.crypto.verify_peer(&frame).await?,\n")
	rsBuf.WriteString("        FrameKind::Commit => self.wal.append_commit(&frame).await?,\n")
	rsBuf.WriteString("    }\n")
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&rsBuf, "    let tail_pad_%d = %d;\n", i, i)
	}
	rsBuf.WriteString("    if !self.quorum.is_reached() {\n        bail!(\"quorum lost\");\n    }\n")
	rsBuf.WriteString("    self.state = NodeState::Synced;\n")
	rsBuf.WriteString("    return Ok(Ack::accepted(frame.id));\n")
	rsBuf.WriteString("}\n")
	rsSrc := rsBuf.String()
	rsEndLine := strings.Count(rsSrc, "\n")
	require.Greater(t, rsEndLine, 305)
	writeLearnFile(t, root, "core/src/frame.rs", rsSrc)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/engine/protocol.go", Language: "go"},
			{Path: "web/src/services/settlement.ts", Language: "typescript"},
			{Path: "worker/pipeline.py", Language: "python"},
			{Path: "core/src/frame.rs", Language: "rust"},
		},
		Nodes: []codegraph.Node{
			{ID: "go-entry", Path: "internal/engine/protocol.go", Name: "HandleProtocol", Kind: "method", Parent: "Engine", Exported: true, Line: 4, EndLine: goEndLine},
			{ID: "ts-entry", Path: "web/src/services/settlement.ts", Name: "orchestrateSettlement", Kind: "function", Exported: true, Line: 1, EndLine: tsEndLine},
			{ID: "py-entry", Path: "worker/pipeline.py", Name: "run_pipeline", Kind: "method", Parent: "Worker", Exported: true, Line: 2, EndLine: pyEndLine},
			{ID: "rs-entry", Path: "core/src/frame.rs", Name: "handle_frame", Kind: "method", Parent: "Node", Exported: true, Line: 1, EndLine: rsEndLine},
		},
	}

	buildAndCheck := func(modPath, filePath string) string {
		pack, err := buildModuleStructuralPack(root, index, candidateModule{
			ID:            "mod-" + filepath.Base(modPath),
			Path:          modPath,
			Files:         []string{filePath},
			ExportedCount: 1,
		}, map[string]string{filePath: modPath}, nil, nil)
		require.NoError(t, err)
		require.LessOrEqual(t, len(pack.Summary), modulePackMaxBytes)
		return pack.Summary
	}

	// 验证 Go 340+ 行大函数：头、中、尾主干分支与调用全部捕获，局部变量与调试日志全部跳过。
	goSummary := buildAndCheck("internal/engine", "internal/engine/protocol.go")
	require.Contains(t, goSummary, "if !e.featureEnabled")
	require.Contains(t, goSummary, "switch req.Action")
	require.Contains(t, goSummary, "e.signer.SignPayload")
	require.Contains(t, goSummary, "e.auditStore.PersistFinalRecord")
	require.Contains(t, goSummary, "resp.Status = StatusCommitted")
	require.Contains(t, goSummary, "return resp, nil")
	require.NotContains(t, goSummary, "localParam")
	require.NotContains(t, goSummary, "logger.Debug")

	// 验证 TypeScript 320+ 行大函数。
	tsSummary := buildAndCheck("web/src/services", "web/src/services/settlement.ts")
	require.Contains(t, tsSummary, "switch (batch.mode)")
	require.Contains(t, tsSummary, "this.gateway.dispatchRealtime")
	require.Contains(t, tsSummary, "this.ledgerClient.commitSettlement")
	require.Contains(t, tsSummary, "this.state.lastReceiptId = receipt.id")
	require.Contains(t, tsSummary, "catch (err)")
	require.Contains(t, tsSummary, "this.alertBus.emitSettlementFailure")
	require.NotContains(t, tsSummary, "localStep")
	require.NotContains(t, tsSummary, "console.log")

	// 验证 Python 320+ 行缩进语法函数。
	pySummary := buildAndCheck("worker", "worker/pipeline.py")
	require.Contains(t, pySummary, "@router.post('/v1/jobs')")
	require.Contains(t, pySummary, "elif job.priority == 'URGENT':")
	require.Contains(t, pySummary, "match job.kind:")
	require.Contains(t, pySummary, "async with self.lock_manager.acquire")
	require.Contains(t, pySummary, "yield await self.publisher.publish_checkpoint")
	require.Contains(t, pySummary, "except TimeoutError as exc:")
	require.Contains(t, pySummary, "self.status = 'COMPLETED'")
	require.Contains(t, pySummary, "return job.summary")
	require.NotContains(t, pySummary, "tmp_counter_")
	require.NotContains(t, pySummary, "logging.info")
	require.NotContains(t, pySummary, "Docstring line")

	// 验证 Rust 310+ 行模式匹配函数。
	rsSummary := buildAndCheck("core/src", "core/src/frame.rs")
	require.Contains(t, rsSummary, "match frame.kind")
	require.Contains(t, rsSummary, "FrameKind::Handshake =>")
	require.Contains(t, rsSummary, "FrameKind::Commit =>")
	require.Contains(t, rsSummary, "bail!(\"quorum lost\")")
	require.Contains(t, rsSummary, "self.state = NodeState::Synced")
	require.Contains(t, rsSummary, "return Ok(Ack::accepted(frame.id))")
	require.NotContains(t, rsSummary, "local_pad_")
	require.NotContains(t, rsSummary, "tracing::debug!")
}

func TestModulePackExcludesProcessEntrypointsFromBusinessMethodsAcrossLanguages(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "cmd/server/main.go", "package main\nfunc main() { StartServer() }\nfunc StartServer() error { return nil }\n")
	writeLearnFile(t, root, "worker/cli.py", "def main():\n    run_worker()\n\ndef run_worker():\n    return True\n")
	writeLearnFile(t, root, "app/src/main.rs", "fn main() { boot(); }\npub fn boot() {}\n")
	writeLearnFile(t, root, "jvm/App.java", "public class App {\n  public static void main(String[] args) { launch(); }\n  public static void launch() {}\n}\n")

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "cmd/server/main.go", Language: "go"},
			{Path: "worker/cli.py", Language: "python"},
			{Path: "app/src/main.rs", Language: "rust"},
			{Path: "jvm/App.java", Language: "java"},
		},
		Nodes: []codegraph.Node{
			{ID: "go-main", Path: "cmd/server/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 2},
			{ID: "go-start", Path: "cmd/server/main.go", Name: "StartServer", Kind: "function", Exported: true, Line: 3, EndLine: 3},
			{ID: "py-main", Path: "worker/cli.py", Name: "main", Kind: "function", Exported: true, Line: 1, EndLine: 2},
			{ID: "py-run", Path: "worker/cli.py", Name: "run_worker", Kind: "function", Exported: true, Line: 4, EndLine: 5},
			{ID: "rs-main", Path: "app/src/main.rs", Name: "main", Kind: "function", Exported: false, Line: 1, EndLine: 1},
			{ID: "rs-boot", Path: "app/src/main.rs", Name: "boot", Kind: "function", Exported: true, Line: 2, EndLine: 2},
			{ID: "java-main", Path: "jvm/App.java", Name: "main", Kind: "method", Parent: "App", Exported: true, Line: 2, EndLine: 2},
			{ID: "java-launch", Path: "jvm/App.java", Name: "launch", Kind: "method", Parent: "App", Exported: true, Line: 3, EndLine: 3},
		},
	}

	files := []string{"cmd/server/main.go", "worker/cli.py", "app/src/main.rs", "jvm/App.java"}
	fileToMod := map[string]string{}
	for _, f := range files {
		fileToMod[f] = "."
	}
	pack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:            "mod-entry",
		Path:          ".",
		Files:         files,
		ExportedCount: 6,
	}, fileToMod, nil, nil)
	require.NoError(t, err)

	// main 仍保留在模块结构摘要中用于模式理解，但必须从可复用能力入口 pack.Symbols 中彻底剔除。
	require.Contains(t, pack.Summary, "`main`")
	for path, syms := range pack.Symbols {
		for _, sym := range syms {
			require.NotEqual(t, "main", sym.Name, "process entrypoint main in %s must not enter reusable business-methods", path)
		}
	}
	require.Len(t, pack.Symbols["cmd/server/main.go"], 1)
	require.Equal(t, "StartServer", pack.Symbols["cmd/server/main.go"][0].Name)
	require.Len(t, pack.Symbols["worker/cli.py"], 1)
	require.Equal(t, "run_worker", pack.Symbols["worker/cli.py"][0].Name)
	require.Len(t, pack.Symbols["app/src/main.rs"], 1)
	require.Equal(t, "boot", pack.Symbols["app/src/main.rs"][0].Name)
	require.Len(t, pack.Symbols["jvm/App.java"], 1)
	require.Equal(t, "launch", pack.Symbols["jvm/App.java"][0].Name)
}

func TestEntryBodySkeletonPreservesVariablePAssignmentsInlineBlockCommentsAndComplexHeaders(t *testing.T) {
	root := t.TempDir()

	// 1. Go: `p := s.repo.LoadPayment()` 与行内块注释前缀 `/* guard */ if p == nil { return ErrNil }` 绝不能被误杀。
	goSrc := `package payment

func (s *Service) HandlePayment(id string /* "(" */) error {
	p := s.repo.LoadPayment(id)
	/* guard */ if p == nil { return ErrNil }
	return s.gateway.Settle(p)
}
`
	writeLearnFile(t, root, "internal/payment/service.go", goSrc)

	// 2. Python: 默认字符串参数含 `(` 与 `):`，且体含 `p = self.client.fetch_policy(open_ch)`。
	pySrc := `class PolicyService:
    def fetch_policy(self, open_ch="(", close_ch="):") -> dict:
        p = self.client.fetch_policy(open_ch)
        if not p:
            raise ValueError("missing policy")
        return p
`
	writeLearnFile(t, root, "services/policy.py", pySrc)

	// 3. TypeScript: 多行泛型对象返回类型 `Promise<{\n ok: boolean;\n}> {` + `p = this.repo.saveResult(res);`。
	tsSrc := `export async function submitOrder(
  req: OrderReq,
): Promise<{
  ok: boolean;
  id: string;
}> {
  /* validate */ if (!req.id) { throw new Error('missing id'); }
  p = this.repo.saveResult(req);
  return { ok: true, id: p.id };
}
`
	writeLearnFile(t, root, "web/orders.ts", tsSrc)

	// 4. Ruby: 仅 Ruby 过滤调试打印 `p debug_obj` 与 `puts`，但保留赋值 `p = store.load(id)`。
	rbSrc := `def process_order(id)
  p debug_obj
  puts "debug trace"
  p = store.load(id)
  return p
end
`
	writeLearnFile(t, root, "lib/orders.rb", rbSrc)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/payment/service.go", Language: "go"},
			{Path: "services/policy.py", Language: "python"},
			{Path: "web/orders.ts", Language: "typescript"},
			{Path: "lib/orders.rb", Language: "ruby"},
		},
		Nodes: []codegraph.Node{
			{ID: "go-pay", Path: "internal/payment/service.go", Name: "HandlePayment", Kind: "method", Parent: "Service", Exported: true, Line: 3, EndLine: 7},
			{ID: "py-pol", Path: "services/policy.py", Name: "fetch_policy", Kind: "method", Parent: "PolicyService", Exported: true, Line: 2, EndLine: 6},
			{ID: "ts-sub", Path: "web/orders.ts", Name: "submitOrder", Kind: "function", Exported: true, Line: 1, EndLine: 10},
			{ID: "rb-ord", Path: "lib/orders.rb", Name: "process_order", Kind: "function", Exported: true, Line: 1, EndLine: 6},
		},
	}

	buildSummary := func(modPath, filePath string) string {
		pack, err := buildModuleStructuralPack(root, index, candidateModule{
			ID:            "mod-" + filepath.Base(filePath),
			Path:          modPath,
			Files:         []string{filePath},
			ExportedCount: 1,
		}, map[string]string{filePath: modPath}, nil, nil)
		require.NoError(t, err)
		return pack.Summary
	}

	goSummary := buildSummary("internal/payment", "internal/payment/service.go")
	require.Contains(t, goSummary, "p := s.repo.LoadPayment(id)")
	require.Contains(t, goSummary, "/* guard */ if p == nil { return ErrNil }")
	require.Contains(t, goSummary, "return s.gateway.Settle(p)")

	pySummary := buildSummary("services", "services/policy.py")
	require.Contains(t, pySummary, "p = self.client.fetch_policy(open_ch)")
	require.Contains(t, pySummary, "raise ValueError(\"missing policy\")")

	tsSummary := buildSummary("web", "web/orders.ts")
	require.NotContains(t, tsSummary, "body L4: `ok: boolean;`")
	require.Contains(t, tsSummary, "/* validate */ if (!req.id)")
	require.Contains(t, tsSummary, "p = this.repo.saveResult(req);")
	require.Contains(t, tsSummary, "return { ok: true, id: p.id };")

	rbSummary := buildSummary("lib", "lib/orders.rb")
	require.NotContains(t, rbSummary, "p debug_obj")
	require.NotContains(t, rbSummary, "puts \"debug trace\"")
	require.Contains(t, rbSummary, "p = store.load(id)")
}

func TestPackModuleBatchesAvoidsThreePlusOneFragmentationForFullFourteenKBPacks(t *testing.T) {
	packs := make([]*moduleStructuralPack, 0, 38)
	for i := 0; i < 38; i++ {
		modPath := fmt.Sprintf("src/domain_%02d", i)
		packs = append(packs, &moduleStructuralPack{
			Module: candidateModule{
				ID:    fmt.Sprintf("mod-%02d", i),
				Path:  modPath,
				Files: []string{modPath + "/handler.go"},
			},
			Summary: strings.Repeat("x", modulePackMaxBytes),
			Focus: domain.EvidenceFocus{
				ID:         fmt.Sprintf("mod-%02d", i),
				Name:       modPath,
				EntryPaths: []string{modPath + "/handler.go"},
			},
		})
	}

	jobs, err := packModuleBatches(packs, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.Equal(t, 10, len(jobs), "38 full 14KB modules should pack cleanly into 10 balanced batches without [3,1] fragmentation")
	for _, job := range jobs {
		require.GreaterOrEqual(t, len(job.packs), 3, "no single-module orphan batch should be emitted")
		require.LessOrEqual(t, len(job.packs), maxModuleBatchSize)
		totalBytes := 0
		for _, p := range job.packs {
			totalBytes += len(p.Summary)
		}
		require.LessOrEqual(t, totalBytes, defaultModuleBatchByteLimit)
	}

	// 验证自定义更小字节上限时，4 × 12KB 在 36KB 上限下均衡切分为 [2, 2] 而非 [3, 1]。
	tight := make([]*moduleStructuralPack, 4)
	for i := 0; i < 4; i++ {
		tight[i] = &moduleStructuralPack{
			Module:  candidateModule{ID: fmt.Sprintf("t-%d", i), Path: fmt.Sprintf("m/%d", i), Files: []string{"a.go"}},
			Summary: strings.Repeat("y", 12*1024),
			Focus:   domain.EvidenceFocus{ID: fmt.Sprintf("t-%d", i), Name: fmt.Sprintf("m/%d", i)},
		}
	}
	balanced := splitChunkByByteLimit(tight, 36*1024)
	require.Len(t, balanced, 2)
	require.Len(t, balanced[0], 2)
	require.Len(t, balanced[1], 2)
}

func TestIDLContractsFlowThroughNavigationAggregationAndStructuralPacks(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "go.mod", "module example.com/idlcheck\n\ngo 1.22\n")
	writeLearnFile(t, root, "internal/orders/service.go", "package orders\nfunc PlaceOrder(id string) error { return nil }\n")
	writeLearnFile(t, root, "contracts/grpc/orders.proto", `syntax = "proto3";
package acme.orders.v1;

service OrderGateway {
  rpc PlaceOrder(PlaceOrderReq) returns (PlaceOrderResp);
}

message PlaceOrderReq {
  string order_id = 1;
}
`)
	writeLearnFile(t, root, "contracts/graphql/schema.graphql", `scalar Timestamp
interface Entity {
  id: ID!
}
type Order implements Entity {
  id: ID!
  createdAt: Timestamp!
}
input CreateOrderInput {
  amount: Int!
}
enum OrderStatus {
  OPEN
  CLOSED
}
union OrderSearchResult = Order
`)
	writeLearnFile(t, root, "contracts/openapi/orders.yaml", `openapi: 3.0.3
info:
  title: Orders HTTP API
  version: 1.0.0
paths:
  /v1/orders:
    post:
      operationId: createOrderHTTP
components:
  schemas:
    OrderResponse:
      type: object
      properties:
        id:
          type: string
`)

	cfgRepo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	refresh, err := navigation.RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)

	// 所有契约文件都已从 Unindexed 晋升为正式索引文件与导出节点。
	for _, contractPath := range []string{
		"contracts/grpc/orders.proto",
		"contracts/graphql/schema.graphql",
		"contracts/openapi/orders.yaml",
	} {
		require.NotContains(t, refresh.Index.Unindexed, contractPath)
	}

	agg := aggregateCodeModulesWithRoot(root, refresh.Index, nil)
	require.Contains(t, agg.FileToModule, "contracts/grpc/orders.proto")
	require.Contains(t, agg.FileToModule, "contracts/graphql/schema.graphql")
	require.Contains(t, agg.FileToModule, "contracts/openapi/orders.yaml")

	pack, err := buildModuleStructuralPack(root, refresh.Index, candidateModule{
		ID:            "mod-contracts",
		Path:          "contracts",
		Files:         []string{"contracts/grpc/orders.proto", "contracts/graphql/schema.graphql", "contracts/openapi/orders.yaml"},
		ExportedCount: 10,
	}, agg.FileToModule, nil, nil)
	require.NoError(t, err)
	require.Contains(t, pack.Summary, "`OrderGateway`")
	require.Contains(t, pack.Summary, "rpc PlaceOrder(PlaceOrderReq) returns (PlaceOrderResp)")
	require.Contains(t, pack.Summary, "string order_id = 1;")
	require.Contains(t, pack.Summary, "`CreateOrderInput`")
	require.Contains(t, pack.Summary, "union OrderSearchResult = Order")
	require.Contains(t, pack.Summary, "POST /v1/orders (createOrderHTTP)")
	require.Contains(t, pack.Summary, "schema OrderResponse")
}

func TestAdaptiveBudgetSplitsPureTemplateRepoAndLargeMultiSubdomainRepoCleanly(t *testing.T) {
	// A. 纯模板仓（16 个顶层模板域目录，每目录仅 1~3 个 .tpl/.tmpl 文件）：必须自然拆分为完整模板域而非坍缩成 1~2 个模块。
	templateDomains := []string{
		"api", "rpc", "model", "gateway", "deploy", "k8s", "docker", "config",
		"ci", "handler", "logic", "svc", "types", "middleware", "client", "cron",
	}
	for _, wrapper := range []string{"", "templates/"} {
		idx := &codegraph.Index{}
		for i, d := range templateDomains {
			count := 1 + (i % 3)
			for j := 0; j < count; j++ {
				ext := ".tpl"
				if j%2 == 1 {
					ext = ".tmpl"
				}
				idx.Unindexed = append(idx.Unindexed, fmt.Sprintf("%s%s/file_%d%s", wrapper, d, j, ext))
			}
		}
		agg := aggregateCodeModules(idx, nil)
		modPaths := make(map[string]bool, len(agg.Modules))
		for _, m := range agg.Modules {
			modPaths[m.Path] = true
		}
		for _, d := range templateDomains {
			expected := wrapper + d
			require.True(t, modPaths[expected], "template domain %s must become its own module (got %d modules)", expected, len(agg.Modules))
		}
	}

	// B. 大型多子域业务仓（36 个独立多语言业务域 + 20 个同构 2 文件实体叶子目录，总计 >800 文件）：
	// 自适应覆盖预算突破静态 30 桶上限覆盖核心子域，同时 20 个同构微叶保持折叠，且单批 LLM 载荷仍严格紧凑可控。
	largeIdx := &codegraph.Index{}
	exts := []string{".go", ".ts", ".py"}
	for d := 0; d < 36; d++ {
		ext := exts[d%len(exts)]
		group := "backend"
		if d >= 18 {
			group = "services"
		}
		for f := 0; f < 22; f++ {
			p := fmt.Sprintf("src/%s/domain_%02d/handler_%02d%s", group, d, f, ext)
			largeIdx.Files = append(largeIdx.Files, codegraph.File{Path: p})
			largeIdx.Nodes = append(largeIdx.Nodes, codegraph.Node{
				ID:       "fn:" + p,
				Path:     p,
				Name:     "Execute",
				Kind:     "function",
				Exported: true,
				Line:     2,
				EndLine:  40,
			})
		}
	}
	for e := 0; e < 20; e++ {
		for f := 0; f < 2; f++ {
			p := fmt.Sprintf("src/storage/entities/tbl_%02d/entity_%d.go", e, f)
			largeIdx.Files = append(largeIdx.Files, codegraph.File{Path: p})
			largeIdx.Nodes = append(largeIdx.Nodes, codegraph.Node{
				ID:       "fn:" + p,
				Path:     p,
				Name:     "Load",
				Kind:     "function",
				Exported: true,
				Line:     2,
				EndLine:  12,
			})
		}
	}

	agg := aggregateCodeModules(largeIdx, nil)
	require.GreaterOrEqual(t, len(agg.Modules), 16, "large multi-subdomain repo should converge into high-signal 16-22 core modules")
	require.LessOrEqual(t, len(agg.Modules), moduleAggregationAdaptiveHardCap)

	entitySubMods := 0
	for _, m := range agg.Modules {
		if strings.HasPrefix(m.Path, "src/storage/entities/") {
			entitySubMods++
		}
	}
	require.Zero(t, entitySubMods, "20 uniform 2-file entity leaves must still stay folded")

	// 验证大型仓在紧凑上限下收敛至 4~6 批，且每批 <= 4 模块、总字节 <= defaultModuleBatchByteLimit。
	packs := make([]*moduleStructuralPack, 0, len(agg.Modules))
	for _, m := range agg.Modules {
		packs = append(packs, &moduleStructuralPack{
			Module:  m,
			Summary: strings.Repeat("x", modulePackMaxBytes),
			Focus: domain.EvidenceFocus{
				ID:         m.ID,
				Name:       m.Path,
				EntryPaths: m.Files[:min(len(m.Files), 2)],
			},
		})
	}
	jobs, err := packModuleBatches(packs, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.LessOrEqual(t, len(jobs), 6, "large repo should stay within 4-6 batches")
	for _, job := range jobs {
		require.LessOrEqual(t, len(job.packs), maxModuleBatchSize)
		totalBytes := 0
		for _, p := range job.packs {
			totalBytes += len(p.Summary)
		}
		require.LessOrEqual(t, totalBytes, defaultModuleBatchByteLimit, "LLM batch must stay compact under byte cap")
	}
}
