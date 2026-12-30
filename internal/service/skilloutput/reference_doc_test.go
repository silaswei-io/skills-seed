package skilloutput

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvaluateReferenceDocAndInlineMarkdownPreservesFencesAndDemotesHeadings(t *testing.T) {
	t.Run("micro doc strips zh meta and preserves fenced comments", func(t *testing.T) {
		shortDoc := "# 接口契约摘要\n\n**语言**: go | **更新**: 2026-12-30\n\n本页统计 1 个文件。\n\n## Protobuf\n\n```bash\n# shell comment must not be demoted\necho ok\n```\n"
		decision := EvaluateReferenceDoc(shortDoc)
		require.False(t, decision.Standalone)
		require.Contains(t, decision.InlineBody, "## 接口契约摘要")
		require.Contains(t, decision.InlineBody, "### Protobuf")
		require.NotContains(t, decision.InlineBody, "**语言**: go")
		require.Contains(t, decision.InlineBody, "# shell comment must not be demoted")
	})

	t.Run("substantial doc returns Standalone true", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("# Substantial Reference\n\n**Language**: go | **Updated**: 2026-12-30\n\n")
		for i := 0; i < 15; i++ {
			b.WriteString("- Detailed verified item line with substantial useful content for readers.\n")
		}
		decision := EvaluateReferenceDoc(b.String())
		require.True(t, decision.Standalone)
		require.Empty(t, decision.InlineBody)
	})

	t.Run("en-US meta stripping, H6 clamping, 4-space indented non-fence, and immediate fence after H1", func(t *testing.T) {
		doc := "# Summary\n```text\n# inside fence\n```\n\n**Language**: should stay in body\n\n    ```not-a-fence\n###### Deep Heading\n"
		inlined := InlineReferenceMarkdown(doc)
		require.Contains(t, inlined, "## Summary\n\n```text\n# inside fence\n```")
		require.Contains(t, inlined, "**Language**: should stay in body", "meta check must finish once fence starts after top heading")
		require.Contains(t, inlined, "###### Deep Heading", "H6 heading must remain H6 without adding a 7th hash")
		require.NotContains(t, inlined, "####### Deep Heading")
		require.Equal(t, byte(0), func() byte { ch, _ := DetectCodeFenceStart("    ```go"); return ch }(), "4-space indented line is not a CommonMark fence")
	})
}
