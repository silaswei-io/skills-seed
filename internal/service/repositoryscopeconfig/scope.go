// Package repositoryscopeconfig 将项目配置编译为仓库知识采集范围。
package repositoryscopeconfig

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/gitignore"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/repositoryscope"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

// KnowledgeScope 将项目配置编译为知识采集范围。
func KnowledgeScope(configRepo config.Reader, projectRoot string) repositoryscope.Scope {
	excludes := KnowledgeExcludes(configRepo, projectRoot)
	if configRepo == nil || !configRepo.GetExcludeConfig().GitIgnore {
		return repositoryscope.New(excludes)
	}
	matcher, err := gitignore.NewMatcher(context.Background(), projectRoot)
	if err != nil {
		return repositoryscope.New(excludes)
	}
	return repositoryscope.NewWithGitIgnore(excludes, matcher)
}

// DefaultKnowledgeScope 返回使用默认配置的独立源码发现范围。
func DefaultKnowledgeScope() repositoryscope.Scope {
	return repositoryscope.New(config.LearnExcludePatterns(config.DefaultExcludePatterns(), nil))
}

// KnowledgeExcludes 合并配置排除规则、工作区子项目目录和已生成 Skills 输出目录。
func KnowledgeExcludes(configRepo config.Reader, projectRoot string) []string {
	var excludes []string
	if configRepo != nil {
		excludes = append(excludes, configRepo.GetExclude()...)
	}
	dirExcludes := append([]string(nil), GeneratedSkillDirs(configRepo, projectRoot)...)
	dirExcludes = append(dirExcludes, WorkspaceProjectDirs(configRepo, projectRoot)...)
	return config.LearnExcludePatterns(excludes, dirExcludes)
}

// WorkspaceProjectDirs 返回工作区配置声明的子项目相对目录，供根级扫描自动排除。
func WorkspaceProjectDirs(configRepo config.Reader, projectRoot string) []string {
	if configRepo == nil {
		return nil
	}
	projects := configRepo.GetWorkspaceConfig().Projects
	if len(projects) == 0 {
		return nil
	}
	configuredRoot := strings.TrimSpace(configRepo.GetProjectConfig().RootPath)
	if configuredRoot != "" && strings.TrimSpace(projectRoot) != "" && !sameDirectoryPath(configuredRoot, projectRoot) {
		return nil
	}
	dirs := make([]string, 0, len(projects))
	for _, project := range projects {
		rel := normalizeWorkspaceSubprojectDir(projectRoot, project.Path)
		if rel != "" {
			dirs = append(dirs, rel)
		}
	}
	sort.Strings(dirs)
	return stringx.UniqueNonEmpty(dirs)
}

func sameDirectoryPath(left, right string) bool {
	leftAbs, err := filepath.Abs(filepath.Clean(left))
	if err != nil {
		return filepath.Clean(left) == filepath.Clean(right)
	}
	rightAbs, err := filepath.Abs(filepath.Clean(right))
	if err != nil {
		return filepath.Clean(left) == filepath.Clean(right)
	}
	if leftResolved, err := filepath.EvalSymlinks(leftAbs); err == nil {
		leftAbs = leftResolved
	}
	if rightResolved, err := filepath.EvalSymlinks(rightAbs); err == nil {
		rightAbs = rightResolved
	}
	return leftAbs == rightAbs
}

func normalizeWorkspaceSubprojectDir(projectRoot, rawPath string) string {
	cleaned := strings.TrimSpace(rawPath)
	if cleaned == "" {
		return ""
	}
	if strings.TrimSpace(projectRoot) != "" {
		rootAbs, err := filepath.Abs(filepath.Clean(projectRoot))
		if err == nil {
			target := cleaned
			if !filepath.IsAbs(target) {
				target = filepath.Join(rootAbs, filepath.FromSlash(cleaned))
			}
			if targetAbs, err := filepath.Abs(filepath.Clean(target)); err == nil {
				if rel, err := filepath.Rel(rootAbs, targetAbs); err == nil {
					rel = strings.Trim(filepath.ToSlash(filepath.Clean(rel)), "/")
					if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
						return ""
					}
					return rel
				}
			}
		}
	}
	rel := strings.Trim(filepath.ToSlash(filepath.Clean(cleaned)), "/")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(cleaned) {
		return ""
	}
	return rel
}

// GeneratedSkillDirs 返回当前项目及子项目配置声明的 Skills 主目录、软链镜像目录与输出目录（防扫描器自扫技能目录）。
func GeneratedSkillDirs(configRepo config.Reader, projectRoot string) []string {
	dirs := make([]string, 0)
	readers := []config.Reader{}
	if configRepo != nil {
		readers = append(readers, configRepo)
	}
	childSeedPath := filepath.Join(projectRoot, ".skills-seed")
	if _, err := os.Stat(filepath.Join(childSeedPath, "config.yaml")); err == nil {
		if childRepo, err := config.NewRepository(childSeedPath, ""); err == nil {
			readers = append(readers, childRepo)
		}
	}
	addCandidate := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		resolved, err := projectpath.ResolveOutput(projectRoot, candidate)
		if err != nil {
			return
		}
		rel, err := filepath.Rel(projectRoot, resolved)
		if err != nil {
			return
		}
		relSlash := filepath.ToSlash(filepath.Clean(rel))
		if relSlash == "" || relSlash == "." || relSlash == ".." || strings.HasPrefix(relSlash, "../") {
			return
		}
		dirs = append(dirs, relSlash)
	}
	for _, reader := range readers {
		addCandidate(reader.GetEffectiveSkillsDir())
		addCandidate(reader.GetEffectiveSkillsPath())
		for _, linkDir := range reader.GetEffectiveSkillsLinks() {
			addCandidate(linkDir)
		}
		for _, outputPath := range reader.GetSkillsConfig().Paths {
			addCandidate(outputPath)
		}
	}
	sort.Strings(dirs)
	return stringx.UniqueNonEmpty(dirs)
}
