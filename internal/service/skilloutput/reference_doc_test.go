package skilloutput

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvaluateReferenceDocAndInlineMarkdownPreservesFencesAndDemotesHeadings(t *testing.T) {
	shortDoc := "# 接口契约摘要\n\n**语言**: go | **更新**: 2026-12-30\n\n本页统计 1 个文件。\n\n## Protobuf\n\n```bash\n# shell comment must not be demoted\necho ok\n```\n"
	decision := EvaluateReferenceDoc(shortDoc)
	require.False(t, decision.Standalone)
	require.Contains(t, decision.InlineBody, "## 接口契约摘要")
	require.Contains(t, decision.InlineBody, "### Protobuf")
	require.NotContains(t, decision.InlineBody, "**语言**: go")
	require.Contains(t, decision.InlineBody, "# shell comment must not be demoted")
}
