package llm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	seenReal := make(map[string]struct{}, len(candidates))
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

		// 原始相对路径与 EvalSymlinks 解析后的真实相对路径双侧敏感过滤，防软链绕过。
		if isSensitiveContextPath(rel) {
			continue
		}

		fullPath, realRel, ok := resolveSafeFileWithinRoot(absRoot, rel)
		if !ok {
			continue
		}
		if isSensitiveContextPath(realRel) {
			continue
		}
		if _, dupReal := seenReal[fullPath]; dupReal {
			continue
		}
		seenReal[fullPath] = struct{}{}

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
	slash := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./"))
	base := filepath.Base(slash)
	wrapped := "/" + slash + "/"
	if strings.Contains(wrapped, "/.git/") || slash == ".git" ||
		strings.Contains(wrapped, "/.skills-seed/") || slash == ".skills-seed" ||
		strings.Contains(wrapped, "/.skills-seed.backup/") || slash == ".skills-seed.backup" {
		return true
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}
	switch base {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", ".netrc", ".npmrc", ".pypirc",
		"credentials.json", "secrets.yaml", "secrets.yml", "secrets.json":
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p8", ".p12", ".pfx", ".jks", ".keystore", ".kdbx"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return false
}

func resolveSafeFileWithinRoot(absRoot, rel string) (string, string, bool) {
	joined := filepath.Join(absRoot, rel)
	info, err := os.Stat(joined)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return "", "", false
	}
	realPath, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", "", false
	}
	relCheck, err := filepath.Rel(absRoot, realPath)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", "", false
	}
	return realPath, filepath.ToSlash(filepath.Clean(relCheck)), true
}

func readBoundedTextFile(path string, limit int) (string, bool, bool) {
	if limit <= 0 {
		return "", false, false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false, false
	}
	defer f.Close()

	// 通过 io.LimitReader 严格限制最多读取 limit+1 字节，既能检测是否截断又避免大文件 OOM。
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(data) == 0 {
		return "", false, false
	}
	truncated := len(data) > limit
	if truncated {
		data = data[:limit]
	}

	// 跳过二进制文件（NUL 字节或非法 UTF-8 采样）；对截断样本先回退尾部不完整多字节 UTF-8 续字节再校验。
	sample := data
	if len(sample) > 1024 {
		sample = trimIncompleteTrailingUTF8(sample[:1024])
	} else if truncated {
		sample = trimIncompleteTrailingUTF8(sample)
	}
	if bytes.IndexByte(sample, 0) >= 0 || !utf8.Valid(sample) {
		return "", false, false
	}
	if truncated {
		data = trimIncompleteTrailingUTF8(data)
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return "", false, false
	}
	return content, truncated, true
}

// trimIncompleteTrailingUTF8 仅当切片末尾恰好截断了一个合法 UTF-8 多字节字符时回退该不完整字符的字节，
// 不吞掉非法字节或中间位置的损坏序列，避免中文等多字节文本在 1024/limit 字节边界被误判为二进制。
func trimIncompleteTrailingUTF8(b []byte) []byte {
	n := len(b)
	if n == 0 {
		return b
	}
	start := n - 1
	for steps := 0; start > 0 && steps < 3 && (b[start]&0xC0) == 0x80; steps++ {
		start--
	}
	lead := b[start]
	var expectedLen int
	switch {
	case lead&0x80 == 0x00:
		expectedLen = 1
	case lead&0xE0 == 0xC0:
		expectedLen = 2
	case lead&0xF0 == 0xE0:
		expectedLen = 3
	case lead&0xF8 == 0xF0:
		expectedLen = 4
	default:
		return b
	}
	if n-start < expectedLen {
		return b[:start]
	}
	return b
}
