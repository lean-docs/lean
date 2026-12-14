package lean_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	lean "github.com/lean-docs/lean"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

const symbolsDoc = "docx-rs/image_inline_and_anchor"
const notesDoc = "mammoth.js/endnotes"

func modifyReference(t *testing.T, name, part string, change func(string) string) []byte {
	t.Helper()
	src := referenceDOCX(t, name)
	r, e := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	require.NoError(t, e)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	original := editingPart(t, src, "word/"+part+".xml")
	modified := change(original)
	require.NotEqual(t, original, modified)
	for _, f := range r.File {
		if f.Name != "word/"+part+".xml" {
			require.NoError(t, w.Copy(f))
			continue
		}
		out, e := w.Create(f.Name)
		require.NoError(t, e)
		_, e = io.WriteString(out, modified)
		require.NoError(t, e)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func roundTripEdit(t *testing.T, src []byte, cmds ...lean.DocumentCommand) ([]byte, *ir.Document) {
	t.Helper()
	d, r, e := lean.OpenDOCX(src)
	require.NoError(t, e)
	require.True(t, r.Editable, r.Unsupported)
	if len(cmds) > 0 {
		d, e = lean.ApplyDOCXCommands(d, cmds)
		require.NoError(t, e)
	}
	out, r, e := lean.SaveDOCX(d)
	require.NoError(t, e, r.Unsupported)
	after, r, e := lean.OpenDOCX(out)
	require.NoError(t, e)
	require.True(t, r.Editable, r.Unsupported)
	return out, after
}

func TestCommentOffset(t *testing.T) {
	_, d := roundTripEdit(t, referenceDOCX(t, "mammoth.js/comments"), lean.DocumentCommand{ID: "text.replace", Block: "p1", Start: 1, End: 1, Text: "X"})
	var content string
	for _, r := range d.Sections[0].Blocks[0].(*ir.Paragraph).Runs {
		if r.Comment != nil {
			content += "[" + r.Comment.Type + r.Comment.ID + "]"
		}
		content += r.Text
	}
	require.Equal(t, "[commentRangeStart0]OXuch[commentRangeEnd0][commentReference0].[commentReference2]", content)
}

func TestControlBoundary(t *testing.T) {
	src := referenceDOCX(t, "docx-rs/toc1")
	d, _, e := lean.OpenDOCX(src)
	require.NoError(t, e)
	b := d.Sections[0].Blocks
	n := b[0].(*ir.Paragraph).Control.Count
	t.Run("section", func(t *testing.T) {
		_, after := roundTripEdit(t, src, lean.DocumentCommand{ID: "section.insert", At: n})
		require.Len(t, after.Sections, 2)
	})
	t.Run("delete", func(t *testing.T) {
		var cmds []lean.DocumentCommand
		for _, p := range b[:n] {
			cmds = append(cmds, lean.DocumentCommand{ID: "paragraph.delete", Block: p.BlockID()})
		}
		_, e := lean.ApplyDOCXCommands(d, cmds)
		require.Error(t, e)
	})
}

func TestMixedSymbol(t *testing.T) {
	for _, mode := range []string{"text", "split", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			src := modifyReference(t, symbolsDoc, "document", func(s string) string {
				i := strings.Index(s, "<w16se:symEx")
				a := strings.LastIndex(s[:i], "<mc:AlternateContent>")
				if mode == "standalone" {
					return s[:a] + s[i:i+strings.Index(s[i:], "/>")+2] + s[i+strings.Index(s[i:], "</mc:AlternateContent>")+len("</mc:AlternateContent>"):]
				}
				return s[:a] + "<w:t>H</w:t>" + s[a:]
			})
			var cmds []lean.DocumentCommand
			if mode == "split" {
				d, _, e := lean.OpenDOCX(src)
				require.NoError(t, e)
				for _, b := range d.Sections[0].Blocks {
					if p, ok := b.(*ir.Paragraph); ok {
						for _, r := range p.Runs {
							if len(cmds) == 0 && strings.Contains(r.Text, "🐱") {
								cmds = append(cmds, lean.DocumentCommand{ID: "paragraph.split", Block: p.ID, At: 14})
							}
						}
					}
				}
				require.Len(t, cmds, 1)
			}
			out, _ := roundTripEdit(t, src, cmds...)
			require.Len(t, referenceXML(t, out, "document", "symEx"), 2)
			if mode == "text" {
				require.NotContains(t, referenceXML(t, out, "document", "t"), "Fallback/t:H🐱")
				require.Contains(t, referenceXML(t, out, "document", "t"), "Fallback/t:🐱")
			}
			dec := xml.NewDecoder(strings.NewReader(editingPart(t, out, "word/document.xml")))
			for {
				tok, e := dec.Token()
				if e == io.EOF {
					break
				}
				require.NoError(t, e)
				if x, ok := tok.(xml.StartElement); ok && x.Name.Local == "symEx" {
					require.Equal(t, "http://schemas.microsoft.com/office/word/2015/wordml/symex", x.Name.Space)
				}
			}
		})
	}
}

func TestNoteOrder(t *testing.T) {
	for _, mode := range []string{"mixed", "bookmark"} {
		t.Run(mode, func(t *testing.T) {
			src := modifyReference(t, notesDoc, "document", func(s string) string {
				if mode == "mixed" {
					return strings.Replace(s, `</w:r><w:r><w:rPr><w:rStyle w:val="style16"/></w:rPr>`, "", 1)
				}
				ref := `<w:r><w:rPr><w:rStyle w:val="style16"/></w:rPr><w:endnoteReference w:id="2"/></w:r>`
				return strings.Replace(s, ref, `<w:bookmarkStart w:id="1" w:name="Note"/>`+ref+`<w:bookmarkEnd w:id="1"/>`, 1)
			})
			out, _ := roundTripEdit(t, src)
			tags := "t bookmarkStart bookmarkEnd endnoteReference"
			require.Equal(t, referenceXML(t, src, "document", tags), referenceXML(t, out, "document", tags))
		})
	}
}

func TestUnsafeSource(t *testing.T) {
	for _, tc := range []struct{ name, part, old, new string }{
		{notesDoc, "document", `endnoteReference w:id="3"`, `endnoteReference w:id="2"`},
		{"docx-rs/override", "numbering", "decimal", "ordinal"},
		{"docx-rs/image_in_textbox", "document", "</w:txbxContent>", `<w:r><w:pict><v:shape style="width:24pt;height:24pt"><v:imagedata r:id="rId4"/></v:shape></w:pict></w:r>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := modifyReference(t, tc.name, tc.part, func(s string) string {
				if tc.part == "numbering" {
					return strings.ReplaceAll(s, tc.old, tc.new)
				}
				i := strings.LastIndex(s, tc.old)
				if strings.Contains(tc.name, "textbox") {
					i = strings.LastIndex(s[:i], "</w:p>")
					return s[:i] + tc.new + s[i:]
				}
				return s[:i] + strings.Replace(s[i:], tc.old, tc.new, 1)
			})
			d, r, e := lean.OpenDOCX(src)
			require.NoError(t, e)
			require.False(t, r.Editable)
			reason := map[string]string{notesDoc: "endnotes", "docx-rs/override": "roundtrip:numbering:numFmt/numFmt", "docx-rs/image_in_textbox": "alternate-content"}
			require.Contains(t, r.Unsupported, reason[tc.name])
			_, _, e = lean.SaveDOCX(d)
			require.ErrorIs(t, e, lean.ErrUnsupportedDocument)
		})
	}
}

func TestBidiOrder(t *testing.T) {
	out, _ := roundTripEdit(t, referenceDOCX(t, "poi/rtl"))
	matched := false
	for _, p := range strings.Split(editingPart(t, out, "word/document.xml"), "<w:pPr>")[1:] {
		pr, _, _ := strings.Cut(p, "</w:pPr>")
		if strings.Contains(pr, "<w:bidi") && strings.Contains(pr, "<w:jc") {
			matched = true
			require.Less(t, strings.Index(pr, "<w:bidi"), strings.Index(pr, "<w:jc"))
		}
	}
	require.True(t, matched)
}

func BenchmarkOpenLargestReference(b *testing.B) {
	src, e := os.ReadFile("testdata/fixtures/ooxml/reference/" + symbolsDoc + ".docx")
	require.NoError(b, e)
	b.ReportAllocs()
	for b.Loop() {
		_, r, e := lean.OpenDOCX(src)
		require.NoError(b, e)
		require.True(b, r.Editable, r.Unsupported)
	}
}

func TestPropertyOrder(t *testing.T) {
	order := map[string][]string{
		"pPr":   strings.Fields("pStyle keepNext keepLines pageBreakBefore framePr widowControl numPr pBdr shd tabs bidi spacing ind jc outlineLvl rPr sectPr"),
		"sdt":   strings.Fields("sdtPr sdtEndPr sdtContent"),
		"tblPr": strings.Fields("tblStyle tblW jc tblInd tblBorders shd tblCellMar tblLook"),
		"tcPr":  strings.Fields("tcW gridSpan vMerge tcBorders shd tcMar vAlign"),
	}
	for _, name := range []string{"docx-rs/toc1", "docx-rs/page_num_in_header", "poi/rtl", "poi/table_footnotes"} {
		t.Run(name, func(t *testing.T) {
			out, _ := roundTripEdit(t, referenceDOCX(t, name))
			parts := []string{"document"}
			if name == "docx-rs/page_num_in_header" {
				parts = append(parts, "header1", "header2")
			}
			for _, part := range parts {
				d := xml.NewDecoder(strings.NewReader(editingPart(t, out, "word/"+part+".xml")))
				type scope struct {
					name string
					last int
				}
				var stack []scope
				for {
					tok, e := d.Token()
					if e == io.EOF {
						break
					}
					require.NoError(t, e)
					switch el := tok.(type) {
					case xml.StartElement:
						if n := len(stack); n > 0 {
							parent := &stack[n-1]
							if sequence, ok := order[parent.name]; ok {
								i := slices.Index(sequence, el.Name.Local)
								require.Greater(t, i, parent.last, "%s/%s", parent.name, el.Name.Local)
								parent.last = i
							}
						}
						stack = append(stack, scope{el.Name.Local, -1})
					case xml.EndElement:
						stack = stack[:len(stack)-1]
					}
				}
			}
		})
	}
}
