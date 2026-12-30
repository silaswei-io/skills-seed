package skilloutput

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// qualityMicroFileMaxNonEmptyLines 判定参考文档为微文件的最大非空行数阈值。
	qualityMicroFileMaxNonEmptyLines = 12
	// qualityMicroFileMaxBytes 判定参考文档为微文件的最大字节数阈值。
	qualityMicroFileMaxBytes = 280
)

// QualityAudit 保存 sync 生成完成后的确定性质量体检统计（零 LLM）。
type QualityAudit struct {
	SkillFiles            int
	ReferenceFiles        int
	MicroFiles            int
	BrokenLinks           int
	BrokenAnchors         int
	Patterns              int
	EvidencePatterns      int
	SourcePrimaryPatterns int
}

// Merge 将另一份子项目或工作区根的体检结果累加到当前汇总。
func (a *QualityAudit) Merge(other QualityAudit) {
	a.SkillFiles += other.SkillFiles
	a.ReferenceFiles += other.ReferenceFiles
	a.MicroFiles += other.MicroFiles
	a.BrokenLinks += other.BrokenLinks
	a.BrokenAnchors += other.BrokenAnchors
	a.Patterns += other.Patterns
	a.EvidencePatterns += other.EvidencePatterns
	a.SourcePrimaryPatterns += other.SourcePrimaryPatterns
}

// SourcePrimaryRatioText 返回可读的业务/模式源码主证据占比（如 "100.0% (12/12)"）。
func (a QualityAudit) SourcePrimaryRatioText() string {
	if a.EvidencePatterns <= 0 {
		return "N/A (0/0)"
	}
	pct := float64(a.SourcePrimaryPatterns) * 100 / float64(a.EvidencePatterns)
	return fmt.Sprintf("%.1f%% (%d/%d)", pct, a.SourcePrimaryPatterns, a.EvidencePatterns)
}

// MicroFileRatioText 返回可读的参考文档微文件占比（如 "0.0% (0/14)"）。
func (a QualityAudit) MicroFileRatioText() string {
	if a.ReferenceFiles <= 0 {
		return "0.0% (0/0)"
	}
	pct := float64(a.MicroFiles) * 100 / float64(a.ReferenceFiles)
	return fmt.Sprintf("%.1f%% (%d/%d)", pct, a.MicroFiles, a.ReferenceFiles)
}

// AuditGeneratedQuality 对已生成的 skill 目录与有效模式执行纯本地确定性质量体检：
// 统计产物与参考页数量、微文件占比、断链与断锚点数，以及业务/有效模式的源码主证据占比。
func AuditGeneratedQuality(skillDir string, allowedExternalRoots []string, patterns []domain.Pattern) QualityAudit {
	audit := QualityAudit{}
	auditPatternsQuality(&audit, patterns)

	trimmedDir := strings.TrimSpace(skillDir)
	if trimmedDir == "" {
		return audit
	}
	auditRoot := canonicalizeExistingPath(trimmedDir)
	info, err := os.Stat(auditRoot)
	if err != nil || !info.IsDir() {
		return audit
	}

	anchorCache := make(map[string]map[string]bool)
	loadAnchors := func(mdFilePath string) (map[string]bool, error) {
		cleanFile := filepath.Clean(mdFilePath)
		if cached, ok := anchorCache[cleanFile]; ok {
			return cached, nil
		}
		data, err := os.ReadFile(cleanFile)
		if err != nil {
			return nil, err
		}
		anchors := extractMarkdownHeadingAnchors(data)
		anchorCache[cleanFile] = anchors
		return anchors, nil
	}

	_ = filepath.WalkDir(auditRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		audit.SkillFiles++

		rel, relErr := filepath.Rel(auditRoot, path)
		if relErr == nil {
			slashRel := filepath.ToSlash(rel)
			if strings.HasPrefix(slashRel, "references/") {
				audit.ReferenceFiles++
				if IsMicroReferenceMarkdown(content) {
					audit.MicroFiles++
				}
			}
		}

		anchorCache[filepath.Clean(path)] = extractMarkdownHeadingAnchors(content)
		for _, rawTarget := range markdownLinkTargets(string(content)) {
			target, fragment, isLocal := parseLocalMarkdownTarget(rawTarget)
			if !isLocal {
				continue
			}
			if target == "" {
				if fragment != "" {
					anchors, anchorErr := loadAnchors(path)
					if anchorErr != nil || !hasMarkdownHeadingAnchor(anchors, fragment) {
						audit.BrokenAnchors++
					}
				}
				continue
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(target)))
			relTarget, err := filepath.Rel(auditRoot, resolved)
			escapesRoot := err != nil || relTarget == ".." || strings.HasPrefix(relTarget, ".."+string(filepath.Separator))
			if escapesRoot {
				allowedRoot := matchingAllowedExternalRoot(resolved, allowedExternalRoots)
				if allowedRoot == "" {
					audit.BrokenLinks++
					continue
				}
				fi, statErr := os.Stat(resolved)
				if statErr != nil || !fi.Mode().IsRegular() {
					audit.BrokenLinks++
					continue
				}
				if _, canonErr := projectpath.CanonicalWithinRoot(allowedRoot, resolved); canonErr != nil {
					audit.BrokenLinks++
					continue
				}
			} else {
				fi, statErr := os.Stat(resolved)
				if statErr != nil || !fi.Mode().IsRegular() {
					audit.BrokenLinks++
					continue
				}
				if _, canonErr := projectpath.CanonicalWithinRoot(auditRoot, resolved); canonErr != nil {
					audit.BrokenLinks++
					continue
				}
			}
			if fragment != "" && strings.EqualFold(filepath.Ext(resolved), ".md") {
				anchors, anchorErr := loadAnchors(resolved)
				if anchorErr != nil || !hasMarkdownHeadingAnchor(anchors, fragment) {
					audit.BrokenAnchors++
				}
			}
		}
		return nil
	})
	return audit
}

func auditPatternsQuality(audit *QualityAudit, patterns []domain.Pattern) {
	retained := domain.RetainedPatterns(patterns)
	audit.Patterns = len(retained)
	if len(retained) == 0 {
		return
	}

	// 若存在业务分类模式且带证据，优先以业务模式主证据统计源码主证据占比；否则对全部含证据的有效模式统计。
	var businessWithEv []domain.Pattern
	var allWithEv []domain.Pattern
	for _, pat := range retained {
		if len(pat.EvidenceLocations) == 0 {
			continue
		}
		allWithEv = append(allWithEv, pat)
		if pat.Category == domain.CategoryBusiness && !pat.AllowsHardConstraint() {
			businessWithEv = append(businessWithEv, pat)
		}
	}
	target := allWithEv
	if len(businessWithEv) > 0 {
		target = businessWithEv
	}
	audit.EvidencePatterns = len(target)
	for _, pat := range target {
		primary := pathx.CleanEvidenceLocationPath(pat.EvidenceLocations[0].Path)
		if sourcecode.IsImplementationSourcePath(primary) && !sourcecode.IsDemoOrPlaceholderPath(primary) {
			audit.SourcePrimaryPatterns++
		}
	}
}

// IsMicroReferenceMarkdown 判断单份参考文档是否落入微文件阈值（字节数 <= 280 或非空行数 < 12）。
func IsMicroReferenceMarkdown(content []byte) bool {
	if len(content) <= qualityMicroFileMaxBytes {
		return true
	}
	nonEmpty := 0
	for _, line := range strings.Split(string(content), "\n") {
		if strings.TrimSpace(line) != "" {
			nonEmpty++
			if nonEmpty >= qualityMicroFileMaxNonEmptyLines {
				return false
			}
		}
	}
	return nonEmpty < qualityMicroFileMaxNonEmptyLines
}
