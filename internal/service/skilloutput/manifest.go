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
	DegradedSymlinks      []ManagedSymlink `json:"degraded_symlinks,omitempty"`       // Windows/受限环境软链权限降级记录，避免重复 sync 陷入死循环
	ManagedChildSymlinks  []ManagedSymlink `json:"managed_child_symlinks,omitempty"`  // 工作区开启 workspace.expose_child_skills 时登记的子仓技能受管相对软链
	DegradedChildSymlinks []ManagedSymlink `json:"degraded_child_symlinks,omitempty"` // 工作区子仓软链权限降级记录，保持降级幂等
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

// RuntimeManifestPath 返回指定 Skills 目标的当前受管清单路径。
func RuntimeManifestPath(seedPath, targetAgent string) string {
	return ManifestPath(seedPath, targetAgent)
}

// ReadManifest 读取指定路径的受管清单。
func ReadManifest(manifestPath string) (*Manifest, error) {
	if strings.TrimSpace(manifestPath) == "" {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// CollectOutputFiles 采集指定 Skills 输出目录（通常为 staging）的常规文件摘要列表。
func CollectOutputFiles(root string) ([]ManifestFile, error) {
	return outputFiles(root)
}

// WriteManifest 根据 Skills 输出写入受管审计清单。
func WriteManifest(outputPath, manifestPath string, manifest Manifest) error {
	files, err := outputFiles(outputPath)
	if err != nil {
		return err
	}
	return WriteManifestWithFiles(manifestPath, manifest, files)
}

// WriteManifestWithFiles 使用预采集的输出文件摘要写入受管审计清单（含受管相对软链登记）。
func WriteManifestWithFiles(manifestPath string, manifest Manifest, files []ManifestFile) error {
	return writeManifest(manifestPath, manifest, files, encodeManifest)
}

// ReadManagedSymlinks 从受管清单读取上次登记的受管相对软链列表；清单不存在或损坏时返回 nil。
func ReadManagedSymlinks(manifestPath string) []ManagedSymlink {
	manifest, err := ReadManifest(manifestPath)
	if err != nil || manifest == nil || len(manifest.ManagedSymlinks) == 0 {
		return nil
	}
	return sanitizeManifestSymlinks(manifest.ManagedSymlinks)
}

// ReadManagedChildSymlinks 从工作区根受管清单读取上次登记的子仓技能相对软链列表；清单不存在或损坏时返回 nil。
func ReadManagedChildSymlinks(manifestPath string) []ManagedSymlink {
	manifest, err := ReadManifest(manifestPath)
	if err != nil || manifest == nil || len(manifest.ManagedChildSymlinks) == 0 {
		return nil
	}
	return sanitizeManifestSymlinks(manifest.ManagedChildSymlinks)
}

func sanitizeManifestSymlinks(items []ManagedSymlink) []ManagedSymlink {
	out := make([]ManagedSymlink, 0, len(items))
	for _, item := range items {
		linkPath := strings.TrimSpace(filepath.ToSlash(item.LinkPath))
		target := strings.TrimSpace(filepath.ToSlash(item.Target))
		if linkPath == "" || target == "" {
			continue
		}
		out = append(out, ManagedSymlink{LinkPath: linkPath, Target: target})
	}
	return out
}

// AllManifestPaths 枚举指定 .skills-seed 目录下全部现存的受管清单路径。
func AllManifestPaths(seedPath string) []string {
	if strings.TrimSpace(seedPath) == "" {
		return nil
	}
	base := layout.New(seedPath).Cache("generated-skills")
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(base, entry.Name(), manifestFileName)
		info, statErr := os.Stat(candidate)
		if statErr != nil || info.IsDir() {
			continue
		}
		paths = append(paths, filepath.Clean(candidate))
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
