package skilloutput

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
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

// isLegacyManagedSkillFile 在历史 manifest 缺失（如新鲜克隆、CI 或 reset 后升级同步）时，
// 结合精确历史路径与常规文件内容指纹保守识别 v1.0.x 遗留碎片文件及过渡态单文件 references/reference.md，
// 绝不误删用户自定义文件或符号链接。
func isLegacyManagedSkillFile(targetRoot, rel string) bool {
	if strings.TrimSpace(targetRoot) == "" {
		return false
	}
	slashRel := strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(rel))), "./")
	if slashRel == "" || slashRel == "." || strings.HasPrefix(slashRel, "../") || path.IsAbs(slashRel) {
		return false
	}
	isTransitionalRef := slashRel == "references/reference.md"
	markers, ok := legacyFileSignatureMarkers(slashRel)
	if !isTransitionalRef && !ok {
		return false
	}
	fullPath := filepath.Join(targetRoot, filepath.FromSlash(slashRel))
	info, err := os.Lstat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	head, err := readFileHead(fullPath, maxLegacySignatureReadBytes)
	if err != nil {
		return false
	}
	lowerHead := strings.ToLower(head)
	if isTransitionalRef {
		return matchesTransitionalReferenceFingerprint(lowerHead)
	}
	for _, marker := range markers {
		if strings.Contains(lowerHead, marker) {
			return true
		}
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

func legacyFileSignatureMarkers(slashRel string) ([]string, bool) {
	switch slashRel {
	case "references/code-navigation.md":
		return []string{
			"# 本地代码导航",
			"# local code navigation",
			"# 代码导航",
			"# code navigation",
		}, true
	case "references/business-methods.md":
		return []string{
			"能力入口索引",
			"capability entry index",
			"business methods",
		}, true
	case "references/modules.md":
		return []string{
			"关键模块",
			"key modules",
		}, true
	case "references/project-docs.md":
		return []string{
			"# 仓内工程与测试文档索引",
			"# repository engineering & testing docs",
			"# repository engineering and testing docs",
		}, true
	case "references/project-overview.md":
		return []string{
			"项目概览",
			"project overview",
		}, true
	case "references/project-spec.md":
		return []string{
			"项目规范",
			"project spec",
		}, true
	}

	dir, base := path.Split(slashRel)
	if !strings.HasSuffix(base, ".md") {
		return nil, false
	}
	stem := strings.TrimSuffix(base, ".md")
	if stem == "" {
		return nil, false
	}

	switch dir {
	case "references/patterns/":
		if !legacyKnownPatternFiles[stem] {
			return nil, false
		}
		return []string{
			"**分类**: ",
			"**category**: ",
			"# 业务模式地图",
			"# business pattern map",
		}, true
	case "references/modules/":
		return []string{
			"**分类**: business",
			"**category**: business",
		}, true
	case "references/business-methods/":
		return []string{
			"**当前位置**:",
			"**current location**:",
			"**入口签名**",
			"**entry signature**",
		}, true
	default:
		return nil, false
	}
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
// 仅在路径为真实目录（非符号链接）且目录内零条目时删除，绝不触碰用户目录或非空目录。
func cleanupEmptyLegacyDirs(targetRoot string) {
	if strings.TrimSpace(targetRoot) == "" {
		return
	}
	for _, relDir := range legacyPrunableDirs {
		fullDir := filepath.Join(targetRoot, filepath.FromSlash(relDir))
		info, err := os.Lstat(fullDir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		entries, err := os.ReadDir(fullDir)
		if err != nil || len(entries) != 0 {
			continue
		}
		_ = os.Remove(fullDir)
	}
	refsDir := filepath.Join(targetRoot, "references")
	if info, err := os.Lstat(refsDir); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		if entries, err := os.ReadDir(refsDir); err == nil && len(entries) == 0 {
			_ = os.Remove(refsDir)
		}
	}
}
