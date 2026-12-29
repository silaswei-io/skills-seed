package ui

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
)

// ErrorDetail 描述一个结构化的终端错误块。
type ErrorDetail struct {
	Title       string
	Cause       string
	Diagnostics string
	Hints       []string
}

// ErrorDetailProvider 允许业务错误在不反向依赖 ui 包的情况下提供结构化渲染信息。
type ErrorDetailProvider interface {
	UIErrorDetail() (title, cause, diagnostics string, hints []string)
}

// RenderError 将错误渲染为结构化、无重复的终端错误块（输出到 w，通常为 os.Stderr）。
func RenderError(w io.Writer, err error) {
	if err == nil || w == nil {
		return
	}
	detail := ClassifyError(err)
	RenderErrorDetail(w, detail)
}

// RenderErrorDetail 将 ErrorDetail 渲染到指定输出流。
func RenderErrorDetail(w io.Writer, detail ErrorDetail) {
	if w == nil {
		return
	}
	p := NewPalette(w)
	title := strings.TrimSpace(detail.Title)
	if title == "" {
		title = i18n.Get("CliFatalError")
	}
	_, _ = fmt.Fprintf(w, "%s %s\n", p.IconErr(), p.Bold(title))

	var rows []KVRow
	if cause := strings.TrimSpace(detail.Cause); cause != "" {
		rows = append(rows, KVRow{Key: i18n.Get("UIErrorLabelCause"), Value: cause})
	}
	if diag := strings.TrimSpace(detail.Diagnostics); diag != "" {
		rows = append(rows, KVRow{Key: i18n.Get("UIErrorLabelDiagnostics"), Value: p.Dim(diag)})
	}
	var cleanHints []string
	for _, hint := range detail.Hints {
		if trimmed := strings.TrimSpace(hint); trimmed != "" {
			cleanHints = append(cleanHints, trimmed)
		}
	}
	hintLabel := i18n.Get("UIErrorLabelHint")
	labelWidth := 0
	for _, r := range rows {
		if kw := DisplayWidth(r.Key); kw > labelWidth {
			labelWidth = kw
		}
	}
	if len(cleanHints) > 0 {
		if kw := DisplayWidth(hintLabel); kw > labelWidth {
			labelWidth = kw
		}
	}
	for _, r := range rows {
		_, _ = fmt.Fprintf(w, "  %s  %s\n", PadRight(p.Dim(r.Key), labelWidth), r.Value)
	}
	contIndent := "  " + strings.Repeat(" ", labelWidth+2)
	for idx, hint := range cleanHints {
		if idx == 0 {
			_, _ = fmt.Fprintf(w, "  %s  %s\n", PadRight(p.Dim(hintLabel), labelWidth), hint)
		} else {
			_, _ = fmt.Fprintf(w, "%s%s\n", contIndent, hint)
		}
	}
}

// ClassifyError 提取错误的结构化展示信息；优先使用 ErrorDetailProvider，其次做常见错误启发式归类。
func ClassifyError(err error) ErrorDetail {
	if err == nil {
		return ErrorDetail{}
	}
	var provider ErrorDetailProvider
	if errors.As(err, &provider) {
		title, cause, diagnostics, hints := provider.UIErrorDetail()
		if strings.TrimSpace(title) != "" {
			return ErrorDetail{
				Title:       title,
				Cause:       cause,
				Diagnostics: diagnostics,
				Hints:       hints,
			}
		}
	}

	msg := strings.TrimSpace(err.Error())
	lower := strings.ToLower(msg)

	// 1. 缺少 API Key / LLM 不可用
	if strings.Contains(lower, "api key") &&
		(strings.Contains(msg, "尚未配置") || strings.Contains(lower, "no usable api key") ||
			strings.Contains(lower, "missing api key") || strings.Contains(lower, "not configured")) {
		return ErrorDetail{
			Title: i18n.Get("UIErrorTitleMissingAPIKey"),
			Cause: msg,
			Hints: []string{
				i18n.Get("UIErrorHintMissingAPIKeyAuth"),
				i18n.Get("UIErrorHintMissingAPIKeyLocalOnly"),
			},
		}
	}

	// 2. HTTP 429 限流 / 重试耗尽
	if strings.Contains(lower, "429") || strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many requests") {
		return ErrorDetail{
			Title: i18n.Get("UIErrorTitleRateLimit"),
			Cause: msg,
			Hints: []string{
				i18n.Get("UIErrorHintRateLimit"),
			},
		}
	}

	// 3. 跨主机 Key 保护
	if strings.Contains(lower, "cross-host") || strings.Contains(msg, "跨主机") {
		return ErrorDetail{
			Title: i18n.Get("UIErrorTitleCrossHostKey"),
			Cause: msg,
			Hints: []string{
				i18n.Get("UIErrorHintCrossHostKey"),
			},
		}
	}

	// 4. 技能产物就绪校验失败
	if strings.Contains(lower, "skill readiness:") || strings.Contains(msg, "就绪校验") {
		return ErrorDetail{
			Title: i18n.Get("UIErrorTitleReadiness"),
			Cause: msg,
			Hints: []string{
				i18n.Get("UIErrorHintReadiness"),
			},
		}
	}

	// 5. 未初始化项目
	if msg == i18n.Get("ErrNotInitialized") || strings.Contains(lower, "not initialized") {
		return ErrorDetail{
			Title: msg,
			Hints: []string{
				i18n.Get("UIErrorHintRunInit"),
			},
		}
	}

	return ErrorDetail{
		Title: msg,
	}
}
