package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimefiles"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
	"gopkg.in/yaml.v3"
)

const (
	workflowDirName      = "workflows"
	workflowFileName     = "WORKFLOW.md"
	workflowMetaFileName = "metadata.yaml"
	scriptsDirName       = "scripts"
)

var ErrNotFound = errors.New("workflow not found")

// Repository 把工作流保存为 .skills-seed/workflows/<id>/。
type Repository struct {
	root string
}

type workflowMetadata struct {
	ID         string   `yaml:"id"`
	Name       string   `yaml:"name"`
	Summary    string   `yaml:"summary,omitempty"`
	RouteTerms []string `yaml:"route_terms,omitempty"`
	CreatedAt  string   `yaml:"created_at,omitempty"`
	UpdatedAt  string   `yaml:"updated_at,omitempty"`
}

// NewRepository 创建工作流仓储。
func NewRepository(seedPath string) *Repository {
	return &Repository{root: filepath.Join(seedPath, workflowDirName)}
}

// Root 返回工作流仓储根目录路径。
func (r *Repository) Root() string {
	return r.root
}

// List 读取所有工作流。
func (r *Repository) List() ([]domain.Workflow, error) {
	if err := r.ensureRootNoSymlink(); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(r.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	workflows := make([]domain.Workflow, 0, len(entries))
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink not allowed in workflows directory: %s", entry.Name())
		}
		if !entry.IsDir() {
			continue
		}
		workflow, err := r.Get(entry.Name())
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, *workflow)
	}
	sort.SliceStable(workflows, func(i, j int) bool {
		return workflows[i].ID < workflows[j].ID
	})
	return workflows, nil
}

// Get 读取指定工作流。
func (r *Repository) Get(id string) (*domain.Workflow, error) {
	id = workflowID(id)
	if id == "" {
		return nil, ErrNotFound
	}

	meta, err := r.readMetadata(id)
	if err != nil {
		return nil, err
	}
	content, err := r.readContent(id)
	if err != nil {
		return nil, err
	}
	scripts, err := r.Scripts(id)
	if err != nil {
		return nil, err
	}
	workflow := metadataToWorkflow(meta)
	if workflow.ID == "" {
		workflow.ID = id
	}
	workflow.Content = content
	workflow.Scripts = scripts
	return &workflow, nil
}

// Save 写入指定工作流。
func (r *Repository) Save(workflow domain.Workflow) error {
	workflow.ID = workflowID(workflow.ID)
	if workflow.ID == "" {
		return fmt.Errorf("workflow id is required")
	}
	if strings.TrimSpace(workflow.Name) == "" {
		workflow.Name = workflow.ID
	}
	if workflow.CreatedAt.IsZero() {
		workflow.CreatedAt = time.Now()
	}
	if workflow.UpdatedAt.IsZero() {
		workflow.UpdatedAt = time.Now()
	}
	content := strings.TrimSpace(workflow.Content)
	if content == "" {
		content = "# " + strings.TrimSpace(workflow.Name)
	}
	if err := r.ensureRootNoSymlink(); err != nil && !os.IsNotExist(err) {
		return err
	}
	targetDir := filepath.Join(r.root, workflow.ID)
	if info, err := os.Lstat(targetDir); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed for workflow directory: %s", targetDir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(r.root, targetDir); err != nil {
		return err
	}
	return fileio.ReplaceDir(targetDir, func(staging string) error {
		stagingScripts := filepath.Join(staging, scriptsDirName)
		existingScripts := filepath.Join(targetDir, scriptsDirName)
		if info, err := os.Lstat(existingScripts); err == nil {
			if info.Mode()&fs.ModeSymlink != 0 {
				return fmt.Errorf("symlink not allowed for workflow scripts directory: %s", existingScripts)
			}
			if !info.IsDir() {
				return fmt.Errorf("workflow scripts path is not a directory: %s", existingScripts)
			}
			if _, err := projectpath.CanonicalWithinRoot(r.root, existingScripts); err != nil {
				return err
			}
			if err := copyDirRegularFilesOnly(r.root, existingScripts, stagingScripts); err != nil {
				return err
			}
		} else if os.IsNotExist(err) {
			if err := os.MkdirAll(stagingScripts, 0o755); err != nil {
				return err
			}
		} else {
			return err
		}
		if err := fileio.WriteFileAtomic(filepath.Join(staging, workflowMetaFileName), renderWorkflowMetadata(workflow), 0o644); err != nil {
			return err
		}
		return fileio.WriteFileAtomic(filepath.Join(staging, workflowFileName), []byte(content+"\n"), 0o644)
	})
}

func copyDirRegularFilesOnly(authRoot, srcDir, dstDir string) error {
	canonicalSrcDir, err := projectpath.CanonicalWithinRoot(authRoot, srcDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(canonicalSrcDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry == nil {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in workflow scripts: %s", path)
		}
		if _, err := projectpath.CanonicalWithinRoot(authRoot, path); err != nil {
			return err
		}
		canonicalPath, err := projectpath.CanonicalWithinRoot(canonicalSrcDir, path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(canonicalSrcDir, canonicalPath)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		dstPath := filepath.Join(dstDir, rel)
		if _, err := projectpath.CanonicalWithinRoot(dstDir, dstPath); err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular file not allowed in workflow scripts: %s", path)
		}
		return copyRegularFile(canonicalPath, dstPath)
	})
}

func copyRegularFile(src, dst string) error {
	linfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if linfo.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed in workflow scripts: %s", src)
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("non-regular file not allowed in workflow scripts: %s", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(perm); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// Delete 删除指定工作流及其关联脚本目录。
func (r *Repository) Delete(id string) error {
	id = workflowID(id)
	if id == "" {
		return ErrNotFound
	}
	if _, err := r.Get(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(r.root, id))
}

// ScriptsDir 返回工作流脚本目录。
func (r *Repository) ScriptsDir(id string) string {
	return filepath.Join(r.root, workflowID(id), scriptsDirName)
}

// Scripts 读取指定工作流的脚本清单。
func (r *Repository) Scripts(id string) ([]domain.WorkflowScript, error) {
	if err := r.ensureRootNoSymlink(); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	scriptsRoot := r.ScriptsDir(id)
	if err := r.ensureNoSymlinkPath(scriptsRoot); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	canonicalScriptsRoot, err := projectpath.CanonicalWithinRoot(r.root, scriptsRoot)
	if err != nil {
		return nil, err
	}
	var scripts []domain.WorkflowScript
	if err := filepath.WalkDir(canonicalScriptsRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry == nil {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in workflow scripts: %s", path)
		}
		if _, err := projectpath.CanonicalWithinRoot(canonicalScriptsRoot, path); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular file not allowed in workflow scripts: %s", path)
		}
		rel, err := filepath.Rel(canonicalScriptsRoot, path)
		if err != nil {
			return err
		}
		script, err := workflowScript(canonicalScriptsRoot, rel)
		if err != nil {
			return err
		}
		scripts = append(scripts, script)
		return nil
	}); err != nil {
		return nil, err
	}
	sort.SliceStable(scripts, func(i, j int) bool {
		return scripts[i].Path < scripts[j].Path
	})
	return scripts, nil
}

func (r *Repository) readMetadata(id string) (workflowMetadata, error) {
	data, err := r.readRegularFile(r.metadataPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return workflowMetadata{}, ErrNotFound
		}
		return workflowMetadata{}, err
	}
	var meta workflowMetadata
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return workflowMetadata{}, err
	}
	meta.ID = workflowID(meta.ID)
	return meta, nil
}

func (r *Repository) readContent(id string) (string, error) {
	data, err := r.readRegularFile(r.workflowPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func (r *Repository) ensureRootNoSymlink() error {
	info, err := os.Lstat(r.root)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed for workflows root: %s", r.root)
	}
	return nil
}

func (r *Repository) ensureNoSymlinkPath(target string) error {
	rel, err := filepath.Rel(r.root, target)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("workflow path %q escapes repository root %q", target, r.root)
	}
	cur := r.root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in workflow storage: %s", cur)
		}
	}
	return nil
}

func (r *Repository) readRegularFile(target string) ([]byte, error) {
	if err := r.ensureRootNoSymlink(); err != nil {
		return nil, err
	}
	if err := r.ensureNoSymlinkPath(target); err != nil {
		return nil, err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("workflow path %q is not a regular file", target)
	}
	canonical, err := projectpath.CanonicalWithinRoot(r.root, target)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(canonical)
}

func (r *Repository) workflowPath(id string) string {
	return filepath.Join(r.root, workflowID(id), workflowFileName)
}

func (r *Repository) metadataPath(id string) string {
	return filepath.Join(r.root, workflowID(id), workflowMetaFileName)
}

func workflowScript(root, rel string) (domain.WorkflowScript, error) {
	path := filepath.Join(root, rel)
	info, err := os.Lstat(path)
	if err != nil {
		return domain.WorkflowScript{}, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return domain.WorkflowScript{}, fmt.Errorf("symlink not allowed in workflow scripts: %s", path)
	}
	if !info.Mode().IsRegular() {
		return domain.WorkflowScript{}, fmt.Errorf("non-regular file not allowed in workflow scripts: %s", path)
	}
	canonical, err := projectpath.CanonicalWithinRoot(root, path)
	if err != nil {
		return domain.WorkflowScript{}, err
	}
	data, err := os.ReadFile(canonical)
	if err != nil {
		return domain.WorkflowScript{}, err
	}
	sum := sha256.Sum256(data)
	return domain.WorkflowScript{
		Path:   filepath.ToSlash(rel),
		SHA256: hex.EncodeToString(sum[:]),
		Mode:   fmt.Sprintf("%#o", info.Mode().Perm()),
	}, nil
}

func renderWorkflowMetadata(workflow domain.Workflow) []byte {
	data, _ := yaml.Marshal(workflowToMetadata(workflow))
	return data
}

func workflowToMetadata(workflow domain.Workflow) workflowMetadata {
	return workflowMetadata{
		ID:         workflow.ID,
		Name:       strings.TrimSpace(workflow.Name),
		Summary:    strings.TrimSpace(workflow.Summary),
		RouteTerms: stringx.UniqueNonBlank(workflow.RouteTerms),
		CreatedAt:  formatWorkflowTime(workflow.CreatedAt),
		UpdatedAt:  formatWorkflowTime(workflow.UpdatedAt),
	}
}

func metadataToWorkflow(meta workflowMetadata) domain.Workflow {
	return domain.Workflow{
		ID:         workflowID(meta.ID),
		Name:       strings.TrimSpace(meta.Name),
		Summary:    strings.TrimSpace(meta.Summary),
		RouteTerms: stringx.UniqueNonBlank(meta.RouteTerms),
		CreatedAt:  parseWorkflowTime(meta.CreatedAt),
		UpdatedAt:  parseWorkflowTime(meta.UpdatedAt),
	}
}

func workflowID(value string) string {
	return runtimefiles.SafePart(value, "")
}

func parseWorkflowTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, value)
	return t
}

func formatWorkflowTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}
