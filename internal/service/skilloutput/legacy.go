package skilloutput

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

const (
	// maxLegacySignatureReadBytes 限制无清单升级场景下核验历史受管文件头部的最大读取字节数。
	maxLegacySignatureReadBytes = 4096
)

// legacyKnownPatternFiles 记录 v1.0.x 固定生成的分类模式文件名集合（不含扩展名）。
var legacyKnownPatternFiles = map[string]bool{
	"api":         true,
	"business":    true,
	"concurrency": true,
	"config":      true,
	"database":    true,
	"error":       true,
	"middleware":  true,
	"naming":      true,
	"structure":   true,
	"utils":       true,
}

// legacyPrunableDirs 记录 v1.0.x 曾生成的碎片参考子目录；当其中不再包含任何文件时可安全回收。
var legacyPrunableDirs = []string{
	"references/business-methods",
	"references/modules",
	"references/patterns",
}

// resolveSafeLegacyPath 是 legacy 文件识别与空目录回收共用的统一安全路径原语：
// 1. 要求 targetRoot 可规范解析；
// 2. 逐段执行 os.ReadDir 精确区分大小写核对（防止 macOS/Windows 大小写不敏感文件系统误删用户目录如 references/Patterns/）；
// 3. 逐段执行 os.Lstat 拒绝任何中间段或末段符号链接；
// 4. 最终通过 projectpath.CanonicalWithinRoot 二次锁定在 targetRoot 边界内。
func resolveSafeLegacyPath(targetRoot, slashRel string) (string, os.FileInfo, bool) {
	if strings.TrimSpace(targetRoot) == "" {
		return "", nil, false
	}
	cleaned := strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(slashRel))), "./")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return "", nil, false
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(targetRoot, targetRoot)
	if err != nil {
		return "", nil, false
	}
	cur := canonRoot
	var finalInfo os.FileInfo
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", nil, false
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", nil, false
		}
		matchedExact := false
		for _, entry := range entries {
			if entry.Name() == seg {
				matchedExact = true
				break
			}
		}
		if !matchedExact {
			return "", nil, false
		}
		next := filepath.Join(cur, seg)
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", nil, false
		}
		cur = next
		finalInfo = info
	}
	canonFull, err := projectpath.CanonicalWithinRoot(canonRoot, cur)
	if err != nil || finalInfo == nil {
		return "", nil, false
	}
	return canonFull, finalInfo, true
}

// isLegacyManagedSkillFile 在历史 manifest 缺失（如新鲜克隆、CI 或 reset 后升级同步）时，
// 结合安全路径校验、精确历史路径与多特征合取指纹保守识别 v1.0.x 遗留碎片文件及过渡态单文件 references/reference.md，
// 绝不误删用户自定义文件、大小写变体文件或符号链接。
func isLegacyManagedSkillFile(targetRoot, rel string) bool {
	if strings.TrimSpace(targetRoot) == "" {
		return false
	}
	slashRel := strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(rel))), "./")
	if slashRel == "" || slashRel == "." || strings.HasPrefix(slashRel, "../") || path.IsAbs(slashRel) {
		return false
	}
	if !isKnownLegacyManagedPath(slashRel) {
		return false
	}
	fullPath, info, ok := resolveSafeLegacyPath(targetRoot, slashRel)
	if !ok || !info.Mode().IsRegular() {
		return false
	}
	head, err := readFileHead(fullPath, maxLegacySignatureReadBytes)
	if err != nil {
		return false
	}
	return matchesLegacySkillFileFingerprint(slashRel, strings.ToLower(head))
}

func isKnownLegacyManagedPath(slashRel string) bool {
	switch slashRel {
	case "references/reference.md",
		"references/code-navigation.md",
		"references/business-methods.md",
		"references/modules.md",
		"references/project-docs.md",
		"references/project-overview.md",
		"references/project-spec.md":
		return true
	}
	dir, base := path.Split(slashRel)
	if !strings.HasSuffix(base, ".md") {
		return false
	}
	stem := strings.TrimSuffix(base, ".md")
	if stem == "" {
		return false
	}
	switch dir {
	case "references/patterns/":
		return legacyKnownPatternFiles[stem]
	case "references/modules/", "references/business-methods/":
		return true
	default:
		return false
	}
}

// matchesLegacySkillFileFingerprint 对所有历史受管路径执行与 v1.0.1 模板头强绑定的多特征合取指纹核验，
// 避免无 manifest 升级时误删用户手写的同名文档。
func matchesLegacySkillFileFingerprint(slashRel, lowerHead string) bool {
	switch slashRel {
	case "references/reference.md":
		return matchesTransitionalReferenceFingerprint(lowerHead)
	case "references/code-navigation.md":
		return hasAnySubstring(lowerHead,
			"# 本地代码导航",
			"# local code navigation",
			"# 代码导航",
			"# code navigation",
		)
	case "references/project-docs.md":
		return hasAnySubstring(lowerHead,
			"# 仓内工程与测试文档索引",
			"# repository engineering & testing docs",
			"# repository engineering and testing docs",
		)
	case "references/modules.md":
		return (hasTopLevelHeadingSuffix(lowerHead, "关键模块") && hasAnySubstring(lowerHead, "本文件提供模块导航", "模块路径来自当前源码")) ||
			(hasTopLevelHeadingSuffix(lowerHead, "key modules") && hasAnySubstring(lowerHead, "this file provides module navigation", "module paths come from current source"))
	case "references/project-overview.md":
		return (hasTopLevelHeadingSuffix(lowerHead, "项目概览") && hasAnySubstring(lowerHead, "**语言**: ", "仅列出已保存的导航知识", "## 项目概览摘要")) ||
			(hasTopLevelHeadingSuffix(lowerHead, "project overview") && hasAnySubstring(lowerHead, "**language**: ", "only saved navigation knowledge is listed", "## project overview summary"))
	case "references/project-spec.md":
		return (hasTopLevelHeadingSuffix(lowerHead, "项目规范") && hasAnySubstring(lowerHead, "**语言**: ", "**生成时间**: ", "本规范是权威规则入口")) ||
			(hasTopLevelHeadingSuffix(lowerHead, "project spec") && hasAnySubstring(lowerHead, "**language**: ", "**generated at**: ", "this spec is the authoritative-rule entry point"))
	case "references/business-methods.md":
		return (hasTopLevelHeadingSuffix(lowerHead, "能力入口索引") && hasAnySubstring(lowerHead, "按模块和当前位置定位可复用能力", "./business-methods/", "./patterns/business.md")) ||
			(hasTopLevelHeadingSuffix(lowerHead, "capability entry index") && hasAnySubstring(lowerHead, "find a reusable capability by module and current location", "./business-methods/", "./patterns/business.md")) ||
			(hasTopLevelHeadingSuffix(lowerHead, "business methods") && hasAnySubstring(lowerHead, "**language**: ", "./business-methods/", "./patterns/business.md"))
	}

	dir, base := path.Split(slashRel)
	if !strings.HasSuffix(base, ".md") || strings.TrimSuffix(base, ".md") == "" {
		return false
	}
	switch dir {
	case "references/patterns/":
		return hasAnySubstring(lowerHead,
			"**分类**: ",
			"**category**: ",
			"# 业务模式地图",
			"# business pattern map",
		)
	case "references/modules/":
		return hasAnySubstring(lowerHead,
			"**分类**: business",
			"**category**: business",
		)
	case "references/business-methods/":
		return hasAnySubstring(lowerHead,
			"**当前位置**:",
			"**current location**:",
			"**入口签名**",
			"**entry signature**",
		)
	default:
		return false
	}
}

// matchesTransitionalReferenceFingerprint 严格校验过渡态单文件 references/reference.md 的 skills-seed 生成指纹，
// 避免误删用户自建的同名 references/reference.md 文件。
func matchesTransitionalReferenceFingerprint(lowerHead string) bool {
	if strings.Contains(lowerHead, "本页汇总 `skill.md` 未内联的剩余能力入口") ||
		strings.Contains(lowerHead, "this page consolidates remaining reusable entries not inlined in `skill.md`") {
		return true
	}
	if strings.Contains(lowerHead, "按需参考") &&
		strings.Contains(lowerHead, "**语言**: ") &&
		strings.Contains(lowerHead, "**更新**: ") {
		return true
	}
	if strings.Contains(lowerHead, "on-demand reference") &&
		strings.Contains(lowerHead, "**language**: ") &&
		strings.Contains(lowerHead, "**updated**: ") {
		return true
	}
	return false
}

func hasTopLevelHeadingSuffix(lowerHead, suffix string) bool {
	for _, rawLine := range strings.Split(lowerHead, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(rawLine, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "<!--") {
			continue
		}
		if !strings.HasPrefix(line, "# ") {
			return false
		}
		title := strings.TrimSpace(strings.TrimPrefix(line, "# "))
		return title == suffix || strings.HasSuffix(title, " "+suffix)
	}
	return false
}

func hasAnySubstring(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

func readFileHead(filePath string, limit int64) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// cleanupEmptyLegacyDirs 清理已经为空的 v1.0.x 遗留碎片子目录（例如同步前已为空目录的场景）。
// 先验 references 为真实常规目录且无中间软链，再逐目录执行精确大小写匹配与 CanonicalWithinRoot 校验，
// 仅在目录内零条目时删除，绝不穿透软链逃逸或误删用户目录。
func cleanupEmptyLegacyDirs(targetRoot string) {
	refsDir, refsInfo, ok := resolveSafeLegacyPath(targetRoot, "references")
	if !ok || !refsInfo.IsDir() {
		return
	}
	for _, relDir := range legacyPrunableDirs {
		fullDir, info, valid := resolveSafeLegacyPath(targetRoot, relDir)
		if !valid || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(fullDir)
		if err != nil || len(entries) != 0 {
			continue
		}
		_ = os.Remove(fullDir)
	}
	if entries, err := os.ReadDir(refsDir); err == nil && len(entries) == 0 {
		_ = os.Remove(refsDir)
	}
}
