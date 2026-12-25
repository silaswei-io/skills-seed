package generator

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
)

const (
	maxIDLOperationsPerFile = 30
	maxIDLTopTypesPerFile   = 12
)

type idlContractSummary struct {
	TotalFiles            int
	ServiceCount          int
	OperationCount        int
	TypeCount             int
	DeduplicatedFiles     int
	Formats               []string
	Groups                []idlFormatGroup
	ExternalReferenceDocs []string
}

type idlFormatGroup struct {
	Format string
	Title  string
	Files  []idlContractFile
}

type idlContractFile struct {
	Path              string
	Format            string
	Package           string
	Services          []idlServiceSummary
	Operations        []idlOperationSummary
	OmittedOperations int
	TopTypes          []string
	OmittedTopTypes   int
	TotalTopTypeCount int
}

type idlServiceSummary struct {
	Name              string
	Line              int
	RPCs              []idlOperationSummary
	OmittedOperations int
}

type idlOperationSummary struct {
	Name      string
	Signature string
	Line      int
}

func (s idlContractSummary) Empty() bool {
	return s.TotalFiles == 0 && len(s.ExternalReferenceDocs) == 0
}

var idlExcludedDirSegments = map[string]bool{
	"third_party":      true,
	"third-party":      true,
	"thirdparty":       true,
	"vendor":           true,
	"node_modules":     true,
	"testdata":         true,
	"fixtures":         true,
	"fixture":          true,
	"mocks":            true,
	"mock":             true,
	"__mocks__":        true,
	"bower_components": true,
}

var idlReferenceDocDirSegments = map[string]bool{
	"docs":          true,
	"doc":           true,
	"documentation": true,
	"examples":      true,
	"example":       true,
	"samples":       true,
	"sample":        true,
}

var idlAggregateFileStems = map[string]bool{
	"all":      true,
	"merged":   true,
	"combined": true,
	"bundle":   true,
	"bundled":  true,
	"full":     true,
	"complete": true,
	"swagger":  true,
	"openapi":  true,
	"apidocs":  true,
	"api-docs": true,
	"api_docs": true,
}

type protoRPCLookup struct {
	seenPkgServiceRPC map[string]bool // lower(pkg) + "\x00" + lower(service) + "." + lower(rpc)
	pkgServiceRPC     map[string]bool // 带 package 前缀的显式派生 operationId 形态
	serviceRPC        map[string]bool // lower(service) + "." + lower(rpc)
	serviceRPCFlat    map[string]bool // lower(service) + "_" + lower(rpc)
	stemRPC           map[string]bool // lower(fileStem) + ":" + lower(rpc)
}

func newProtoRPCLookup() *protoRPCLookup {
	return &protoRPCLookup{
		seenPkgServiceRPC: make(map[string]bool),
		pkgServiceRPC:     make(map[string]bool),
		serviceRPC:        make(map[string]bool),
		serviceRPCFlat:    make(map[string]bool),
		stemRPC:           make(map[string]bool),
	}
}

func (l *protoRPCLookup) record(pkgName, relPath, serviceName, rpcName string) bool {
	pkg := strings.ToLower(strings.TrimSpace(pkgName))
	svc := strings.ToLower(strings.TrimSpace(serviceName))
	rpc := strings.ToLower(strings.TrimSpace(rpcName))
	if svc == "" || rpc == "" {
		return false
	}
	// .proto 去重键必须纳入规范化 package，避免不同版本/命名空间的同名服务（如 acme.v1 与 acme.v2 的 HealthService.Check）被错误折叠。
	dedupKey := pkg + "\x00" + svc + "." + rpc
	if l.seenPkgServiceRPC[dedupKey] {
		return false
	}
	l.seenPkgServiceRPC[dedupKey] = true
	l.serviceRPC[svc+"."+rpc] = true
	l.serviceRPCFlat[svc+"_"+rpc] = true
	if pkg != "" {
		pkgUnderscore := strings.ReplaceAll(pkg, ".", "_")
		l.pkgServiceRPC[pkg+"."+svc+"."+rpc] = true
		l.pkgServiceRPC[pkg+"."+svc+"_"+rpc] = true
		l.pkgServiceRPC[pkgUnderscore+"_"+svc+"_"+rpc] = true
	}
	if stem := idlFileBaseStem(relPath); stem != "" {
		l.stemRPC[stem+":"+rpc] = true
	}
	return true
}

// matchesDerivedOperation 判断 OpenAPI 路由 operationId 是否为已索引 .proto (package, service, rpc) 的派生投影。
// 严禁仅凭全局裸 RPC 名跨文件误杀无关 swagger；必须命中显式 Service/Package 限定形式或同文件 stem 匹配。
func (l *protoRPCLookup) matchesDerivedOperation(relPath, opID string) bool {
	if l == nil || len(l.serviceRPC) == 0 {
		return false
	}
	normOp := strings.ToLower(strings.TrimSpace(opID))
	if normOp == "" {
		return false
	}
	// 1. 直接匹配 Service.Method / Service_Method / pkg.Service.Method / pkg.Service_Method / pkg_Service_Method
	if l.serviceRPC[normOp] || l.serviceRPCFlat[normOp] || l.pkgServiceRPC[normOp] {
		return true
	}
	// 2. 匹配任意前缀限定后的 .Service_Method / _Service_Method / .Service.Method
	for key := range l.serviceRPCFlat {
		if strings.HasSuffix(normOp, "_"+key) || strings.HasSuffix(normOp, "."+key) {
			return true
		}
	}
	for key := range l.serviceRPC {
		if strings.HasSuffix(normOp, "."+key) {
			return true
		}
	}
	// 3. 裸 RPC 名兜底仅允许在同 stem 派生文件（如 order.proto <-> order.swagger.json）内命中。
	stem := idlFileBaseStem(relPath)
	if stem != "" && l.stemRPC[stem+":"+normOp] {
		return true
	}
	return false
}

// buildIDLContractSummary 零 LLM 确定性从本地 CodeGraph 索引提取 protobuf/openapi/graphql 契约摘要，
// 永久排除第三方/夹具目录，隔离 docs/ 参考文档 swagger，并对 (service, rpc) 与 (method, path) 去重。
func buildIDLContractSummary(index *codegraph.Index) idlContractSummary {
	if index == nil || len(index.Nodes) == 0 {
		return idlContractSummary{}
	}

	langByPath := make(map[string]string, len(index.Files))
	for _, f := range index.Files {
		norm := normalizeIDLRelPath(f.Path)
		lang := normalizeIDLFormat(f.Language)
		if norm != "" && lang != "" {
			langByPath[norm] = lang
		}
	}

	nodesByFile := make(map[string][]codegraph.Node)
	formatByFile := make(map[string]string)
	for _, node := range index.Nodes {
		if node.Kind == "file" || node.Kind == "import" {
			continue
		}
		norm := normalizeIDLRelPath(node.Path)
		if norm == "" || isExcludedThirdPartyIDLPath(norm) {
			continue
		}
		format := detectIDLNodeFormat(node, langByPath[norm])
		if format == "" {
			continue
		}
		formatByFile[norm] = format
		nodesByFile[norm] = append(nodesByFile[norm], node)
	}
	if len(nodesByFile) == 0 {
		return idlContractSummary{}
	}

	// 将 docs/、doc/ 等参考文档目录下的外部 OpenAPI/Swagger 与仓内现役契约分离：
	// 当仓内存在现役契约时，外部参考 swagger 不混入现役统计与主体分组。
	activePaths := make([]string, 0, len(nodesByFile))
	refDocPaths := make([]string, 0)
	for p := range nodesByFile {
		if isReferenceDocIDLPath(p, formatByFile[p]) {
			refDocPaths = append(refDocPaths, p)
		} else {
			activePaths = append(activePaths, p)
		}
	}
	sort.Strings(activePaths)
	sort.Strings(refDocPaths)

	selectedPaths := activePaths
	var separatedRefDocs []string
	if len(activePaths) > 0 {
		separatedRefDocs = refDocPaths
	} else {
		selectedPaths = refDocPaths
	}

	var protoPaths, openAPIPaths, graphQLPaths []string
	for _, p := range selectedPaths {
		switch formatByFile[p] {
		case "protobuf":
			protoPaths = append(protoPaths, p)
		case "openapi":
			openAPIPaths = append(openAPIPaths, p)
		case "graphql":
			graphQLPaths = append(graphQLPaths, p)
		}
	}

	// 对每个文件的节点先按行号/类型/名称稳定排序。
	for _, p := range selectedPaths {
		nodes := nodesByFile[p]
		sort.SliceStable(nodes, func(i, j int) bool {
			if nodes[i].Line != nodes[j].Line {
				return nodes[i].Line < nodes[j].Line
			}
			if nodes[i].Kind != nodes[j].Kind {
				return nodes[i].Kind < nodes[j].Kind
			}
			return nodes[i].Name < nodes[j].Name
		})
		nodesByFile[p] = nodes
	}

	// 为 OpenAPI 文件排定规范优先级：单服务/手写 YAML 优先于聚合/派生 .swagger.json。
	sortOpenAPIPathsCanonicalFirst(openAPIPaths, nodesByFile)

	filesByFormat := make(map[string][]idlContractFile, 3)
	summary := idlContractSummary{
		ExternalReferenceDocs: separatedRefDocs,
	}

	protoLookup := newProtoRPCLookup()
	seenHTTPRoutes := make(map[string]bool)
	seenGraphQLOps := make(map[string]bool)
	seenGlobalTypes := make(map[string]bool)

	recordUniqueTypes := func(typeNames []string) {
		for _, t := range typeNames {
			key := strings.ToLower(strings.TrimSpace(t))
			if key != "" && !seenGlobalTypes[key] {
				seenGlobalTypes[key] = true
				summary.TypeCount++
			}
		}
	}

	// 1. 先处理 Protobuf 契约并按 (service, rpc) 去重。
	for _, relPath := range protoPaths {
		fileSummary, allTypes, hadOriginalOps, droppedAllOps := summarizeProtobufFileDedup(relPath, nodesByFile[relPath], protoLookup)
		if hadOriginalOps && droppedAllOps {
			summary.DeduplicatedFiles++
			continue
		}
		summary.TotalFiles++
		summary.ServiceCount += len(fileSummary.Services)
		for _, svc := range fileSummary.Services {
			summary.OperationCount += len(svc.RPCs) + svc.OmittedOperations
		}
		recordUniqueTypes(allTypes)
		filesByFormat["protobuf"] = append(filesByFormat["protobuf"], fileSummary)
	}

	// 2. 再处理 OpenAPI/Swagger 契约，按 (method, path) 与已索引 .proto (service, rpc) 去重。
	for _, relPath := range openAPIPaths {
		fileSummary, allTypes, hadOriginalOps, droppedAllOps := summarizeOpenAPIFileDedup(relPath, nodesByFile[relPath], seenHTTPRoutes, protoLookup)
		if hadOriginalOps && droppedAllOps {
			summary.DeduplicatedFiles++
			continue
		}
		if !hadOriginalOps && allTypesAlreadySeen(allTypes, seenGlobalTypes) && len(allTypes) > 0 {
			summary.DeduplicatedFiles++
			continue
		}
		summary.TotalFiles++
		summary.OperationCount += len(fileSummary.Operations) + fileSummary.OmittedOperations
		recordUniqueTypes(allTypes)
		filesByFormat["openapi"] = append(filesByFormat["openapi"], fileSummary)
	}

	// 3. 最后处理 GraphQL 契约，按操作名去重。
	for _, relPath := range graphQLPaths {
		fileSummary, allTypes, hadOriginalOps, droppedAllOps := summarizeGraphQLFileDedup(relPath, nodesByFile[relPath], seenGraphQLOps)
		if hadOriginalOps && droppedAllOps {
			summary.DeduplicatedFiles++
			continue
		}
		summary.TotalFiles++
		summary.OperationCount += len(fileSummary.Operations) + fileSummary.OmittedOperations
		recordUniqueTypes(allTypes)
		filesByFormat["graphql"] = append(filesByFormat["graphql"], fileSummary)
	}

	formatOrder := []struct {
		key   string
		title string
	}{
		{key: "protobuf", title: "Protocol Buffers (.proto)"},
		{key: "openapi", title: "OpenAPI / Swagger"},
		{key: "graphql", title: "GraphQL (.graphql / .gql)"},
	}
	for _, spec := range formatOrder {
		files := filesByFormat[spec.key]
		if len(files) == 0 {
			continue
		}
		// 展示时按路径字典序稳定输出。
		sort.Slice(files, func(i, j int) bool {
			return files[i].Path < files[j].Path
		})
		summary.Formats = append(summary.Formats, spec.key)
		summary.Groups = append(summary.Groups, idlFormatGroup{
			Format: spec.key,
			Title:  spec.title,
			Files:  files,
		})
	}
	return summary
}

func summarizeProtobufFileDedup(relPath string, nodes []codegraph.Node, lookup *protoRPCLookup) (file idlContractFile, allTypes []string, hadOriginalOps bool, droppedAllOps bool) {
	out := idlContractFile{
		Path:   relPath,
		Format: "protobuf",
	}
	// 先提取 package 声明，确保后续所有 method 节点均携带完整 package 参与去重。
	for _, n := range nodes {
		if n.Kind == "namespace" {
			if pkg := strings.TrimSpace(n.Name); pkg != "" {
				out.Package = pkg
				break
			}
		}
	}
	serviceByName := make(map[string]*idlServiceSummary)
	serviceOrder := make([]string, 0)
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)
	keptOps := 0

	for _, n := range nodes {
		switch n.Kind {
		case "namespace":
			if out.Package == "" {
				out.Package = strings.TrimSpace(n.Name)
			}
		case "interface":
			name := strings.TrimSpace(n.Name)
			if name == "" {
				continue
			}
			if _, exists := serviceByName[name]; !exists {
				serviceByName[name] = &idlServiceSummary{Name: name, Line: n.Line}
				serviceOrder = append(serviceOrder, name)
			}
		case "method":
			svcName := strings.TrimSpace(n.Parent)
			rpcName := strings.TrimSpace(n.Name)
			if svcName == "" || rpcName == "" {
				continue
			}
			hadOriginalOps = true
			if lookup != nil && !lookup.record(out.Package, relPath, svcName, rpcName) {
				continue
			}
			keptOps++
			svc, exists := serviceByName[svcName]
			if !exists {
				svc = &idlServiceSummary{Name: svcName, Line: n.Line}
				serviceByName[svcName] = svc
				serviceOrder = append(serviceOrder, svcName)
			}
			if len(svc.RPCs) >= maxIDLOperationsPerFile {
				svc.OmittedOperations++
				continue
			}
			sig := strings.TrimSpace(n.Signature)
			if sig == "" {
				sig = "rpc " + rpcName
			}
			svc.RPCs = append(svc.RPCs, idlOperationSummary{
				Name:      rpcName,
				Signature: sig,
				Line:      n.Line,
			})
		case "struct", "enum":
			if n.Parent != "" && n.ParentKind != "" && n.ParentKind != "file" {
				continue
			}
			name := strings.TrimSpace(n.Name)
			if name != "" && !seenTypes[name] {
				seenTypes[name] = true
				topTypes = append(topTypes, name)
			}
		}
	}

	for _, name := range serviceOrder {
		svc := serviceByName[name]
		// 若该 service 原先声明了 RPC 但全部与其他 .proto 重复，则不再空挂该 service。
		if hadOriginalOps && len(svc.RPCs) == 0 && svc.OmittedOperations == 0 {
			continue
		}
		out.Services = append(out.Services, *svc)
	}
	out.TotalTopTypeCount = len(topTypes)
	if len(topTypes) > maxIDLTopTypesPerFile {
		out.TopTypes = topTypes[:maxIDLTopTypesPerFile]
		out.OmittedTopTypes = len(topTypes) - maxIDLTopTypesPerFile
	} else {
		out.TopTypes = topTypes
	}
	return out, topTypes, hadOriginalOps, hadOriginalOps && keptOps == 0
}

func summarizeOpenAPIFileDedup(relPath string, nodes []codegraph.Node, seenHTTPRoutes map[string]bool, protoLookup *protoRPCLookup) (file idlContractFile, allTypes []string, hadOriginalOps bool, droppedAllOps bool) {
	out := idlContractFile{
		Path:   relPath,
		Format: "openapi",
	}
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)
	keptOps := 0

	for _, n := range nodes {
		switch n.Kind {
		case "route":
			hadOriginalOps = true
			routeKey, opID := extractOpenAPIRouteKeyAndOpID(n)
			if routeKey != "" && seenHTTPRoutes[routeKey] {
				continue
			}
			if opID != "" && protoLookup != nil && protoLookup.matchesDerivedOperation(relPath, opID) {
				if routeKey != "" {
					seenHTTPRoutes[routeKey] = true
				}
				continue
			}
			if routeKey != "" {
				seenHTTPRoutes[routeKey] = true
			}
			keptOps++
			if len(out.Operations) >= maxIDLOperationsPerFile {
				out.OmittedOperations++
				continue
			}
			sig := strings.TrimSpace(n.Signature)
			if sig == "" {
				sig = strings.TrimSpace(n.Name)
			}
			out.Operations = append(out.Operations, idlOperationSummary{
				Name:      strings.TrimSpace(n.Name),
				Signature: sig,
				Line:      n.Line,
			})
		case "struct", "enum", "interface", "type":
			name := strings.TrimSpace(n.Name)
			if name != "" && !seenTypes[name] {
				seenTypes[name] = true
				topTypes = append(topTypes, name)
			}
		}
	}

	out.TotalTopTypeCount = len(topTypes)
	if len(topTypes) > maxIDLTopTypesPerFile {
		out.TopTypes = topTypes[:maxIDLTopTypesPerFile]
		out.OmittedTopTypes = len(topTypes) - maxIDLTopTypesPerFile
	} else {
		out.TopTypes = topTypes
	}
	return out, topTypes, hadOriginalOps, hadOriginalOps && keptOps == 0
}

func summarizeGraphQLFileDedup(relPath string, nodes []codegraph.Node, seenOps map[string]bool) (file idlContractFile, allTypes []string, hadOriginalOps bool, droppedAllOps bool) {
	out := idlContractFile{
		Path:   relPath,
		Format: "graphql",
	}
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)
	keptOps := 0

	for _, n := range nodes {
		name := strings.TrimSpace(n.Name)
		if name == "" {
			continue
		}
		isRootOrInterface := n.Kind == "interface" ||
			strings.EqualFold(name, "Query") ||
			strings.EqualFold(name, "Mutation") ||
			strings.EqualFold(name, "Subscription")
		if isRootOrInterface {
			hadOriginalOps = true
			opKey := strings.ToLower(n.Kind) + ":" + strings.ToLower(name)
			if seenOps[opKey] {
				continue
			}
			seenOps[opKey] = true
			keptOps++
			if len(out.Operations) >= maxIDLOperationsPerFile {
				out.OmittedOperations++
				continue
			}
			sig := strings.TrimSpace(n.Signature)
			if sig == "" {
				sig = name
			}
			out.Operations = append(out.Operations, idlOperationSummary{
				Name:      name,
				Signature: sig,
				Line:      n.Line,
			})
			continue
		}
		if !seenTypes[name] {
			seenTypes[name] = true
			topTypes = append(topTypes, name)
		}
	}

	out.TotalTopTypeCount = len(topTypes)
	if len(topTypes) > maxIDLTopTypesPerFile {
		out.TopTypes = topTypes[:maxIDLTopTypesPerFile]
		out.OmittedTopTypes = len(topTypes) - maxIDLTopTypesPerFile
	} else {
		out.TopTypes = topTypes
	}
	return out, topTypes, hadOriginalOps, hadOriginalOps && keptOps == 0
}

func allTypesAlreadySeen(types []string, seen map[string]bool) bool {
	for _, t := range types {
		key := strings.ToLower(strings.TrimSpace(t))
		if key != "" && !seen[key] {
			return false
		}
	}
	return true
}

// sortOpenAPIPathsCanonicalFirst 将 OpenAPI 文件按规范源优先顺序排列：
// 手写 YAML / 单服务定义排在聚合/合包 swagger（如 all.swagger.json、openapi.json 或覆盖 >=2 个单服务路由集合的超集文件）之前。
func sortOpenAPIPathsCanonicalFirst(paths []string, nodesByFile map[string][]codegraph.Node) {
	if len(paths) <= 1 {
		return
	}
	routeSets := make(map[string]map[string]bool, len(paths))
	for _, p := range paths {
		set := make(map[string]bool)
		for _, n := range nodesByFile[p] {
			if n.Kind == "route" {
				if rk, _ := extractOpenAPIRouteKeyAndOpID(n); rk != "" {
					set[rk] = true
				}
			}
		}
		routeSets[p] = set
	}

	isAggregate := make(map[string]bool, len(paths))
	for _, p := range paths {
		if idlAggregateFileStems[idlFileBaseStem(p)] {
			isAggregate[p] = true
			continue
		}
		mySet := routeSets[p]
		if len(mySet) < 2 {
			continue
		}
		coveredOthers := 0
		for _, other := range paths {
			if other == p {
				continue
			}
			otherSet := routeSets[other]
			if len(otherSet) == 0 || len(otherSet) >= len(mySet) {
				continue
			}
			if isRouteSetSuperset(mySet, otherSet) {
				coveredOthers++
			}
		}
		if coveredOthers >= 2 {
			isAggregate[p] = true
		}
	}

	rank := func(p string) int {
		if isAggregate[p] {
			return 3
		}
		lower := strings.ToLower(p)
		if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
			return 0
		}
		if isDerivedSwaggerPath(p) {
			return 2
		}
		return 1
	}

	sort.Slice(paths, func(i, j int) bool {
		ri, rj := rank(paths[i]), rank(paths[j])
		if ri != rj {
			return ri < rj
		}
		return paths[i] < paths[j]
	})
}

func isRouteSetSuperset(sup, sub map[string]bool) bool {
	for k := range sub {
		if !sup[k] {
			return false
		}
	}
	return true
}

func extractOpenAPIRouteKeyAndOpID(n codegraph.Node) (routeKey, opID string) {
	sig := strings.TrimSpace(n.Signature)
	name := strings.TrimSpace(n.Name)

	// 典型 Signature 形如: "GET /v1/orders (listOrders)" 或 "POST /v1/orders"
	if sig != "" {
		fields := strings.Fields(sig)
		if len(fields) >= 2 && isHTTPMethodToken(fields[0]) {
			method := strings.ToUpper(fields[0])
			routePath := normalizeHTTPContractPath(fields[1])
			routeKey = method + " " + routePath
			if len(fields) >= 3 && strings.HasPrefix(fields[2], "(") && strings.HasSuffix(fields[2], ")") {
				opID = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(fields[2], "("), ")"))
			}
		}
	}
	if routeKey == "" && name != "" {
		if colon := strings.IndexByte(name, ':'); colon > 0 && isHTTPMethodToken(name[:colon]) {
			routeKey = strings.ToUpper(name[:colon]) + " " + normalizeHTTPContractPath(name[colon+1:])
		}
	}
	if opID == "" && name != "" && !strings.Contains(name, ":") && !strings.Contains(name, "/") {
		opID = name
	}
	return routeKey, opID
}

func isHTTPMethodToken(tok string) bool {
	switch strings.ToUpper(strings.TrimSpace(tok)) {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE":
		return true
	default:
		return false
	}
}

func normalizeHTTPContractPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p != "/" {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func isExcludedThirdPartyIDLPath(relPath string) bool {
	for _, seg := range strings.Split(relPath, "/") {
		if idlExcludedDirSegments[strings.ToLower(strings.TrimSpace(seg))] {
			return true
		}
	}
	return false
}

func isReferenceDocIDLPath(relPath, format string) bool {
	if format != "openapi" {
		return false
	}
	dir := filepath.ToSlash(filepath.Dir(relPath))
	if dir == "." || dir == "" {
		return false
	}
	for _, seg := range strings.Split(dir, "/") {
		if idlReferenceDocDirSegments[strings.ToLower(strings.TrimSpace(seg))] {
			return true
		}
	}
	return false
}

func isDerivedSwaggerPath(relPath string) bool {
	lower := strings.ToLower(relPath)
	return strings.HasSuffix(lower, ".swagger.json") ||
		strings.HasSuffix(lower, ".swagger.yaml") ||
		strings.HasSuffix(lower, ".swagger.yml") ||
		strings.HasSuffix(lower, ".openapi.json") ||
		strings.HasSuffix(lower, ".pb.swagger.json")
}

func idlFileBaseStem(relPath string) string {
	base := strings.ToLower(filepath.Base(relPath))
	for _, suffix := range []string{
		".pb.swagger.json",
		".swagger.json",
		".swagger.yaml",
		".swagger.yml",
		".openapi.json",
		".openapi.yaml",
		".openapi.yml",
		".proto",
		".graphql",
		".gql",
		".yaml",
		".yml",
		".json",
	} {
		if strings.HasSuffix(base, suffix) {
			return strings.TrimSuffix(base, suffix)
		}
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func detectIDLNodeFormat(node codegraph.Node, fileLang string) string {
	if lang := normalizeIDLFormat(fileLang); lang != "" {
		return lang
	}
	if strings.HasPrefix(node.ID, "idl:protobuf:") {
		return "protobuf"
	}
	if strings.HasPrefix(node.ID, "idl:openapi:") {
		return "openapi"
	}
	if strings.HasPrefix(node.ID, "idl:graphql:") {
		return "graphql"
	}
	switch strings.ToLower(filepath.Ext(node.Path)) {
	case ".proto":
		return "protobuf"
	case ".graphql", ".gql":
		return "graphql"
	default:
		return ""
	}
}

func normalizeIDLFormat(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "protobuf", "proto":
		return "protobuf"
	case "openapi", "swagger":
		return "openapi"
	case "graphql", "gql":
		return "graphql"
	default:
		return ""
	}
}

func normalizeIDLRelPath(raw string) string {
	cleaned := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "./")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}
