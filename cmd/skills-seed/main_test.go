package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/stretchr/testify/require"
)

type fakeStructuredErr struct{}

func (fakeStructuredErr) Error() string { return "raw underlying error" }
func (fakeStructuredErr) UIErrorDetail() (string, string, string, []string) {
	return "结构化错误标题", "详细原因说明", "/tmp/diag.json", []string{"执行修复命令"}
}

func TestExecute(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	ui.SetNoColor(true)
	defer ui.SetNoColor(false)

	var stderr bytes.Buffer
	require.NoError(t, execute(func() error { return nil }, &stderr))
	require.Empty(t, stderr.String())

	wantErr := errors.New("startup failed")
	err := execute(func() error { return wantErr }, &stderr)
	require.ErrorIs(t, err, wantErr)
	require.Contains(t, stderr.String(), "startup failed")
	require.NotContains(t, stderr.String(), "\033[", "--no-color must disable ANSI escapes")

	stderr.Reset()
	err = execute(func() error { return fakeStructuredErr{} }, &stderr)
	require.Error(t, err)
	require.Contains(t, stderr.String(), "结构化错误标题")
	require.Contains(t, stderr.String(), "详细原因说明")
	require.Contains(t, stderr.String(), "/tmp/diag.json")
	require.Contains(t, stderr.String(), "执行修复命令")
}
