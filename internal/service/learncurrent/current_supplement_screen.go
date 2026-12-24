package learncurrent

import (
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

// screenCandidatesLocally 使用纯本地确定性规则筛选候选文件（零 Agent 调用）：
//  1. 始终保留受保护项（已有知识的变更候选、路由入口）；
//  2. 排除通用生成产物、测试/mock/fixture 文件与无跨文件行为的纯样板访问器；
//  3. 仅在 semantic.mode=signature 且存在基线时，结合导出符号变更阈值过滤无实质结构变化的候选；
//     semantic.mode=full 模式下绝不静默降级为 signature 门控。
func screenCandidatesLocally(index *codegraph.Index, gaps []semanticGap, diff *codegraph.SignatureDiff, mode config.SemanticMode, cfg config.SemanticConfig) map[string]string {
	skip := make(map[string]string)
	if len(gaps) == 0 {
		return skip
	}

	nodes := make(map[string]codegraph.Node)
	if index != nil {
		for _, node := range index.Nodes {
			nodes[node.ID] = node
		}
	}
	crossFileTouch := make(map[string]bool)
	if index != nil {
		for _, call := range index.Calls {
			src, srcOK := nodes[call.Source]
			dst, dstOK := nodes[call.Target]
			if srcOK && dstOK && src.Path != dst.Path {
				crossFileTouch[src.ID] = true
				crossFileTouch[dst.ID] = true
			}
		}
	}

	minDelta := cfg.EffectiveMinExportedDelta()
	applySignatureGate := mode == config.SemanticModeSignature && diff != nil && diff.HasBaseline
	for _, gap := range gaps {
		if gap.Existing {
			continue
		}
		if reason := deterministicExcludedCandidateReason(gap.Path); reason != "" {
			skip[gap.Path] = reason
			continue
		}

		hasRoute := false
		hasCrossFileBehavior := false
		hasNonBoilerplateSymbol := false
		symbolCount := 0
		for _, id := range gap.Symbols {
			node, ok := nodes[id]
			if !ok {
				continue
			}
			symbolCount++
			if node.Kind == "route" {
				hasRoute = true
			}
			if crossFileTouch[id] {
				hasCrossFileBehavior = true
			}
			if !isTrivialAccessorSymbol(node.Name) {
				hasNonBoilerplateSymbol = true
			}
		}
		if hasRoute {
			continue
		}

		if applySignatureGate {
			if !diff.HasStructuralChange(gap.Path) {
				skip[gap.Path] = "no exported signature or route change"
				continue
			}
			if fileDiff, ok := diff.FileDiff(gap.Path); ok && !fileDiff.FileAdded && !fileDiff.HasRouteChange && fileDiff.ExportedDelta < minDelta {
				skip[gap.Path] = "exported symbol delta below threshold"
				continue
			}
		}

		if symbolCount > 0 && !hasCrossFileBehavior && !hasNonBoilerplateSymbol {
			skip[gap.Path] = "trivial accessor symbols without cross-file behavior"
			continue
		}
	}
	return skip
}

// deterministicExcludedCandidateReason 对通用生成代码、测试夹具和 mock/stub 文件执行确定性排除。
func deterministicExcludedCandidateReason(path string) string {
	slash := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./"))
	if slash == "" {
		return "empty path"
	}
	base := filepath.Base(slash)

	for _, segment := range strings.Split(slash, "/") {
		switch segment {
		case "testdata", "fixtures", "fixture", "__tests__", "__mocks__", "mocks", "stubs":
			return "test or mock fixture directory"
		}
	}

	for _, suffix := range []string{
		"_gen.go", ".pb.go", ".pb.gw.go", "_string.go", "wire_gen.go",
		"_generated.go", ".generated.go", ".generated.ts", ".generated.js",
		"_generated.ts", "_generated.js", ".gen.go", ".gen.ts", ".gen.js", ".d.ts",
	} {
		if strings.HasSuffix(base, suffix) {
			return "generated source artifact"
		}
	}
	if strings.HasPrefix(base, "zz_generated.") {
		return "generated source artifact"
	}

	for _, suffix := range []string{
		"_test.go", ".test.ts", ".test.tsx", ".test.js", ".test.jsx",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		"_mock.go", ".mock.ts", ".mock.js",
	} {
		if strings.HasSuffix(base, suffix) {
			return "test or mock source file"
		}
	}
	if strings.HasPrefix(base, "mock_") && strings.HasSuffix(base, ".go") {
		return "mock source file"
	}
	return ""
}

func isTrivialAccessorSymbol(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	switch trimmed {
	case "String", "GoString", "Error", "TableName", "Reset", "ProtoMessage", "Descriptor":
		return true
	}
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"get", "set", "is", "has"} {
		if len(trimmed) > len(prefix) && strings.HasPrefix(lower, prefix) {
			next := trimmed[len(prefix)]
			if next >= 'A' && next <= 'Z' || next == '_' {
				return true
			}
		}
	}
	return false
}
