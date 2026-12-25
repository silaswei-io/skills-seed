package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiffExportedSignaturesDetectsStructuralChangesAndIgnoresBodyEdits(t *testing.T) {
	// 无基线（首次扫描）时默认全部视为有结构变化。
	initial := DiffExportedSignatures(nil, &Index{Files: []File{{Path: "order.go"}}})
	require.False(t, initial.HasBaseline)
	require.True(t, initial.HasStructuralChange("order.go"))

	previous := &Index{
		Files: []File{{Path: "body_only.go"}, {Path: "sig_changed.go"}, {Path: "route_changed.go"}, {Path: "deleted.go"}},
		Nodes: []Node{
			{ID: "b1", Path: "body_only.go", Name: "Process", Kind: "function", Signature: "func Process(id string) error", Exported: true, Line: 10, EndLine: 20},
			{ID: "b2", Path: "body_only.go", Name: "helper", Kind: "function", Signature: "func helper()", Exported: false, Line: 22, EndLine: 30},
			{ID: "s1", Path: "sig_changed.go", Name: "Submit", Kind: "method", Signature: "func (s *Svc) Submit(id string) error", Exported: true, Line: 10, EndLine: 20},
			{ID: "r1", Path: "route_changed.go", Name: "GET /health", Kind: "route", Signature: "GET /health", Exported: false, Line: 5, EndLine: 10},
			{ID: "d1", Path: "deleted.go", Name: "Legacy", Kind: "function", Signature: "func Legacy()", Exported: true, Line: 2, EndLine: 5},
		},
	}
	current := &Index{
		Files: []File{{Path: "body_only.go"}, {Path: "sig_changed.go"}, {Path: "route_changed.go"}, {Path: "added.go"}},
		Nodes: []Node{
			// 仅行号变化 + 内部未导出函数改动，导出签名完全一致。
			{ID: "b1", Path: "body_only.go", Name: "Process", Kind: "function", Signature: "func  Process(id string)  error", Exported: true, Line: 15, EndLine: 45},
			{ID: "b2", Path: "body_only.go", Name: "helper", Kind: "function", Signature: "func helper(debug bool)", Exported: false, Line: 50, EndLine: 60},
			// 导出方法签名发生变化。
			{ID: "s1", Path: "sig_changed.go", Name: "Submit", Kind: "method", Signature: "func (s *Svc) Submit(id string, dryRun bool) error", Exported: true, Line: 10, EndLine: 25},
			// 新增路由声明。
			{ID: "r1", Path: "route_changed.go", Name: "GET /health", Kind: "route", Signature: "GET /health", Exported: false, Line: 5, EndLine: 10},
			{ID: "r2", Path: "route_changed.go", Name: "POST /orders", Kind: "route", Signature: "POST /orders", Exported: false, Line: 12, EndLine: 20},
			// 新增文件。
			{ID: "a1", Path: "added.go", Name: "NewClient", Kind: "function", Signature: "func NewClient() *Client", Exported: true, Line: 3, EndLine: 8},
		},
	}

	diff := DiffExportedSignatures(previous, current)
	require.True(t, diff.HasBaseline)

	require.False(t, diff.HasStructuralChange("body_only.go"))
	require.Zero(t, diff.ExportedDelta("body_only.go"))

	require.True(t, diff.HasStructuralChange("sig_changed.go"))
	require.Equal(t, 1, diff.ExportedDelta("sig_changed.go"))
	sigEntry, ok := diff.FileDiff("sig_changed.go")
	require.True(t, ok)
	require.Equal(t, []string{"Submit"}, sigEntry.ModifiedSymbols)

	require.True(t, diff.HasStructuralChange("route_changed.go"))
	routeEntry, ok := diff.FileDiff("route_changed.go")
	require.True(t, ok)
	require.True(t, routeEntry.HasRouteChange)
	require.Equal(t, []string{"POST /orders"}, routeEntry.AddedSymbols)

	require.True(t, diff.HasStructuralChange("added.go"))
	addedEntry, _ := diff.FileDiff("added.go")
	require.True(t, addedEntry.FileAdded)

	require.True(t, diff.HasStructuralChange("deleted.go"))
	deletedEntry, _ := diff.FileDiff("deleted.go")
	require.True(t, deletedEntry.FileDeleted)
}

func TestNormalizeGoExportsValidatesReceiverExportedness(t *testing.T) {
	idx := &Index{
		Nodes: []Node{
			{ID: "m1", Path: "repo.go", Name: "Insert", Kind: "method", Parent: "defaultRepoModel", ParentKind: "struct"},
			{ID: "m2", Path: "repo.go", Name: "FindOne", Kind: "method", Parent: "*PublicRepo[T]", ParentKind: "struct"},
			{ID: "m3", Path: "repo.go", Name: "internalFind", Kind: "method", Parent: "PublicRepo", ParentKind: "struct"},
			{ID: "m4", Path: "repo.go", Name: "Save", Kind: "method", Signature: "func (r *privateStore) Save() error"},
		},
	}
	NormalizeIndex(idx)

	require.False(t, idx.Nodes[0].Exported, "私有 receiver 上的大写方法不得标为导出")
	require.True(t, idx.Nodes[1].Exported, "导出泛型/指针 receiver 上的大写方法应标为导出")
	require.False(t, idx.Nodes[2].Exported, "小写方法名不得标为导出")
	require.False(t, idx.Nodes[3].Exported, "从签名解析出私有 receiver 时不得标为导出")
}

func TestDiffExportedSignaturesSeparatesMultiReceiversAndDetectsDeclarationFieldDiffs(t *testing.T) {
	// 1. 同文件多 receiver 同名方法不碰撞，且方法迁移 receiver 能精准检出。
	prevMulti := &Index{
		Files: []File{{Path: "handler.go"}},
		Nodes: []Node{
			{ID: "a", Path: "handler.go", Name: "Handle", Kind: "method", Parent: "AlphaHandler", ParentKind: "struct", Signature: "(ctx Context) error", Exported: true},
			{ID: "b", Path: "handler.go", Name: "Handle", Kind: "method", Parent: "BetaHandler", ParentKind: "struct", Signature: "(ctx Context) error", Exported: true},
		},
	}
	currMulti := &Index{
		Files: []File{{Path: "handler.go"}},
		Nodes: []Node{
			{ID: "a", Path: "handler.go", Name: "Handle", Kind: "method", Parent: "AlphaHandler", ParentKind: "struct", Signature: "(ctx Context) error", Exported: true},
			{ID: "b", Path: "handler.go", Name: "Handle", Kind: "method", Parent: "BetaHandler", ParentKind: "struct", Signature: "(ctx Context, force bool) error", Exported: true},
			{ID: "g", Path: "handler.go", Name: "Close", Kind: "method", Parent: "GammaHandler", ParentKind: "struct", Signature: "() error", Exported: true},
		},
	}
	multiDiff := DiffExportedSignatures(prevMulti, currMulti)
	require.True(t, multiDiff.HasStructuralChange("handler.go"))
	entry, ok := multiDiff.FileDiff("handler.go")
	require.True(t, ok)
	require.Equal(t, []string{"BetaHandler.Handle"}, entry.ModifiedSymbols)
	require.Equal(t, []string{"GammaHandler.Close"}, entry.AddedSymbols)

	// 2. 空 Signature 的 struct / interface / type_alias / class / enum 声明哈希对比。
	rootPrev := t.TempDir()
	rootCurr := t.TempDir()
	writePair := func(rel, prevSrc, currSrc string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(rootPrev, rel)), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(rootCurr, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(rootPrev, rel), []byte(prevSrc), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(rootCurr, rel), []byte(currSrc), 0o644))
	}

	// dto.go: struct 字段变更（必须检出），comment_only.go: struct 仅注释和空白调整（必须忽略）。
	writePair("dto.go",
		"package api\ntype CreateUserReq struct {\n\tName string `json:\"name\"`\n}\n",
		"package api\ntype CreateUserReq struct {\n\tName string `json:\"name\"`\n\tRole string `json:\"role\"`\n}\n",
	)
	writePair("comment_only.go",
		"package api\ntype Config struct {\n\tHost string `json:\"host\"` // host addr\n\tPort int\n}\n",
		"package api\ntype Config struct {\n\t/* updated block comment */\n\tHost   string   `json:\"host\"`\n\n\tPort int\n}\n",
	)
	// types.ts: interface / type_alias / enum 变更检出，class 纯方法体改动忽略。
	writePair("types.ts",
		"export interface Store {\n  get(id: string): Promise<string>;\n}\nexport type ID = string;\nexport enum Role {\n  User = 'user',\n}\n",
		"export interface Store {\n  get(id: string): Promise<string>;\n  del(id: string): Promise<void>;\n}\nexport type ID = string | number;\nexport enum Role {\n  User = 'user',\n  Admin = 'admin',\n}\n",
	)
	writePair("service.ts",
		"export class OrderClient {\n  readonly endpoint: string = '/v1';\n  send(id: string): boolean {\n    console.log('v1', id);\n    return true;\n  }\n}\n",
		"export class OrderClient {\n  readonly endpoint: string = '/v1';\n  send(id: string): boolean {\n    console.log('v2 body edit only', id);\n    return false;\n  }\n}\n",
	)

	prevTypes := &Index{
		Files: []File{{Path: "dto.go"}, {Path: "comment_only.go"}, {Path: "types.ts"}, {Path: "service.ts"}},
		Nodes: []Node{
			{ID: "d1", Path: "dto.go", Name: "CreateUserReq", Kind: "struct", Exported: true, Line: 2, EndLine: 4},
			{ID: "c1", Path: "comment_only.go", Name: "Config", Kind: "struct", Exported: true, Line: 2, EndLine: 5},
			{ID: "t1", Path: "types.ts", Name: "Store", Kind: "interface", Exported: true, Line: 1, EndLine: 3},
			{ID: "t2", Path: "types.ts", Name: "ID", Kind: "type_alias", Exported: true, Line: 4, EndLine: 4},
			{ID: "t3", Path: "types.ts", Name: "Role", Kind: "enum", Exported: true, Line: 5, EndLine: 7},
			{ID: "s1", Path: "service.ts", Name: "OrderClient", Kind: "class", Exported: true, Line: 1, EndLine: 7},
			{ID: "s2", Path: "service.ts", Name: "send", Kind: "method", Parent: "OrderClient", ParentKind: "class", Signature: "send(id: string): boolean", Exported: true, Line: 3, EndLine: 6},
		},
	}
	currTypes := &Index{
		Files: []File{{Path: "dto.go"}, {Path: "comment_only.go"}, {Path: "types.ts"}, {Path: "service.ts"}},
		Nodes: []Node{
			{ID: "d1", Path: "dto.go", Name: "CreateUserReq", Kind: "struct", Exported: true, Line: 2, EndLine: 5},
			{ID: "c1", Path: "comment_only.go", Name: "Config", Kind: "struct", Exported: true, Line: 2, EndLine: 7},
			{ID: "t1", Path: "types.ts", Name: "Store", Kind: "interface", Exported: true, Line: 1, EndLine: 4},
			{ID: "t2", Path: "types.ts", Name: "ID", Kind: "type_alias", Exported: true, Line: 5, EndLine: 5},
			{ID: "t3", Path: "types.ts", Name: "Role", Kind: "enum", Exported: true, Line: 6, EndLine: 9},
			{ID: "s1", Path: "service.ts", Name: "OrderClient", Kind: "class", Exported: true, Line: 1, EndLine: 7},
			{ID: "s2", Path: "service.ts", Name: "send", Kind: "method", Parent: "OrderClient", ParentKind: "class", Signature: "send(id: string): boolean", Exported: true, Line: 3, EndLine: 6},
		},
	}
	PopulateStructuralSignatures(rootPrev, prevTypes)
	PopulateStructuralSignatures(rootCurr, currTypes)

	typeDiff := DiffExportedSignatures(prevTypes, currTypes)
	require.True(t, typeDiff.HasStructuralChange("dto.go"))
	dtoEntry, _ := typeDiff.FileDiff("dto.go")
	require.Equal(t, []string{"CreateUserReq"}, dtoEntry.ModifiedSymbols)

	require.False(t, typeDiff.HasStructuralChange("comment_only.go"))
	require.False(t, typeDiff.HasStructuralChange("service.ts"), "class 内纯方法体修改不应误判为类声明结构变更")

	require.True(t, typeDiff.HasStructuralChange("types.ts"))
	tsEntry, _ := typeDiff.FileDiff("types.ts")
	require.Equal(t, []string{"ID", "Role", "Store"}, tsEntry.ModifiedSymbols)
}

func TestBridgeScanPopulatesParentAndDetectsStructFieldEvolutionEndToEnd(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	srcV1 := `package order

type OrderDTO struct {
	ID string
}

type privateModel struct{}

func (m *privateModel) Insert() error { return nil }

type AlphaSvc struct{}
type BetaSvc struct{}

func (a *AlphaSvc) Execute(id string) error { return nil }
func (b *BetaSvc) Execute(id string) error { return nil }
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "order.go"), []byte(srcV1), 0o600))
	idx1, err := Scan(context.Background(), root, []string{"order.go"}, "embedded")
	require.NoError(t, err)

	foundInsert := false
	for _, n := range idx1.Nodes {
		if n.Kind == "method" && n.Name == "Insert" {
			foundInsert = true
			require.Equal(t, "privateModel", n.Parent)
			require.Equal(t, "struct", n.ParentKind)
			require.False(t, n.Exported, "bridge.cjs + normalizeGoExports 应把私有 struct 上的大写方法标为未导出")
		}
	}
	require.True(t, foundInsert)

	// 修改 OrderDTO 字段并将 BetaSvc.Execute 迁移到 GammaSvc.Execute。
	srcV2 := `package order

type OrderDTO struct {
	ID     string
	Amount int64
}

type privateModel struct{}

func (m *privateModel) Insert() error { return nil }

type AlphaSvc struct{}
type GammaSvc struct{}

func (a *AlphaSvc) Execute(id string) error { return nil }
func (g *GammaSvc) Execute(id string) error { return nil }
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "order.go"), []byte(srcV2), 0o600))
	idx2, err := Scan(context.Background(), root, []string{"order.go"}, "embedded")
	require.NoError(t, err)

	diff := DiffExportedSignatures(idx1, idx2)
	require.True(t, diff.HasStructuralChange("order.go"))
	fd, ok := diff.FileDiff("order.go")
	require.True(t, ok)
	require.Contains(t, fd.ModifiedSymbols, "OrderDTO")
	require.Contains(t, fd.RemovedSymbols, "BetaSvc.Execute")
	require.Contains(t, fd.AddedSymbols, "GammaSvc.Execute")
}

func TestRealScanTypeScriptExportedClassMethodEvolution(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	tsV1 := `export class OrderClient {
  readonly endpoint: string = '/v1';

  submit(orderId: string): boolean {
    const normalize = (raw: string) => raw.trim();
    return normalize(orderId).length > 0;
  }

  private sign(payload: string): string {
    return payload;
  }

  protected buildHeaders(): Record<string, string> {
    return { 'x-version': '1' };
  }

  #secretToken(): string {
    return 'k1';
  }
}

class LocalAuditHelper {
  record(msg: string): void {}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "order_client.ts"), []byte(tsV1), 0o600))
	idxV1, err := Scan(context.Background(), root, []string{"order_client.ts"}, "embedded")
	require.NoError(t, err)

	exportedBySymbol := make(map[string]bool)
	for _, n := range idxV1.Nodes {
		key := n.Kind + ":" + n.Parent + "." + n.Name
		exportedBySymbol[key] = n.Exported
	}
	require.True(t, exportedBySymbol["class:.OrderClient"], "export class 应标为导出")
	require.True(t, exportedBySymbol["method:OrderClient.submit"], "export class 的公开方法必须由真实 Scan 自动补标 Exported=true")
	require.False(t, exportedBySymbol["method:OrderClient.sign"], "private 方法不得标为导出")
	require.False(t, exportedBySymbol["method:OrderClient.buildHeaders"], "protected 方法不得标为导出")
	require.False(t, exportedBySymbol["method:OrderClient.#secretToken"], "# 私有方法不得标为导出")
	require.False(t, exportedBySymbol["function:submit.normalize"], "方法体内局部箭头函数不得标为导出")
	require.False(t, exportedBySymbol["class:.LocalAuditHelper"], "未 export 的本地类不得标为导出")
	require.False(t, exportedBySymbol["method:LocalAuditHelper.record"], "未导出类的方法不得标为导出")

	// 1. 仅修改公开方法体、内部箭头函数签名、private/protected/# 方法签名以及未导出类方法签名：不应触发结构变更。
	tsBodyAndPrivateEdit := `export class OrderClient {
  readonly endpoint: string = '/v1';

  submit(orderId: string): boolean {
    // 调整方法体内部局部函数与实现细节
    const normalize = (raw: string, lower: boolean) => lower ? raw.trim().toLowerCase() : raw.trim();
    console.log('submitting', orderId);
    return normalize(orderId, true).length > 1;
  }

  private sign(payload: string, salt: string): string {
    return payload + salt;
  }

  protected buildHeaders(traceId: string): Record<string, string> {
    return { 'x-trace': traceId };
  }

  #secretToken(prefix: string): string {
    return prefix + 'k2';
  }
}

class LocalAuditHelper {
  record(msg: string, level: number): void {}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "order_client.ts"), []byte(tsBodyAndPrivateEdit), 0o600))
	idxBodyOnly, err := Scan(context.Background(), root, []string{"order_client.ts"}, "embedded")
	require.NoError(t, err)

	bodyDiff := DiffExportedSignatures(idxV1, idxBodyOnly)
	require.False(t, bodyDiff.HasStructuralChange("order_client.ts"), "纯方法体及私有成员改动不得误判为导出签名变更")
	require.Zero(t, bodyDiff.ExportedDelta("order_client.ts"))

	// 2. 修改公开方法 submit 参数/返回类型，并新增公开方法 cancelOrder：必须精准检出。
	tsV2 := `export class OrderClient {
  readonly endpoint: string = '/v1';

  submit(orderId: string, retryCount: number, force: boolean): Promise<string> {
    return Promise.resolve(orderId);
  }

  cancelOrder(orderId: string, reason: string): Promise<void> {
    return Promise.resolve();
  }

  private sign(payload: string): string {
    return payload;
  }
}
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "order_client.ts"), []byte(tsV2), 0o600))
	idxV2, err := Scan(context.Background(), root, []string{"order_client.ts"}, "embedded")
	require.NoError(t, err)

	pubDiff := DiffExportedSignatures(idxV1, idxV2)
	require.True(t, pubDiff.HasStructuralChange("order_client.ts"))
	fd, ok := pubDiff.FileDiff("order_client.ts")
	require.True(t, ok)
	require.Equal(t, []string{"OrderClient.submit"}, fd.ModifiedSymbols)
	require.Equal(t, []string{"OrderClient.cancelOrder"}, fd.AddedSymbols)
}

func TestRealScanPythonAndMultiLanguageExportedSignatureEvolution(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()

	// Python 场景：特意让公开方法 login 位于 AuthService 末尾，使 login.EndLine == AuthService.EndLine。
	pyV1 := `class AuthService:
    issuer: str = "skills-seed"

    def __init__(self, secret: str) -> None:
        self.secret = secret

    def _hash_secret(self, raw: str) -> str:
        return raw.strip()

    def login(self, username: str) -> bool:
        cleaned = self._hash_secret(username)
        return len(cleaned) > 0


class _InternalCache:
    def get(self, key: str) -> str:
        return key


def parse_bearer(header: str) -> str:
    return header.strip()


def _normalize_token(raw: str) -> str:
    return raw.lower()
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "auth.py"), []byte(pyV1), 0o600))
	idxPyV1, err := Scan(context.Background(), root, []string{"auth.py"}, "embedded")
	require.NoError(t, err)

	var classEndLine, loginEndLine int
	pyExported := make(map[string]bool)
	for _, n := range idxPyV1.Nodes {
		pyExported[n.Kind+":"+n.Parent+"."+n.Name] = n.Exported
		if n.Kind == "class" && n.Name == "AuthService" {
			classEndLine = n.EndLine
		}
		if n.Kind == "method" && n.Parent == "AuthService" && n.Name == "login" {
			loginEndLine = n.EndLine
		}
	}
	require.Greater(t, classEndLine, 0)
	require.Equal(t, classEndLine, loginEndLine, "Python 类末尾方法 EndLine 应等于 class.EndLine")
	require.True(t, pyExported["class:.AuthService"])
	require.True(t, pyExported["method:AuthService.__init__"])
	require.True(t, pyExported["method:AuthService.login"])
	require.False(t, pyExported["method:AuthService._hash_secret"])
	require.False(t, pyExported["class:._InternalCache"])
	require.False(t, pyExported["method:_InternalCache.get"])
	require.True(t, pyExported["function:.parse_bearer"])
	require.False(t, pyExported["function:._normalize_token"])

	// 1. 仅修改 AuthService 末尾方法 login 的函数体及私有辅助函数签名：必须 0 误报（验证 declaration_hash.go mr[1] <= endLine）。
	pyBodyOnly := `class AuthService:
    issuer: str = "skills-seed"

    def __init__(self, secret: str) -> None:
        self.secret = secret

    def _hash_secret(self, raw: str, salt: str = "v2") -> str:
        return (raw + salt).strip()

    def login(self, username: str) -> bool:
        # 仅末尾方法体内部逻辑与行数发生变化
        cleaned = self._hash_secret(username, "custom")
        if not cleaned:
            return False
        return cleaned.startswith("u_")


class _InternalCache:
    def get(self, key: str, default: str = "") -> str:
        return default


def parse_bearer(header: str) -> str:
    parts = header.split(" ")
    return parts[-1].strip()


def _normalize_token(raw: str, strict: bool = False) -> str:
    return raw.lower()
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "auth.py"), []byte(pyBodyOnly), 0o600))
	idxPyBody, err := Scan(context.Background(), root, []string{"auth.py"}, "embedded")
	require.NoError(t, err)
	pyBodyDiff := DiffExportedSignatures(idxPyV1, idxPyBody)
	require.False(t, pyBodyDiff.HasStructuralChange("auth.py"), "Python 末尾方法纯函数体与私有函数改动不得误报结构变更")

	// 2. 修改 AuthService.login 参数/返回签名并新增顶层函数 verify_jwt_token：必须精准检出。
	pyV2 := `class AuthService:
    issuer: str = "skills-seed"

    def __init__(self, secret: str) -> None:
        self.secret = secret

    def _hash_secret(self, raw: str) -> str:
        return raw.strip()

    def login(self, username: str, otp_code: str) -> dict[str, str]:
        return {"user": username, "otp": otp_code}


def parse_bearer(header: str) -> str:
    return header.strip()


def verify_jwt_token(token: str, issuer: str) -> bool:
    return bool(token and issuer)
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "auth.py"), []byte(pyV2), 0o600))
	idxPyV2, err := Scan(context.Background(), root, []string{"auth.py"}, "embedded")
	require.NoError(t, err)
	pyPubDiff := DiffExportedSignatures(idxPyV1, idxPyV2)
	require.True(t, pyPubDiff.HasStructuralChange("auth.py"))
	pyFD, ok := pyPubDiff.FileDiff("auth.py")
	require.True(t, ok)
	require.Equal(t, []string{"AuthService.login"}, pyFD.ModifiedSymbols)
	require.Equal(t, []string{"verify_jwt_token"}, pyFD.AddedSymbols)

	// 3. Java 与 Rust 真实 Scan 可见性归一化验证（无需手工构造 Exported）。
	javaV1 := "public interface Ledger {\n  long balance(String accountId);\n}\npublic class LedgerService implements Ledger {\n  public long balance(String accountId) { return 0L; }\n  private void audit(String msg) {}\n}\n"
	rustV1 := "pub trait Processor {\n    fn process(&self, input: &str) -> bool;\n}\npub struct Runner;\nimpl Runner {\n    pub fn execute(&self, job_id: u64) -> bool { true }\n    fn internal_step(&self) {}\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "LedgerService.java"), []byte(javaV1), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "lib.rs"), []byte(rustV1), 0o600))

	idxMulti1, err := Scan(context.Background(), root, []string{"LedgerService.java", "lib.rs"}, "embedded")
	require.NoError(t, err)

	javaV2 := "public interface Ledger {\n  long balance(String accountId, String currency);\n}\npublic class LedgerService implements Ledger {\n  public long balance(String accountId, String currency) { return 0L; }\n  private void audit(String msg, int retry) {}\n}\n"
	rustV2 := "pub trait Processor {\n    fn process(&self, input: &str) -> bool;\n}\npub struct Runner;\nimpl Runner {\n    pub fn execute(&self, job_id: u64, force: bool) -> bool { force }\n    fn internal_step(&self, v: u32) {}\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "LedgerService.java"), []byte(javaV2), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "lib.rs"), []byte(rustV2), 0o600))

	idxMulti2, err := Scan(context.Background(), root, []string{"LedgerService.java", "lib.rs"}, "embedded")
	require.NoError(t, err)

	multiDiff := DiffExportedSignatures(idxMulti1, idxMulti2)
	javaFD, ok := multiDiff.FileDiff("LedgerService.java")
	require.True(t, ok)
	require.True(t, javaFD.StructurallyChanged)
	require.Contains(t, javaFD.ModifiedSymbols, "Ledger.balance")
	require.Contains(t, javaFD.ModifiedSymbols, "LedgerService.balance")
	require.NotContains(t, javaFD.ModifiedSymbols, "LedgerService.audit")

	rustFD, ok := multiDiff.FileDiff("lib.rs")
	require.True(t, ok)
	require.True(t, rustFD.StructurallyChanged)
	require.Equal(t, []string{"Runner.execute"}, rustFD.ModifiedSymbols)
}
