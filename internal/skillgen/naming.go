package skillgen

import (
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

// ConfiguredSkillName 统一解析入口、输出目录和工作区路由使用的 Skill 名称。
func ConfiguredSkillName(project config.ProjectConfig, skills config.SkillsConfig) string {
	return config.ConfiguredSkillName(project, skills)
}

// GeneratedSkillName 把项目名规整为 skills-seed 生成 skill 使用的稳定目录名。
func GeneratedSkillName(projectName string) string {
	return config.GeneratedSkillName(projectName)
}

// GeneratedWorkspaceSkillName 把工作区名规整为根 workspace skill 使用的稳定目录名。
func GeneratedWorkspaceSkillName(workspaceName string) string {
	return config.GeneratedWorkspaceSkillName(workspaceName)
}
