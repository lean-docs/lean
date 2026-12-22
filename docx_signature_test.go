package lean

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSignatureIgnoresEquivalentMarkup(t *testing.T) {
	for _, tc := range []struct{ name, source, export string }{
		{"implicit vertical merge continuation", `<w:tc><w:tcPr><w:vMerge w:val="continue"/></w:tcPr></w:tc>`, `<w:tc><w:tcPr><w:vMerge/></w:tcPr></w:tc>`},
		{"text split by a rendering hint", `<w:r><w:t>the first</w:t><w:lastRenderedPageBreak/><w:t xml:space="preserve"> one</w:t></w:r>`, `<w:r><w:t xml:space="preserve">the first one</w:t></w:r>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wrap := func(body string) []byte {
				return []byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p>` + body + `</w:p></w:body></w:document>`)
			}
			source, err := storyEvents(wrap(tc.source), nil)
			require.NoError(t, err)
			export, err := storyEvents(wrap(tc.export), nil)
			require.NoError(t, err)
			require.Equal(t, source, export)
		})
	}
}

func TestStoryComparisonDeniesUnmodelledChanges(t *testing.T) {
	wrap := func(s string) []byte {
		return []byte(`<w:p xmlns:w="` + wordNS + `" xmlns:x="urn:example">` + s + `</w:p>`)
	}
	for _, pair := range [][2]string{
		{`<w:tcMar><w:left/><w:left/></w:tcMar>`, `<w:tcMar><w:left/></w:tcMar>`},
		{`<w:tcMar><w:start/></w:tcMar>`, `<w:tcMar><w:left/></w:tcMar>`},
		{`<w:tcMar><x:left/><w:top/></w:tcMar>`, `<w:tcMar><w:top/><x:left/></w:tcMar>`},
		{`<w:tr><w:tc/><w:tc><w:p/></w:tc></w:tr>`, `<w:tr><w:tc><w:p/></w:tc><w:tc/></w:tr>`},
		{`<w:r><w:t>A</w:t><x:future/></w:r>`, `<w:r><w:t>A</w:t></w:r>`},
		{`<w:r><w:t x:future="1">A</w:t></w:r>`, `<w:r><w:t>A</w:t></w:r>`},
		{`<w:r><w:t>A</w:t></w:r>`, `<w:r><x:t>A</x:t></w:r>`},
		{`<w:r><w:t>A</w:t><w:tab/></w:r>`, `<w:r><w:tab/><w:t>A</w:t></w:r>`},
		{`<w:r><w:rPr><w:vanish/></w:rPr><w:t>A</w:t></w:r><w:r><w:t>B</w:t></w:r>`, `<w:r><w:rPr><w:vanish/></w:rPr><w:t>AB</w:t></w:r>`},
		{`<w:r><w:t>A</w:t></w:r>`, `<w:r><w:t>A </w:t></w:r>`},
	} {
		a, e := storyEvents(wrap(pair[0]), nil)
		require.NoError(t, e)
		b, e := storyEvents(wrap(pair[1]), nil)
		require.NoError(t, e)
		require.NotEqual(t, a, b, pair)
	}
}

func TestStoryLargeParagraph(t *testing.T) {
	runs := strings.Repeat("<w:r><w:t>Ouch</w:t></w:r>", 16000)
	raw := []byte(`<w:p xmlns:w="` + wordNS + `">` + runs + "</w:p>")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	events, e := storyEvents(raw, nil)
	runtime.ReadMemStats(&after)
	require.NoError(t, e)
	require.Contains(t, events, structureEvent{"#text", strings.Repeat("Ouch", 16000)})
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(128<<20))
}

func BenchmarkDOCXComparison(b *testing.B) {
	for _, name := range []string{"testdata/fixtures/ooxml/python-docx/having-images.docx", "testdata/fixtures/ooxml/reference/docx-rs/image_inline_and_anchor.docx", "4000", "8000", "16000"} {
		var data, raw []byte
		rels := map[string]string{}
		if n, err := strconv.Atoi(name); err == nil {
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			f, err := z.Create("word/document.xml")
			require.NoError(b, err)
			raw = []byte(`<w:document xmlns:w="` + wordNS + `"><w:body><w:p>` + strings.Repeat("<w:r><w:t>Ouch</w:t></w:r>", n) + `</w:p><w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:bottom="1440" w:left="1440" w:right="1440" w:gutter="0"/></w:sectPr></w:body></w:document>`)
			_, err = f.Write(raw)
			require.NoError(b, err)
			require.NoError(b, z.Close())
			data = buf.Bytes()
		} else {
			data, err = os.ReadFile(name)
			require.NoError(b, err)
			z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			require.NoError(b, e)
			for _, f := range z.File {
				switch f.Name {
				case "word/document.xml":
					raw, e = partBytes(f)
					require.NoError(b, e)
				case "word/_rels/document.xml.rels":
					content, e := partBytes(f)
					require.NoError(b, e)
					var list relationshipList
					require.NoError(b, xml.Unmarshal(content, &list))
					for _, r := range list.Items {
						rels[r.ID] = r.Target
					}
				}
			}
		}
		b.Run(filepath.Base(name)+"/storyEvents", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, e := storyEvents(raw, rels)
				if e != nil {
					b.Fatal(e)
				}
			}
		})
		b.Run(filepath.Base(name)+"/OpenDOCX", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, r, e := OpenDOCX(data)
				if e != nil || !r.Editable {
					b.Fatal(e, r.Unsupported)
				}
			}
		})
	}
}

func TestPropertyOrder(t *testing.T) {
	for _, tc := range []struct{ parent, first, second string }{
		{"tcMar", "start", "end"}, {"tblCellMar", "bottom", "left"},
		{"tblBorders", "insideV", "start"}, {"tcBorders", "end", "insideH"},
		{"pBdr", "between", "left"}, {"pgBorders", "right", "bottom"},
		{"pPr", "jc", "spacing"}, {"rPr", "i", "b"}, {"numPr", "numId", "ilvl"},
		{"tblPr", "tblW", "jc"}, {"trPr", "tblHeader", "trHeight"}, {"tcPr", "tcMar", "tcW"},
		{"sectPr", "pgMar", "pgSz"}, {"style", "name", "basedOn"}, {"tblStylePr", "tcPr", "pPr"},
		{"lvl", "lvlText", "start"}, {"lvlOverride", "lvl", "startOverride"},
	} {
		t.Run(tc.parent, func(t *testing.T) {
			events := func(a, b string) []structureEvent {
				raw := `<w:` + tc.parent + ` xmlns:w="` + wordNS + `"><w:` + a + `/><w:` + b + `/></w:` + tc.parent + `>`
				raw = strings.ReplaceAll(raw, "<w:pPr/>", "<w:pPr><w:keepNext/></w:pPr>")
				got, err := storyEvents([]byte(raw), nil)
				require.NoError(t, err)
				return got
			}
			require.Equal(t, events(tc.first, tc.second), events(tc.second, tc.first))
		})
	}
}
