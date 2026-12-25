package learncurrent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

// SemanticModulePreview 描述 dry-run 预览中待执行语义合成的模块信息。
type SemanticModulePreview struct {
	ID        string
	Path      string
	FileCount int
	Files     []string
	Reason    string
}

// SemanticDryRunPreview 描述启用语义模式时的只读同步预览结果。
type SemanticDryRunPreview struct {
	Enabled         bool
	EffectiveMode   config.SemanticMode
	Initial         bool
	ChangedFiles    []string
	SelectedModules []SemanticModulePreview
}

// PreviewSemanticDryRun 基于持久化的 semantic-baseline.json、本地 navigation.json 与当前文件变更，
// 纯只读计算本轮 sync --semantic 将触发语义合成的模块与文件集合，不写入任何持久化状态或日志。
func PreviewSemanticDryRun(
	ctx context.Context,
	cont *container.Container,
	root string,
	focusPaths []string,
	force bool,
	semanticMode config.SemanticMode,
	explicitSemantic bool,
	changes *fileanalysis.FileChanges,
	hasExistingDB bool,
) (SemanticDryRunPreview, error) {
	if cont == nil || cont.ConfigRepo == nil {
		return SemanticDryRunPreview{}, nil
	}
	effectiveMode := resolveEffectiveSemanticMode(cont, learnCurrentProjectOptions{
		localOnly:    semanticMode == config.SemanticModeOff,
		semanticMode: semanticMode,
		semantic:     explicitSemantic,
	})
	if effectiveMode == config.SemanticModeOff {
		return SemanticDryRunPreview{
			Enabled:       false,
			EffectiveMode: config.SemanticModeOff,
		}, nil
	}

	persistedBaseline, err := loadSemanticBaseline(cont.SeedPath)
	if err != nil {
		return SemanticDryRunPreview{}, fmt.Errorf("load semantic baseline: %w", err)
	}

	var previous supplementStatus
	if cont.SeedPath != "" {
		statusPath := filepath.Join(cont.SeedPath, "runtime", "local-supplement.json")
		if data, readErr := os.ReadFile(statusPath); readErr == nil {
			_ = json.Unmarshal(data, &previous)
		}
	}
	prevPendingModules := make(map[string]bool, len(previous.PendingModules)*2)
	prevPendingFiles := make(map[string]bool)
	for _, mod := range previous.PendingModules {
		if mod.ID != "" {
			prevPendingModules[mod.ID] = true
		}
		if mod.Path != "" {
			prevPendingModules[mod.Path] = true
		}
		for _, f := range mod.Files {
			if f != "" {
				prevPendingFiles[f] = true
			}
		}
	}

	currentHashes := make(map[string]string)
	var patterns []domain.Pattern
	if hasExistingDB {
		if cont.FileTracker != nil {
			if tracked, listErr := cont.FileTracker.ListAnalyzedFiles(ctx, domain.FileAnalysisScope{}); listErr == nil {
				for _, rec := range tracked {
					if rec.Path != "" && rec.Hash != "" {
						currentHashes[filepath.ToSlash(rec.Path)] = rec.Hash
					}
				}
			}
		}
		if cont.PatternReader != nil {
			if existing, patErr := cont.PatternReader.GetAll(ctx); patErr == nil {
				patterns = existing
			}
		}
	}
	dirtySet := make(map[string]bool)
	deletedSet := make(map[string]bool)
	var deletedPaths []string
	if changes != nil {
		for _, rec := range changes.Records {
			if rec.Path != "" && rec.Hash != "" {
				currentHashes[filepath.ToSlash(rec.Path)] = rec.Hash
			}
		}
		for _, p := range changes.AddedOrModified {
			if norm := normalizeModuleRelPath(p); norm != "" {
				dirtySet[norm] = true
			}
		}
		for _, p := range changes.Deleted {
			if norm := normalizeModuleRelPath(p); norm != "" {
				deletedSet[norm] = true
				deletedPaths = append(deletedPaths, norm)
			}
		}
	}

	index, unrescannedDirty, err := buildReadOnlyDryRunIndex(cont.ConfigRepo, root, dirtySet, deletedSet)
	if err != nil {
		return SemanticDryRunPreview{}, err
	}
	if index != nil {
		for _, file := range index.Files {
			if file.Path != "" && currentHashes[file.Path] == "" && file.Hash != "" {
				currentHashes[file.Path] = file.Hash
			}
		}
	}

	var baselineIndex *codegraph.Index
	var unchangedBaselinePaths map[string]bool
	if persistedBaseline != nil {
		unchangedBaselinePaths = persistedBaseline.unchangedFileSet(root, currentHashes, deletedSet, prevPendingFiles, force)
		for path := range unrescannedDirty {
			delete(unchangedBaselinePaths, path)
		}
		baselineIndex = persistedBaseline.toIndexForDiff(root, unchangedBaselinePaths)
	}

	sigDiff := codegraph.DiffExportedSignatures(baselineIndex, index)
	if sigDiff != nil && sigDiff.HasBaseline && len(unrescannedDirty) > 0 {
		for path := range unrescannedDirty {
			fd := sigDiff.Files[path]
			if !fd.StructurallyChanged {
				fd.Path = path
				fd.StructurallyChanged = true
				if fd.ExportedDelta < 1 {
					fd.ExportedDelta = 1
				}
				sigDiff.Files[path] = fd
			}
		}
	}
	suppressUnchangedSignatureDiffs(sigDiff, unchangedBaselinePaths)

	changed := make(map[string]bool, len(dirtySet))
	for p := range dirtySet {
		if !unchangedBaselinePaths[p] {
			changed[p] = true
		}
	}
	if persistedBaseline == nil {
		if index != nil {
			for _, file := range index.Files {
				if file.Path != "" {
					changed[file.Path] = true
				}
			}
			for _, path := range index.Unindexed {
				if path != "" {
					changed[path] = true
				}
			}
		}
	} else {
		candidatePaths := make(map[string]struct{}, len(currentHashes))
		for path := range currentHashes {
			candidatePaths[path] = struct{}{}
		}
		if index != nil {
			for _, file := range index.Files {
				if file.Path != "" {
					candidatePaths[file.Path] = struct{}{}
				}
			}
		}
		for path := range candidatePaths {
			if deletedSet[path] || unchangedBaselinePaths[path] {
				continue
			}
			if sigDiff.HasStructuralChange(path) {
				changed[path] = true
				continue
			}
			prevHash, existed := persistedBaseline.FileHashes[path]
			if !existed || (currentHashes[path] != "" && prevHash != currentHashes[path]) {
				changed[path] = true
			}
		}
	}

	var focusScopePaths map[string]bool
	if len(focusPaths) > 0 {
		focuses, focusErr := resolveFocusPaths(root, focusPaths)
		if focusErr != nil {
			return SemanticDryRunPreview{}, focusErr
		}
		focusScopePaths = make(map[string]bool)
		var allFiles []string
		if index != nil {
			for _, f := range index.Files {
				if f.Path != "" {
					allFiles = append(allFiles, f.Path)
				}
			}
			for _, p := range index.Unindexed {
				if p != "" {
					allFiles = append(allFiles, p)
				}
			}
		}
		for _, filePath := range allFiles {
			for _, focus := range focuses {
				rel, relErr := filepath.Rel(focus, filepath.Join(root, filepath.FromSlash(filePath)))
				if relErr == nil && (rel == "." || filepath.IsLocal(rel)) {
					focusScopePaths[normalizeModuleRelPath(filePath)] = true
					break
				}
			}
		}
	}

	isInitialSemantic := persistedBaseline == nil
	aggregation := aggregateCodeModules(index, patterns)
	selection := selectModulesForSynthesis(moduleSelectionRequest{
		Index:            index,
		Aggregation:      aggregation,
		ChangedPaths:     changed,
		UnchangedPaths:   unchangedBaselinePaths,
		DeletedPaths:     deletedPaths,
		PendingModules:   prevPendingModules,
		PendingFilePaths: prevPendingFiles,
		FocusScopePaths:  focusScopePaths,
		Patterns:         patterns,
		SigDiff:          sigDiff,
		Mode:             effectiveMode,
		SemanticCfg:      cont.ConfigRepo.GetSemanticConfig(),
		Force:            force,
		Initial:          isInitialSemantic,
		ExplicitSemantic: explicitSemantic,
	})

	previews := make([]SemanticModulePreview, 0, len(selection.SelectedModules))
	selectedFileSet := make(map[string]bool)
	for _, mod := range selection.SelectedModules {
		files := append([]string(nil), mod.Files...)
		for _, f := range files {
			if f != "" {
				selectedFileSet[f] = true
			}
		}
		previews = append(previews, SemanticModulePreview{
			ID:        mod.ID,
			Path:      mod.Path,
			FileCount: len(files),
			Files:     files,
			Reason:    mod.Reason,
		})
	}
	selectedFiles := make([]string, 0, len(selectedFileSet))
	for f := range selectedFileSet {
		selectedFiles = append(selectedFiles, f)
	}
	sort.Strings(selectedFiles)

	return SemanticDryRunPreview{
		Enabled:         true,
		EffectiveMode:   effectiveMode,
		Initial:         isInitialSemantic,
		ChangedFiles:    selectedFiles,
		SelectedModules: previews,
	}, nil
}

func buildReadOnlyDryRunIndex(cfg config.Reader, root string, dirtySet, deletedSet map[string]bool) (*codegraph.Index, map[string]bool, error) {
	unrescannedDirty := make(map[string]bool)
	loaded, err := codegraph.Load(root)
	if err == nil && loaded != nil {
		// 剔除磁盘已删除的文件与节点，并刷新类型级声明哈希。
		keptFiles := make([]codegraph.File, 0, len(loaded.Files))
		indexedSet := make(map[string]codegraph.File, len(loaded.Files))
		for _, f := range loaded.Files {
			norm := normalizeModuleRelPath(f.Path)
			if norm == "" || deletedSet[norm] {
				continue
			}
			f.Path = norm
			keptFiles = append(keptFiles, f)
			indexedSet[norm] = f
		}
		keptNodes := make([]codegraph.Node, 0, len(loaded.Nodes))
		for _, n := range loaded.Nodes {
			norm := normalizeModuleRelPath(n.Path)
			if norm == "" || deletedSet[norm] {
				continue
			}
			n.Path = norm
			keptNodes = append(keptNodes, n)
		}
		loaded.Files = keptFiles
		loaded.Nodes = keptNodes
		codegraph.RefreshStructuralSignatures(root, loaded)

		// 处理尚未刷新进 navigation.json 的新增或脏文件。
		for dirtyPath := range dirtySet {
			if deletedSet[dirtyPath] {
				continue
			}
			navFile, existed := indexedSet[dirtyPath]
			if !existed {
				if deterministicExcludedCandidateReason(dirtyPath) == "" && !sourcecode.IsProcedureSource(dirtyPath) {
					loaded.Files = append(loaded.Files, codegraph.File{Path: dirtyPath})
					loaded.Nodes = append(loaded.Nodes, syntheticDryRunNode(dirtyPath))
				}
				continue
			}
			if navFile.Hash != "" {
				if diskHash, hashErr := sha256FileHex(filepath.Join(root, filepath.FromSlash(dirtyPath))); hashErr == nil && diskHash != navFile.Hash {
					unrescannedDirty[dirtyPath] = true
				}
			} else {
				unrescannedDirty[dirtyPath] = true
			}
		}
		return loaded, unrescannedDirty, nil
	}

	// 尚未生成 .codegraph/navigation.json 时，从可选文件列表构造轻量只读索引以完成目录模块预览。
	selection, selErr := fileanalysis.SelectFiles(fileanalysis.SelectOptions{
		Root:   root,
		Policy: fileanalysis.NewConfiguredSelectionPolicy(cfg, root),
	})
	if selErr != nil {
		return nil, nil, selErr
	}
	fallback := &codegraph.Index{}
	for _, p := range selection.Paths() {
		norm := normalizeModuleRelPath(p)
		if norm == "" || deletedSet[norm] {
			continue
		}
		fallback.Files = append(fallback.Files, codegraph.File{Path: norm})
		if deterministicExcludedCandidateReason(norm) == "" && !sourcecode.IsProcedureSource(norm) {
			fallback.Nodes = append(fallback.Nodes, syntheticDryRunNode(norm))
		}
	}
	return fallback, unrescannedDirty, nil
}

func syntheticDryRunNode(relPath string) codegraph.Node {
	return codegraph.Node{
		ID:        "dryrun:" + relPath,
		Name:      " PreviewEntry",
		Kind:      "function",
		Path:      relPath,
		Line:      1,
		EndLine:   1,
		Signature: "func PreviewEntry()",
		Exported:  true,
	}
}

func sha256FileHex(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
