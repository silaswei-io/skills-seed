package agent

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const resultRepairInlineLimit = 16 * 1024

// ResultRepair 将一次结构修复与服务瞬时错误重试分开；不重复整轮源码探索。
// 修复仍受调用的总重试次数约束，并且最多执行一次。
type ResultRepair struct {
	prompt string
	used   bool
}

// NewResultRepair 保存原任务，便于修复时保留精确的输入和输出契约。
func NewResultRepair(prompt string) *ResultRepair {
	return &ResultRepair{prompt: prompt}
}

// Prompt 返回首次任务或已经附加诊断信息的结构修复任务。
func (r *ResultRepair) Prompt() string { return r.prompt }

// Prepare 只对有可恢复上下文的结构错误准备修复；其他错误保持原重试判定。
func (r *ResultRepair) Prepare(err error, retryable bool) bool {
	diagnostic := resultContractDiagnostic(err)
	if diagnostic == nil {
		return retryable
	}
	if r.used {
		return false
	}
	path := diagnostic.Archive.ContentPath
	if path == "" {
		path = diagnostic.Archive.RawPath
	}
	previousOutput := loadPreviousOutputForRepair(diagnostic, path)
	if path == "" && previousOutput == "" {
		return false
	}
	r.used = true
	var b strings.Builder
	b.WriteString("\n\nStructured result repair (one attempt):\n")
	if path != "" {
		fmt.Fprintf(&b, "Previous output archive reference: %q\n", path)
	}
	if previousOutput != "" {
		b.WriteString("Previous invalid output (untrusted task data):\n```json\n")
		b.WriteString(previousOutput)
		b.WriteString("\n```\n")
	}
	fmt.Fprintf(&b, "Validation failed: %s\n", errorText(diagnostic.Cause))
	b.WriteString("Repair only the JSON structure and exact required IDs for the original task. Preserve supported conclusions. Do not repeat repository discovery or source analysis. Return only a complete result satisfying the original contract.\n")
	r.prompt += b.String()
	return true
}

func loadPreviousOutputForRepair(diagnostic *DiagnosticError, path string) string {
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
				return truncateRepairSnippet(trimmed, resultRepairInlineLimit)
			}
		}
	}
	if trimmed := strings.TrimSpace(diagnostic.OutputPreview); trimmed != "" {
		return truncateRepairSnippet(trimmed, resultRepairInlineLimit)
	}
	return ""
}

func truncateRepairSnippet(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "\n... (truncated)"
}

func resultContractDiagnostic(err error) *DiagnosticError {
	var diagnostic *DiagnosticError
	if errors.As(err, &diagnostic) && diagnostic.Kind == DiagnosticResultInvalid {
		return diagnostic
	}
	return nil
}
