package learncurrent

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// maxQualityRetriesPerBatch 严格限制每个异常批次最多触发 1 次定向质量自愈重跑，保证整体吞吐速度。
	maxQualityRetriesPerBatch = 1
	// maxQualityFeedbackBytes 限制拼入重试提示词的诊断反馈最大字节数。
	maxQualityFeedbackBytes = 2048
	// minVerifiableConstraintRunes 判定描述或规则非空泛的最小有效字符数。
	minVerifiableConstraintRunes = 10
)

type batchQualityIssue struct {
	Code    string
	Module  string
	Message string
}

type batchQualityReport struct {
	Passed   bool
	Score    int
	Issues   []batchQualityIssue
	Feedback string
}

// evaluateModuleBatchQuality 对单批语义学习产出执行轻量确定性质量红线检测（零 LLM）：
//  1. 含真实实现源码的模块中，所有业务模式主证据全部落在契约/生成/文档/演示文件（无任何实现源码锚点）；
//  2. 模式出现缺失证据占位复述（如 "function body not provided" / "meaning unknown" / "待补充"）或严重空泛/同义反复；
//  3. LLM 产出候选模式因路径/行号幻觉或必填字段缺失在确定性校验中大面积坍塌（单模块 100% 淘汰或整批淘汰率 > 50%）。
//
// 常规合格批次直接通过（Passed=true），零额外 LLM 开销。
func evaluateModuleBatchQuality(
	packs []*moduleStructuralPack,
	input *agent.LearningSupplement,
	preGateByFocus map[string][]domain.Pattern,
	verifiedByFocus map[string][]domain.Pattern,
) batchQualityReport {
	report := batchQualityReport{
		Passed: true,
		Score:  100,
	}
	if len(packs) == 0 {
		return report
	}

	totalRaw := 0
	totalVerified := 0
	var allVerified []domain.Pattern

	for _, pack := range packs {
		focusID := pack.Focus.ID
		raw := preGateByFocus[focusID]
		verified := verifiedByFocus[focusID]
		totalRaw += len(raw)
		totalVerified += len(verified)
		allVerified = append(allVerified, verified...)

		// 红线 1：含真实实现源码的模块中，所有业务模式均仅依赖契约/生成/文档/演示文件，缺乏源码主证据。
		if implFiles := packImplementationSourceFiles(pack, input); len(implFiles) > 0 {
			preBizCount := 0
			preBizAllTier2 := 0
			var badPaths []string
			seenBad := make(map[string]bool)
			for _, pat := range raw {
				if pat.Category != domain.CategoryBusiness || pat.AllowsHardConstraint() {
					continue
				}
				preBizCount++
				allNonImpl := true
				for _, ev := range pat.EvidenceLocations {
					if knowledge.EvidencePriorityTier(ev.Path) < 2 {
						allNonImpl = false
						break
					}
				}
				if allNonImpl {
					preBizAllTier2++
					for _, ev := range pat.EvidenceLocations {
						p := pathx.CleanEvidenceLocationPath(ev.Path)
						if p != "" && !seenBad[p] {
							seenBad[p] = true
							badPaths = append(badPaths, p)
						}
					}
				}
			}
			if preBizCount > 0 && preBizAllTier2 == preBizCount {
				sort.Strings(badPaths)
				sampleImpl := implFiles
				if len(sampleImpl) > 4 {
					sampleImpl = sampleImpl[:4]
				}
				report.Score -= 45
				report.Issues = append(report.Issues, batchQualityIssue{
					Code:   "contract_primary_evidence",
					Module: pack.Module.Path,
					Message: fmt.Sprintf(
						"Module %q contains real implementation source files (%s), yet all %d business pattern(s) cited only contract/generated/doc/demo files (%s). Re-anchor business patterns to real implementation source files and exact symbols from the supplied module pack (leave pure API contracts to idl-contracts).",
						pack.Module.Path,
						strings.Join(sampleImpl, ", "),
						preBizCount,
						strings.Join(badPaths, ", "),
					),
				})
			}
		}

		// 红线 3a：单模块产出 >=2 条候选模式，但经确定性校验后全部淘汰（路径/行号/符号幻觉或必填字段严重缺失）。
		if len(raw) >= 2 && len(verified) == 0 {
			report.Score -= 40
			report.Issues = append(report.Issues, batchQualityIssue{
				Code:   "module_grounding_collapse",
				Module: pack.Module.Path,
				Message: fmt.Sprintf(
					"Module %q emitted %d candidate pattern(s) but 0 passed deterministic evidence/symbol verification. Cite ONLY verbatim file paths, exact symbol names, allowed kinds, and 1-based line numbers printed in the module pack.",
					pack.Module.Path,
					len(raw),
				),
			})
		}
	}

	// 红线 3b：整批候选模式在确定性校验中超过半数被淘汰（totalRaw >= 3 且 verified/raw < 50%）。
	if totalRaw >= 3 && totalVerified*2 < totalRaw {
		report.Score -= 35
		report.Issues = append(report.Issues, batchQualityIssue{
			Code:   "batch_citation_collapse",
			Module: "batch",
			Message: fmt.Sprintf(
				"Only %d of %d candidate patterns passed deterministic grounding verification. Fix ungrounded file paths, out-of-range lines, invalid evidence kinds, missing good_example lines, or unverified business_method signatures using verbatim entries from the module pack.",
				totalVerified,
				totalRaw,
			),
		})
	}

	// 红线 2：缺失可验证行为约束、出现缺失证据占位复述或严重空泛/同义反复。
	var admissionPatterns []string
	var vaguePatterns []string
	for _, pat := range allVerified {
		if pat.AllowsHardConstraint() {
			continue
		}
		if hasMissingEvidenceAdmission(pat) {
			admissionPatterns = append(admissionPatterns, patternQualityLabel(pat))
			continue
		}
		if isEmptyOrTautologicalPattern(pat) {
			vaguePatterns = append(vaguePatterns, patternQualityLabel(pat))
		}
	}
	if len(admissionPatterns) > 0 {
		report.Score -= 40
		report.Issues = append(report.Issues, batchQualityIssue{
			Code:   "missing_evidence_admission",
			Module: "batch",
			Message: fmt.Sprintf(
				"Pattern(s) %s contain forbidden missing-evidence placeholder text (e.g. 'function body not provided' / 'meaning unknown' / 'TODO'). Synthesize ONLY concrete, verifiable responsibilities, call flows, and constraints evidenced in the pack, or omit ungrounded details.",
				strings.Join(admissionPatterns, ", "),
			),
		})
	}
	if len(allVerified) > 0 && len(vaguePatterns) > 0 && len(vaguePatterns)*2 >= len(allVerified) {
		report.Score -= 35
		report.Issues = append(report.Issues, batchQualityIssue{
			Code:   "vague_or_tautological_constraints",
			Module: "batch",
			Message: fmt.Sprintf(
				"Pattern(s) %s lack verifiable behavioral constraints or merely restate the title without concrete symbols, call boundaries, or invariants. Provide crisp, evidence-backed descriptions and actionable rules grounded in the supplied symbols and call graph.",
				strings.Join(vaguePatterns, ", "),
			),
		})
	}

	if report.Score < 0 {
		report.Score = 0
	}
	if len(report.Issues) > 0 {
		report.Passed = false
		report.Feedback = formatBatchQualityFeedback(report.Issues)
	}
	return report
}

func packImplementationSourceFiles(pack *moduleStructuralPack, input *agent.LearningSupplement) []string {
	if pack == nil {
		return nil
	}
	seen := make(map[string]bool)
	var files []string
	for _, f := range pack.Module.Files {
		norm := normalizeModuleRelPath(f)
		if norm == "" || seen[norm] {
			continue
		}
		if knowledge.EvidencePriorityTier(norm) != 0 {
			continue
		}
		if input != nil && len(input.SourceHashes) > 0 && input.SourceHashes[norm] == "" {
			continue
		}
		seen[norm] = true
		files = append(files, norm)
	}
	sort.Strings(files)
	return files
}

var missingEvidenceAdmissionMarkers = []string{
	"function body not provided",
	"body not provided",
	"not shown in structural evidence",
	"not shown in the structural",
	"implementation not provided",
	"source code not provided",
	"meaning unknown",
	"behavior unknown",
	"cannot be determined from",
	"unable to determine from",
	"未提供函数体",
	"函数体未提供",
	"结构摘要未展示",
	"实现细节未提供",
	"含义未知",
	"行为未知",
	"无法从摘要确定",
}

func hasMissingEvidenceAdmission(pat domain.Pattern) bool {
	parts := []string{pat.Description, pat.Rule}
	if pat.BusinessMethod != nil {
		parts = append(parts, pat.BusinessMethod.Description, pat.BusinessMethod.Prerequisites, pat.BusinessMethod.Returns, pat.BusinessMethod.Usage)
	}
	combined := strings.ToLower(strings.Join(parts, "\n"))
	for _, marker := range missingEvidenceAdmissionMarkers {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

var emptyPlaceholderPhrases = map[string]bool{
	"todo":        true,
	"tbd":         true,
	"n/a":         true,
	"none":        true,
	"unknown":     true,
	"placeholder": true,
	"see code":    true,
	"see source":  true,
	"待补充":         true,
	"见源码":         true,
	"见代码":         true,
	"未知":          true,
	"暂无":          true,
	"无":           true,
}

func isEmptyOrTautologicalPattern(pat domain.Pattern) bool {
	desc := strings.TrimSpace(pat.Description)
	rule := strings.TrimSpace(pat.Rule)
	name := strings.TrimSpace(pat.Name)

	descLower := strings.ToLower(strings.Trim(desc, ".。!！:： "))
	ruleLower := strings.ToLower(strings.Trim(rule, ".。!！:： "))
	if emptyPlaceholderPhrases[descLower] || emptyPlaceholderPhrases[ruleLower] {
		return true
	}

	descRunes := utf8.RuneCountInString(desc)
	ruleRunes := utf8.RuneCountInString(rule)
	if descRunes < minVerifiableConstraintRunes && ruleRunes < minVerifiableConstraintRunes {
		return true
	}

	// 同义反复：description 仅原样复述标题且缺少具体 rule 约束。
	if name != "" && desc != "" {
		normName := normalizeTautologyCompare(name)
		normDesc := normalizeTautologyCompare(desc)
		if normName != "" && normDesc == normName && ruleRunes < minVerifiableConstraintRunes {
			return true
		}
	}
	return false
}

func normalizeTautologyCompare(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, ".。!！:：;；-_()（）[] ")
	return strings.Join(strings.Fields(s), " ")
}

func patternQualityLabel(pat domain.Pattern) string {
	if id := strings.TrimSpace(pat.ID); id != "" {
		return fmt.Sprintf("%q", id)
	}
	return fmt.Sprintf("%q", strings.TrimSpace(pat.Name))
}

func formatBatchQualityFeedback(issues []batchQualityIssue) string {
	var b strings.Builder
	for i, issue := range issues {
		line := fmt.Sprintf("%d. [%s] %s\n", i+1, issue.Code, issue.Message)
		if b.Len()+len(line) > maxQualityFeedbackBytes {
			break
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}

// mergeQualityRetryAttempt 按 focusID 维度安全合并首轮与定向自愈重试结果，严防空产出或劣质重试覆盖首轮合法模式：
//  1. 若某 focus 在首轮已通过质量门禁且含有效模式，除非重试同样通过门禁且未丢失模式数，否则保留首轮产出；
//  2. 若某 focus 在首轮未通过门禁，仅当重试产出非空有效模式且质量严格更优（或由未通过转为通过）时才切换；
//  3. 整批维度若 attempt1 全空且 attempt0 非空，严禁覆盖首轮且必须返回 recovered=false。
func mergeQualityRetryAttempt(
	packs []*moduleStructuralPack,
	input *agent.LearningSupplement,
	attempt0 moduleBatchAttemptResult,
	report0 batchQualityReport,
	attempt1 moduleBatchAttemptResult,
) (merged moduleBatchAttemptResult, recovered bool) {
	if len(attempt1.verified) == 0 && len(attempt0.verified) > 0 {
		return attempt0, false
	}

	merged = moduleBatchAttemptResult{
		preGateByFocus:  make(map[string][]domain.Pattern, len(packs)),
		verifiedByFocus: make(map[string][]domain.Pattern, len(packs)),
	}
	switchedAny := false
	switchedAnyFailed := false
	for _, pack := range packs {
		fid := pack.Focus.ID
		singlePack := []*moduleStructuralPack{pack}
		fReport0 := evaluateModuleBatchQuality(singlePack, input, attempt0.preGateByFocus, attempt0.verifiedByFocus)
		fReport1 := evaluateModuleBatchQuality(singlePack, input, attempt1.preGateByFocus, attempt1.verifiedByFocus)
		v0 := attempt0.verifiedByFocus[fid]
		v1 := attempt1.verifiedByFocus[fid]

		useAttempt1 := false
		if fReport0.Passed && len(v0) > 0 {
			// 首轮已达标的非空焦点：绝不用空或退化的重试结果覆盖。
			useAttempt1 = fReport1.Passed && len(v1) >= len(v0) && fReport1.Score >= fReport0.Score
		} else if len(v1) > 0 {
			// 首轮未达标（或为空）的焦点：仅当重试产出非空且质量严格更优或转为通过时才采纳。
			if fReport1.Passed && !fReport0.Passed {
				useAttempt1 = true
			} else if fReport1.Score > fReport0.Score {
				useAttempt1 = true
			} else if fReport1.Score == fReport0.Score && len(v1) > len(v0) {
				useAttempt1 = true
			}
		}

		if useAttempt1 {
			switchedAny = true
			if !fReport0.Passed {
				switchedAnyFailed = true
			}
			merged.preGateByFocus[fid] = append([]domain.Pattern(nil), attempt1.preGateByFocus[fid]...)
			merged.verifiedByFocus[fid] = append([]domain.Pattern(nil), v1...)
			merged.verified = append(merged.verified, v1...)
		} else {
			merged.preGateByFocus[fid] = append([]domain.Pattern(nil), attempt0.preGateByFocus[fid]...)
			merged.verifiedByFocus[fid] = append([]domain.Pattern(nil), v0...)
			merged.verified = append(merged.verified, v0...)
		}
	}

	// 合并淘汰 ID：若重试保留或补充了合法淘汰集合则合并，避免丢失首轮已识别的淘汰决策。
	merged.retiredIDs = appendUniquePatternIDs(nil, attempt0.retiredIDs...)
	if switchedAny {
		merged.retiredIDs = appendUniquePatternIDs(merged.retiredIDs, attempt1.retiredIDs...)
	}

	if len(merged.verified) == 0 && len(attempt0.verified) > 0 {
		return attempt0, false
	}

	mergedReport := evaluateModuleBatchQuality(packs, input, merged.preGateByFocus, merged.verifiedByFocus)
	if !switchedAny && mergedReport.Score <= report0.Score {
		return attempt0, false
	}
	if !mergedReport.Passed && mergedReport.Score < report0.Score {
		return attempt0, false
	}
	recovered = (switchedAnyFailed || (!report0.Passed && switchedAny)) && mergedReport.Passed && len(merged.verified) > 0
	return merged, recovered
}

// countFilteredDeadModules 统计前置去死/孤立资源筛查过滤的独立死模块目录数与文件数。
func countFilteredDeadModules(filteredReason map[string]string) (modules int, files int) {
	if len(filteredReason) == 0 {
		return 0, 0
	}
	dirs := make(map[string]bool)
	for path, reason := range filteredReason {
		if !isDeadModuleFilterReason(reason) {
			continue
		}
		files++
		dir := filepath.ToSlash(filepath.Dir(normalizeModuleRelPath(path)))
		if dir == "" {
			dir = "."
		}
		dirs[dir] = true
	}
	return len(dirs), files
}

func isDeadModuleFilterReason(reason string) bool {
	lower := strings.ToLower(strings.TrimSpace(reason))
	for _, prefix := range []string{
		"unreferenced dead sibling",
		"isolated backup/copy",
		"isolated 0-in-degree",
		"orphaned historical/snapshot",
		"unreferenced example/demo",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
