package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MergeContractIndex 在本地索引合并阶段解析通用契约文件（.proto、.graphql/.gql 及标准 OpenAPI/Swagger），
// 将其从 index.Unindexed 或无符号的原始配置索引项提升为正式的契约 index.Files 与导出 index.Nodes，
// 使其自然参与模块聚合、结构包构建与签名级增量 diff。
// 算法 100% 通用、纯 Go 零外部依赖；普通非契约 YAML/JSON 配置文件不会被误提升。
func MergeContractIndex(root string, index *Index) int {
	if strings.TrimSpace(root) == "" || index == nil {
		return 0
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return 0
	}

	nodeCountByFile := make(map[string]int, len(index.Files))
	for _, n := range index.Nodes {
		if norm := normalizeContractRelPath(n.Path); norm != "" && n.Kind != "file" && n.Kind != "import" {
			nodeCountByFile[norm]++
		}
	}

	existingFiles := make(map[string]int, len(index.Files))
	for i, f := range index.Files {
		if norm := normalizeContractRelPath(f.Path); norm != "" {
			existingFiles[norm] = i
		}
	}

	promoted := 0

	// 1. 升级已进入 index.Files 但尚无任何语义符号的契约文件（例如 CodeGraph 将 OpenAPI YAML/JSON 索引为无节点的 yaml/json 文件）。
	for i := range index.Files {
		relPath := normalizeContractRelPath(index.Files[i].Path)
		if relPath == "" || nodeCountByFile[relPath] > 0 || !isSupportedContractCandidatePath(relPath) {
			continue
		}
		src, ok := readContractFileSafe(canonicalRoot, relPath)
		if !ok {
			continue
		}
		fileMeta, nodes, matched := ParseContractFile(relPath, src)
		if !matched || len(nodes) == 0 {
			continue
		}
		index.Files[i].Language = fileMeta.Language
		if index.Files[i].Hash == "" {
			index.Files[i].Hash = fileMeta.Hash
		}
		index.Nodes = append(index.Nodes, nodes...)
		nodeCountByFile[relPath] = len(nodes)
		promoted++
	}

	// 2. 将位于 index.Unindexed 中的契约文件（如 .proto/.graphql/.gql 或未入库 OpenAPI）提升为正式 Files 与 Nodes。
	if len(index.Unindexed) > 0 {
		remaining := make([]string, 0, len(index.Unindexed))
		for _, rawPath := range index.Unindexed {
			relPath := normalizeContractRelPath(rawPath)
			if relPath == "" {
				continue
			}
			if _, exists := existingFiles[relPath]; exists {
				continue
			}
			if !isSupportedContractCandidatePath(relPath) {
				remaining = append(remaining, rawPath)
				continue
			}
			src, ok := readContractFileSafe(canonicalRoot, relPath)
			if !ok {
				remaining = append(remaining, rawPath)
				continue
			}
			fileMeta, nodes, matched := ParseContractFile(relPath, src)
			if !matched || len(nodes) == 0 {
				remaining = append(remaining, rawPath)
				continue
			}
			existingFiles[relPath] = len(index.Files)
			index.Files = append(index.Files, fileMeta)
			index.Nodes = append(index.Nodes, nodes...)
			nodeCountByFile[relPath] = len(nodes)
			promoted++
		}
		index.Unindexed = remaining
	}

	if promoted > 0 {
		sort.Slice(index.Files, func(i, j int) bool {
			return index.Files[i].Path < index.Files[j].Path
		})
	}
	return promoted
}

// ParseContractFile 使用纯 Go 零外部依赖轻量解析器提取 .proto、.graphql/.gql 或标准 OpenAPI/Swagger 契约符号。
// 仅当文件属于上述受支持契约格式且成功提取出至少一个契约符号时返回 ok=true。
func ParseContractFile(relPath string, src []byte) (File, []Node, bool) {
	normPath := normalizeContractRelPath(relPath)
	if normPath == "" || len(src) == 0 {
		return File{}, nil, false
	}
	ext := strings.ToLower(filepath.Ext(normPath))
	var (
		lang  string
		nodes []Node
	)
	switch ext {
	case ".proto":
		lang = "protobuf"
		nodes = parseProtoContract(normPath, src)
	case ".graphql", ".gql":
		lang = "graphql"
		nodes = parseGraphQLContract(normPath, src)
	case ".yaml", ".yml":
		nodes = parseOpenAPIYAMLContract(normPath, src)
		if len(nodes) > 0 {
			lang = "openapi"
		}
	case ".json":
		nodes = parseOpenAPIJSONContract(normPath, src)
		if len(nodes) > 0 {
			lang = "openapi"
		}
	default:
		return File{}, nil, false
	}
	if lang == "" || len(nodes) == 0 {
		return File{}, nil, false
	}
	sum := sha256.Sum256(src)
	fileMeta := File{
		Path:     normPath,
		Language: lang,
		Hash:     hex.EncodeToString(sum[:]),
	}
	return fileMeta, nodes, true
}

func isSupportedContractCandidatePath(relPath string) bool {
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ".proto", ".graphql", ".gql", ".yaml", ".yml", ".json":
		return true
	default:
		return false
	}
}

func normalizeContractRelPath(path string) string {
	cleaned := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(path))), "./")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func readContractFileSafe(canonicalRoot, relPath string) ([]byte, bool) {
	localPath := filepath.FromSlash(relPath)
	if !filepath.IsLocal(localPath) {
		return nil, false
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, localPath))
	if err != nil {
		return nil, false
	}
	rel, err := filepath.Rel(canonicalRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, false
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, false
	}
	return data, true
}

func contractNodeID(lang, relPath, kind, parent, name string, line int) string {
	if parent != "" {
		return fmt.Sprintf("idl:%s:%s:%s:%s.%s:%d", lang, relPath, kind, parent, name, line)
	}
	return fmt.Sprintf("idl:%s:%s:%s:%s:%d", lang, relPath, kind, name, line)
}

func splitNormalizedLines(src []byte) []string {
	normalized := strings.ReplaceAll(string(src), "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	return strings.Split(normalized, "\n")
}

// ============================================================================
// 1. Protocol Buffers (.proto) 纯 Go 轻量解析器
// ============================================================================

type protoContainer struct {
	name      string
	kind      string // "interface" (service) 或 "struct" (message)
	nodeIndex int
	depth     int // 容器体开启后的花括号深度
}

func parseProtoContract(relPath string, src []byte) []Node {
	lines := splitNormalizedLines(src)
	var nodes []Node
	var stack []protoContainer
	braceDepth := 0
	inBlockComment := false

	// pendingDecl 支持跨行声明（如 `message Foo\n{` 或跨行 `rpc Foo(\n  Req\n) returns (\n  Resp\n);`）。
	var pendingRPC struct {
		active      bool
		startLine   int
		serviceName string
		buf         strings.Builder
	}
	var pendingContainer struct {
		active    bool
		nodeIndex int
		name      string
		kind      string
	}

	flushPendingRPC := func(endLine int) {
		if !pendingRPC.active {
			return
		}
		raw := strings.TrimSpace(pendingRPC.buf.String())
		pendingRPC.active = false
		pendingRPC.buf.Reset()
		name, sig := parseProtoRPCSignature(raw)
		if name == "" {
			return
		}
		nodes = append(nodes, Node{
			ID:              contractNodeID("protobuf", relPath, "method", pendingRPC.serviceName, name, pendingRPC.startLine),
			Name:            name,
			Kind:            "method",
			Parent:          pendingRPC.serviceName,
			ParentKind:      "interface",
			Path:            relPath,
			Line:            pendingRPC.startLine,
			EndLine:         endLine,
			Signature:       sig,
			Visibility:      "public",
			Exported:        true,
			DeclarationOnly: true,
		})
	}

	for idx, rawLine := range lines {
		lineNum := idx + 1
		cleaned, nextBlock := stripCStyleCommentsAndStrings(rawLine, inBlockComment)
		inBlockComment = nextBlock

		trimmed := strings.TrimSpace(cleaned)
		if trimmed == "" {
			continue
		}

		// 若正在累积跨行 rpc 声明，则持续拼装直至遇到 ';' 或 '{'。
		if pendingRPC.active {
			pendingRPC.buf.WriteByte(' ')
			pendingRPC.buf.WriteString(trimmed)
			if strings.ContainsAny(trimmed, ";{") {
				flushPendingRPC(lineNum)
			}
			braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
			continue
		}

		parentName, parentKind := "", "file"
		if len(stack) > 0 {
			top := stack[len(stack)-1]
			parentName = top.name
			parentKind = top.kind
		}

		// 仅在文件顶层提取 package 声明。
		if braceDepth == 0 {
			if pkgName, ok := parseProtoPackage(trimmed); ok {
				nodes = append(nodes, Node{
					ID:              contractNodeID("protobuf", relPath, "namespace", "", pkgName, lineNum),
					Name:            pkgName,
					Kind:            "namespace",
					ParentKind:      "file",
					Path:            relPath,
					Line:            lineNum,
					EndLine:         lineNum,
					Signature:       "package " + pkgName,
					Visibility:      "public",
					Exported:        true,
					DeclarationOnly: true,
				})
				braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
				continue
			}
		}

		// 提取 service 声明。
		if svcName, ok := parseProtoBlockKeyword(trimmed, "service"); ok && braceDepth == 0 {
			nodeIdx := len(nodes)
			nodes = append(nodes, Node{
				ID:              contractNodeID("protobuf", relPath, "interface", "", svcName, lineNum),
				Name:            svcName,
				Kind:            "interface",
				ParentKind:      "file",
				Path:            relPath,
				Line:            lineNum,
				EndLine:         lineNum,
				Signature:       "service " + svcName,
				Visibility:      "public",
				Exported:        true,
				DeclarationOnly: true,
			})
			pendingContainer.active = true
			pendingContainer.nodeIndex = nodeIdx
			pendingContainer.name = svcName
			pendingContainer.kind = "interface"
			braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
			continue
		}

		// 提取 service 内的 rpc 声明（支持单行、跨行、stream 及 { option ... } 尾块）。
		if parentKind == "interface" && hasKeywordPrefix(trimmed, "rpc") {
			pendingRPC.active = true
			pendingRPC.startLine = lineNum
			pendingRPC.serviceName = parentName
			pendingRPC.buf.Reset()
			pendingRPC.buf.WriteString(trimmed)
			if strings.ContainsAny(trimmed, ";{") {
				flushPendingRPC(lineNum)
			}
			braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
			continue
		}

		// 提取顶层及嵌套 message 声明。
		if msgName, ok := parseProtoBlockKeyword(trimmed, "message"); ok && (parentKind == "file" || parentKind == "struct") {
			nodeIdx := len(nodes)
			nodes = append(nodes, Node{
				ID:              contractNodeID("protobuf", relPath, "struct", parentName, msgName, lineNum),
				Name:            msgName,
				Kind:            "struct",
				Parent:          parentName,
				ParentKind:      parentKind,
				Path:            relPath,
				Line:            lineNum,
				EndLine:         lineNum,
				Signature:       "message " + msgName,
				Visibility:      "public",
				Exported:        true,
				DeclarationOnly: true,
			})
			pendingContainer.active = true
			pendingContainer.nodeIndex = nodeIdx
			pendingContainer.name = msgName
			pendingContainer.kind = "struct"
			braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
			continue
		}

		// 提取顶层及嵌套 enum 声明。
		if enumName, ok := parseProtoBlockKeyword(trimmed, "enum"); ok && (parentKind == "file" || parentKind == "struct") {
			nodeIdx := len(nodes)
			nodes = append(nodes, Node{
				ID:              contractNodeID("protobuf", relPath, "enum", parentName, enumName, lineNum),
				Name:            enumName,
				Kind:            "enum",
				Parent:          parentName,
				ParentKind:      parentKind,
				Path:            relPath,
				Line:            lineNum,
				EndLine:         lineNum,
				Signature:       "enum " + enumName,
				Visibility:      "public",
				Exported:        true,
				DeclarationOnly: true,
			})
			pendingContainer.active = true
			pendingContainer.nodeIndex = nodeIdx
			pendingContainer.name = enumName
			pendingContainer.kind = "enum"
			braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
			continue
		}

		braceDepth = applyProtoBraces(trimmed, braceDepth, lineNum, &stack, nodes, &pendingContainer)
	}

	// 若仍有未闭合容器，将 EndLine 兜底对齐到文件末尾。
	for _, c := range stack {
		if c.nodeIndex >= 0 && c.nodeIndex < len(nodes) && nodes[c.nodeIndex].EndLine < len(lines) {
			nodes[c.nodeIndex].EndLine = len(lines)
		}
	}

	// 为结构性类型节点（service/message/enum）计算声明哈希，支持字段级增量 SignatureDiff。
	for i := range nodes {
		if isStructuralDeclarationHashKind(nodes[i].Kind) {
			nodes[i].DeclarationHash = computeNormalizedDeclarationHash(lines, ".proto", nodes[i], nil)
		}
	}
	return nodes
}

func applyProtoBraces(
	cleanedLine string,
	braceDepth int,
	lineNum int,
	stack *[]protoContainer,
	nodes []Node,
	pending *struct {
		active    bool
		nodeIndex int
		name      string
		kind      string
	},
) int {
	for i := 0; i < len(cleanedLine); i++ {
		switch cleanedLine[i] {
		case '{':
			braceDepth++
			if pending.active {
				*stack = append(*stack, protoContainer{
					name:      pending.name,
					kind:      pending.kind,
					nodeIndex: pending.nodeIndex,
					depth:     braceDepth,
				})
				pending.active = false
			}
		case '}':
			for len(*stack) > 0 && (*stack)[len(*stack)-1].depth == braceDepth {
				top := (*stack)[len(*stack)-1]
				*stack = (*stack)[:len(*stack)-1]
				if top.nodeIndex >= 0 && top.nodeIndex < len(nodes) {
					nodes[top.nodeIndex].EndLine = lineNum
				}
			}
			if braceDepth > 0 {
				braceDepth--
			}
		}
	}
	return braceDepth
}

func parseProtoPackage(trimmed string) (string, bool) {
	if !hasKeywordPrefix(trimmed, "package") {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[len("package"):])
	if semi := strings.IndexByte(rest, ';'); semi >= 0 {
		rest = rest[:semi]
	}
	pkg := strings.TrimSpace(rest)
	if !isProtoQualifiedIdent(pkg) {
		return "", false
	}
	return pkg, true
}

func parseProtoBlockKeyword(trimmed, keyword string) (string, bool) {
	if !hasKeywordPrefix(trimmed, keyword) {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[len(keyword):])
	name := scanLeadingIdent(rest)
	if name == "" {
		return "", false
	}
	return name, true
}

func parseProtoRPCSignature(raw string) (string, string) {
	if !hasKeywordPrefix(raw, "rpc") {
		return "", ""
	}
	head := raw
	if brace := strings.IndexByte(head, '{'); brace >= 0 {
		head = head[:brace]
	}
	if semi := strings.IndexByte(head, ';'); semi >= 0 {
		head = head[:semi]
	}
	head = normalizeContractSpacing(head)
	rest := strings.TrimSpace(head[len("rpc"):])
	name := scanLeadingIdent(rest)
	if name == "" {
		return "", ""
	}
	return name, head
}

// ============================================================================
// 2. GraphQL (.graphql / .gql) 纯 Go 轻量解析器
// ============================================================================

func parseGraphQLContract(relPath string, src []byte) []Node {
	lines := splitNormalizedLines(src)
	var nodes []Node

	inBlockDesc := false
	braceDepth := 0
	activeBlockIdx := -1
	activeBlockDepth := 0
	pendingBlockIdx := -1

	for idx, rawLine := range lines {
		lineNum := idx + 1
		cleaned, nextDesc := stripGraphQLCommentsAndDescriptions(rawLine, inBlockDesc)
		inBlockDesc = nextDesc

		trimmed := strings.TrimSpace(cleaned)
		if trimmed == "" {
			continue
		}

		// 仅在顶层解析 GraphQL 类型系统定义（type/input/interface/enum/union/scalar 及 extend 变体）。
		if braceDepth == 0 {
			if kw, name, sig, hasBlock, ok := parseGraphQLTopLevelDecl(trimmed); ok {
				kind := mapGraphQLKind(kw)
				nodeIdx := len(nodes)
				nodes = append(nodes, Node{
					ID:              contractNodeID("graphql", relPath, kind, "", name, lineNum),
					Name:            name,
					Kind:            kind,
					ParentKind:      "file",
					Path:            relPath,
					Line:            lineNum,
					EndLine:         lineNum,
					Signature:       sig,
					Visibility:      "public",
					Exported:        true,
					DeclarationOnly: true,
				})
				if hasBlock {
					pendingBlockIdx = nodeIdx
				}
			}
		}

		// 跟踪花括号，确定每个块级类型定义的准确 EndLine。
		for i := 0; i < len(trimmed); i++ {
			switch trimmed[i] {
			case '{':
				braceDepth++
				if pendingBlockIdx >= 0 {
					activeBlockIdx = pendingBlockIdx
					activeBlockDepth = braceDepth
					pendingBlockIdx = -1
				}
			case '}':
				if activeBlockIdx >= 0 && braceDepth == activeBlockDepth {
					nodes[activeBlockIdx].EndLine = lineNum
					activeBlockIdx = -1
					activeBlockDepth = 0
				}
				if braceDepth > 0 {
					braceDepth--
				}
			}
		}
	}

	if activeBlockIdx >= 0 && activeBlockIdx < len(nodes) && nodes[activeBlockIdx].EndLine < len(lines) {
		nodes[activeBlockIdx].EndLine = len(lines)
	}
	for i := range nodes {
		if isStructuralDeclarationHashKind(nodes[i].Kind) {
			nodes[i].DeclarationHash = computeNormalizedDeclarationHash(lines, ".graphql", nodes[i], nil)
		}
	}
	return nodes
}

func parseGraphQLTopLevelDecl(trimmed string) (keyword, name, signature string, hasBlock bool, ok bool) {
	rest := trimmed
	isExtend := false
	if hasKeywordPrefix(rest, "extend") {
		isExtend = true
		rest = strings.TrimSpace(rest[len("extend"):])
	}
	for _, kw := range []string{"type", "input", "interface", "enum", "union", "scalar"} {
		if !hasKeywordPrefix(rest, kw) {
			continue
		}
		afterKW := strings.TrimSpace(rest[len(kw):])
		ident := scanLeadingIdent(afterKW)
		if ident == "" {
			return "", "", "", false, false
		}
		head := trimmed
		if brace := strings.IndexByte(head, '{'); brace >= 0 {
			head = head[:brace]
		}
		head = normalizeContractSpacing(head)
		if isExtend && !strings.HasPrefix(head, "extend ") {
			head = "extend " + kw + " " + ident
		}
		block := kw == "type" || kw == "input" || kw == "interface" || kw == "enum"
		return kw, ident, head, block, true
	}
	return "", "", "", false, false
}

func mapGraphQLKind(kw string) string {
	switch kw {
	case "interface":
		return "interface"
	case "enum":
		return "enum"
	case "union", "scalar":
		return "type_alias"
	default:
		// type / input
		return "struct"
	}
}

// ============================================================================
// 3. OpenAPI 3.x / Swagger 2.0 (YAML / JSON) 纯 Go 轻量解析器
// ============================================================================

var openAPIHTTPMethods = map[string]bool{
	"get":     true,
	"post":    true,
	"put":     true,
	"delete":  true,
	"patch":   true,
	"head":    true,
	"options": true,
	"trace":   true,
}

// parseOpenAPIYAMLContract 严格校验文件顶层存在 openapi: 3.x 或 swagger: 2.x 声明后，
// 按缩进结构精确提取 paths 路由节点与 components.schemas / definitions 类型节点及其源码行号。
func parseOpenAPIYAMLContract(relPath string, src []byte) []Node {
	lines := splitNormalizedLines(src)
	if !hasOpenAPIYAMLHeader(lines) {
		return nil
	}

	var nodes []Node
	topSection := ""
	subSection := ""
	subSectionIndent := -1

	pathsChildIndent := -1
	currentPath := ""
	currentPathIndent := -1
	currentPathChildIndent := -1

	currentOpIdx := -1
	currentOpIndent := -1
	currentOpChildIndent := -1
	currentOpMethod := ""
	currentOpPath := ""

	currentSchemaIdx := -1
	currentSchemaIndent := -1
	currentSchemaChildIndent := -1

	closeOp := func(endLine int) {
		if currentOpIdx >= 0 && currentOpIdx < len(nodes) {
			if endLine < nodes[currentOpIdx].Line {
				endLine = nodes[currentOpIdx].Line
			}
			nodes[currentOpIdx].EndLine = endLine
		}
		currentOpIdx = -1
		currentOpIndent = -1
		currentOpChildIndent = -1
		currentOpMethod = ""
		currentOpPath = ""
	}
	closeSchema := func(endLine int) {
		if currentSchemaIdx >= 0 && currentSchemaIdx < len(nodes) {
			if endLine < nodes[currentSchemaIdx].Line {
				endLine = nodes[currentSchemaIdx].Line
			}
			nodes[currentSchemaIdx].EndLine = endLine
		}
		currentSchemaIdx = -1
		currentSchemaIndent = -1
		currentSchemaChildIndent = -1
	}

	for idx, rawLine := range lines {
		lineNum := idx + 1
		stripped := stripYAMLComment(rawLine)
		trimmed := strings.TrimSpace(stripped)
		if trimmed == "" || trimmed == "---" || trimmed == "..." {
			continue
		}
		indent := leadingSpaces(rawLine)

		// 闭合已离开缩进作用域的操作或 Schema。
		if currentOpIdx >= 0 && indent <= currentOpIndent {
			closeOp(lineNum - 1)
		}
		if currentSchemaIdx >= 0 && indent <= currentSchemaIndent {
			closeSchema(lineNum - 1)
		}

		// 顶层分段切换（indent == 0）。
		if indent == 0 {
			closeOp(lineNum - 1)
			closeSchema(lineNum - 1)
			pathsChildIndent = -1
			currentPath = ""
			currentPathIndent = -1
			currentPathChildIndent = -1
			subSection = ""
			subSectionIndent = -1
			if key, _, ok := parseYAMLKeyValue(trimmed); ok {
				topSection = key
			} else {
				topSection = ""
			}
			continue
		}

		// 跳过列表项（- ...），仅处理映射键。
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			continue
		}
		key, val, ok := parseYAMLKeyValue(trimmed)
		if !ok {
			continue
		}

		switch topSection {
		case "paths":
			if pathsChildIndent < 0 || indent < pathsChildIndent {
				pathsChildIndent = indent
			}
			if indent == pathsChildIndent {
				closeOp(lineNum - 1)
				currentPathChildIndent = -1
				if strings.HasPrefix(key, "/") {
					currentPath = key
					currentPathIndent = indent
				} else {
					currentPath = ""
					currentPathIndent = -1
				}
				continue
			}
			if currentPath != "" && indent > currentPathIndent {
				if currentPathChildIndent < 0 || indent < currentPathChildIndent {
					currentPathChildIndent = indent
				}
				// 仅在路径项直接子缩进层级识别 HTTP 动词，绝不将 parameters/requestBody/schema 深层字段误产为伪路由。
				if indent == currentPathChildIndent {
					closeOp(lineNum - 1)
					lowerKey := strings.ToLower(key)
					if openAPIHTTPMethods[lowerKey] {
						methodUpper := strings.ToUpper(lowerKey)
						routeName := methodUpper + ":" + currentPath
						currentOpIdx = len(nodes)
						currentOpIndent = indent
						currentOpChildIndent = -1
						currentOpMethod = methodUpper
						currentOpPath = currentPath
						nodes = append(nodes, Node{
							ID:              contractNodeID("openapi", relPath, "route", "", routeName, lineNum),
							Name:            routeName,
							Kind:            "route",
							ParentKind:      "file",
							Path:            relPath,
							Line:            lineNum,
							EndLine:         lineNum,
							Signature:       methodUpper + " " + currentPath,
							Visibility:      "public",
							Exported:        true,
							DeclarationOnly: true,
						})
					}
					continue
				}
				// 仅在当前 HTTP 操作的直接子缩进层级识别 operationId，防止深层属性穿透覆盖路由名。
				if currentOpIdx >= 0 && indent > currentOpIndent {
					if currentOpChildIndent < 0 || indent < currentOpChildIndent {
						currentOpChildIndent = indent
					}
					if indent == currentOpChildIndent && strings.EqualFold(key, "operationId") {
						opID := unquoteYAMLScalar(val)
						if isValidSymbolToken(opID) {
							nodes[currentOpIdx].Name = opID
							nodes[currentOpIdx].ID = contractNodeID("openapi", relPath, "route", "", opID, nodes[currentOpIdx].Line)
							nodes[currentOpIdx].Signature = currentOpMethod + " " + currentOpPath + " (" + opID + ")"
						}
					}
				}
			}

		case "components":
			if subSectionIndent < 0 || indent <= subSectionIndent {
				closeSchema(lineNum - 1)
				subSection = key
				subSectionIndent = indent
				continue
			}
			if subSection == "schemas" && indent > subSectionIndent {
				if currentSchemaIndent < 0 || indent <= currentSchemaIndent {
					closeSchema(lineNum - 1)
					if isValidSymbolToken(key) {
						currentSchemaIdx = len(nodes)
						currentSchemaIndent = indent
						currentSchemaChildIndent = -1
						nodes = append(nodes, Node{
							ID:              contractNodeID("openapi", relPath, "struct", "", key, lineNum),
							Name:            key,
							Kind:            "struct",
							ParentKind:      "file",
							Path:            relPath,
							Line:            lineNum,
							EndLine:         lineNum,
							Signature:       "schema " + key,
							Visibility:      "public",
							Exported:        true,
							DeclarationOnly: true,
						})
					}
				} else if currentSchemaIdx >= 0 && indent > currentSchemaIndent {
					if currentSchemaChildIndent < 0 || indent < currentSchemaChildIndent {
						currentSchemaChildIndent = indent
					}
					// 仅当 enum: 为当前 Schema 自身的直接子键时才标注为 enum，绝不被 properties 内子属性的 enum 篡改。
					if indent == currentSchemaChildIndent && key == "enum" {
						nodes[currentSchemaIdx].Kind = "enum"
						nodes[currentSchemaIdx].Signature = "enum " + nodes[currentSchemaIdx].Name
						nodes[currentSchemaIdx].ID = contractNodeID("openapi", relPath, "enum", "", nodes[currentSchemaIdx].Name, nodes[currentSchemaIdx].Line)
					}
				}
			}

		case "definitions":
			// Swagger 2.0 顶层 definitions 下的每个 schema。
			if currentSchemaIndent < 0 || indent <= currentSchemaIndent {
				closeSchema(lineNum - 1)
				if isValidSymbolToken(key) {
					currentSchemaIdx = len(nodes)
					currentSchemaIndent = indent
					currentSchemaChildIndent = -1
					nodes = append(nodes, Node{
						ID:              contractNodeID("openapi", relPath, "struct", "", key, lineNum),
						Name:            key,
						Kind:            "struct",
						ParentKind:      "file",
						Path:            relPath,
						Line:            lineNum,
						EndLine:         lineNum,
						Signature:       "schema " + key,
						Visibility:      "public",
						Exported:        true,
						DeclarationOnly: true,
					})
				}
			} else if currentSchemaIdx >= 0 && indent > currentSchemaIndent {
				if currentSchemaChildIndent < 0 || indent < currentSchemaChildIndent {
					currentSchemaChildIndent = indent
				}
				if indent == currentSchemaChildIndent && key == "enum" {
					nodes[currentSchemaIdx].Kind = "enum"
					nodes[currentSchemaIdx].Signature = "enum " + nodes[currentSchemaIdx].Name
					nodes[currentSchemaIdx].ID = contractNodeID("openapi", relPath, "enum", "", nodes[currentSchemaIdx].Name, nodes[currentSchemaIdx].Line)
				}
			}
		}
	}

	closeOp(len(lines))
	closeSchema(len(lines))

	for i := range nodes {
		if isStructuralDeclarationHashKind(nodes[i].Kind) {
			nodes[i].DeclarationHash = computeNormalizedDeclarationHash(lines, ".yaml", nodes[i], nil)
		}
	}
	return nodes
}

func hasOpenAPIYAMLHeader(lines []string) bool {
	limit := min(len(lines), 40)
	for i := 0; i < limit; i++ {
		raw := lines[i]
		if leadingSpaces(raw) != 0 {
			continue
		}
		trimmed := strings.TrimSpace(stripYAMLComment(raw))
		if trimmed == "" || trimmed == "---" {
			continue
		}
		key, val, ok := parseYAMLKeyValue(trimmed)
		if !ok {
			continue
		}
		val = unquoteYAMLScalar(val)
		if key == "openapi" && strings.HasPrefix(val, "3.") {
			return true
		}
		if key == "swagger" && strings.HasPrefix(val, "2.") {
			return true
		}
	}
	return false
}

// parseOpenAPIJSONContract 严格解析标准 JSON 格式 OpenAPI 3.x / Swagger 2.0 规范，
// 结合源码行扫描定位准确的 1-based 行号。
func parseOpenAPIJSONContract(relPath string, src []byte) []Node {
	var doc map[string]any
	if err := json.Unmarshal(src, &doc); err != nil || len(doc) == 0 {
		return nil
	}
	isOpenAPI := false
	if v, ok := doc["openapi"].(string); ok && strings.HasPrefix(strings.TrimSpace(v), "3.") {
		isOpenAPI = true
	}
	if v, ok := doc["swagger"].(string); ok && strings.HasPrefix(strings.TrimSpace(v), "2.") {
		isOpenAPI = true
	}
	if !isOpenAPI {
		return nil
	}

	lines := splitNormalizedLines(src)
	var nodes []Node

	if pathsMap, ok := doc["paths"].(map[string]any); ok {
		pathKeys := sortedMapKeys(pathsMap)
		for _, pKey := range pathKeys {
			pathItem, ok := pathsMap[pKey].(map[string]any)
			if !ok {
				continue
			}
			pathLine := findJSONKeyLine(lines, pKey, 1)
			methodKeys := sortedMapKeys(pathItem)
			for _, mKey := range methodKeys {
				lowerMethod := strings.ToLower(mKey)
				if !openAPIHTTPMethods[lowerMethod] {
					continue
				}
				opObj, _ := pathItem[mKey].(map[string]any)
				opLine := findJSONKeyLine(lines, mKey, max(1, pathLine))
				methodUpper := strings.ToUpper(lowerMethod)
				routeName := methodUpper + ":" + pKey
				sig := methodUpper + " " + pKey
				if opObj != nil {
					if opID, ok := opObj["operationId"].(string); ok && isValidSymbolToken(strings.TrimSpace(opID)) {
						routeName = strings.TrimSpace(opID)
						sig = methodUpper + " " + pKey + " (" + routeName + ")"
					}
				}
				nodes = append(nodes, Node{
					ID:              contractNodeID("openapi", relPath, "route", "", routeName, opLine),
					Name:            routeName,
					Kind:            "route",
					ParentKind:      "file",
					Path:            relPath,
					Line:            opLine,
					EndLine:         opLine,
					Signature:       sig,
					Visibility:      "public",
					Exported:        true,
					DeclarationOnly: true,
				})
			}
		}
	}

	extractSchemas := func(schemasMap map[string]any, sectionAnchor string) {
		anchorLine := findJSONKeyLine(lines, sectionAnchor, 1)
		for _, name := range sortedMapKeys(schemasMap) {
			if !isValidSymbolToken(name) {
				continue
			}
			schemaObj, _ := schemasMap[name].(map[string]any)
			kind := "struct"
			sigPrefix := "schema "
			if schemaObj != nil {
				if _, hasEnum := schemaObj["enum"]; hasEnum {
					kind = "enum"
					sigPrefix = "enum "
				}
			}
			schemaLine := findJSONKeyLine(lines, name, max(1, anchorLine))
			schemaEnd := findJSONObjectEndLine(lines, schemaLine)
			node := Node{
				ID:              contractNodeID("openapi", relPath, kind, "", name, schemaLine),
				Name:            name,
				Kind:            kind,
				ParentKind:      "file",
				Path:            relPath,
				Line:            schemaLine,
				EndLine:         schemaEnd,
				Signature:       sigPrefix + name,
				Visibility:      "public",
				Exported:        true,
				DeclarationOnly: true,
			}
			node.DeclarationHash = computeNormalizedDeclarationHash(lines, ".json", node, nil)
			nodes = append(nodes, node)
		}
	}

	if components, ok := doc["components"].(map[string]any); ok {
		if schemas, ok := components["schemas"].(map[string]any); ok {
			extractSchemas(schemas, "schemas")
		}
	}
	if defs, ok := doc["definitions"].(map[string]any); ok {
		extractSchemas(defs, "definitions")
	}

	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Line != nodes[j].Line {
			return nodes[i].Line < nodes[j].Line
		}
		return nodes[i].Name < nodes[j].Name
	})
	return nodes
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func findJSONKeyLine(lines []string, key string, startLine int) int {
	quoted := `"` + key + `"`
	if startLine < 1 {
		startLine = 1
	}
	for i := startLine - 1; i < len(lines); i++ {
		if idx := strings.Index(lines[i], quoted); idx >= 0 {
			rest := strings.TrimSpace(lines[i][idx+len(quoted):])
			if strings.HasPrefix(rest, ":") {
				return i + 1
			}
		}
	}
	return startLine
}

func findJSONObjectEndLine(lines []string, startLine int) int {
	if startLine < 1 || startLine > len(lines) {
		return startLine
	}
	depth := 0
	opened := false
	inStr := false
	for i := startLine - 1; i < len(lines); i++ {
		line := lines[i]
		for j := 0; j < len(line); j++ {
			ch := line[j]
			if inStr {
				if ch == '\\' && j+1 < len(line) {
					j++
					continue
				}
				if ch == '"' {
					inStr = false
				}
				continue
			}
			switch ch {
			case '"':
				inStr = true
			case '{':
				depth++
				opened = true
			case '}':
				if depth > 0 {
					depth--
				}
				if opened && depth == 0 {
					return i + 1
				}
			}
		}
	}
	return startLine
}

// ============================================================================
// 通用轻量词法辅助函数
// ============================================================================

// stripCStyleCommentsAndStrings 去除行内 // 与 /* ... */ 注释，并将字符串内容替换为空格占位，
// 确保注释或字符串内的花括号与关键字不会干扰 .proto 块结构解析。
func stripCStyleCommentsAndStrings(line string, inBlock bool) (string, bool) {
	var b strings.Builder
	b.Grow(len(line))
	n := len(line)
	for i := 0; i < n; {
		if inBlock {
			if i+1 < n && line[i] == '*' && line[i+1] == '/' {
				inBlock = false
				i += 2
				b.WriteByte(' ')
				continue
			}
			i++
			continue
		}
		if i+1 < n && line[i] == '/' && line[i+1] == '/' {
			break
		}
		if i+1 < n && line[i] == '/' && line[i+1] == '*' {
			inBlock = true
			i += 2
			b.WriteByte(' ')
			continue
		}
		if line[i] == '"' || line[i] == '\'' {
			quote := line[i]
			i++
			for i < n {
				if line[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(line[i])
		i++
	}
	return b.String(), inBlock
}

// stripGraphQLCommentsAndDescriptions 去除 GraphQL 的 # 行注释、"""...""" 块描述与 "..." 字符串字面量。
func stripGraphQLCommentsAndDescriptions(line string, inBlockDesc bool) (string, bool) {
	var b strings.Builder
	b.Grow(len(line))
	n := len(line)
	for i := 0; i < n; {
		if inBlockDesc {
			if i+2 < n && line[i:i+3] == `"""` {
				inBlockDesc = false
				i += 3
				b.WriteByte(' ')
				continue
			}
			i++
			continue
		}
		if line[i] == '#' {
			break
		}
		if i+2 < n && line[i:i+3] == `"""` {
			inBlockDesc = true
			i += 3
			b.WriteByte(' ')
			continue
		}
		if line[i] == '"' {
			i++
			for i < n {
				if line[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == '"' {
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(line[i])
		i++
	}
	return b.String(), inBlockDesc
}

func stripYAMLComment(line string) string {
	inSingle := false
	inDouble := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inDouble {
			if ch == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '#':
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
				return line[:i]
			}
		}
	}
	return line
}

func leadingSpaces(line string) int {
	count := 0
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' {
			count++
		} else if line[i] == '\t' {
			count += 2
		} else {
			break
		}
	}
	return count
}

func parseYAMLKeyValue(trimmed string) (key, val string, ok bool) {
	if trimmed == "" {
		return "", "", false
	}
	if trimmed[0] == '"' || trimmed[0] == '\'' {
		quote := trimmed[0]
		end := -1
		for i := 1; i < len(trimmed); i++ {
			if trimmed[i] == '\\' && quote == '"' && i+1 < len(trimmed) {
				i++
				continue
			}
			if trimmed[i] == quote {
				end = i
				break
			}
		}
		if end <= 1 || end+1 >= len(trimmed) || trimmed[end+1] != ':' {
			return "", "", false
		}
		key = trimmed[1:end]
		val = strings.TrimSpace(trimmed[end+2:])
		return key, val, key != ""
	}
	colon := -1
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ':' && (i+1 == len(trimmed) || trimmed[i+1] == ' ' || trimmed[i+1] == '\t') {
			colon = i
			break
		}
	}
	if colon <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(trimmed[:colon])
	val = strings.TrimSpace(trimmed[colon+1:])
	return key, val, key != ""
}

func unquoteYAMLScalar(val string) string {
	s := strings.TrimSpace(val)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func hasKeywordPrefix(trimmed, keyword string) bool {
	if !strings.HasPrefix(trimmed, keyword) {
		return false
	}
	if len(trimmed) == len(keyword) {
		return false
	}
	next := trimmed[len(keyword)]
	return next == ' ' || next == '\t'
}

func scanLeadingIdent(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !isIdentStart(s[0]) {
		return ""
	}
	end := 1
	for end < len(s) && isIdentPart(s[end]) {
		end++
	}
	return s[:end]
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isProtoQualifiedIdent(s string) bool {
	if s == "" {
		return false
	}
	parts := strings.Split(s, ".")
	for _, p := range parts {
		if p == "" || scanLeadingIdent(p) != p {
			return false
		}
	}
	return true
}

func isValidSymbolToken(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "() \t\r\n") {
		return false
	}
	return true
}

func normalizeContractSpacing(raw string) string {
	joined := strings.Join(strings.Fields(raw), " ")
	joined = strings.ReplaceAll(joined, "( ", "(")
	joined = strings.ReplaceAll(joined, " )", ")")
	return strings.TrimSpace(joined)
}
