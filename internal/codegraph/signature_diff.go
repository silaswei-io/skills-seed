package codegraph

import (
	"sort"
	"strings"
)

// FileSignatureDiff 描述单个文件在两次 CodeGraph 索引之间的导出符号签名与结构变更。
type FileSignatureDiff struct {
	Path                string
	FileAdded           bool
	FileDeleted         bool
	AddedSymbols        []string
	RemovedSymbols      []string
	ModifiedSymbols     []string
	ExportedDelta       int
	HasRouteChange      bool
	StructurallyChanged bool
}

// SignatureDiff 保存新旧 CodeGraph 索引的签名级结构 diff 结果。
type SignatureDiff struct {
	HasBaseline bool
	Files       map[string]FileSignatureDiff
}

// HasStructuralChange 判断文件是否发生了结构性变更（新增/删除/导出符号或路由签名变化）。
// 若没有旧基线（首次扫描），所有文件均视为发生了结构性变更。
func (d *SignatureDiff) HasStructuralChange(path string) bool {
	if d == nil || !d.HasBaseline {
		return true
	}
	diff, ok := d.Files[path]
	if !ok {
		return false
	}
	return diff.StructurallyChanged
}

// ExportedDelta 返回指定文件发生变化的导出符号/路由数量。
func (d *SignatureDiff) ExportedDelta(path string) int {
	if d == nil || !d.HasBaseline {
		return 1
	}
	diff, ok := d.Files[path]
	if !ok {
		return 0
	}
	return diff.ExportedDelta
}

// FileDiff 返回指定文件的签名 diff 详情。
func (d *SignatureDiff) FileDiff(path string) (FileSignatureDiff, bool) {
	if d == nil {
		return FileSignatureDiff{}, false
	}
	diff, ok := d.Files[path]
	return diff, ok
}

type structuralSymbolItem struct {
	Signature      string
	DeclOnly       bool
	HasExplicitSig bool
}

type structuralSymbolSignature struct {
	Key            string
	Kind           string
	Parent         string
	RawName        string
	Name           string
	Signature      string
	DeclOnly       bool
	HasExplicitSig bool
	Items          []structuralSymbolItem
}

// DiffExportedSignatures 对比新旧 CodeGraph 索引的导出符号签名与路由结构。
// 仅忽略行号与纯函数体改动，聚焦导出符号、类型/接口契约和路由声明的结构性差异。
func DiffExportedSignatures(previous, current *Index) *SignatureDiff {
	if previous == nil {
		return &SignatureDiff{HasBaseline: false, Files: map[string]FileSignatureDiff{}}
	}
	diff := &SignatureDiff{
		HasBaseline: true,
		Files:       make(map[string]FileSignatureDiff),
	}
	prevFiles := indexFileSet(previous)
	currFiles := indexFileSet(current)
	prevSigs := indexStructuralSignatures(previous)
	currSigs := indexStructuralSignatures(current)

	allPaths := make(map[string]struct{}, len(prevFiles)+len(currFiles))
	for path := range prevFiles {
		allPaths[path] = struct{}{}
	}
	for path := range currFiles {
		allPaths[path] = struct{}{}
	}

	for path := range allPaths {
		_, inPrev := prevFiles[path]
		_, inCurr := currFiles[path]
		prevMap := prevSigs[path]
		currMap := currSigs[path]

		entry := FileSignatureDiff{
			Path:        path,
			FileAdded:   !inPrev && inCurr,
			FileDeleted: inPrev && !inCurr,
		}

		handledPrev := make(map[string]bool)
		handledCurr := make(map[string]bool)

		// 兼容旧版 v1 基线中未记录 Parent（parentName=""）的导出方法，支持单 receiver 与同名多 receiver 无损对齐。
		for prevKey, prevSym := range prevMap {
			if prevSym.Kind != "method" || prevSym.Parent != "" {
				continue
			}
			if _, exactInCurr := currMap[prevKey]; exactInCurr {
				continue
			}
			var candidates []structuralSymbolSignature
			for currKey, currSym := range currMap {
				if currSym.Kind != "method" || currSym.Parent == "" || currSym.RawName != prevSym.RawName {
					continue
				}
				if _, explicitInPrev := prevMap[currKey]; explicitInPrev {
					continue
				}
				candidates = append(candidates, currSym)
			}
			if len(candidates) == 0 {
				continue
			}
			sort.Slice(candidates, func(i, j int) bool {
				return candidates[i].Key < candidates[j].Key
			})
			handledPrev[prevKey] = true
			for _, cand := range candidates {
				handledCurr[cand.Key] = true
			}
			reconcileLegacyParentlessMethods(&entry, prevSym, candidates)
		}

		for key, currSym := range currMap {
			if handledCurr[key] {
				continue
			}
			prevSym, existed := prevMap[key]
			if !existed {
				entry.AddedSymbols = append(entry.AddedSymbols, currSym.Name)
				if currSym.Kind == "route" {
					entry.HasRouteChange = true
				}
				continue
			}
			if !structuralSignaturesMatch(prevSym, currSym) {
				entry.ModifiedSymbols = append(entry.ModifiedSymbols, currSym.Name)
				if currSym.Kind == "route" {
					entry.HasRouteChange = true
				}
			}
		}
		for key, prevSym := range prevMap {
			if handledPrev[key] {
				continue
			}
			if _, exists := currMap[key]; !exists {
				entry.RemovedSymbols = append(entry.RemovedSymbols, prevSym.Name)
				if prevSym.Kind == "route" {
					entry.HasRouteChange = true
				}
			}
		}
		sort.Strings(entry.AddedSymbols)
		sort.Strings(entry.RemovedSymbols)
		sort.Strings(entry.ModifiedSymbols)
		entry.ExportedDelta = len(entry.AddedSymbols) + len(entry.RemovedSymbols) + len(entry.ModifiedSymbols)
		entry.StructurallyChanged = entry.FileAdded || entry.FileDeleted || entry.ExportedDelta > 0 || entry.HasRouteChange
		diff.Files[path] = entry
	}
	return diff
}

func structuralSignaturesMatch(prevSym, currSym structuralSymbolSignature) bool {
	if prevSym.DeclOnly != currSym.DeclOnly {
		return false
	}
	if prevSym.Signature == currSym.Signature {
		return true
	}
	// 兼容旧版 v1 基线中无 Signature 且尚未落盘 DeclarationHash 的结构性类型节点（避免仅注释/函数体微调时误判类型变更）。
	if !prevSym.HasExplicitSig && isStructuralDeclarationHashKind(currSym.Kind) && strings.HasPrefix(currSym.Signature, "decl:") {
		return true
	}
	return false
}

func reconcileLegacyParentlessMethods(entry *FileSignatureDiff, prevSym structuralSymbolSignature, candidates []structuralSymbolSignature) {
	type currMethodItem struct {
		displayName string
		sig         string
		declOnly    bool
		consumed    bool
	}
	var currItems []currMethodItem
	for _, cand := range candidates {
		for _, item := range cand.Items {
			currItems = append(currItems, currMethodItem{
				displayName: cand.Name,
				sig:         item.Signature,
				declOnly:    item.DeclOnly,
			})
		}
	}
	prevConsumed := make([]bool, len(prevSym.Items))

	// 1. 先消费签名与声明属性完全一致的方法（覆盖单 receiver 或多同名 receiver 零变更场景）。
	for ci := range currItems {
		for pi, pItem := range prevSym.Items {
			if prevConsumed[pi] {
				continue
			}
			if pItem.Signature == currItems[ci].sig && pItem.DeclOnly == currItems[ci].declOnly {
				prevConsumed[pi] = true
				currItems[ci].consumed = true
				break
			}
		}
	}

	// 2. 剩余未匹配项按位置配对为签名修改，超出部分分别记为新增或移除。
	var remPrev []int
	for pi := range prevSym.Items {
		if !prevConsumed[pi] {
			remPrev = append(remPrev, pi)
		}
	}
	var remCurr []currMethodItem
	for _, item := range currItems {
		if !item.consumed {
			remCurr = append(remCurr, item)
		}
	}

	paired := len(remPrev)
	if len(remCurr) < paired {
		paired = len(remCurr)
	}
	for i := 0; i < paired; i++ {
		entry.ModifiedSymbols = append(entry.ModifiedSymbols, remCurr[i].displayName)
	}
	for i := paired; i < len(remCurr); i++ {
		entry.AddedSymbols = append(entry.AddedSymbols, remCurr[i].displayName)
	}
	for i := paired; i < len(remPrev); i++ {
		entry.RemovedSymbols = append(entry.RemovedSymbols, prevSym.Name)
	}
}

func indexFileSet(index *Index) map[string]struct{} {
	files := make(map[string]struct{})
	if index == nil {
		return files
	}
	for _, file := range index.Files {
		if file.Path != "" {
			files[file.Path] = struct{}{}
		}
	}
	for _, node := range index.Nodes {
		if node.Path != "" {
			files[node.Path] = struct{}{}
		}
	}
	return files
}

func indexStructuralSignatures(index *Index) map[string]map[string]structuralSymbolSignature {
	byFile := make(map[string]map[string]structuralSymbolSignature)
	if index == nil {
		return byFile
	}
	for _, node := range index.Nodes {
		if node.Path == "" {
			continue
		}
		if !node.Exported && node.Kind != "route" {
			continue
		}
		parent := canonicalParentName(node)
		key := node.Kind + "\x00" + parent + "\x00" + node.Name
		displayName := node.Name
		if parent != "" {
			displayName = parent + "." + node.Name
		}
		sig := canonicalSignature(node.Signature)
		declHash := strings.TrimSpace(node.DeclarationHash)
		hasExplicitSig := sig != ""
		if sig == "" {
			if declHash != "" {
				sig = "decl:" + declHash
				hasExplicitSig = true
			} else {
				sig = displayName
			}
		} else if declHash != "" {
			// IDL 契约等同时携带可读声明签名与结构块哈希的节点，将二者组合以便感知字段级结构变更。
			sig = sig + "|decl:" + declHash
		}
		item := structuralSymbolItem{
			Signature:      sig,
			DeclOnly:       node.DeclarationOnly,
			HasExplicitSig: hasExplicitSig,
		}
		if byFile[node.Path] == nil {
			byFile[node.Path] = make(map[string]structuralSymbolSignature)
		}
		// 同文件同父级同名重载/多签名符号拼接保留，避免覆盖。
		if existing, exists := byFile[node.Path][key]; exists {
			parts := strings.Split(existing.Signature, "\n")
			parts = append(parts, sig)
			sort.Strings(parts)
			existing.Signature = strings.Join(parts, "\n")
			existing.DeclOnly = existing.DeclOnly && node.DeclarationOnly
			existing.HasExplicitSig = existing.HasExplicitSig && hasExplicitSig
			existing.Items = append(existing.Items, item)
			byFile[node.Path][key] = existing
			continue
		}
		byFile[node.Path][key] = structuralSymbolSignature{
			Key:            key,
			Kind:           node.Kind,
			Parent:         parent,
			RawName:        node.Name,
			Name:           displayName,
			Signature:      sig,
			DeclOnly:       node.DeclarationOnly,
			HasExplicitSig: hasExplicitSig,
			Items:          []structuralSymbolItem{item},
		}
	}
	return byFile
}

func canonicalParentName(node Node) string {
	if node.ParentKind == "file" {
		return ""
	}
	parent := strings.TrimSpace(node.Parent)
	if parent != "" && strings.HasSuffix(node.Path, ".go") && node.Kind == "method" {
		return goBaseTypeName(parent)
	}
	return parent
}

func canonicalSignature(signature string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(signature)), " ")
}
