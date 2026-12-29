package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	rulestore "github.com/silaswei-io/skills-seed/internal/infra/storage/rule"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

const (
	// maxEnclosingWorkspaceSearchDepth 限制单子项目独立生成时向上探测所属工作区根的最大父目录层数。
	maxEnclosingWorkspaceSearchDepth = 4
)

func (s *GeneratorService) loadRules(projected []domain.Rule) ([]domain.Rule, error) {
	var rules []domain.Rule
	if s.ruleRepo != nil {
		stored, err := s.ruleRepo.List()
		if err != nil {
			return nil, err
		}
		rules = append(rules, stored...)
	}
	rules = append(rules, projected...)
	seen := make(map[string]bool, len(rules))
	for _, rule := range rules {
		if seen[rule.ID] {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("GenerateRuleIDConflict", map[string]interface{}{"ID": rule.ID}))
		}
		seen[rule.ID] = true
	}
	return rules, nil
}

// resolveRuleReferencesAndExternalRoots 组合子项目本地规则引用与工作区根规则相对回链，并返回允许通过就绪审计的受控外部规则目录。
func (s *GeneratorService) resolveRuleReferencesAndExternalRoots(
	projectRoot, resolvedOutputPath string,
	localRules []domain.Rule,
	opts GenerateOptions,
) ([]RuleReference, []string, error) {
	refs := ruleReferences(localRules)
	seenIDs := make(map[string]bool, len(refs))
	for _, r := range refs {
		if r.ID != "" {
			seenIDs[r.ID] = true
		}
	}

	wsRules := opts.WorkspaceRules
	wsOutPath := strings.TrimSpace(opts.WorkspaceSkillOutputPath)
	wsProjPath := strings.TrimSpace(opts.WorkspaceProjectPath)
	if len(wsRules) == 0 && wsOutPath == "" && strings.TrimSpace(projectRoot) != "" {
		wsRules, wsOutPath, wsProjPath = s.discoverEnclosingWorkspaceRules(projectRoot)
	}
	if len(wsRules) == 0 || wsOutPath == "" {
		return refs, nil, nil
	}

	filtered := make([]domain.Rule, 0, len(wsRules))
	wsRulesDir := filepath.Join(wsOutPath, filepath.FromSlash(ruleoutput.RuleOutputDir()))
	for _, r := range wsRules {
		id := strings.TrimSpace(r.ID)
		if id == "" || seenIDs[id] {
			continue
		}
		// 仅回链已实际落盘在工作区根技能目录中的规则文件，杜绝产生断链。
		if info, err := os.Stat(filepath.Join(wsRulesDir, id+".md")); err != nil || !info.Mode().IsRegular() {
			continue
		}
		seenIDs[id] = true
		filtered = append(filtered, r)
	}
	if len(filtered) == 0 {
		return refs, nil, nil
	}

	backlinks, err := ruleoutput.WorkspaceBacklinkReferences(filtered, resolvedOutputPath, wsOutPath, wsProjPath)
	if err != nil {
		return nil, nil, err
	}
	for _, bl := range backlinks {
		refs = append(refs, RuleReference(bl))
	}
	return refs, []string{wsRulesDir}, nil
}

// DiscoverEnclosingWorkspaceRulesDir 探测包含当前单项目子仓的外层工作区根技能规则目录（rules），
// 供单项目 sync 质量体检审计复用来放行合法的工作区规则回链，与 resolveRuleReferencesAndExternalRoots 保持一致。
func DiscoverEnclosingWorkspaceRulesDir(projectRoot, locale string) string {
	if strings.TrimSpace(projectRoot) == "" {
		return ""
	}
	cleanChildRoot, err := filepath.Abs(filepath.Clean(projectRoot))
	if err != nil {
		return ""
	}
	canonChildRoot := canonicalizeRulePath(cleanChildRoot)
	if strings.TrimSpace(locale) == "" {
		locale = config.DefaultToolLocale
	}

	cur := cleanChildRoot
	for depth := 0; depth < maxEnclosingWorkspaceSearchDepth; depth++ {
		parent := filepath.Dir(cur)
		if parent == cur || parent == "" {
			break
		}
		cur = parent
		wsSeedDir := filepath.Join(cur, ".skills-seed")
		wsCfgFile := filepath.Join(wsSeedDir, "config.yaml")
		if info, statErr := os.Stat(wsCfgFile); statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		wsCfgRepo, cfgErr := config.NewRepository(wsSeedDir, locale)
		if cfgErr != nil || wsCfgRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
			continue
		}
		matched := false
		for _, proj := range wsCfgRepo.GetWorkspaceConfig().Projects {
			resolvedProjRoot, resolveErr := workspacediscovery.ResolveProjectRoot(cur, proj)
			if resolveErr == nil && (filepath.Clean(resolvedProjRoot) == cleanChildRoot || canonicalizeRulePath(resolvedProjRoot) == canonChildRoot) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		wsName := strings.TrimSpace(wsCfgRepo.GetProjectConfig().Name)
		if wsName == "" {
			wsName = "workspace"
		}
		wsSkillName := skillgen.ConfiguredSkillName(config.ProjectConfig{Name: wsName, Mode: domain.ModeWorkspace}, wsCfgRepo.GetSkillsConfig())
		configuredOut, outErr := projectpath.ConfiguredSkillOutput(cur, wsCfgRepo)
		if outErr != nil {
			return ""
		}
		wsSkillOut := filepath.Join(filepath.Dir(configuredOut), wsSkillName)
		wsRulesDir := filepath.Join(wsSkillOut, filepath.FromSlash(ruleoutput.RuleOutputDir()))
		if info, statErr := os.Stat(wsRulesDir); statErr == nil && info.IsDir() {
			return wsRulesDir
		}
		fallbackRulesDir := filepath.Join(configuredOut, filepath.FromSlash(ruleoutput.RuleOutputDir()))
		if info, statErr := os.Stat(fallbackRulesDir); statErr == nil && info.IsDir() {
			return fallbackRulesDir
		}
		return ""
	}
	return ""
}

// discoverEnclosingWorkspaceRules 在单子项目目录直接触发生成时自动探测外层工作区适用规则及其根技能输出目录。
func (s *GeneratorService) discoverEnclosingWorkspaceRules(projectRoot string) ([]domain.Rule, string, string) {
	cleanChildRoot, err := filepath.Abs(filepath.Clean(projectRoot))
	if err != nil {
		return nil, "", ""
	}
	canonChildRoot := canonicalizeRulePath(cleanChildRoot)
	locale := config.DefaultToolLocale
	if s.configRepo != nil {
		locale = s.configRepo.GetToolLocale()
	}

	cur := cleanChildRoot
	for depth := 0; depth < maxEnclosingWorkspaceSearchDepth; depth++ {
		parent := filepath.Dir(cur)
		if parent == cur || parent == "" {
			break
		}
		cur = parent
		wsSeedDir := filepath.Join(cur, ".skills-seed")
		wsCfgFile := filepath.Join(wsSeedDir, "config.yaml")
		if info, statErr := os.Stat(wsCfgFile); statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		wsCfgRepo, cfgErr := config.NewRepository(wsSeedDir, locale)
		if cfgErr != nil || wsCfgRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
			continue
		}
		var matched *config.WorkspaceProjectConfig
		for _, proj := range wsCfgRepo.GetWorkspaceConfig().Projects {
			resolvedProjRoot, resolveErr := workspacediscovery.ResolveProjectRoot(cur, proj)
			if resolveErr == nil && (filepath.Clean(resolvedProjRoot) == cleanChildRoot || canonicalizeRulePath(resolvedProjRoot) == canonChildRoot) {
				cp := proj
				matched = &cp
				break
			}
		}
		if matched == nil {
			continue
		}
		allRules, listErr := rulestore.NewRepository(wsSeedDir).List()
		if listErr != nil || len(allRules) == 0 {
			return nil, "", ""
		}
		applicable := ruleoutput.ApplicableToProject(allRules, matched.ID, matched.Path)
		if len(applicable) == 0 {
			return nil, "", ""
		}
		wsName := strings.TrimSpace(wsCfgRepo.GetProjectConfig().Name)
		if wsName == "" {
			wsName = "workspace"
		}
		wsSkillName := skillgen.ConfiguredSkillName(config.ProjectConfig{Name: wsName, Mode: domain.ModeWorkspace}, wsCfgRepo.GetSkillsConfig())
		configuredOut, outErr := projectpath.ConfiguredSkillOutput(cur, wsCfgRepo)
		if outErr != nil {
			return nil, "", ""
		}
		wsSkillOut := filepath.Join(filepath.Dir(configuredOut), wsSkillName)
		if info, statErr := os.Stat(filepath.Join(wsSkillOut, filepath.FromSlash(ruleoutput.RuleOutputDir()))); statErr != nil || !info.IsDir() {
			if cfgInfo, cfgStatErr := os.Stat(filepath.Join(configuredOut, filepath.FromSlash(ruleoutput.RuleOutputDir()))); cfgStatErr == nil && cfgInfo.IsDir() {
				wsSkillOut = configuredOut
			}
		}
		return applicable, wsSkillOut, matched.Path
	}
	return nil, "", ""
}

func canonicalizeRulePath(path string) string {
	cleaned := filepath.Clean(path)
	if eval, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(eval)
	}
	return cleaned
}

func ruleReferences(rules []domain.Rule) []RuleReference {
	refs := ruleoutput.References(rules)
	out := make([]RuleReference, 0, len(refs))
	for _, ref := range refs {
		out = append(out, RuleReference(ref))
	}
	return out
}

// RuleReferences 把规则转换为工作区模板可用的路由引用。
func RuleReferences(rules []domain.Rule) []RuleReference { return ruleReferences(rules) }

func writeRuleOutputs(rules []domain.Rule, outputPath string) error {
	return ruleoutput.Write(rules, outputPath)
}
