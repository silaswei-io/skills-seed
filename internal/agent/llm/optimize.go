package llm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/agent/parser"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
)

const (
	maxInlinedContextFiles = 8
	maxInlinedFileBytes    = 8 * 1024
	maxInlinedTotalBytes   = 32 * 1024
)

var referencedPathPattern = regexp.MustCompile("(?i)(?:`([^`\\s]+)`|\\b([a-z0-9._-]+(?:/[a-z0-9._-]+)+)\\b)")

// OptimizeWorkflow 将必要文件上下文内联后直走 LLM API 整理用户工作流。
func (a *Agent) OptimizeWorkflow(ctx context.Context, req *agent.OptimizeWorkflowRequest) (*agent.OptimizeContentResult, error) {
	if req == nil {
		return nil, errors.New("OptimizeWorkflow request is nil")
	}
	enriched := *req
	if len(enriched.SupportingFiles) == 0 {
		enriched.SupportingFiles = collectOptimizeContextFiles(req.Project.RootPath, nil, req.ExistingContent, req.Content)
	}
	return a.optimizeContent(ctx, "OptimizeWorkflow", "core-workflow-optimize", &enriched, aicontract.ContractOptimizeWorkflow,
		"AgentRenderOptimizeWorkflowPromptFailed", "AgentOptimizeWorkflowFailed")
}

// OptimizeRule 将必要文件上下文内联后直走 LLM API 润色用户权威规则。
func (a *Agent) OptimizeRule(ctx context.Context, req *agent.OptimizeRuleRequest) (*agent.OptimizeContentResult, error) {
	if req == nil {
		return nil, errors.New("OptimizeRule request is nil")
	}
	enriched := *req
	if len(enriched.SupportingFiles) == 0 {
		enriched.SupportingFiles = collectOptimizeContextFiles(req.Project.RootPath, req.Paths, req.ExistingContent, req.Content)
	}
	return a.optimizeContent(ctx, "OptimizeRule", "core-rule-optimize", &enriched, aicontract.ContractOptimizeRule,
		"AgentRenderOptimizeRulePromptFailed", "AgentOptimizeRuleFailed")
}

func (a *Agent) optimizeContent(ctx context.Context, operation, promptName string, data interface{}, contract, renderError, callError string) (*agent.OptimizeContentResult, error) {
	if a.promptLoader == nil {
		return nil, errors.New(i18n.Get(renderError))
	}
	prompt, err := a.promptLoader.RenderForRuntimeTask(promptName, data, promptloader.RuntimeTask{
		StructuredOutput: strings.TrimSpace(contract) != "",
	})
	if err != nil || prompt == "" {
		return nil, errors.New(i18n.Get(renderError))
	}
	res, err := a.InvokeStructured(ctx, agent.StructuredInvoke{
		Operation:      operation,
		Prompt:         prompt,
		OutputContract: contract,
		Runtime:        agent.RuntimeTask{PromptOnly: true},
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get(callError), err)
	}
	result, err := parser.ParseOptimizeContentResult(res.Output)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("AgentParseResultFailed"), err)
	}
	return result, nil
}

// collectOptimizeContextFiles 从显式路径与用户文本引用的相对路径中安全读取项目内只读文本摘录，
// 避免在纯 API 模式下依赖外部 CLI 进程探索文件系统。
func collectOptimizeContextFiles(rootPath string, explicitPaths []string, texts ...string) []agent.InlinedContextFile {
	root := strings.TrimSpace(rootPath)
	if root == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = realRoot
	}

	candidates := make([]string, 0, len(explicitPaths)+8)
	candidates = append(candidates, explicitPaths...)
	for _, text := range texts {
		candidates = append(candidates, extractReferencedPaths(text)...)
	}

	seen := make(map[string]struct{}, len(candidates))
	files := make([]agent.InlinedContextFile, 0, maxInlinedContextFiles)
	totalBytes := 0

	for _, raw := range candidates {
		if len(files) >= maxInlinedContextFiles || totalBytes >= maxInlinedTotalBytes {
			break
		}
		rel := cleanCandidateRelPath(raw)
		if rel == "" {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}

		if isSensitiveContextPath(rel) {
			continue
		}

		fullPath, ok := resolveSafeFileWithinRoot(absRoot, rel)
		if !ok {
			continue
		}
		remaining := maxInlinedTotalBytes - totalBytes
		limit := maxInlinedFileBytes
		if remaining < limit {
			limit = remaining
		}
		content, truncated, ok := readBoundedTextFile(fullPath, limit)
		if !ok {
			continue
		}
		totalBytes += len(content)
		files = append(files, agent.InlinedContextFile{
			Path:      filepath.ToSlash(rel),
			Content:   content,
			Truncated: truncated,
		})
	}
	return files
}

func extractReferencedPaths(text string) []string {
	matches := referencedPathPattern.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		candidate := m[1]
		if candidate == "" {
			candidate = m[2]
		}
		candidate = strings.TrimSpace(candidate)
		if candidate != "" {
			out = append(out, candidate)
		}
	}
	return out
}

func cleanCandidateRelPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, "\"'()[]{}.,;:")
	if trimmed == "" || strings.Contains(trimmed, "://") || strings.ContainsAny(trimmed, "*?[]") {
		return ""
	}
	// 去除 path:line 形式的行号后缀。
	if idx := strings.IndexByte(trimmed, ':'); idx > 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.TrimPrefix(trimmed, "./")
	if trimmed == "" || filepath.IsAbs(trimmed) {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return ""
	}
	return cleaned
}

func isSensitiveContextPath(rel string) bool {
	slash := strings.ToLower(filepath.ToSlash(rel))
	base := filepath.Base(slash)
	if strings.HasPrefix(slash, ".git/") || slash == ".git" || strings.HasPrefix(slash, ".skills-seed/") {
		return true
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return false
}

func resolveSafeFileWithinRoot(absRoot, rel string) (string, bool) {
	joined := filepath.Join(absRoot, rel)
	info, err := os.Stat(joined)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return "", false
	}
	realPath, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", false
	}
	relCheck, err := filepath.Rel(absRoot, realPath)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", false
	}
	return realPath, true
}

func readBoundedTextFile(path string, limit int) (string, bool, bool) {
	if limit <= 0 {
		return "", false, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return "", false, false
	}
	// 跳过二进制文件（NUL 字节或非法 UTF-8 采样）。
	sample := data
	if len(sample) > 1024 {
		sample = sample[:1024]
	}
	if bytes.IndexByte(sample, 0) >= 0 || !utf8.Valid(sample) {
		return "", false, false
	}
	truncated := false
	if len(data) > limit {
		data = data[:limit]
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
		truncated = true
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return "", false, false
	}
	return content, truncated, true
}
