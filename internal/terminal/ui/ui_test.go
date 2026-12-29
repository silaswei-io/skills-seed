package ui

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/require"
)

func TestColorGatingPrecedence(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			v, ok := m[k]
			return v, ok
		}
	}

	// 1. NO_COLOR 非空最高优先级（即使 FORCE_COLOR=1 且 isTTY=true 也必须禁用）
	require.False(t, resolveColorEnabled(true, false, env(map[string]string{
		"NO_COLOR":    "1",
		"FORCE_COLOR": "1",
	})))

	// 2. --no-color 优先于 FORCE_COLOR 和 TTY
	require.False(t, resolveColorEnabled(true, true, env(map[string]string{
		"FORCE_COLOR": "1",
	})))

	// 3. TERM=dumb 优先于 FORCE_COLOR 和 TTY
	require.False(t, resolveColorEnabled(true, false, env(map[string]string{
		"TERM":        "dumb",
		"FORCE_COLOR": "1",
	})))

	// 4. FORCE_COLOR=1 在非 TTY 下启用颜色
	require.True(t, resolveColorEnabled(false, false, env(map[string]string{
		"FORCE_COLOR": "1",
	})))

	// 5. FORCE_COLOR=0 不强制开启颜色
	require.False(t, resolveColorEnabled(false, false, env(map[string]string{
		"FORCE_COLOR": "0",
	})))

	// 6. 默认回退到 TTY 状态
	require.True(t, resolveColorEnabled(true, false, env(nil)))
	require.False(t, resolveColorEnabled(false, false, env(nil)))

	// 7. 空 NO_COLOR 不禁用颜色（按 no-color.org 规范仅非空值禁用）
	require.True(t, resolveColorEnabled(true, false, env(map[string]string{
		"NO_COLOR": "",
	})))
}

func TestDetectWidthFallbackAndColumns(t *testing.T) {
	var buf bytes.Buffer
	caps := DetectWithEnv(&buf, func(string) (string, bool) { return "", false }, false)
	require.False(t, caps.IsTTY)
	require.False(t, caps.ColorEnabled)
	require.Equal(t, 80, caps.Width)

	capsCols := DetectWithEnv(&buf, func(k string) (string, bool) {
		if k == "COLUMNS" {
			return "120", true
		}
		return "", false
	}, false)
	require.Equal(t, 120, capsCols.Width)
}

func TestPaletteNeverEmitsANSIWhite(t *testing.T) {
	p := PaletteForCapabilities(Capabilities{IsTTY: true, ColorEnabled: true, UnicodeEnabled: true, Width: 80})
	samples := []string{
		p.Plain("hello"),
		p.Bold("title"),
		p.Dim("meta"),
		p.Success("ok"),
		p.Warn("warn"),
		p.Error("err"),
		p.Accent("accent"),
		p.IconOK(),
		p.IconWarn(),
		p.IconErr(),
		p.IconDot(),
	}
	for _, s := range samples {
		require.NotContains(t, s, "\033[37m", "ansiWhite must never be emitted")
	}
	require.Equal(t, "hello", p.Plain("hello"))

	// 非彩色模式下不含任何 ESC
	plain := PaletteForCapabilities(Capabilities{IsTTY: false, ColorEnabled: false, UnicodeEnabled: false, Width: 80})
	require.NotContains(t, plain.Error("fail"), "\033[")
	require.Equal(t, "OK", plain.IconOK())
	require.Equal(t, "WARN", plain.IconWarn())
	require.Equal(t, "ERR", plain.IconErr())
}

func TestANSIAwareCJKWidthAndTruncatePreventsColorBleed(t *testing.T) {
	p := PaletteForCapabilities(Capabilities{IsTTY: true, ColorEnabled: true, UnicodeEnabled: true, Width: 80})
	colored := p.Error("中文测试长标题内容")

	// DisplayWidth 应忽略 ANSI 转义序列，按 CJK 2 列计算（9 个汉字 = 18 列）
	require.Equal(t, 18, DisplayWidth(colored))

	// 截断至 10 列：最多 4 个汉字(8列) + "…"(1列) = 9 列 <= 10，且末尾必补 \033[0m 防止颜色泄漏
	truncated := Truncate(colored, 10)
	require.LessOrEqual(t, DisplayWidth(truncated), 10)
	require.Contains(t, truncated, "…")
	require.True(t, strings.HasSuffix(truncated, ansiReset), "truncated ANSI string must reset color, got %q", truncated)

	// 混合中英文 + 多段 ANSI 序列
	mixed := p.Success("✓") + " " + p.Bold("api-gateway") + " " + p.Dim("同步完成：变更 12 个文件")
	cut := Truncate(mixed, 20)
	require.LessOrEqual(t, DisplayWidth(cut), 20)
	require.True(t, strings.HasSuffix(cut, ansiReset))

	// 未超宽时保持原样
	short := p.Success("短文本")
	require.Equal(t, short, Truncate(short, 20))
}

func TestTruncatePreservesGraphemeClustersZWJEmojiAndANSI(t *testing.T) {
	p := PaletteForCapabilities(Capabilities{IsTTY: true, ColorEnabled: true, UnicodeEnabled: true, Width: 80})

	family := "👨‍👩‍👧‍👦"
	thumbsMed := "👍🏽"
	cases := []struct {
		name  string
		input string
	}{
		{name: "plain ZWJ family", input: "ab" + family + "cd"},
		{name: "colored ZWJ family", input: p.Accent("任务" + family + "完成" + thumbsMed + "结束")},
		{name: "skin tone modifier", input: p.Success("ok " + thumbsMed + " done")},
		{name: "combining accent", input: "cafe\u0301-测试-e\u0301"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for maxW := 1; maxW <= 16; maxW++ {
				cut := Truncate(tc.input, maxW)
				require.LessOrEqual(t, DisplayWidth(cut), maxW, "width=%d cut=%q", maxW, cut)

				plain := StripANSI(cut)
				beforeEllipsis := strings.TrimSuffix(plain, "…")
				require.False(t, strings.HasSuffix(beforeEllipsis, "\u200d"), "dangling ZWJ U+200D at width=%d: %q", maxW, cut)

				// 若输入含完整家庭 ZWJ Emoji，截断结果要么完整保留它，要么完全不包含其拆分后的男性子符
				if strings.Contains(tc.input, family) && strings.Contains(plain, "👨") {
					require.Contains(t, plain, family, "ZWJ family emoji was split at width=%d: %q", maxW, cut)
				}
				// 若输入含带肤色修饰符的 👍🏽，绝不能只剩裸 👍 或裸肤色块 🏽
				if strings.Contains(tc.input, thumbsMed) && (strings.Contains(plain, "👍") || strings.Contains(plain, "🏽")) {
					require.Contains(t, plain, thumbsMed, "skin-tone emoji was split at width=%d: %q", maxW, cut)
				}
				// 若带 ANSI 且被截断，末尾必须闭合 reset 防颜色泄漏
				if strings.Contains(tc.input, "\033[") && cut != tc.input && maxW > 1 {
					require.True(t, strings.HasSuffix(cut, ansiReset), "missing ansi reset at width=%d: %q", maxW, cut)
				}
			}
		})
	}
}

func TestTableAndKVTableCJKAlignmentAndEmptyState(t *testing.T) {
	var buf bytes.Buffer
	err := (Table{
		Headers:      []string{"ID", "名称", "范围"},
		Rows:         nil,
		EmptyMessage: "暂无规则",
	}).Render(&buf)
	require.NoError(t, err)
	require.Equal(t, "暂无规则\n", buf.String())

	buf.Reset()
	err = (Table{
		Headers: []string{"ID", "名称", "范围"},
		Rows: [][]string{
			{"r1", "数据库安全规范", "backend"},
			{"rule-long", "API", "all"},
		},
	}).Render(&buf)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	require.Len(t, lines, 3)

	// 验证第三列（"范围" / "backend" / "all"）在终端显示列上严格左对齐
	col3Pos := func(line, token string) int {
		idx := strings.Index(line, token)
		require.GreaterOrEqual(t, idx, 0, "missing %q in %q", token, line)
		return DisplayWidth(line[:idx])
	}
	pos0 := col3Pos(lines[0], "范围")
	pos1 := col3Pos(lines[1], "backend")
	pos2 := col3Pos(lines[2], "all")
	require.Equal(t, pos0, pos1)
	require.Equal(t, pos1, pos2)

	// KVTable CJK 键对齐
	buf.Reset()
	err = (KVTable{
		Indent: "  ",
		Gap:    2,
		Rows: []KVRow{
			{Key: "全局配置", Value: "/tmp/config.yaml", Meta: "(0600)"},
			{Key: "API Key", Value: "sk-****89ab", Meta: "(global)"},
		},
	}).Render(&buf)
	require.NoError(t, err)
	kvLines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	require.Len(t, kvLines, 2)
	valPos0 := DisplayWidth(kvLines[0][:strings.Index(kvLines[0], "/tmp/config.yaml")])
	valPos1 := DisplayWidth(kvLines[1][:strings.Index(kvLines[1], "sk-****89ab")])
	require.Equal(t, valPos0, valPos1)
}

func TestFormatDuration(t *testing.T) {
	require.Equal(t, "0ms", FormatDuration(0))
	require.Equal(t, "<1ms", FormatDuration(500*time.Microsecond))
	require.Equal(t, "320ms", FormatDuration(320*time.Millisecond))
	require.Equal(t, "1.4s", FormatDuration(1420*time.Millisecond))
	require.Equal(t, "42s", FormatDuration(42*time.Second))
	require.Equal(t, "1m12s", FormatDuration(72*time.Second))
}

type sampleProviderError struct{}

func (sampleProviderError) Error() string { return "raw error" }
func (sampleProviderError) UIErrorDetail() (string, string, string, []string) {
	return "结构化标题", "具体原因", ".skills-seed/runtime/diag.json", []string{"第一步建议", "第二步建议"}
}

func TestRenderErrorStructuredAndFallbacks(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	var buf bytes.Buffer
	RenderError(&buf, sampleProviderError{})
	out := buf.String()
	require.Contains(t, out, "结构化标题")
	require.Contains(t, out, "原因")
	require.Contains(t, out, "具体原因")
	require.Contains(t, out, "诊断")
	require.Contains(t, out, ".skills-seed/runtime/diag.json")
	require.Contains(t, out, "建议")
	require.Contains(t, out, "第一步建议")
	require.Contains(t, out, "第二步建议")

	buf.Reset()
	RenderError(&buf, errors.New("HTTP 429 Too Many Requests"))
	require.Contains(t, buf.String(), "429")
	require.Contains(t, buf.String(), "skills-seed sync --resume")

	buf.Reset()
	RenderError(&buf, errors.New("skill readiness: broken link"))
	require.Contains(t, buf.String(), "就绪校验")
	require.Contains(t, buf.String(), "skills-seed sync --restart")

	buf.Reset()
	RenderError(&buf, errors.New("plain failure"))
	require.Contains(t, buf.String(), "plain failure")
}
