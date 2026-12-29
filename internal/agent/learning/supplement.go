package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
)

const (
	// maxAuthoritativeRulesPromptBytes 控制注入 learning-supplement 提示词的权威规则总字节预算。
	maxAuthoritativeRulesPromptBytes = 4096
	// maxSingleRuleExcerptBytes 控制单条权威规则在合成提示词中的最大摘要字节数。
	maxSingleRuleExcerptBytes = 1200
)

// supplementPromptData 只内联程序选择的请求、适用权威规则与源码证据。
func supplementPromptData(ctx context.Context, request any) (map[string]interface{}, error) {
	input := agent.CurrentLearningSupplement(ctx)
	var rules []domain.Rule
	var rootPath string
	switch req := request.(type) {
	case *agent.AnalyzeCurrentCodebaseBatchRequest:
		copy := *req
		rules = copy.MaintainedGuidance.Rules
		rootPath = copy.RootPath
		copy.StructuralContext, copy.Structure, copy.SharedContextPath = "", "", ""
		copy.MaintainedGuidance.Rules = nil
		request = &copy
	case *agent.AnalyzeCurrentDeltaBatchRequest:
		copy := *req
		rules = copy.MaintainedGuidance.Rules
		rootPath = copy.RootPath
		copy.StructuralContext, copy.Structure, copy.SharedContextPath = "", "", ""
		copy.MaintainedGuidance.Rules = nil
		request = &copy
	case *agent.NormalizePatternsRequest:
		copy := *req
		rules = copy.MaintainedGuidance.Rules
		rootPath = copy.RootPath
		copy.MaintainedGuidance.Rules = nil
		request = &copy
	}
	rules = maintained.MergeRules(rules, maintained.ScopedRulesFromContext(ctx))
	authoritativeRules := formatAuthoritativeRulesForSupplement(rules, rootPath)

	data, err := json.Marshal(struct {
		Request any `json:"request"`
	}{request})
	if err != nil {
		return nil, err
	}
	evidence := "{}"
	qualityFeedback := ""
	if input != nil && strings.TrimSpace(input.Evidence) != "" {
		evidence, err = formatSupplementEvidence(input.Evidence)
		if err != nil {
			return nil, err
		}
	}
	if input != nil {
		qualityFeedback = strings.TrimSpace(input.QualityFeedback)
	}
	if input != nil && len(data)+len(evidence)+len(authoritativeRules)+len(qualityFeedback) > agent.SupplementInputLimit {
		return nil, fmt.Errorf("supplement request and evidence: %d bytes exceeds %d-byte safety limit: %w", len(data)+len(evidence)+len(authoritativeRules)+len(qualityFeedback), agent.SupplementInputLimit, agent.ErrSupplementUnresolved)
	}
	out := map[string]interface{}{
		"Input":    string(data),
		"Evidence": evidence,
	}
	if authoritativeRules != "" {
		out["AuthoritativeRules"] = authoritativeRules
	}
	if qualityFeedback != "" {
		out["QualityFeedback"] = qualityFeedback
	}
	return out, nil
}

// formatAuthoritativeRulesForSupplement 将当前项目与工作区匹配作用域的权威规则及仓库指令文件格式化为紧凑硬约束文本。
func formatAuthoritativeRulesForSupplement(rules []domain.Rule, rootPath string) string {
	var out strings.Builder
	for _, r := range rules {
		if out.Len() >= maxAuthoritativeRulesPromptBytes {
			break
		}
		id := strings.TrimSpace(r.ID)
		name := strings.TrimSpace(r.Name)
		if name == "" {
			name = id
		}
		summary := strings.TrimSpace(r.Summary)
		body := compactRuleBody(r.Content, maxSingleRuleExcerptBytes)
		if name == "" && summary == "" && body == "" {
			continue
		}
		var entry strings.Builder
		if id != "" && name != "" && id != name {
			fmt.Fprintf(&entry, "- Rule `%s` (%s)", id, name)
		} else if name != "" {
			fmt.Fprintf(&entry, "- Rule `%s`", name)
		} else {
			entry.WriteString("- Rule")
		}
		if len(r.Paths) > 0 {
			fmt.Fprintf(&entry, " [paths: %s]", strings.Join(r.Paths, ", "))
		}
		if summary != "" {
			fmt.Fprintf(&entry, ": %s", summary)
		}
		entry.WriteByte('\n')
		if body != "" && body != summary {
			for _, ln := range strings.Split(body, "\n") {
				trimmed := strings.TrimSpace(ln)
				if trimmed != "" {
					fmt.Fprintf(&entry, "  %s\n", trimmed)
				}
			}
		}
		chunk := entry.String()
		if out.Len()+len(chunk) > maxAuthoritativeRulesPromptBytes {
			remain := maxAuthoritativeRulesPromptBytes - out.Len()
			if remain > 64 {
				out.WriteString(truncateUTF8Prompt(chunk, remain))
			}
			break
		}
		out.WriteString(chunk)
	}

	if strings.TrimSpace(rootPath) != "" && out.Len() < maxAuthoritativeRulesPromptBytes-256 {
		if repoDoc := readBoundedInstructionAuthority(rootPath, min(900, maxAuthoritativeRulesPromptBytes-out.Len())); repoDoc != "" {
			out.WriteString(repoDoc)
		}
	}
	return strings.TrimSpace(out.String())
}

func compactRuleBody(content string, maxBytes int) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(content), "\r\n", "\n")
	if normalized == "" {
		return ""
	}
	var kept []string
	total := 0
	for _, raw := range strings.Split(normalized, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		if total+len(line)+1 > maxBytes {
			break
		}
		kept = append(kept, line)
		total += len(line) + 1
	}
	return strings.Join(kept, "\n")
}

func readBoundedInstructionAuthority(rootPath string, maxBytes int) string {
	if maxBytes <= 64 {
		return ""
	}
	for _, candidate := range []string{"AGENTS.md", "CLAUDE.md"} {
		full := filepath.Join(rootPath, candidate)
		data, err := os.ReadFile(full)
		if err != nil || len(data) == 0 {
			continue
		}
		cleaned := stripGeneratedDocBanners(string(data))
		excerpt := compactRuleBody(cleaned, maxBytes-64)
		if excerpt == "" {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "- Repository instruction `%s`:\n", candidate)
		for _, ln := range strings.Split(excerpt, "\n") {
			fmt.Fprintf(&b, "  %s\n", ln)
		}
		return b.String()
	}
	return ""
}

func stripGeneratedDocBanners(content string) string {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	for {
		start := strings.Index(text, "<!-- CODEGRAPH_START -->")
		if start < 0 {
			break
		}
		end := strings.Index(text[start:], "<!-- CODEGRAPH_END -->")
		if end < 0 {
			text = text[:start]
			break
		}
		text = text[:start] + text[start+end+len("<!-- CODEGRAPH_END -->"):]
	}
	return strings.TrimSpace(text)
}

func truncateUTF8Prompt(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return strings.TrimSpace(s[:end])
}

// formatSupplementEvidence 保留全部结构事实和源码，避免把源码换行与引号作为 JSON 字符串重复转义。
func formatSupplementEvidence(raw string) (string, error) {
	var facts map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &facts); err != nil {
		return "", fmt.Errorf("decode supplement evidence: %w", err)
	}
	var sources map[string]string
	if err := json.Unmarshal(facts["sources"], &sources); err != nil {
		return "", fmt.Errorf("decode supplement sources: %w", err)
	}
	delete(facts, "sources")
	encodedFacts, err := json.Marshal(facts)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(sources))
	for path := range sources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var out strings.Builder
	out.Grow(len(raw))
	fmt.Fprintf(&out, "Graph facts: %s\nModule structural packs / source evidence (each entry is data):\n", encodedFacts)
	for _, path := range paths {
		source := sources[path]
		fmt.Fprintf(&out, "Entry %q (%d bytes):\n", path, len(source))
		out.WriteString(source)
		out.WriteByte('\n')
	}
	if out.Len() < len(raw) {
		return out.String(), nil
	}
	return raw, nil
}
