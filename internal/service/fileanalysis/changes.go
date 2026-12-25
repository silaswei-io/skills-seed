package fileanalysis

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/repositoryscopeconfig"
)

type FileChanges struct {
	Scope domain.FileAnalysisScope
	// ScannedFileCount 是本地文件过滤实际扫描并判定的文件数，不包含被整目录排除后未遍历到的子文件。
	ScannedFileCount int
	// SourceFileCount 是本地选择策略接受的当前源文件数，不包含排除文件、非源码文件和焦点外文件。
	SourceFileCount            int
	PreviousAnalyzedCount      int
	Records                    []domain.FileAnalysisRecord
	AddedOrModified            []string
	Deleted                    []string
	Unchanged                  []string
	Skipped                    []string
	SkippedFiles               []SkippedFile
	ExcludedGeneratedSkillDirs []string
}

type CurrentChangeOptions struct {
	Force       bool
	Preselected *FileSelection // 可选：复用同一次运行已完成的 SelectFiles 结果，避免重复遍历文件系统
}

func PrepareCurrentChanges(ctx context.Context, tracker domain.FileAnalysisTracker, configRepo config.Reader, repoRoot string, scanRoot string, scope domain.FileAnalysisScope, focusAbsPaths []string) (*FileChanges, error) {
	return PrepareCurrentChangesWithOptions(ctx, tracker, configRepo, repoRoot, scanRoot, scope, focusAbsPaths, CurrentChangeOptions{})
}

func PrepareCurrentChangesWithOptions(ctx context.Context, tracker domain.FileAnalysisTracker, configRepo config.Reader, repoRoot string, scanRoot string, scope domain.FileAnalysisScope, focusAbsPaths []string, opts CurrentChangeOptions) (*FileChanges, error) {
	_ = repoRoot
	if tracker == nil {
		return nil, fmt.Errorf("file analysis tracker is nil")
	}
	focusRelPaths := projectpath.Relative(scanRoot, focusAbsPaths)

	records, err := tracker.ListAnalyzedFiles(ctx, scope)
	if err != nil {
		return nil, err
	}
	previous := make(map[string]domain.FileAnalysisRecord, len(records))
	for _, record := range records {
		if scope.ContainsPath(record.Path, focusRelPaths) {
			previous[filepath.ToSlash(record.Path)] = record
		}
	}

	policy := NewConfiguredSelectionPolicy(configRepo, scanRoot)
	selection := opts.Preselected
	if selection == nil || len(focusAbsPaths) > 0 {
		selection, err = SelectFiles(SelectOptions{
			Root:          scanRoot,
			Policy:        policy,
			FocusAbsPaths: focusAbsPaths,
		})
		if err != nil {
			return nil, err
		}
	}
	current := make(map[string]domain.FileAnalysisRecord)
	changes := &FileChanges{
		Scope:                      scope,
		ScannedFileCount:           len(selection.Files) + len(selection.Skipped),
		SourceFileCount:            len(selection.Files),
		PreviousAnalyzedCount:      len(previous),
		ExcludedGeneratedSkillDirs: repositoryscopeconfig.GeneratedSkillDirs(configRepo, scanRoot),
		SkippedFiles:               append([]SkippedFile{}, selection.Skipped...),
	}
	for _, skipped := range selection.Skipped {
		changes.Skipped = append(changes.Skipped, skipped.Path)
	}
	skippedCurrent := make(map[string]bool, len(selection.Skipped))
	for _, skipped := range selection.Skipped {
		skippedCurrent[filepath.ToSlash(filepath.Clean(skipped.Path))] = true
	}

	type fingerprintResult struct {
		relPath string
		record  domain.FileAnalysisRecord
		err     error
		outOf   bool
	}
	results := make([]fingerprintResult, len(selection.Files))
	candidateIndices := make([]int, 0, len(selection.Files))
	for i, file := range selection.Files {
		relPath := filepath.ToSlash(filepath.Clean(file.Path))
		results[i].relPath = relPath
		if !scope.ContainsPath(relPath, focusRelPaths) {
			results[i].outOf = true
			continue
		}
		candidateIndices = append(candidateIndices, i)
	}
	// 纯本地文件指纹计算按 CPU 核数并发，与 Agent 并发预算完全解耦。
	fingerprintAt := func(idx int) {
		relPath := results[idx].relPath
		var prevPtr *domain.FileAnalysisRecord
		if !opts.Force {
			if prev, ok := previous[relPath]; ok {
				prevCopy := prev
				prevPtr = &prevCopy
			}
		}
		results[idx].record, results[idx].err = fingerprintLearnFileWithPrevious(scanRoot, scope, relPath, prevPtr)
	}
	workers := min(max(1, runtime.NumCPU()), len(candidateIndices))
	if workers <= 1 || len(candidateIndices) <= 32 {
		for _, idx := range candidateIndices {
			fingerprintAt(idx)
		}
	} else {
		jobs := make(chan int, len(candidateIndices))
		for _, idx := range candidateIndices {
			jobs <- idx
		}
		close(jobs)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					fingerprintAt(idx)
				}
			}()
		}
		wg.Wait()
	}

	for _, res := range results {
		if res.outOf {
			changes.addSkipped(res.relPath, SkipReasonOutOfFocus)
			continue
		}
		if res.err != nil {
			changes.addSkipped(res.relPath, SkipReasonUnreadable)
			continue
		}
		current[res.relPath] = res.record
		if prev, ok := previous[res.relPath]; opts.Force || !ok || prev.Hash != res.record.Hash {
			changes.AddedOrModified = append(changes.AddedOrModified, res.relPath)
			changes.Records = append(changes.Records, res.record)
		} else {
			changes.Unchanged = append(changes.Unchanged, res.relPath)
		}
	}

	for path := range previous {
		if _, ok := current[path]; !ok {
			if skippedCurrent[path] || policy.IsExcluded(path) {
				continue
			}
			changes.Deleted = append(changes.Deleted, path)
		}
	}

	sort.Strings(changes.AddedOrModified)
	sort.Strings(changes.Deleted)
	sort.Strings(changes.Unchanged)
	sort.Strings(changes.Skipped)
	sort.Slice(changes.SkippedFiles, func(i, j int) bool { return changes.SkippedFiles[i].Path < changes.SkippedFiles[j].Path })
	sort.Slice(changes.Records, func(i, j int) bool { return changes.Records[i].Path < changes.Records[j].Path })
	return changes, nil
}

func CommitCurrentChanges(ctx context.Context, tracker domain.FileAnalysisTracker, changes *FileChanges) error {
	if changes == nil {
		return nil
	}
	if len(changes.Records) > 0 {
		if err := tracker.SaveAnalyzedFiles(ctx, changes.Records); err != nil {
			return err
		}
	}
	if len(changes.Deleted) > 0 {
		return tracker.DeleteAnalyzedFiles(ctx, changes.Scope, changes.Deleted)
	}
	return nil
}

func (c FileChanges) HasChanges() bool {
	return len(c.AddedOrModified) > 0 || len(c.Deleted) > 0
}

func (c FileChanges) FocusPaths() []string {
	paths := append([]string{}, c.AddedOrModified...)
	paths = append(paths, c.Deleted...)
	sort.Strings(paths)
	return paths
}

func (c FileChanges) SkippedCount(reason SkipReason) int {
	count := 0
	for _, skipped := range c.SkippedFiles {
		if skipped.Reason == reason {
			count++
		}
	}
	return count
}

func (c *FileChanges) ApplyLearningSelection(selectedPaths []string, reason string) {
	if c == nil {
		return
	}
	selected := make(map[string]bool, len(selectedPaths))
	for _, path := range selectedPaths {
		selected[filepath.ToSlash(filepath.Clean(path))] = true
	}
	for i := range c.Records {
		path := filepath.ToSlash(filepath.Clean(c.Records[i].Path))
		if selected[path] {
			c.Records[i].AnalysisStatus = domain.FileAnalysisStatusAnalyzed
			c.Records[i].SelectionReason = ""
			continue
		}
		c.Records[i].AnalysisStatus = domain.FileAnalysisStatusSelectionSkipped
		c.Records[i].SelectionReason = reason
	}
}

func (c *FileChanges) addSkipped(path string, reason SkipReason) {
	if c == nil {
		return
	}
	path = filepath.ToSlash(filepath.Clean(path))
	c.Skipped = append(c.Skipped, path)
	c.SkippedFiles = append(c.SkippedFiles, SkippedFile{Path: path, Reason: reason})
}

func fingerprintLearnFile(projectRoot string, scope domain.FileAnalysisScope, relPath string) (domain.FileAnalysisRecord, error) {
	return fingerprintLearnFileWithPrevious(projectRoot, scope, relPath, nil)
}

// fingerprintLearnFileWithPrevious 在非强制模式下先通过 os.Stat 对比 (Size, ModTime)，
// 命中未变快路径时直接复用 prev.Hash，避免增量同步对数千个未变文件重复整文件读取与哈希计算。
func fingerprintLearnFileWithPrevious(projectRoot string, scope domain.FileAnalysisScope, relPath string, prev *domain.FileAnalysisRecord) (domain.FileAnalysisRecord, error) {
	path := filepath.Join(projectRoot, filepath.FromSlash(relPath))
	path, err := projectpath.CanonicalWithinRoot(projectRoot, path)
	if err != nil {
		return domain.FileAnalysisRecord{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return domain.FileAnalysisRecord{}, err
	}
	now := time.Now().Format(time.RFC3339)
	modTimeNano := info.ModTime().Format(time.RFC3339Nano)
	if prev != nil && prev.Hash != "" && prev.Size == info.Size() && fileModTimeMatches(info.ModTime(), prev.ModTime) {
		algo := prev.HashAlgorithm
		if algo == "" {
			algo = domain.FileAnalysisHashMD5
		}
		return domain.FileAnalysisRecord{
			ProjectID:      scope.ProjectID,
			ScopePath:      scope.ScopePath,
			Path:           relPath,
			Hash:           prev.Hash,
			HashAlgorithm:  algo,
			Size:           info.Size(),
			ModTime:        modTimeNano,
			Source:         domain.FileAnalysisSourceCurrentCode,
			AnalysisStatus: domain.FileAnalysisStatusAnalyzed,
			LastAnalyzedAt: now,
		}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.FileAnalysisRecord{}, err
	}
	sum := md5.Sum(data)
	return domain.FileAnalysisRecord{
		ProjectID:      scope.ProjectID,
		ScopePath:      scope.ScopePath,
		Path:           relPath,
		Hash:           hex.EncodeToString(sum[:]),
		HashAlgorithm:  domain.FileAnalysisHashMD5,
		Size:           info.Size(),
		ModTime:        modTimeNano,
		Source:         domain.FileAnalysisSourceCurrentCode,
		AnalysisStatus: domain.FileAnalysisStatusAnalyzed,
		LastAnalyzedAt: now,
	}, nil
}

func fileModTimeMatches(mtime time.Time, recorded string) bool {
	if recorded == "" {
		return false
	}
	if mtime.Format(time.RFC3339Nano) == recorded {
		return true
	}
	// 兼容旧版秒级 RFC3339 存档：仅在已过 2 秒同秒竞争窗口后命中快路径，避免同秒覆写漏检。
	if !strings.Contains(recorded, ".") && time.Since(mtime) > 2*time.Second {
		return mtime.Format(time.RFC3339) == recorded
	}
	return false
}

func ConfiguredLearnExcludes(configRepo config.Reader, projectRoot string) []string {
	return repositoryscopeconfig.KnowledgeExcludes(configRepo, projectRoot)
}

func GeneratedSkillExcludeDirs(configRepo config.Reader, projectRoot string) []string {
	return repositoryscopeconfig.GeneratedSkillDirs(configRepo, projectRoot)
}
