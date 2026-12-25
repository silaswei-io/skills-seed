package skilloutput

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/runtimeclean"
	"github.com/stretchr/testify/require"
)

func TestWriteManifestRecordsStableOutputHashes(t *testing.T) {
	root := t.TempDir()
	manifestPath := RuntimeManifestPath(filepath.Join(root, ".skills-seed"), "codex")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("skill\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "example.md"), []byte("reference\n"), 0o644))

	require.NoError(t, WriteManifest(root, manifestPath, Manifest{
		KnowledgeSnapshotHash: "knowledge-hash",
		ProgramVersion:        "v1.2.3",
		TargetAgent:           "codex",
		OutputPath:            ".agents/skills/demo-dev",
		TemplatesHash:         "templates-hash",
	}))

	data, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var manifest Manifest
	require.NoError(t, json.Unmarshal(data, &manifest))
	require.Equal(t, 2, manifest.SchemaVersion)
	require.Equal(t, "knowledge-hash", manifest.KnowledgeSnapshotHash)
	require.Equal(t, "codex", manifest.TargetAgent)
	require.Equal(t, ".agents/skills/demo-dev", manifest.OutputPath)
	require.NoFileExists(t, filepath.Join(root, manifestFileName))
	require.Equal(t, []ManifestFile{
		{Path: "SKILL.md", SHA256: "3088e5b60779a95389e4ed08d2ecee6eaac2311c590dab3f2e4beb3090a54f00"},
		{Path: "references/example.md", SHA256: "4151674fad2310eaff3e54db63b6ee84a6c96a68dd46c0f8df5df620d57f899a"},
	}, manifest.OutputFiles)
}

func TestRuntimeManifestPathUsesSafeTargetDirectory(t *testing.T) {
	path := RuntimeManifestPath("/project/.skills-seed", "Custom Target/Agent")

	require.Equal(t, "/project/.skills-seed/cache/generated-skills/custom-target-agent/manifest.json", filepath.ToSlash(path))
}

func TestWriteManifestRejectsMissingOutput(t *testing.T) {
	root := t.TempDir()

	err := WriteManifest(filepath.Join(root, "missing"), filepath.Join(root, "manifest.json"), Manifest{})

	require.Error(t, err)
}

func TestWriteManifestReturnsEncodingError(t *testing.T) {
	wantErr := errors.New("encode manifest")

	err := writeManifest(filepath.Join(t.TempDir(), "manifest.json"), Manifest{}, nil, func(Manifest) ([]byte, error) {
		return nil, wantErr
	})

	require.ErrorIs(t, err, wantErr)
}

func TestOutputFilesSkipsNonRegularEntries(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("skill\n"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(root, "SKILL.md"), filepath.Join(root, "skill-link")))

	files, err := outputFiles(root)

	require.NoError(t, err)
	require.Equal(t, []ManifestFile{{Path: "SKILL.md", SHA256: "3088e5b60779a95389e4ed08d2ecee6eaac2311c590dab3f2e4beb3090a54f00"}}, files)
}

func TestOutputFilesReturnsEntryInfoError(t *testing.T) {
	base := fstest.MapFS{"broken.md": {Data: []byte("content\n")}}
	info, err := fs.Stat(base, "broken.md")
	require.NoError(t, err)
	wantErr := errors.New("entry info")
	fileSystem := controlledOutputFS{
		FS:      base,
		entries: []fs.DirEntry{controlledDirEntry{name: "broken.md", info: info, err: wantErr}},
	}

	_, err = outputFilesFS(fileSystem)

	require.ErrorIs(t, err, wantErr)
}

func TestOutputFilesReturnsReadError(t *testing.T) {
	base := fstest.MapFS{"broken.md": {Data: []byte("content\n")}}
	info, err := fs.Stat(base, "broken.md")
	require.NoError(t, err)
	wantErr := errors.New("read file")
	fileSystem := controlledOutputFS{
		FS:        base,
		entries:   []fs.DirEntry{controlledDirEntry{name: "broken.md", info: info}},
		openError: map[string]error{"broken.md": wantErr},
	}

	_, err = outputFilesFS(fileSystem)

	require.ErrorIs(t, err, wantErr)
}

func TestReplaceReplacesExistingDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "skill")
	require.NoError(t, os.MkdirAll(root, 0o755))
	oldPath := filepath.Join(root, "old.md")
	require.NoError(t, os.WriteFile(oldPath, []byte("old\n"), 0o644))

	require.NoError(t, Replace(root, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644)
	}))
	require.NoFileExists(t, oldPath)
	require.FileExists(t, filepath.Join(root, "SKILL.md"))
}

func TestReplaceReturnsBuildError(t *testing.T) {
	wantErr := errors.New("build failed")

	err := Replace(filepath.Join(t.TempDir(), "skill"), func(string) error { return wantErr })

	require.ErrorIs(t, err, wantErr)
}

func TestReplaceWithinRootPublishesOutput(t *testing.T) {
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")

	err := ReplaceWithinRoot(projectRoot, outputPath, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644)
	})

	require.NoError(t, err)
	require.FileExists(t, filepath.Join(outputPath, "SKILL.md"))
}

func TestReplaceWithinRootResolvesRelativeOutputFromProjectRoot(t *testing.T) {
	projectRoot := t.TempDir()
	relativeOutput := filepath.Join(".agents", "skills", "demo-dev")

	err := ReplaceWithinRoot(projectRoot, relativeOutput, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644)
	})

	require.NoError(t, err)
	require.FileExists(t, filepath.Join(projectRoot, relativeOutput, "SKILL.md"))
}

func TestReplaceWithinRootSupportsUnscopedOutput(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "skill")

	err := ReplaceWithinRoot("", outputPath, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644)
	})

	require.NoError(t, err)
	require.FileExists(t, filepath.Join(outputPath, "SKILL.md"))
}

func TestReplaceWithinRootRejectsOutputOutsideProject(t *testing.T) {
	root := t.TempDir()
	projectRoot := filepath.Join(root, "project")
	require.NoError(t, os.Mkdir(projectRoot, 0o755))

	err := ReplaceWithinRoot(projectRoot, filepath.Join(root, "outside"), func(string) error { return nil })

	require.Error(t, err)
}

func TestReplaceWithinRootRejectsOutputPathChangedDuringBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 创建符号链接需要额外权限")
	}
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, "skill")
	redirectPath := filepath.Join(projectRoot, "redirect")
	require.NoError(t, os.Mkdir(redirectPath, 0o755))

	err := ReplaceWithinRoot(projectRoot, outputPath, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644))
		return os.Symlink(redirectPath, outputPath)
	})

	require.Error(t, err)
	require.ErrorContains(t, err, i18n.Get("SkillOutputPathChanged"))
	require.NoFileExists(t, filepath.Join(redirectPath, "SKILL.md"))
}

func TestReplaceWithinRootRejectsOutputEscapingDuringBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 创建符号链接需要额外权限")
	}
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, "skill")
	outside := t.TempDir()

	err := ReplaceWithinRoot(projectRoot, outputPath, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("new\n"), 0o644))
		return os.Symlink(outside, outputPath)
	})

	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(outside, "SKILL.md"))
}

func TestRemoveDeletesConfiguredDirectory(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("existing\n"), 0o644))

	require.NoError(t, Remove(root))
	require.NoDirExists(t, root)
	require.NoError(t, Remove(root))
}

func TestReplaceWithinRootIncrementalUpdateAndCleansOrphanHashFiles(t *testing.T) {
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")

	// 预置旧版 64 位 SHA256 item 文件、16 位 group 哈希文件、用户自定义文件以及未变更文件。
	legacyItemDir := filepath.Join(outputPath, "references", "patterns", "business", "items")
	legacyGroupDir := filepath.Join(outputPath, "references", "patterns", "business", "groups")
	legacyMethodDir := filepath.Join(outputPath, "references", "business-methods")
	userCustomDir := filepath.Join(outputPath, "custom")
	require.NoError(t, os.MkdirAll(legacyItemDir, 0o755))
	require.NoError(t, os.MkdirAll(legacyGroupDir, 0o755))
	require.NoError(t, os.MkdirAll(legacyMethodDir, 0o755))
	require.NoError(t, os.MkdirAll(userCustomDir, 0o755))

	legacyItem := filepath.Join(legacyItemDir, strings.Repeat("a", 64)+".md")
	legacyGroup := filepath.Join(legacyGroupDir, strings.Repeat("b", 16)+".md")
	legacyMethod := filepath.Join(legacyMethodDir, strings.Repeat("c", 64)+".md")
	userCustomFile := filepath.Join(userCustomDir, "team-notes.md")
	userRootFile := filepath.Join(outputPath, "USER_README.md")
	unchangedPath := filepath.Join(outputPath, "SKILL.md")
	require.NoError(t, os.WriteFile(legacyItem, []byte("legacy item\n"), 0o644))
	require.NoError(t, os.WriteFile(legacyGroup, []byte("legacy group\n"), 0o644))
	require.NoError(t, os.WriteFile(legacyMethod, []byte("legacy method\n"), 0o644))
	require.NoError(t, os.WriteFile(userCustomFile, []byte("user owned note\n"), 0o644))
	require.NoError(t, os.WriteFile(userRootFile, []byte("keep me\n"), 0o644))
	require.NoError(t, os.WriteFile(unchangedPath, []byte("same skill content\n"), 0o644))

	past := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(unchangedPath, past, past))

	err := ReplaceWithinRoot(projectRoot, outputPath, func(staging string) error {
		if err := os.MkdirAll(filepath.Join(staging, "references", "modules"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("same skill content\n"), 0o644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(staging, "references", "modules", "order-service.md"), []byte("# order\n"), 0o644)
	})
	require.NoError(t, err)

	// 未变更文件保持原有 mtime 不被无谓重写。
	info, err := os.Stat(unchangedPath)
	require.NoError(t, err)
	require.Equal(t, past.Unix(), info.ModTime().Unix())

	// 新稳定模块文件存在，旧孤立哈希文件与空目录均被平滑清理。
	require.FileExists(t, filepath.Join(outputPath, "references", "modules", "order-service.md"))
	require.NoFileExists(t, legacyItem)
	require.NoFileExists(t, legacyGroup)
	require.NoFileExists(t, legacyMethod)
	require.NoDirExists(t, legacyItemDir)
	require.NoDirExists(t, legacyGroupDir)
	require.NoDirExists(t, legacyMethodDir)

	// 用户自定义文件必须完好保留，严禁被无差别删除（P1-4）。
	require.FileExists(t, userCustomFile)
	require.FileExists(t, userRootFile)
}

func TestSyncWithinRootCleansExpiredManifestFilesAndHandlesFileDirSwaps(t *testing.T) {
	projectRoot := t.TempDir()
	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	manifestPath := RuntimeManifestPath(filepath.Join(projectRoot, ".skills-seed"), "codex")

	// 第一轮发布：生成 references/old-module.md 与受管节点 references/swap-target（文件）和 references/dir-to-file/a.md（目录）。
	require.NoError(t, SyncWithinRoot(projectRoot, outputPath, manifestPath, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references", "dir-to-file"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v1\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "old-module.md"), []byte("old\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "swap-target"), []byte("file-v1\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "dir-to-file", "a.md"), []byte("child\n"), 0o644))
		return WriteManifest(staging, manifestPath, Manifest{TargetAgent: "codex"})
	}))

	// 用户手动新增自定义文件，必须保留。
	userNote := filepath.Join(outputPath, "references", "user-note.md")
	require.NoError(t, os.WriteFile(userNote, []byte("custom\n"), 0o644))

	// 第二轮发布：移除 old-module.md；将 swap-target 从文件换成目录；将 dir-to-file 从目录换成文件。
	require.NoError(t, SyncWithinRoot(projectRoot, outputPath, manifestPath, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references", "swap-target"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v2\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "swap-target", "child.md"), []byte("nested\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "dir-to-file"), []byte("now-a-file\n"), 0o644))
		return WriteManifest(staging, manifestPath, Manifest{TargetAgent: "codex"})
	}))

	require.NoFileExists(t, filepath.Join(outputPath, "references", "old-module.md"))
	require.FileExists(t, filepath.Join(outputPath, "references", "swap-target", "child.md"))
	data, err := os.ReadFile(filepath.Join(outputPath, "references", "dir-to-file"))
	require.NoError(t, err)
	require.Equal(t, "now-a-file\n", string(data))
	require.FileExists(t, userNote)

	// 若目录内包含未受管用户文件，尝试用同名文件替换该目录时应报错保护用户数据。
	protectedDir := filepath.Join(outputPath, "references", "protected")
	require.NoError(t, os.MkdirAll(protectedDir, 0o755))
	protectedUserFile := filepath.Join(protectedDir, "mine.md")
	require.NoError(t, os.WriteFile(protectedUserFile, []byte("do not delete\n"), 0o644))

	err = SyncWithinRoot(projectRoot, outputPath, manifestPath, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v3\n"), 0o644))
		return os.WriteFile(filepath.Join(staging, "references", "protected"), []byte("conflict\n"), 0o644)
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "unmanaged file")
	require.FileExists(t, protectedUserFile)
	// 写失败回滚：SKILL.md 仍保持 v2。
	skillBytes, err := os.ReadFile(filepath.Join(outputPath, "SKILL.md"))
	require.NoError(t, err)
	require.Equal(t, "v2\n", string(skillBytes))
}

func TestSyncWithinRootPreservesCleanupAfterRuntimeResetAndWorktreeMove(t *testing.T) {
	originParent := t.TempDir()
	originRoot := filepath.Join(originParent, "worktree-a")
	originSeed := filepath.Join(originRoot, ".skills-seed")
	originOutput := filepath.Join(originRoot, ".agents", "skills", "demo-dev")
	originManifest := ManifestPath(originSeed, "codex")

	// 1. 在原路径生成含 old-rule.md 的产物，并附带 runtime 临时文件与用户自定义文件。
	require.NoError(t, os.MkdirAll(filepath.Join(originSeed, "runtime", "logs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(originSeed, "runtime", "logs", "sync.log"), []byte("log"), 0o644))
	require.NoError(t, SyncWithinRoot(originRoot, originOutput, originManifest, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "rules"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v1\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "rules", "old-rule.md"), []byte("deprecated\n"), 0o644))
		return WriteManifest(staging, originManifest, Manifest{TargetAgent: "codex"})
	}))
	require.NoError(t, os.WriteFile(filepath.Join(originOutput, "rules", "user-manual-rule.md"), []byte("keep\n"), 0o644))

	// 2. 执行 reset --runtime（清空 runtime/），随后将整个仓库迁移到全新目录（模拟 Git Worktree 切换或移动目录）。
	require.NoError(t, runtimeclean.Clear(originSeed))
	require.NoDirExists(t, filepath.Join(originSeed, "runtime"))
	require.FileExists(t, originManifest)

	movedRoot := filepath.Join(t.TempDir(), "worktree-b")
	require.NoError(t, os.Rename(originRoot, movedRoot))
	movedOutput := filepath.Join(movedRoot, ".agents", "skills", "demo-dev")
	movedManifest := ManifestPath(filepath.Join(movedRoot, ".skills-seed"), "codex")

	// 3. 在新路径重新同步（移除 old-rule.md），必须基于 cache 下的 manifest 清理旧受管文件且保留用户文件。
	require.NoError(t, SyncWithinRoot(movedRoot, movedOutput, movedManifest, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v2\n"), 0o644))
		return WriteManifest(staging, movedManifest, Manifest{TargetAgent: "codex"})
	}))

	require.NoFileExists(t, filepath.Join(movedOutput, "rules", "old-rule.md"))
	require.FileExists(t, filepath.Join(movedOutput, "rules", "user-manual-rule.md"))
}

func TestRuntimeResetBeforeFirstSyncMigratesLegacyRuntimeManifestAndCleansOrphans(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	legacyManifest := LegacyRuntimeManifestPath(seedPath, "codex")
	cacheManifest := ManifestPath(seedPath, "codex")

	// 1. 模拟旧版仓库：受管清单仅存在于 .skills-seed/runtime/generated-skills/codex/manifest.json，cache 下尚无清单。
	require.NoError(t, os.MkdirAll(filepath.Join(outputPath, "rules"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(outputPath, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outputPath, "SKILL.md"), []byte("v1\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outputPath, "rules", "old-deleted-rule.md"), []byte("legacy managed rule\n"), 0o644))
	require.NoError(t, WriteManifest(outputPath, legacyManifest, Manifest{TargetAgent: "codex"}))
	require.NoFileExists(t, cacheManifest)

	// 用户后来手工新增了非受管笔记文件。
	require.NoError(t, os.WriteFile(filepath.Join(outputPath, "references", "my-handwritten-note.md"), []byte("handwritten\n"), 0o644))

	// 2. 用户升级后先执行 reset --runtime（runtimeclean.Clear），再执行 sync。
	require.NoError(t, runtimeclean.Clear(seedPath))
	require.NoDirExists(t, filepath.Join(seedPath, "runtime"))
	require.FileExists(t, cacheManifest, "reset --runtime 删除 runtime/ 前必须将遗留 manifest.json 原子迁入 cache/")

	// 3. 随后执行首次 sync（不再生成 rules/old-deleted-rule.md）：旧受管孤儿文件必须被清理，且用户手写文件保留。
	require.NoError(t, SyncWithinRoot(projectRoot, outputPath, cacheManifest, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v2\n"), 0o644))
		return WriteManifest(staging, cacheManifest, Manifest{TargetAgent: "codex"})
	}))

	require.NoFileExists(t, filepath.Join(outputPath, "rules", "old-deleted-rule.md"))
	require.FileExists(t, filepath.Join(outputPath, "references", "my-handwritten-note.md"))
}

func TestReadManifestMigratesLegacyRuntimeManifest(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	legacyPath := LegacyRuntimeManifestPath(seedPath, "codex")
	newPath := ManifestPath(seedPath, "codex")

	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(filepath.Join(outputPath, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outputPath, "SKILL.md"), []byte("v1\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outputPath, "references", "legacy-ref.md"), []byte("legacy\n"), 0o644))

	// 模拟升级前遗留在 runtime/generated-skills/codex/manifest.json 的旧版清单。
	require.NoError(t, WriteManifest(outputPath, legacyPath, Manifest{TargetAgent: "codex", NavigationHash: "nav-1"}))
	require.FileExists(t, legacyPath)
	require.NoFileExists(t, newPath)

	// 迁移到新工作目录后直接按新路径 SyncWithinRoot，应自动读取并迁移旧版清单，精准清理 legacy-ref.md。
	movedRoot := filepath.Join(t.TempDir(), "moved-repo")
	require.NoError(t, os.Rename(projectRoot, movedRoot))
	movedSeed := filepath.Join(movedRoot, ".skills-seed")
	movedOutput := filepath.Join(movedRoot, ".agents", "skills", "demo-dev")
	movedNewManifest := ManifestPath(movedSeed, "codex")
	movedLegacyManifest := LegacyRuntimeManifestPath(movedSeed, "codex")

	require.NoError(t, SyncWithinRoot(movedRoot, movedOutput, movedNewManifest, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("v2\n"), 0o644))
		return WriteManifest(staging, movedNewManifest, Manifest{TargetAgent: "codex", NavigationHash: "nav-2"})
	}))

	require.NoFileExists(t, filepath.Join(movedOutput, "references", "legacy-ref.md"))
	require.FileExists(t, movedNewManifest)
	require.NoFileExists(t, movedLegacyManifest)
}

type controlledOutputFS struct {
	fs.FS
	entries   []fs.DirEntry
	openError map[string]error
}

func (f controlledOutputFS) Open(name string) (fs.File, error) {
	if err := f.openError[name]; err != nil {
		return nil, err
	}
	return f.FS.Open(name)
}

func (f controlledOutputFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == "." {
		return f.entries, nil
	}
	return fs.ReadDir(f.FS, name)
}

type controlledDirEntry struct {
	name string
	info fs.FileInfo
	err  error
}

func (e controlledDirEntry) Name() string               { return e.name }
func (e controlledDirEntry) IsDir() bool                { return false }
func (e controlledDirEntry) Type() fs.FileMode          { return e.info.Mode().Type() }
func (e controlledDirEntry) Info() (fs.FileInfo, error) { return e.info, e.err }
