package ui

import (
	"fmt"
	"strings"
	"time"
)

// FormatDuration 将耗时格式化为人类友好的紧凑表示（如 320ms / 1.4s / 1m12s），避免快路径出现粗糙的 0s。
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "0ms"
	}
	if d < time.Millisecond {
		return "<1ms"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Round(time.Millisecond).Milliseconds())
	}
	if d < time.Minute {
		tenths := d.Round(100 * time.Millisecond)
		if tenths >= time.Minute {
			return "1m0s"
		}
		secs := tenths.Seconds()
		if secs >= 10 {
			return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
		}
		return fmt.Sprintf("%.1fs", secs)
	}
	rounded := d.Round(time.Second)
	mins := int(rounded / time.Minute)
	secs := int((rounded % time.Minute) / time.Second)
	if mins >= 60 {
		hours := mins / 60
		remMins := mins % 60
		return fmt.Sprintf("%dh%dm%ds", hours, remMins, secs)
	}
	return fmt.Sprintf("%dm%ds", mins, secs)
}

// CompactJoin 使用指定分隔符拼接所有非空（TrimSpace 后）片段。
func CompactJoin(sep string, parts ...string) string {
	filtered := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			filtered = append(filtered, trimmed)
		}
	}
	return strings.Join(filtered, sep)
}
