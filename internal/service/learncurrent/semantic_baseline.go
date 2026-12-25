package learncurrent

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
)

// semanticBaselineVersion 为按文件紧凑聚合存储的版本号；读取时同时兼容旧版 version=1 平铺格式。
const semanticBaselineVersion = 2

// semanticBaseline 持久记录最近一次完成语义学习时的 CodeGraph 导出签名与文件指纹。
// 独立于静态 navigation.json 与 FileTracker，确保默认 off 模式 sync 不会覆盖后续 --semantic 的签名变更基线。
type semanticBaseline struct {
	Version    int               `json:"version"`
	Files      []codegraph.File  `json:"files,omitempty"`
	Nodes      []codegraph.Node  `json:"nodes,omitempty"`
	FileHashes map[string]string `json:"file_hashes,omitempty"`
}

// compactBaselineSymbol 仅持久化签名 diff 所需的符号契约字段，剔除行号、节点 ID 与重复文件路径。
type compactBaselineSymbol struct {
	Name            string `json:"n"`
	Kind            string `json:"k"`
	Parent          string `json:"p,omitempty"`
	ParentKind      string `json:"pk,omitempty"`
	Signature       string `json:"s,omitempty"`
	DeclarationHash string `json:"dh,omitempty"`
	Exported        bool   `json:"e,omitempty"`
	DeclarationOnly bool   `json:"d,omitempty"`
}

// compactBaselineFile 按文件路径聚合单个源码文件的语言、指纹与导出符号契约。
type compactBaselineFile struct {
	Language    string                  `json:"l,omitempty"`
	ContentHash string                  `json:"ch,omitempty"`
	FileHash    string                  `json:"fh,omitempty"`
	Symbols     []compactBaselineSymbol `json:"sym,omitempty"`
}

type semanticBaselineDisk struct {
	Version    int                            `json:"version"`
	Entries    map[string]compactBaselineFile `json:"entries,omitempty"`
	Files      []codegraph.File               `json:"files,omitempty"`
	Nodes      []codegraph.Node               `json:"nodes,omitempty"`
	FileHashes map[string]string              `json:"file_hashes,omitempty"`
}

func (b *semanticBaseline) toIndex() *codegraph.Index {
	return b.toIndexForDiff("", nil)
}

func (b *semanticBaseline) toIndexForDiff(root string, unchangedPaths map[string]bool) *codegraph.Index {
	if b == nil {
		return nil
	}
	index := &codegraph.Index{
		Files: append([]codegraph.File(nil), b.Files...),
		Nodes: append([]codegraph.Node(nil), b.Nodes...),
	}
	codegraph.NormalizeIndex(index)
	// 对旧版 v1 基线中字节未变的磁盘文件，回填结构性类型声明哈希以实现平滑零误判升级。
	if b.Version < semanticBaselineVersion && strings.TrimSpace(root) != "" && len(unchangedPaths) > 0 {
		codegraph.PopulateStructuralSignaturesForPaths(root, index, unchangedPaths)
	}
	return index
}

// unchangedFileSet 返回相对于持久化语义基线字节完全未变（且非 force/restart、非删除、非挂起重试）的文件集合。
func (b *semanticBaseline) unchangedFileSet(
	root string,
	currentHashes map[string]string,
	deletedSet map[string]bool,
	pendingFiles map[string]bool,
	force bool,
) map[string]bool {
	out := make(map[string]bool)
	if b == nil || force || len(b.FileHashes) == 0 {
		return out
	}
	for rawPath, prevHash := range b.FileHashes {
		path := normalizeModuleRelPath(rawPath)
		if path == "" || prevHash == "" || deletedSet[path] || pendingFiles[path] {
			continue
		}
		currHash := currentHashes[path]
		if currHash != "" && len(currHash) == len(prevHash) {
			if currHash == prevHash {
				out[path] = true
			}
			continue
		}
		if matchesDiskHash(root, path, prevHash) {
			out[path] = true
		}
	}
	return out
}

func matchesDiskHash(root, relPath, expected string) bool {
	if strings.TrimSpace(root) == "" || relPath == "" || expected == "" {
		return false
	}
	fullPath := filepath.Join(root, filepath.FromSlash(relPath))
	switch len(expected) {
	case 32:
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return false
		}
		sum := md5.Sum(data)
		return strings.EqualFold(hex.EncodeToString(sum[:]), expected)
	case 64:
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return false
		}
		sum := sha256.Sum256(data)
		return strings.EqualFold(hex.EncodeToString(sum[:]), expected)
	default:
		return false
	}
}

func suppressUnchangedSignatureDiffs(sigDiff *codegraph.SignatureDiff, unchangedPaths map[string]bool) {
	if sigDiff == nil || !sigDiff.HasBaseline || len(unchangedPaths) == 0 {
		return
	}
	for path := range unchangedPaths {
		if entry, exists := sigDiff.Files[path]; exists && entry.StructurallyChanged {
			sigDiff.Files[path] = codegraph.FileSignatureDiff{Path: path}
		}
	}
}

func loadSemanticBaseline(seedPath string) (*semanticBaseline, error) {
	if seedPath == "" {
		return nil, nil
	}
	path := layout.New(seedPath).SemanticBaseline()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return decodeSemanticBaseline(data)
}

func decodeSemanticBaseline(data []byte) (*semanticBaseline, error) {
	var disk semanticBaselineDisk
	if err := json.Unmarshal(data, &disk); err != nil {
		return nil, err
	}
	if len(disk.Entries) > 0 || (disk.Version >= 2 && len(disk.Files) == 0 && len(disk.Nodes) == 0 && len(disk.FileHashes) == 0) {
		out := &semanticBaseline{
			Version:    disk.Version,
			FileHashes: make(map[string]string, len(disk.Entries)),
		}
		paths := make([]string, 0, len(disk.Entries))
		for p := range disk.Entries {
			if p != "" {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		for _, p := range paths {
			entry := disk.Entries[p]
			if entry.Language != "" || entry.ContentHash != "" || len(entry.Symbols) > 0 {
				out.Files = append(out.Files, codegraph.File{
					Path:     p,
					Language: entry.Language,
					Hash:     entry.ContentHash,
				})
			}
			if entry.FileHash != "" {
				out.FileHashes[p] = entry.FileHash
			} else if entry.ContentHash != "" {
				out.FileHashes[p] = entry.ContentHash
			}
			for _, sym := range entry.Symbols {
				out.Nodes = append(out.Nodes, codegraph.Node{
					Name:            sym.Name,
					Kind:            sym.Kind,
					Parent:          sym.Parent,
					ParentKind:      sym.ParentKind,
					Path:            p,
					Signature:       sym.Signature,
					DeclarationHash: sym.DeclarationHash,
					Exported:        sym.Exported,
					DeclarationOnly: sym.DeclarationOnly,
				})
			}
		}
		return out, nil
	}

	out := &semanticBaseline{
		Version:    disk.Version,
		Files:      disk.Files,
		Nodes:      disk.Nodes,
		FileHashes: disk.FileHashes,
	}
	if out.FileHashes == nil {
		out.FileHashes = make(map[string]string)
	}
	return out, nil
}

func saveSemanticBaseline(seedPath string, baseline *semanticBaseline) error {
	if seedPath == "" || baseline == nil {
		return nil
	}
	path := layout.New(seedPath).SemanticBaseline()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := encodeCompactSemanticBaseline(baseline)
	if err != nil {
		return err
	}
	return fileio.WriteFileAtomic(path, append(data, '\n'), 0o600)
}

func encodeCompactSemanticBaseline(baseline *semanticBaseline) ([]byte, error) {
	entries := make(map[string]compactBaselineFile, len(baseline.Files)+len(baseline.FileHashes))
	for _, f := range baseline.Files {
		if f.Path == "" {
			continue
		}
		entry := entries[f.Path]
		entry.Language = f.Language
		entry.ContentHash = f.Hash
		entries[f.Path] = entry
	}
	for p, hash := range baseline.FileHashes {
		if p == "" || hash == "" {
			continue
		}
		entry := entries[p]
		entry.FileHash = hash
		if entry.FileHash == entry.ContentHash {
			entry.FileHash = ""
		}
		entries[p] = entry
	}
	for _, n := range baseline.Nodes {
		if n.Path == "" || (!n.Exported && n.Kind != "route") {
			continue
		}
		entry := entries[n.Path]
		entry.Symbols = append(entry.Symbols, compactBaselineSymbol{
			Name:            n.Name,
			Kind:            n.Kind,
			Parent:          n.Parent,
			ParentKind:      n.ParentKind,
			Signature:       n.Signature,
			DeclarationHash: n.DeclarationHash,
			Exported:        n.Exported,
			DeclarationOnly: n.DeclarationOnly,
		})
		entries[n.Path] = entry
	}
	disk := semanticBaselineDisk{
		Version: semanticBaselineVersion,
		Entries: entries,
	}
	return json.Marshal(disk)
}

// mergeSemanticBaseline 仅对本次语义运行中已完成（非 pending）且位于本次作用域内的文件推进基线；
// 失败停留在 pending 的文件以及 --focus 作用域外的文件均保留旧基线，避免遗漏任何变更。
func mergeSemanticBaseline(
	prev *semanticBaseline,
	current *codegraph.Index,
	currentFileHashes map[string]string,
	pendingPaths map[string]bool,
	scopePaths map[string]bool, // nil 表示全仓范围；非 nil 时仅更新命中的路径
	deletedPaths []string,
) *semanticBaseline {
	prevFiles := make(map[string]codegraph.File)
	prevNodes := make(map[string][]codegraph.Node)
	prevHashes := make(map[string]string)
	if prev != nil {
		for _, file := range prev.Files {
			prevFiles[file.Path] = file
		}
		for _, node := range prev.Nodes {
			prevNodes[node.Path] = append(prevNodes[node.Path], node)
		}
		for path, hash := range prev.FileHashes {
			prevHashes[path] = hash
		}
	}

	currFiles := make(map[string]codegraph.File)
	currNodes := make(map[string][]codegraph.Node)
	if current != nil {
		for _, file := range current.Files {
			currFiles[file.Path] = file
		}
		for _, node := range current.Nodes {
			if node.Exported || node.Kind == "route" {
				currNodes[node.Path] = append(currNodes[node.Path], node)
			}
		}
	}

	deletedSet := make(map[string]bool, len(deletedPaths))
	for _, path := range deletedPaths {
		deletedSet[path] = true
	}

	allPaths := make(map[string]struct{}, len(prevFiles)+len(currFiles)+len(currentFileHashes))
	for path := range prevFiles {
		allPaths[path] = struct{}{}
	}
	for path := range currFiles {
		allPaths[path] = struct{}{}
	}
	for path := range prevHashes {
		allPaths[path] = struct{}{}
	}
	for path := range currentFileHashes {
		allPaths[path] = struct{}{}
	}

	next := &semanticBaseline{
		Version:    semanticBaselineVersion,
		FileHashes: make(map[string]string),
	}

	sortedPaths := make([]string, 0, len(allPaths))
	for path := range allPaths {
		if path != "" {
			sortedPaths = append(sortedPaths, path)
		}
	}
	sort.Strings(sortedPaths)

	for _, path := range sortedPaths {
		inScope := scopePaths == nil || scopePaths[path]
		if deletedSet[path] && inScope && !pendingPaths[path] {
			continue
		}
		if !inScope || pendingPaths[path] {
			// 保留旧基线；若为本次新增且失败，不写入基线以便下次重试时仍视作新增。
			if file, ok := prevFiles[path]; ok {
				next.Files = append(next.Files, file)
			}
			if nodes := prevNodes[path]; len(nodes) > 0 {
				next.Nodes = append(next.Nodes, nodes...)
			}
			if hash := prevHashes[path]; hash != "" {
				next.FileHashes[path] = hash
			}
			continue
		}

		// 已完成语义处理的文件推进到最新基线。
		if file, ok := currFiles[path]; ok {
			next.Files = append(next.Files, file)
		}
		if nodes := currNodes[path]; len(nodes) > 0 {
			next.Nodes = append(next.Nodes, nodes...)
		}
		if hash := currentFileHashes[path]; hash != "" {
			next.FileHashes[path] = hash
		} else if file, ok := currFiles[path]; ok && file.Hash != "" {
			next.FileHashes[path] = file.Hash
		}
	}

	sort.Slice(next.Files, func(i, j int) bool { return next.Files[i].Path < next.Files[j].Path })
	sort.Slice(next.Nodes, func(i, j int) bool {
		if next.Nodes[i].Path != next.Nodes[j].Path {
			return next.Nodes[i].Path < next.Nodes[j].Path
		}
		if next.Nodes[i].Line != next.Nodes[j].Line {
			return next.Nodes[i].Line < next.Nodes[j].Line
		}
		if next.Nodes[i].Name != next.Nodes[j].Name {
			return next.Nodes[i].Name < next.Nodes[j].Name
		}
		return next.Nodes[i].ID < next.Nodes[j].ID
	})
	return next
}
