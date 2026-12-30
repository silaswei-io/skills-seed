package skilloutput

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommonMarkCodeFenceDetection(t *testing.T) {
	ch, n := DetectCodeFenceStart("```go")
	require.Equal(t, byte('`'), ch)
	require.Equal(t, 3, n)

	ch, n = DetectCodeFenceStart("   ````text")
	require.Equal(t, byte('`'), ch)
	require.Equal(t, 4, n)

	ch, n = DetectCodeFenceStart("~~~mermaid")
	require.Equal(t, byte('~'), ch)
	require.Equal(t, 3, n)

	ch, n = DetectCodeFenceStart("    ```go")
	require.Equal(t, byte(0), ch, "4-space indented line is not a CommonMark fence")
	require.Equal(t, 0, n)

	ch, n = DetectCodeFenceStart("```go`bad")
	require.Equal(t, byte(0), ch, "backtick fence info string cannot contain backticks")
	require.Equal(t, 0, n)

	require.True(t, IsCodeFenceClose("```", '`', 3))
	require.True(t, IsCodeFenceClose("   ````   ", '`', 3))
	require.False(t, IsCodeFenceClose("```", '`', 4))
	require.False(t, IsCodeFenceClose("    ```", '`', 3))
	require.False(t, IsCodeFenceClose("```go", '`', 3))
	require.False(t, IsCodeFenceClose("~~~", '`', 3))
	require.True(t, IsCodeFenceClose("~~~~", '~', 3))
}
