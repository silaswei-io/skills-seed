package ui

import (
	"fmt"
	"io"
	"strings"
)

// KVRow 表示对齐键值表中的一行。
type KVRow struct {
	Key   string
	Value string
	// Meta 为可选尾部弱化注释（如 "(global)" 或 "(0600)"）。
	Meta string
}

// KVTable 渲染 CJK 等宽对齐的键值区块。
type KVTable struct {
	Indent string
	Gap    int
	Rows   []KVRow
}

// Render 将 KVTable 输出至 w。
func (t KVTable) Render(w io.Writer) error {
	if len(t.Rows) == 0 {
		return nil
	}
	p := NewPalette(w)
	indent := t.Indent
	if indent == "" {
		indent = "  "
	}
	gap := t.Gap
	if gap <= 0 {
		gap = 2
	}

	maxKeyWidth := 0
	for _, row := range t.Rows {
		if width := DisplayWidth(row.Key); width > maxKeyWidth {
			maxKeyWidth = width
		}
	}
	spacer := strings.Repeat(" ", gap)
	for _, row := range t.Rows {
		if strings.TrimSpace(row.Key) == "" && strings.TrimSpace(row.Value) == "" {
			continue
		}
		keyCell := PadRight(p.Dim(row.Key), maxKeyWidth)
		val := row.Value
		if strings.TrimSpace(row.Meta) != "" {
			val = val + " " + p.Dim(row.Meta)
		}
		if _, err := fmt.Fprintf(w, "%s%s%s%s\n", indent, keyCell, spacer, val); err != nil {
			return err
		}
	}
	return nil
}

// Table 渲染基于 ANSI-aware go-runewidth 的等宽表格，替代在 CJK 下必然错位的 text/tabwriter。
type Table struct {
	Headers      []string
	Rows         [][]string
	Indent       string
	Gap          int
	EmptyMessage string
}

// Render 将表格写入 w。若无数据行且设置了 EmptyMessage，则输出友好的空态提示。
func (t Table) Render(w io.Writer) error {
	p := NewPalette(w)
	if len(t.Rows) == 0 && strings.TrimSpace(t.EmptyMessage) != "" {
		_, err := fmt.Fprintf(w, "%s%s\n", t.Indent, p.Dim(t.EmptyMessage))
		return err
	}
	colCount := len(t.Headers)
	for _, row := range t.Rows {
		if len(row) > colCount {
			colCount = len(row)
		}
	}
	if colCount == 0 {
		return nil
	}
	gap := t.Gap
	if gap <= 0 {
		gap = 2
	}
	widths := make([]int, colCount)
	for i, h := range t.Headers {
		if width := DisplayWidth(h); width > widths[i] {
			widths[i] = width
		}
	}
	for _, row := range t.Rows {
		for i, cell := range row {
			if width := DisplayWidth(cell); width > widths[i] {
				widths[i] = width
			}
		}
	}

	spacer := strings.Repeat(" ", gap)
	writeRow := func(cells []string, isHeader bool) error {
		var b strings.Builder
		b.WriteString(t.Indent)
		for i := 0; i < colCount; i++ {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			if isHeader {
				cell = p.Bold(cell)
			}
			if i < colCount-1 {
				b.WriteString(PadRight(cell, widths[i]))
				b.WriteString(spacer)
			} else {
				b.WriteString(cell)
			}
		}
		_, err := fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
		return err
	}

	if len(t.Headers) > 0 {
		if err := writeRow(t.Headers, true); err != nil {
			return err
		}
	}
	for _, row := range t.Rows {
		if err := writeRow(row, false); err != nil {
			return err
		}
	}
	return nil
}

// WriteHeader 渲染命令顶层标题行（加粗标题 + 可选弱化元信息）。
func WriteHeader(w io.Writer, title string, meta string) error {
	p := NewPalette(w)
	if strings.TrimSpace(meta) == "" {
		_, err := fmt.Fprintln(w, p.Bold(title))
		return err
	}
	_, err := fmt.Fprintf(w, "%s  %s\n", p.Bold(title), p.Dim(meta))
	return err
}

// WriteSection 渲染二级分组标题。
func WriteSection(w io.Writer, title string) error {
	p := NewPalette(w)
	_, err := fmt.Fprintln(w, p.Bold(title))
	return err
}
