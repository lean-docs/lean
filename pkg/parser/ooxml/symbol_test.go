package ooxml

import (
	"testing"

	exporter "github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/stretchr/testify/require"
)

func TestSymbolCharacterRoundTrip(t *testing.T) {
	input := buildDocx(t, para(`<w:r><w:sym w:font="Wingdings" w:char="F03A" /></w:r>`))
	doc, err := Parse(input)
	require.NoError(t, err)
	symbol := firstParagraph(t, doc).Runs[0].Symbol
	require.NotNil(t, symbol)
	require.Equal(t, "Wingdings", symbol.Font)
	require.Equal(t, "F03A", symbol.Char)
	data, err := exporter.Export(doc)
	require.NoError(t, err)
	reopened, err := Parse(data)
	require.NoError(t, err)
	require.Equal(t, firstParagraph(t, doc).Runs, firstParagraph(t, reopened).Runs)
}
