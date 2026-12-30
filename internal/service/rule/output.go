package rule

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

const ruleOutputDir = "rules"

// Reference 描述生成 Skill 中可引用的规则文档。
type Reference struct {
	ID               string
	Name             string
	Path             string
	Summary          string
	RouteTerms       []string
	AffectedProjects []string
	Paths            []string
}

// References 返回规则入口所需的简短路由信息。
func References(rules []domain.Rule) []Reference {
	refs := make([]Reference, 0, len(rules))
	for _, rule := range rules {
		if strings.TrimSpace(rule.ID) == "" {
			continue
		}
		name := strings.TrimSpace(rule.Name)
		if name == "" {
			name = rule.ID
		}
		refs = append(refs, Reference{
			ID:               rule.ID,
			Name:             name,
			Path:             "./" + filepath.ToSlash(filepath.Join(ruleOutputDir, rule.ID+".md")),
			Summary:          strings.TrimSpace(rule.Summary),
			RouteTerms:       append([]string(nil), rule.RouteTerms...),
			AffectedProjects: append([]string(nil), rule.AffectedProjects...),
			Paths:            append([]string(nil), rule.Paths...),
		})
	}
	return refs
}

// Write 把规则原文确定性写入生成的 Skill（通常用于隔离 staging 目录）。
func Write(rules []domain.Rule, outputPath string) error {
	dir := filepath.Join(outputPath, filepath.FromSlash(ruleOutputDir))
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.ID) == "" {
			continue
		}
		content := strings.TrimSpace(rule.Content) + "\n"
		if err := fileio.WriteFileAtomic(filepath.Join(dir, rule.ID+".md"), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// SyncManaged 以非破坏性方式同步线上 Skill 目录的 rules/ 子目录：
// 仅写入当前规则并清理 managedFiles 中登记的已过期受管规则文件，绝不删除用户在 rules/ 下自建的非受管文件。
func SyncManaged(rules []domain.Rule, outputPath string, managedFiles []string) error {
	dir := filepath.Join(outputPath, filepath.FromSlash(ruleOutputDir))
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed for rule output directory: %s", dir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(outputPath, dir); err != nil {
		return err
	}

	expected := make(map[string]string, len(rules))
	for _, rule := range rules {
		id := strings.TrimSpace(rule.ID)
		if id == "" {
			continue
		}
		expected[id+".md"] = strings.TrimSpace(rule.Content) + "\n"
	}

	if len(expected) > 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for fileName, content := range expected {
			target := filepath.Join(dir, fileName)
			if info, err := os.Lstat(target); err == nil && info.Mode()&fs.ModeSymlink != 0 {
				return fmt.Errorf("symlink not allowed for rule output file: %s", target)
			}
			if _, err := projectpath.CanonicalWithinRoot(dir, target); err != nil {
				return err
			}
			if err := fileio.WriteFileAtomic(target, []byte(content), 0o644); err != nil {
				return err
			}
		}
	}

	prefix := filepath.ToSlash(ruleOutputDir) + "/"
	for _, relPath := range managedFiles {
		cleaned := filepath.ToSlash(filepath.Clean(strings.TrimSpace(relPath)))
		if !strings.HasPrefix(cleaned, prefix) {
			continue
		}
		relInRules := strings.TrimPrefix(cleaned, prefix)
		if relInRules == "" || strings.Contains(relInRules, "/") {
			continue
		}
		if _, keep := expected[relInRules]; keep {
			continue
		}
		target := filepath.Join(dir, relInRules)
		if _, err := projectpath.CanonicalWithinRoot(dir, target); err != nil {
			continue
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	if len(expected) == 0 {
		if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
			_ = os.Remove(dir)
		}
	}
	return nil
}

// RuleOutputDir 返回规则投影目录名。
func RuleOutputDir() string {
	return ruleOutputDir
}

// WorkspaceBacklinkReferences 为命中工作区级规则作用域的子项目生成指回根工作区技能 rules/*.md 的相对引用。
func WorkspaceBacklinkReferences(rules []domain.Rule, childSkillOutputPath, workspaceSkillOutputPath, childProjectPath string) ([]Reference, error) {
	if len(rules) == 0 || strings.TrimSpace(childSkillOutputPath) == "" || strings.TrimSpace(workspaceSkillOutputPath) == "" {
		return nil, nil
	}
	absChildOut, err := filepath.Abs(filepath.Clean(childSkillOutputPath))
	if err != nil {
		return nil, err
	}
	absWsRulesDir, err := filepath.Abs(filepath.Join(filepath.Clean(workspaceSkillOutputPath), filepath.FromSlash(ruleOutputDir)))
	if err != nil {
		return nil, err
	}

	refs := make([]Reference, 0, len(rules))
	for _, rule := range rules {
		id := strings.TrimSpace(rule.ID)
		if id == "" {
			continue
		}
		targetFile := filepath.Join(absWsRulesDir, id+".md")
		relPath, err := filepath.Rel(absChildOut, targetFile)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(rule.Name)
		if name == "" {
			name = id
		}
		refs = append(refs, Reference{
			ID:               id,
			Name:             name,
			Path:             filepath.ToSlash(relPath),
			Summary:          strings.TrimSpace(rule.Summary),
			RouteTerms:       append([]string(nil), rule.RouteTerms...),
			AffectedProjects: append([]string(nil), rule.AffectedProjects...),
			Paths:            scopePathsToChildProject(rule.Paths, childProjectPath),
		})
	}
	return refs, nil
}

// scopePathsToChildProject 将工作区根相对路径收敛为当前子项目内的相对路径；若覆盖整个子项目则返回 nil（表示全项目适用）。
func scopePathsToChildProject(paths []string, childProjectPath string) []string {
	if len(paths) == 0 {
		return nil
	}
	cleanChild := normalizeRuleScopePath(childProjectPath)
	if cleanChild == "" {
		return append([]string(nil), paths...)
	}

	scoped := make([]string, 0, len(paths))
	matchedChildPrefix := false
	coversEntireChild := false
	for _, raw := range paths {
		cleaned := normalizeRuleScopePath(raw)
		if cleaned == "" {
			continue
		}
		if cleaned == "**" || cleaned == "*" || cleaned == cleanChild || cleaned == cleanChild+"/**" {
			matchedChildPrefix = true
			coversEntireChild = true
			continue
		}
		if strings.HasSuffix(cleaned, "/**") {
			base := strings.TrimSuffix(cleaned, "/**")
			if base == "" || cleanChild == base || strings.HasPrefix(cleanChild, base+"/") {
				matchedChildPrefix = true
				coversEntireChild = true
				continue
			}
		}
		if strings.HasPrefix(cleaned, cleanChild+"/") {
			matchedChildPrefix = true
			sub := strings.Trim(strings.TrimPrefix(cleaned, cleanChild+"/"), "/")
			if sub == "" || sub == "**" {
				coversEntireChild = true
			} else {
				scoped = append(scoped, sub)
			}
			continue
		}
		if sub, coversAll, ok := matchGlobRelativeToProject(cleaned, cleanChild); ok {
			matchedChildPrefix = true
			if coversAll {
				coversEntireChild = true
			} else if sub != "" {
				scoped = append(scoped, sub)
			}
		}
	}
	if coversEntireChild {
		return nil
	}
	if matchedChildPrefix {
		return scoped
	}
	return append([]string(nil), paths...)
}

var genericProjectRouteTermStopwords = map[string]bool{
	"api": true, "app": true, "apps": true, "web": true, "ui": true, "ux": true,
	"doc": true, "docs": true, "test": true, "tests": true, "cli": true, "sdk": true,
	"agent": true, "admin": true, "core": true, "lib": true, "libs": true,
	"common": true, "shared": true, "server": true, "client": true, "service": true,
	"services": true, "config": true, "model": true, "models": true, "logic": true,
	"handler": true, "utils": true, "scripts": true, "templates": true, "template": true,
	"plugins": true, "plugin": true, "system": true, "internal": true, "pkg": true,
	"src": true, "cmd": true, "bin": true, "build": true, "deploy": true,
}

// ApplicableToProject 返回适用于指定工作区子项目的根规则。
// 支持：1) 空范围全局规则（AffectedProjects 与 Paths 均为空）；2) AffectedProjects 通配/大小写/连字符与下划线映射；
// 3) Paths 的 ./ 前缀、父目录通配（如 libs/**）与段级 glob 命中；4) RouteTerms 中对非泛化项目标识的精确点名。
func ApplicableToProject(rules []domain.Rule, projectID, projectPath string) []domain.Rule {
	var out []domain.Rule
	for _, rule := range rules {
		if isGlobalWorkspaceRule(rule) ||
			projectMatchesAffected(rule.AffectedProjects, projectID, projectPath) ||
			pathTargetsProject(rule.Paths, projectPath) ||
			routeTermsTargetProject(rule.RouteTerms, projectID, projectPath) {
			out = append(out, rule)
		}
	}
	return out
}

func isGlobalWorkspaceRule(rule domain.Rule) bool {
	return len(rule.AffectedProjects) == 0 && len(rule.Paths) == 0
}

func projectMatchesAffected(affected []string, projectID, projectPath string) bool {
	if len(affected) == 0 {
		return false
	}
	idNorm := normalizeProjectToken(projectID)
	pathNorm := normalizeRuleScopePath(projectPath)
	pathBaseNorm := ""
	if pathNorm != "" {
		pathBaseNorm = normalizeProjectToken(filepath.Base(pathNorm))
	}
	idCanonical := canonicalProjectAlias(idNorm)
	pathCanonical := canonicalProjectAlias(pathBaseNorm)

	for _, raw := range affected {
		val := strings.TrimSpace(raw)
		if val == "" {
			continue
		}
		if val == "*" || strings.EqualFold(val, "all") {
			return true
		}
		norm := normalizeProjectToken(val)
		if idNorm != "" && norm == idNorm {
			return true
		}
		if pathNorm != "" && strings.EqualFold(normalizeRuleScopePath(val), pathNorm) {
			return true
		}
		if pathBaseNorm != "" && norm == pathBaseNorm {
			return true
		}
		alias := canonicalProjectAlias(norm)
		if alias != "" && (alias == idCanonical || (pathCanonical != "" && alias == pathCanonical)) {
			return true
		}
	}
	return false
}

func routeTermsTargetProject(routeTerms []string, projectID, projectPath string) bool {
	if len(routeTerms) == 0 {
		return false
	}
	candidates := make([]string, 0, 2)
	addCandidate := func(raw string) {
		norm := normalizeProjectToken(raw)
		if norm == "" || len(norm) < 3 {
			return
		}
		// 仅允许非泛化的单段标识或含连字符/下划线/路径分隔符的具名标识，避免通用词误命中无关子仓。
		if !strings.ContainsAny(norm, "-_/") && genericProjectRouteTermStopwords[norm] {
			return
		}
		candidates = append(candidates, norm)
	}
	addCandidate(projectID)
	normPath := normalizeRuleScopePath(projectPath)
	if normPath != "" && !strings.EqualFold(normPath, strings.TrimSpace(projectID)) {
		addCandidate(normPath)
		if base := filepath.Base(normPath); base != normPath {
			addCandidate(base)
		}
	}
	if len(candidates) == 0 {
		return false
	}
	for _, rawTerm := range routeTerms {
		term := normalizeProjectToken(normalizeRuleScopePath(rawTerm))
		if term == "" || strings.ContainsAny(term, "*?") {
			continue
		}
		for _, cand := range candidates {
			if term == cand {
				return true
			}
		}
	}
	return false
}

func pathTargetsProject(paths []string, projectPath string) bool {
	cleanProject := normalizeRuleScopePath(projectPath)
	if cleanProject == "" {
		return false
	}
	for _, raw := range paths {
		p := normalizeRuleScopePath(raw)
		if p == "" {
			continue
		}
		if p == "**" || p == "*" || p == cleanProject || strings.HasPrefix(p, cleanProject+"/") {
			return true
		}
		if strings.HasSuffix(p, "/**") {
			base := strings.TrimSuffix(p, "/**")
			if base == "" || cleanProject == base || strings.HasPrefix(cleanProject, base+"/") {
				return true
			}
		}
		if strings.HasSuffix(p, "/*") {
			base := strings.TrimSuffix(p, "/*")
			if base == "" && !strings.Contains(cleanProject, "/") {
				return true
			}
			if base != "" && filepath.ToSlash(filepath.Dir(cleanProject)) == base {
				return true
			}
		}
		if _, _, matched := matchGlobRelativeToProject(p, cleanProject); matched {
			return true
		}
	}
	return false
}

// matchGlobRelativeToProject 判定带通配符的规则路径（如 */docs/**、core-*/**、**/go.mod、*.proto、**/services/billing/**）
// 是否覆盖或落入目标子项目，并返回收敛到子项目内的相对路径。
// 对 **/<tail>：仅纯文件名型通配（tail 不含目录斜杠，如 **/go.mod、**/*.proto）匹配全部子项目；
// 携带目录前缀的 **/<dir>/... 必须真正匹配目标子项目路径（或其后缀段），杜绝误命中无关子项目。
func matchGlobRelativeToProject(pattern, projectPath string) (relSub string, coversAll bool, matched bool) {
	if !strings.ContainsAny(pattern, "*?") {
		return "", false, false
	}
	// 顶层纯文件名通配（如 *.proto、*.sql、*_test.go）适用于任意子项目；无扩展名的目录名通配（如 core-*）仍按段匹配。
	if !strings.Contains(pattern, "/") && isBareFilenameGlob(pattern) {
		return pattern, false, true
	}

	patSegs := strings.Split(pattern, "/")
	projSegs := strings.Split(projectPath, "/")

	// 逐段匹配直至消耗完 projectPath 或遇到 **。
	for i := 0; i < len(projSegs); i++ {
		if i >= len(patSegs) {
			return "", false, false
		}
		if patSegs[i] == "**" {
			return matchDoubleStarAgainstProjectSuffix(patSegs[i+1:], projSegs[i:])
		}
		ok, err := filepath.Match(patSegs[i], projSegs[i])
		if err != nil || !ok {
			return "", false, false
		}
	}
	if len(patSegs) == len(projSegs) {
		return "", true, true
	}
	rest := strings.Join(patSegs[len(projSegs):], "/")
	if rest == "**" || rest == "*" {
		return "", true, true
	}
	return rest, false, true
}

func matchDoubleStarAgainstProjectSuffix(tailSegs, remainingProjSegs []string) (relSub string, coversAll bool, matched bool) {
	// 跳过连续多余的 **。
	for len(tailSegs) > 0 && tailSegs[0] == "**" {
		tailSegs = tailSegs[1:]
	}
	if len(tailSegs) == 0 {
		return "", true, true
	}
	// 纯文件名型通配（如 **/go.mod、**/*.proto）：适用于目标子项目。
	if len(tailSegs) == 1 {
		if tailSegs[0] == "*" {
			return "", true, true
		}
		return "**/" + tailSegs[0], false, true
	}
	// 目录前缀型 **/<dir>/...：必须在 remainingProjSegs 的某个后缀位置真正匹配目标子项目路径。
	tailPattern := strings.Join(tailSegs, "/")
	for k := 0; k < len(remainingProjSegs); k++ {
		projSuffix := strings.Join(remainingProjSegs[k:], "/")
		if tailPattern == projSuffix || strings.HasPrefix(tailPattern, projSuffix+"/") {
			sub := strings.Trim(strings.TrimPrefix(tailPattern, projSuffix), "/")
			if sub == "" || sub == "**" || sub == "*" {
				return "", true, true
			}
			return sub, false, true
		}
		if strings.HasSuffix(tailPattern, "/**") {
			base := strings.TrimSuffix(tailPattern, "/**")
			if projSuffix == base || strings.HasPrefix(projSuffix, base+"/") {
				return "", true, true
			}
		}
		if sub, covers, ok := matchGlobRelativeToProject(tailPattern, projSuffix); ok {
			return sub, covers, true
		}
	}
	return "", false, false
}

func normalizeRuleScopePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	slash := filepath.ToSlash(trimmed)
	for strings.HasPrefix(slash, "./") {
		slash = strings.TrimPrefix(slash, "./")
	}
	slash = strings.Trim(slash, "/")
	if slash == "." {
		return ""
	}
	return slash
}

func normalizeProjectToken(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func canonicalProjectAlias(lower string) string {
	if lower == "" {
		return ""
	}
	return strings.ReplaceAll(lower, "_", "-")
}

func isBareFilenameGlob(pattern string) bool {
	ext := filepath.Ext(pattern)
	if len(ext) < 2 || ext == pattern {
		return false
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
