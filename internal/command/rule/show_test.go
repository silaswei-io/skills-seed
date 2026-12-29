package rule

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/stretchr/testify/require"
)

func TestRuleShowEmptyTableAndCJKAlignmentAndCleanJSONStdout(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	// 1. 空规则列表展示友好提示，而非裸表头
	var buf bytes.Buffer
	require.NoError(t, writeList(&buf, nil))
	require.Contains(t, buf.String(), "暂无规则")

	// 2. CJK 表格列对齐
	buf.Reset()
	require.NoError(t, writeList(&buf, []summaryView{
		{ID: "r1", Name: "数据库安全规范", Target: "workspace", AffectedProjects: []string{"api"}, UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "rule-long-id", Name: "API", Target: "project", AffectedProjects: []string{"web"}, UpdatedAt: "2026-01-02T00:00:00Z"},
	}))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 3)
	colPos := func(line, token string) int {
		idx := strings.Index(line, token)
		require.GreaterOrEqual(t, idx, 0)
		return ui.DisplayWidth(line[:idx])
	}
	require.Equal(t, colPos(lines[0], "更新时间"), colPos(lines[1], "2026-01-01T00:00:00Z"))
	require.Equal(t, colPos(lines[1], "2026-01-01T00:00:00Z"), colPos(lines[2], "2026-01-02T00:00:00Z"))

	// 3. --format json 输出期间即使 logger 打日志，stdout 仍 100% 为纯净无 ANSI 的 JSON
	var stdoutBuf, stderrBuf bytes.Buffer
	ui.SetWriters(&stdoutBuf, &stderrBuf)
	defer ui.ResetWriters()

	logger.Info("background status log")
	logger.Warn("background warning log")
	require.NoError(t, writeJSON(&stdoutBuf, []summaryView{{ID: "r1", Name: "中文规则"}}))

	require.NotContains(t, stdoutBuf.String(), "\033[")
	require.NotContains(t, stdoutBuf.String(), "background")
	var parsed []summaryView
	require.NoError(t, json.Unmarshal(stdoutBuf.Bytes(), &parsed))
	require.Len(t, parsed, 1)
	require.Contains(t, stderrBuf.String(), "background status log")
}
