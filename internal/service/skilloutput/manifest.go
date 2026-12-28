package skilloutput

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/runtimefiles"
)

const manifestFileName = "manifest.json"

// Manifest 描述一次 Skills 输出对应的已核验知识、生成文件与受管相对软链镜像。
type Manifest struct {
	NavigationHash        string           `json:"navigation_hash,omitempty"` // 对应已生成的本地导航版本；扫描本身不能更新此字段。
	SchemaVersion         int              `json:"schema_version"`
	KnowledgeSnapshotHash string           `json:"knowledge_snapshot_hash"`
	ProgramVersion        string           `json:"program_version"`
	TargetAgent           string           `json:"target_agent,omitempty"`
	OutputPath            string           `json:"output_path"`
	TemplatesHash         string           `json:"templates_hash"`
	OutputFiles           []ManifestFile   `json:"output_files"`
	ManagedSymlinks       []ManagedSymlink `json:"managed_symlinks,omitempty"`
}

// ManagedSymlink 描述 manifest 登记的一条受管相对软链镜像。
type ManagedSymlink struct {
	LinkPath string `json:"link_path"` // 相对于仓库根的软链路径，如 ".claude/skills/demo-dev"
	Target   string `json:"target"`    // 软链实际写入的相对目标，如 "../../.agents/skills/demo-dev"
}

// ManifestFile 是单个生成文件的内容摘要。
type ManifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// ManifestPath 返回指定 Skills 目标的持久化受管清单路径（位于 .skills-seed/cache 下，不受 reset --runtime 影响）。
func ManifestPath(seedPath, targetAgent string) string {
	target := runtimefiles.SafePart(targetAgent, "agent")
	return layout.New(seedPath).Cache("generated-skills", target, manifestFileName)
}

// LegacyRuntimeManifestPath 返回旧版位于 .skills-seed/runtime 下的受管清单路径，仅用于兼容读取与迁移清理。
func LegacyRuntimeManifestPath(seedPath, targetAgent string) string {
	target := runtimefiles.SafePart(targetAgent, "agent")
	return layout.New(seedPath).Runtime("generated-skills", target, manifestFileName)
}

// RuntimeManifestPath 返回指定 Skills 目标的当前受管清单路径。
func RuntimeManifestPath(seedPath, targetAgent string) string {
	return ManifestPath(seedPath, targetAgent)
}

// ReadManifest 读取指定路径的受管清单；若新路径不存在但存在旧 runtime 清单，则自动兼容读取并迁移至新路径。
func ReadManifest(manifestPath string) (*Manifest, error) {
	if strings.TrimSpace(manifestPath) == "" {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(manifestPath)
	fromLegacy := false
	legacyPath := ""
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		legacyPath = legacyManifestPathFor(manifestPath)
		if legacyPath == "" {
			return nil, err
		}
		data, err = os.ReadFile(legacyPath)
		if err != nil {
			return nil, err
		}
		fromLegacy = true
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	if fromLegacy {
		if writeErr := fileio.WriteFileAtomic(manifestPath, data, 0o644); writeErr == nil {
			_ = os.Remove(legacyPath)
		}
	}
	return &manifest, nil
}

func legacyManifestPathFor(manifestPath string) string {
	cleaned := filepath.Clean(manifestPath)
	if filepath.Base(cleaned) != manifestFileName {
		return ""
	}
	targetDir := filepath.Dir(cleaned)
	genDir := filepath.Dir(targetDir)
	cacheDir := filepath.Dir(genDir)
	if filepath.Base(genDir) != "generated-skills" || filepath.Base(cacheDir) != "cache" {
		return ""
	}
	seedPath := filepath.Dir(cacheDir)
	target := filepath.Base(targetDir)
	if seedPath == "" || target == "" || target == "." {
		return ""
	}
	return filepath.Join(seedPath, "runtime", "generated-skills", target, manifestFileName)
}

// CollectOutputFiles 采集指定 Skills 输出目录（通常为 staging）的常规文件摘要列表。
func CollectOutputFiles(root string) ([]ManifestFile, error) {
	return outputFiles(root)
}

// WriteManifest 根据 Skills 输出写入受管审计清单，并清理遗留的旧版 runtime 清单。
func WriteManifest(outputPath, manifestPath string, manifest Manifest) error {
	files, err := outputFiles(outputPath)
	if err != nil {
		return err
	}
	return WriteManifestWithFiles(manifestPath, manifest, files)
}

// WriteManifestWithFiles 使用预采集的输出文件摘要写入受管审计清单（含受管相对软链登记），并清理遗留旧版 runtime 清单。
func WriteManifestWithFiles(manifestPath string, manifest Manifest, files []ManifestFile) error {
	if err := writeManifest(manifestPath, manifest, files, encodeManifest); err != nil {
		return err
	}
	if legacyPath := legacyManifestPathFor(manifestPath); legacyPath != "" {
		_ = os.Remove(legacyPath)
	}
	return nil
}

// ReadManagedSymlinks 从受管清单读取上次登记的受管相对软链列表；清单不存在或损坏时返回 nil。
func ReadManagedSymlinks(manifestPath string) []ManagedSymlink {
	manifest, err := ReadManifest(manifestPath)
	if err != nil || manifest == nil || len(manifest.ManagedSymlinks) == 0 {
		return nil
	}
	out := make([]ManagedSymlink, 0, len(manifest.ManagedSymlinks))
	for _, item := range manifest.ManagedSymlinks {
		linkPath := strings.TrimSpace(filepath.ToSlash(item.LinkPath))
		target := strings.TrimSpace(filepath.ToSlash(item.Target))
		if linkPath == "" || target == "" {
			continue
		}
		out = append(out, ManagedSymlink{LinkPath: linkPath, Target: target})
	}
	return out
}

// AllManifestPaths 枚举指定 .skills-seed 目录下全部现存的受管清单路径（含 cache 与遗留 runtime）。
func AllManifestPaths(seedPath string) []string {
	if strings.TrimSpace(seedPath) == "" {
		return nil
	}
	seedLayout := layout.New(seedPath)
	roots := []string{
		seedLayout.Cache("generated-skills"),
		seedLayout.Runtime("generated-skills"),
	}
	seen := make(map[string]struct{})
	paths := make([]string, 0)
	for _, base := range roots {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			candidate := filepath.Join(base, entry.Name(), manifestFileName)
			info, statErr := os.Stat(candidate)
			if statErr != nil || info.IsDir() {
				continue
			}
			cleaned := filepath.Clean(candidate)
			if _, exists := seen[cleaned]; exists {
				continue
			}
			seen[cleaned] = struct{}{}
			paths = append(paths, cleaned)
		}
	}
	sort.Strings(paths)
	return paths
}

type manifestEncoder func(Manifest) ([]byte, error)

func encodeManifest(manifest Manifest) ([]byte, error) {
	return json.MarshalIndent(manifest, "", "  ")
}

func writeManifest(path string, manifest Manifest, files []ManifestFile, encode manifestEncoder) error {
	manifest.SchemaVersion = 2
	manifest.OutputFiles = files
	data, err := encode(manifest)
	if err != nil {
		return err
	}
	return fileio.WriteFileAtomic(path, append(data, '\n'), 0o644)
}

func outputFiles(root string) ([]ManifestFile, error) {
	return outputFilesFS(os.DirFS(root))
}

func outputFilesFS(fileSystem fs.FS) ([]ManifestFile, error) {
	files := make([]ManifestFile, 0)
	err := fs.WalkDir(fileSystem, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		content, err := fs.ReadFile(fileSystem, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		files = append(files, ManifestFile{
			Path:   filepath.ToSlash(path),
			SHA256: hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.Compare(files[i].Path, files[j].Path) < 0
	})
	return files, nil
}
