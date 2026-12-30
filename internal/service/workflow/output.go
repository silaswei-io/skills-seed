package workflow

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	skilltemplates "github.com/silaswei-io/skills-seed/internal/templates/skills"
)

const (
	workflowOutputDirName = "workflows"
	scriptOutputDirName   = "scripts"
)

// Reference 描述生成 skill 中可引用的工作流文档。
type Reference struct {
	ID          string
	Name        string
	Path        string
	Description string
	Summary     string
	RouteTerms  []string
}

// LoadReferences 读取当前目标的工作流引用。
func LoadReferences(repo domain.WorkflowRepository, locale string) ([]Reference, error) {
	if repo == nil {
		return nil, nil
	}
	workflows, err := repo.List()
	if err != nil {
		return nil, err
	}
	refs := make([]Reference, 0, len(workflows))
	for _, workflow := range workflows {
		if strings.TrimSpace(workflow.ID) == "" {
			continue
		}
		refs = append(refs, Reference{
			ID:          workflow.ID,
			Name:        workflowDisplayName(workflow),
			Path:        workflowReferencePath(workflow.ID),
			Description: Summary(workflow, locale),
			Summary:     strings.TrimSpace(workflow.Summary),
			RouteTerms:  append([]string(nil), workflow.RouteTerms...),
		})
	}
	return refs, nil
}

type workflowRootProvider interface {
	Root() string
}

// Write 把 .skills-seed/workflows 确定性复制到生成的 skill 目录。
func Write(repo domain.WorkflowRepository, outputPath, locale string) error {
	if repo == nil {
		return nil
	}
	workflows, err := repo.List()
	if err != nil {
		return err
	}
	workflowsDir := filepath.Join(outputPath, workflowOutputDirName)
	scriptsRoot := workflowScriptsOutputRoot(outputPath)
	if err := os.RemoveAll(workflowsDir); err != nil {
		return err
	}
	if err := os.RemoveAll(scriptsRoot); err != nil {
		return err
	}
	if len(workflows) == 0 {
		return nil
	}
	if err := os.MkdirAll(workflowsDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(scriptsRoot, 0755); err != nil {
		return err
	}
	var authWorkflowsRoot string
	if provider, ok := repo.(workflowRootProvider); ok {
		authWorkflowsRoot = provider.Root()
	}
	for _, workflow := range workflows {
		if strings.TrimSpace(workflow.ID) == "" {
			continue
		}
		content, err := renderWorkflowOutput(workflow, locale)
		if err != nil {
			return err
		}
		if err := fileio.WriteFileAtomic(workflowOutputPath(outputPath, workflow.ID), []byte(content), 0644); err != nil {
			return err
		}
		srcDir := repo.ScriptsDir(workflow.ID)
		workflowsRoot := authWorkflowsRoot
		if strings.TrimSpace(workflowsRoot) == "" && strings.TrimSpace(srcDir) != "" {
			workflowsRoot = filepath.Dir(filepath.Dir(filepath.Clean(srcDir)))
		}
		if err := copyWorkflowScripts(workflowsRoot, srcDir, workflowScriptOutputDir(outputPath, workflow.ID)); err != nil {
			return err
		}
	}
	return nil
}

type workflowOutputTemplateData struct {
	Title   string
	Summary string
	Content string
	Scripts []string
}

func renderWorkflowOutput(workflow domain.Workflow, locale string) (string, error) {
	data := workflowOutputTemplateData{
		Title:   workflowDisplayName(workflow),
		Summary: Summary(workflow, locale),
		Content: strings.TrimSpace(workflow.Content),
	}
	for _, script := range workflow.Scripts {
		if strings.TrimSpace(script.Path) == "" {
			continue
		}
		data.Scripts = append(data.Scripts, workflowScriptReferencePath(workflow.ID, script.Path))
	}
	return skilltemplates.NewLoader(locale).RenderRelative("shared/workflow-reference", data)
}

func copyWorkflowScripts(workflowsRoot, srcDir, dstDir string) error {
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	if strings.TrimSpace(workflowsRoot) == "" {
		return fmt.Errorf("workflows root is empty")
	}
	if rootInfo, err := os.Lstat(workflowsRoot); err == nil {
		if rootInfo.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed for workflows root: %s", workflowsRoot)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := ensureNoSymlinkBetween(workflowsRoot, srcDir); err != nil {
		if os.IsNotExist(err) {
			return os.MkdirAll(dstDir, 0755)
		}
		return err
	}
	srcInfo, err := os.Lstat(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return os.MkdirAll(dstDir, 0755)
		}
		return err
	}
	if srcInfo.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed for workflow scripts directory: %s", srcDir)
	}
	if !srcInfo.IsDir() {
		return fmt.Errorf("workflow scripts path is not a directory: %s", srcDir)
	}
	canonicalSrcDir, err := projectpath.CanonicalWithinRoot(workflowsRoot, srcDir)
	if err != nil {
		return err
	}
	return filepath.WalkDir(canonicalSrcDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry == nil {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed in workflow scripts: %s", path)
		}
		if _, err := projectpath.CanonicalWithinRoot(workflowsRoot, path); err != nil {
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
		target := filepath.Join(dstDir, rel)
		if _, err := projectpath.CanonicalWithinRoot(dstDir, target); err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular file not allowed in workflow scripts: %s", path)
		}
		return copyFile(canonicalPath, target)
	})
}

func ensureNoSymlinkBetween(root, target string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(filepath.Clean(absRoot), filepath.Clean(absTarget))
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("workflow scripts path %q escapes workflows root %q", target, root)
	}
	cur := filepath.Clean(absRoot)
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
			return fmt.Errorf("symlink not allowed in workflow scripts path: %s", cur)
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	linfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if linfo.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlink not allowed: %s", src)
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", src)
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
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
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
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func workflowDisplayName(workflow domain.Workflow) string {
	if strings.TrimSpace(workflow.Name) != "" {
		return strings.TrimSpace(workflow.Name)
	}
	return workflow.ID
}

// Summary 从标准工作流内容中提取适合列表展示和候选匹配的简短摘要。
func Summary(workflow domain.Workflow, locale string) string {
	if summary := strings.TrimSpace(workflow.Summary); summary != "" {
		return summary
	}
	if description := summarizedWorkflowDescription(workflow.Content, locale); description != "" {
		return description
	}
	return ""
}

func summarizedWorkflowDescription(content, locale string) string {
	lines := strings.Split(content, "\n")
	for _, heading := range workflowSummaryHeadingCandidates(locale) {
		if description := firstContentAfterHeading(lines, heading); description != "" {
			return truncateDescription(description, 120)
		}
	}
	for _, line := range lines {
		if description := normalizedContentLine(line); description != "" {
			return truncateDescription(description, 120)
		}
	}
	return ""
}

func isMarkdownFence(line string) bool {
	return strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
}

func workflowSummaryHeadingCandidates(locale string) []string {
	raw := localized(locale, "WorkflowOutputSummaryHeadingCandidates")
	parts := strings.Split(raw, "|")
	headings := make([]string, 0, len(parts))
	for _, part := range parts {
		if heading := normalizeHeading(part); heading != "" {
			headings = append(headings, heading)
		}
	}
	return headings
}

func firstContentAfterHeading(lines []string, heading string) string {
	for i, line := range lines {
		if normalizeHeading(line) != heading {
			continue
		}
		for _, candidate := range lines[i+1:] {
			if normalized := normalizedContentLine(candidate); normalized != "" {
				return normalized
			}
		}
	}
	return ""
}

func normalizeHeading(line string) string {
	line = strings.TrimSpace(line)
	line = strings.TrimLeft(line, "#")
	line = strings.TrimSpace(line)
	line = strings.TrimSuffix(line, "：")
	line = strings.TrimSuffix(line, ":")
	return strings.TrimSpace(line)
}

func normalizedContentLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") || isMarkdownFence(line) {
		return ""
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
	line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
	line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
	if isWorkflowLabelLine(line) {
		return ""
	}
	return strings.TrimSpace(line)
}

func isWorkflowLabelLine(line string) bool {
	line = strings.TrimSpace(line)
	return len([]rune(line)) <= 40 && (strings.HasSuffix(line, ":") || strings.HasSuffix(line, "："))
}

func truncateDescription(content string, limit int) string {
	runes := []rune(strings.TrimSpace(content))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "..."
}

func workflowReferencePath(id string) string {
	return "./" + filepath.ToSlash(filepath.Join(workflowOutputDirName, id+".md"))
}

func workflowOutputPath(outputPath, id string) string {
	return filepath.Join(outputPath, workflowOutputDirName, id+".md")
}

func workflowScriptsOutputRoot(outputPath string) string {
	return filepath.Join(outputPath, scriptOutputDirName, workflowOutputDirName)
}

func workflowScriptOutputDir(outputPath, id string) string {
	return filepath.Join(workflowScriptsOutputRoot(outputPath), id)
}

func workflowScriptReferencePath(id, scriptPath string) string {
	return "../" + filepath.ToSlash(filepath.Join(scriptOutputDirName, workflowOutputDirName, id, scriptPath))
}

func localized(locale, key string) string {
	return i18n.GetForLocale(locale, key)
}
