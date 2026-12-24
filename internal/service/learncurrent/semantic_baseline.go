package learncurrent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
)

const semanticBaselineVersion = 1

// semanticBaseline 持久记录最近一次完成语义学习时的 CodeGraph 导出签名与文件指纹。
// 独立于静态 navigation.json 与 FileTracker，确保默认 off 模式 sync 不会覆盖后续 --semantic 的签名变更基线。
type semanticBaseline struct {
	Version    int               `json:"version"`
	Files      []codegraph.File  `json:"files,omitempty"`
	Nodes      []codegraph.Node  `json:"nodes,omitempty"`
	FileHashes map[string]string `json:"file_hashes,omitempty"`
}

func (b *semanticBaseline) toIndex() *codegraph.Index {
	if b == nil {
		return nil
	}
	index := &codegraph.Index{
		Files: append([]codegraph.File(nil), b.Files...),
		Nodes: append([]codegraph.Node(nil), b.Nodes...),
	}
	codegraph.NormalizeIndex(index)
	return index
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
	var baseline semanticBaseline
	if err := json.Unmarshal(data, &baseline); err != nil {
		return nil, err
	}
	if baseline.FileHashes == nil {
		baseline.FileHashes = make(map[string]string)
	}
	return &baseline, nil
}

func saveSemanticBaseline(seedPath string, baseline *semanticBaseline) error {
	if seedPath == "" || baseline == nil {
		return nil
	}
	path := layout.New(seedPath).SemanticBaseline()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFileAtomic(path, append(data, '\n'), 0o600)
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
		return next.Nodes[i].ID < next.Nodes[j].ID
	})
	return next
}
