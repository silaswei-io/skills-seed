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
	TotalFiles     int
	ServiceCount   int
	OperationCount int
	TypeCount      int
	Formats        []string
	Groups         []idlFormatGroup
}

type idlFormatGroup struct {
	Format string
	Title  string
	Files  []idlContractFile
}

type idlContractFile struct {
	Path               string
	Format             string
	Package            string
	Services           []idlServiceSummary
	Operations         []idlOperationSummary
	OmittedOperations  int
	TopTypes           []string
	OmittedTopTypes    int
	TotalTopTypeCount  int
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
	return s.TotalFiles == 0
}

// buildIDLContractSummary 零 LLM 确定性从本地 CodeGraph 索引提取 protobuf/openapi/graphql 契约摘要。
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
		if norm == "" {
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

	filesByFormat := make(map[string][]idlContractFile, 3)
	summary := idlContractSummary{}

	paths := make([]string, 0, len(nodesByFile))
	for p := range nodesByFile {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, relPath := range paths {
		format := formatByFile[relPath]
		nodes := nodesByFile[relPath]
		sort.SliceStable(nodes, func(i, j int) bool {
			if nodes[i].Line != nodes[j].Line {
				return nodes[i].Line < nodes[j].Line
			}
			if nodes[i].Kind != nodes[j].Kind {
				return nodes[i].Kind < nodes[j].Kind
			}
			return nodes[i].Name < nodes[j].Name
		})

		var fileSummary idlContractFile
		switch format {
		case "protobuf":
			fileSummary = summarizeProtobufFile(relPath, nodes)
		case "openapi":
			fileSummary = summarizeOpenAPIFile(relPath, nodes)
		case "graphql":
			fileSummary = summarizeGraphQLFile(relPath, nodes)
		default:
			continue
		}

		summary.TotalFiles++
		summary.ServiceCount += len(fileSummary.Services)
		for _, svc := range fileSummary.Services {
			summary.OperationCount += len(svc.RPCs) + svc.OmittedOperations
		}
		summary.OperationCount += len(fileSummary.Operations) + fileSummary.OmittedOperations
		summary.TypeCount += fileSummary.TotalTopTypeCount
		filesByFormat[format] = append(filesByFormat[format], fileSummary)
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
		summary.Formats = append(summary.Formats, spec.key)
		summary.Groups = append(summary.Groups, idlFormatGroup{
			Format: spec.key,
			Title:  spec.title,
			Files:  files,
		})
	}
	return summary
}

func summarizeProtobufFile(relPath string, nodes []codegraph.Node) idlContractFile {
	out := idlContractFile{
		Path:   relPath,
		Format: "protobuf",
	}
	serviceByName := make(map[string]*idlServiceSummary)
	serviceOrder := make([]string, 0)
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)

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
			if svcName == "" {
				continue
			}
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
				sig = "rpc " + strings.TrimSpace(n.Name)
			}
			svc.RPCs = append(svc.RPCs, idlOperationSummary{
				Name:      strings.TrimSpace(n.Name),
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
		out.Services = append(out.Services, *serviceByName[name])
	}
	out.TotalTopTypeCount = len(topTypes)
	if len(topTypes) > maxIDLTopTypesPerFile {
		out.TopTypes = topTypes[:maxIDLTopTypesPerFile]
		out.OmittedTopTypes = len(topTypes) - maxIDLTopTypesPerFile
	} else {
		out.TopTypes = topTypes
	}
	return out
}

func summarizeOpenAPIFile(relPath string, nodes []codegraph.Node) idlContractFile {
	out := idlContractFile{
		Path:   relPath,
		Format: "openapi",
	}
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)

	for _, n := range nodes {
		switch n.Kind {
		case "route":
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
	return out
}

func summarizeGraphQLFile(relPath string, nodes []codegraph.Node) idlContractFile {
	out := idlContractFile{
		Path:   relPath,
		Format: "graphql",
	}
	topTypes := make([]string, 0)
	seenTypes := make(map[string]bool)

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
	return out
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
