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

// resolveSafeLegacyPath 是历史扁平文件安全识别共用的统一路径原语：
// 1. 要求 targetRoot 可规范解析；
// 2. 逐段执行 os.ReadDir 精确区分大小写核对（防止 macOS/Windows 大小写不敏感文件系统误删用户文件如 references/Entries.md）；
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

// isLegacyManagedSkillFile 在历史 manifest 缺失（如新鲜克隆、CI 或 reset 后从 v1.1.0 升级回分层版）时，
// 结合安全路径校验、精确历史路径与多特征合取指纹保守识别 v1.1.0 遗留扁平文件
// （references/entries.md、constraints.md、architecture.md 与过渡态 reference.md），
// 绝不误删用户自定义文件、大小写变体文件、符号链接或经典分层参考文件。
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

// isKnownLegacyManagedPath 仅匹配 v1.1.0 扁平化与早期过渡态曾生成的 4 个历史文件路径。
func isKnownLegacyManagedPath(slashRel string) bool {
	switch slashRel {
	case "references/entries.md",
		"references/constraints.md",
		"references/architecture.md",
		"references/reference.md":
		return true
	default:
		return false
	}
}

// matchesLegacySkillFileFingerprint 对 v1.1.0 扁平文件与过渡态 reference.md 执行与模板头强绑定的多特征合取指纹核验，
// 避免无 manifest 升级时误删用户手写的同名文档。
func matchesLegacySkillFileFingerprint(slashRel, lowerHead string) bool {
	switch slashRel {
	case "references/entries.md":
		return matchesLegacyEntriesFingerprint(lowerHead)
	case "references/constraints.md":
		return matchesLegacyConstraintsFingerprint(lowerHead)
	case "references/architecture.md":
		return matchesLegacyArchitectureFingerprint(lowerHead)
	case "references/reference.md":
		return matchesTransitionalReferenceFingerprint(lowerHead)
	default:
		return false
	}
}

func matchesLegacyEntriesFingerprint(lowerHead string) bool {
	if hasTopLevelHeadingSuffix(lowerHead, "能力入口完整清单") &&
		strings.Contains(lowerHead, "**语言**: ") &&
		strings.Contains(lowerHead, "**更新**: ") &&
		hasAnySubstring(lowerHead,
			"本页汇总 `skill.md` 未内联的其余复用能力入口",
			"## 其余复用入口",
			"## 入口契约详情",
		) {
		return true
	}
	if hasTopLevelHeadingSuffix(lowerHead, "reusable entries & contracts") &&
		strings.Contains(lowerHead, "**language**: ") &&
		strings.Contains(lowerHead, "**updated**: ") &&
		hasAnySubstring(lowerHead,
			"this page lists additional reusable entries not inlined in `skill.md`",
			"## additional reusable entries",
			"## entry contracts",
		) {
		return true
	}
	return false
}

func matchesLegacyConstraintsFingerprint(lowerHead string) bool {
	if hasTopLevelHeadingSuffix(lowerHead, "业务约束与模式详情") &&
		strings.Contains(lowerHead, "**语言**: ") &&
		strings.Contains(lowerHead, "**更新**: ") &&
		strings.Contains(lowerHead, "本页汇总项目的全部业务约束、高风险边界与分类源码模式") {
		return true
	}
	if hasTopLevelHeadingSuffix(lowerHead, "business constraints & pattern details") &&
		strings.Contains(lowerHead, "**language**: ") &&
		strings.Contains(lowerHead, "**updated**: ") &&
		strings.Contains(lowerHead, "this page consolidates all business constraints, high-risk boundaries, and categorized source patterns") {
		return true
	}
	return false
}

func matchesLegacyArchitectureFingerprint(lowerHead string) bool {
	if hasTopLevelHeadingSuffix(lowerHead, "架构、权威规范与工程文档") &&
		strings.Contains(lowerHead, "**语言**: ") &&
		strings.Contains(lowerHead, "**更新**: ") &&
		strings.Contains(lowerHead, "本页汇总项目的权威工程规则、同步覆盖、架构与依赖摘要及仓内工程与测试文档") {
		return true
	}
	if hasTopLevelHeadingSuffix(lowerHead, "architecture, authoritative rules & engineering docs") &&
		strings.Contains(lowerHead, "**language**: ") &&
		strings.Contains(lowerHead, "**updated**: ") &&
		strings.Contains(lowerHead, "this page consolidates authoritative engineering rules, authority sync coverage, architecture and dependency summaries") {
		return true
	}
	return false
}

// matchesTransitionalReferenceFingerprint 严格校验过渡态单文件 references/reference.md 的 skills-seed 生成指纹，
// 避免误删用户自建的同名 references/reference.md 文件。
func matchesTransitionalReferenceFingerprint(lowerHead string) bool {
	if strings.Contains(lowerHead, "本页汇总 `skill.md` 未内联的剩余能力入口") ||
		strings.Contains(lowerHead, "this page consolidates remaining reusable entries not inlined in `skill.md`") {
		return true
	}
	if hasTopLevelHeadingSuffix(lowerHead, "按需参考") &&
		strings.Contains(lowerHead, "**语言**: ") &&
		strings.Contains(lowerHead, "**更新**: ") {
		return true
	}
	if hasTopLevelHeadingSuffix(lowerHead, "on-demand reference") &&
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
