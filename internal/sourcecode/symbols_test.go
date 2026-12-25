package sourcecode

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/stretchr/testify/require"
)

func TestCompatibleKindUsesCanonicalTagFamilies(t *testing.T) {
	tests := []struct {
		requested string
		actual    string
		want      bool
	}{
		{requested: "function", actual: "func", want: true},
		{requested: "method", actual: "func", want: true},
		{requested: "function", actual: "component", want: true},
		{requested: "type", actual: "struct", want: true},
		{requested: "type", actual: "type_alias", want: true},
		{requested: "type", actual: "class", want: true},
		{requested: "type", actual: "interface", want: true},
		{requested: "type", actual: "func", want: false},
		{requested: "file", actual: "struct", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.requested+"-"+tt.actual, func(t *testing.T) {
			require.Equal(t, tt.want, compatibleKind(tt.requested, tt.actual))
		})
	}
}

func TestSimpleSymbolNameKeepsQualifiedReceiverMethods(t *testing.T) {
	tests := map[string]string{
		"component.Check":          "Check",
		"(*component.Worker).Run":  "Run",
		"component::Worker::Start": "Start",
		"component.Worker::Start":  "Start",
		"func Invalid()":           "",
	}

	for input, expected := range tests {
		t.Run(input, func(t *testing.T) {
			require.Equal(t, expected, simpleSymbolName(input))
		})
	}
}

func TestNodesToSymbolsExtractsDeclarationSignaturesWithoutBody(t *testing.T) {
	src := []byte("package service\n\nfunc Start(\n\tctx string,\n) error {\n\treturn nil\n}\n")
	nodes := []codegraph.Node{
		{Name: "service.go", Kind: "file", Path: "service.go", Line: 1, EndLine: 7},
		{Name: "Start", Kind: "function", Path: "service.go", Line: 3, EndLine: 7, Signature: "(ctx string) error"},
	}

	symbols := nodesToSymbols(nodes, src)
	require.Len(t, symbols, 1)
	require.Equal(t, "Start", symbols[0].Name)
	require.Equal(t, "function", symbols[0].Kind)
	require.Equal(t, 3, symbols[0].Line)
	require.Equal(t, "func Start(ctx string) error", symbols[0].Signature)
}
