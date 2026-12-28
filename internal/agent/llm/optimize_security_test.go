package llm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestCollectOptimizeContextFilesBlocksSymlinkSensitiveAndEscapeBypass(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside.txt")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "docs"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "certs"), 0o755))
	require.NoError(t, os.WriteFile(outside, []byte("outside-secret\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("API_SECRET=topsecret\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "certs", "prod.key"), []byte("PRIVATE-KEY-MATERIAL\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "docs", "safe.md"), []byte("# Safe Guide\nWrap errors.\n"), 0o644))

	// 通过仓内无害名称软链指向敏感文件（.env / .key）以及仓外文件。
	require.NoError(t, os.Symlink("../.env", filepath.Join(root, "docs", "config-link.txt")))
	require.NoError(t, os.Symlink("../certs/prod.key", filepath.Join(root, "docs", "key-link.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "docs", "outside-link.txt")))

	files := collectOptimizeContextFiles(
		root,
		[]string{"docs/config-link.txt", "docs/key-link.txt", "docs/outside-link.txt", "docs/safe.md"},
		"Check `docs/config-link.txt`, `docs/key-link.txt`, `docs/outside-link.txt`, and `docs/safe.md`.",
	)
	require.Len(t, files, 1)
	require.Equal(t, "docs/safe.md", files[0].Path)
	require.Contains(t, files[0].Content, "Wrap errors.")
}

func TestReadBoundedTextFileHandlesUTF8MultibyteAcross1024Boundary(t *testing.T) {
	dir := t.TempDir()

	// 构造 3 字节中文字符分别在 1024 字节处切分 1 字节和 2 字节，以及 4 字节 emoji 跨 1024 边界的合法文本文件。
	cases := []struct {
		name   string
		prefix int
		multi  string
	}{
		{name: "3-byte-hanzi-split-1-byte", prefix: 1023, multi: "中文规范说明：跨边界不能误判为二进制。"},
		{name: "3-byte-hanzi-split-2-bytes", prefix: 1022, multi: "中文规范说明：双字节前缀跨边界不能误判。"},
		{name: "4-byte-emoji-split-across-1024", prefix: 1022, multi: "🚀中文文档说明：四字节字符跨边界。"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Repeat("a", tc.prefix) + tc.multi + "\n" + strings.Repeat("b", 200)
			// 确认原始 1024 字节切片确实不合法 UTF-8，确保单测真正覆盖修复点。
			require.False(t, utf8.Valid([]byte(raw)[:1024]), "fixture must split a multibyte UTF-8 rune across byte 1024")

			p := filepath.Join(dir, tc.name+".md")
			require.NoError(t, os.WriteFile(p, []byte(raw), 0o644))

			content, truncated, ok := readBoundedTextFile(p, maxInlinedFileBytes)
			require.True(t, ok, "valid UTF-8 file spanning 1024-byte boundary must not be dropped as binary")
			require.False(t, truncated)
			require.True(t, utf8.ValidString(content))
			require.Contains(t, content, tc.multi)
		})
	}

	// 真实二进制或非法 UTF-8 仍必须被拒绝。
	binPath := filepath.Join(dir, "binary.bin")
	require.NoError(t, os.WriteFile(binPath, append([]byte("hello"), 0x00, 0x01, 0x02), 0o644))
	_, _, ok := readBoundedTextFile(binPath, maxInlinedFileBytes)
	require.False(t, ok)

	badUTF8Path := filepath.Join(dir, "bad-utf8.txt")
	require.NoError(t, os.WriteFile(badUTF8Path, []byte{0xff, 0xfe, 'a', 'b'}, 0o644))
	_, _, ok = readBoundedTextFile(badUTF8Path, maxInlinedFileBytes)
	require.False(t, ok)
}

func TestReadBoundedTextFileBoundsLargeFileWithoutUnboundedRead(t *testing.T) {
	dir := t.TempDir()
	largePath := filepath.Join(dir, "large.txt")

	// 写入 2 MiB 含中文的合法大文件，验证仅按 limit+1 字节有界读取且正确标记截断、截断处保持合法 UTF-8。
	chunk := bytes.Repeat([]byte("规则条目-1234567890\n"), 64*1024)
	require.NoError(t, os.WriteFile(largePath, chunk, 0o644))

	content, truncated, ok := readBoundedTextFile(largePath, 257)
	require.True(t, ok)
	require.True(t, truncated)
	require.LessOrEqual(t, len(content), 257)
	require.True(t, utf8.ValidString(content))
	require.Contains(t, content, "规则条目")
}
