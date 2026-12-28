package config

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
)

// skillsNamePattern 限制名称为小写字母、数字和单个连字符组成的安全目录名。
var skillsNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidateSkillsName 校验显式 Skill 名称；空值表示使用项目默认名。
func ValidateSkillsName(name string) error {
	if name == "" {
		return nil
	}
	if len(name) > 64 || !skillsNamePattern.MatchString(name) {
		return fmt.Errorf("skills.name: %s", i18n.Get("SkillsNameInvalid"))
	}
	return nil
}

// ValidateSkillsDir 校验主输出基目录（空值允许并回退默认 .agents/skills），严禁绝对路径、~ 或 ../ 逃逸。
func ValidateSkillsDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	return ValidateSkillsRelativeDir("skills.dir", dir)
}

// ValidateSkillsLinks 校验镜像软链基目录列表，严禁空项、绝对路径、~ 或 ../ 逃逸。
func ValidateSkillsLinks(links []string) error {
	for _, raw := range links {
		if strings.TrimSpace(raw) == "" {
			return fmt.Errorf("skills.links: %s", i18n.Get("SkillsLinkInvalid"))
		}
		if err := ValidateSkillsRelativeDir("skills.links", raw); err != nil {
			return err
		}
	}
	return nil
}

// ValidateSkillsRelativeDir 校验配置中的相对技能目录路径不越出仓库根目录。
func ValidateSkillsRelativeDir(field, raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
	}
	// 拦截 ~ 展开路径、POSIX 绝对路径与 Windows 盘符/UNC 路径。
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || isWindowsDrivePath(trimmed) {
		return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
	}

	slash := strings.ReplaceAll(trimmed, `\`, "/")
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
		}
	}
	cleaned := path.Clean(slash)
	if cleaned == "." || cleaned == "/" || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("%s: %s", field, i18n.Get("SkillsDirInvalid"))
	}
	return nil
}

func isWindowsDrivePath(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// CleanSkillsRelativePath 清洗相对技能目录配置并保留非法遍历片段，以便后续校验准确拦截。
func CleanSkillsRelativePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	slash := strings.ReplaceAll(trimmed, `\`, "/")
	// 保留 ~、绝对路径和含 .. 的输入，交由校验逻辑显式报错。
	if slash == "~" || strings.HasPrefix(slash, "~/") || strings.HasPrefix(slash, "/") || isWindowsDrivePath(slash) {
		return trimmed
	}
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return strings.TrimRight(slash, "/")
		}
	}
	cleaned := path.Clean(slash)
	if cleaned == "." {
		return "."
	}
	return strings.TrimPrefix(cleaned, "./")
}

// ConfiguredSkillName 统一解析入口、输出目录和工作区路由使用的 Skill 名称。
func ConfiguredSkillName(project ProjectConfig, skills SkillsConfig) string {
	if skills.Name != "" {
		return skills.Name
	}
	if project.Mode == domain.ModeWorkspace {
		return GeneratedWorkspaceSkillName(project.Name)
	}
	return GeneratedSkillName(project.Name)
}

// GeneratedSkillName 把项目名规整为 skills-seed 生成 skill 使用的稳定目录名。
func GeneratedSkillName(projectName string) string {
	var b strings.Builder
	previousHyphen := false
	for _, r := range strings.ToLower(projectName) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			previousHyphen = false
			continue
		}
		if !previousHyphen {
			b.WriteRune('-')
			previousHyphen = true
		}
	}

	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = "project"
	}
	if !strings.HasSuffix(name, "-dev") {
		name += "-dev"
	}
	return name
}

// GeneratedWorkspaceSkillName 把工作区名规整为根 workspace skill 使用的稳定目录名。
func GeneratedWorkspaceSkillName(workspaceName string) string {
	name := GeneratedSkillName(workspaceName)
	if strings.HasSuffix(name, "-workspace-dev") {
		return name
	}
	if strings.HasSuffix(name, "-dev") {
		base := strings.TrimSuffix(name, "-dev")
		if strings.HasSuffix(base, "-workspace") {
			return base + "-dev"
		}
		return base + "-workspace-dev"
	}
	return name + "-workspace-dev"
}
