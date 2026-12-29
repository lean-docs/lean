package lean_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	lean "github.com/lean-docs/lean"
	"github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

func rewriteParts(t testing.TB, data []byte, replace func(string, string) string) []byte {
	t.Helper()
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, e)
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
			require.NoError(t, w.Copy(f))
			continue
		}
		r, e := f.Open()
		require.NoError(t, e)
		raw, e := io.ReadAll(r)
		require.NoError(t, e)
		require.NoError(t, r.Close())
		dest, e := w.Create(f.Name)
		require.NoError(t, e)
		_, e = io.WriteString(dest, replace(f.Name, string(raw)))
		require.NoError(t, e)
	}
	require.NoError(t, w.Close())
	return b.Bytes()
}

func storyFixture(t testing.TB, body string) []byte {
	data, e := ooxml.Export(lean.NewDOCX("Ouch"))
	require.NoError(t, e)
	return rewriteParts(t, data, func(name, s string) string {
		if name != "word/document.xml" {
			return s
		}
		return s[:strings.Index(s, "<w:p>")] + body + s[strings.Index(s, "<w:sectPr>"):]
	})
}

const (
	textRun       = `<w:r><w:t>Ouch</w:t></w:r>`
	beginField    = `<w:r><w:fldChar w:fldCharType="begin"/></w:r>`
	separateField = `<w:r><w:fldChar w:fldCharType="separate"/></w:r>`
	endField      = `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	pageNine      = `<w:r><w:t>9</w:t></w:r>`
)

func instructionRun(s string) string { return "<w:r><w:instrText>" + s + "</w:instrText></w:r>" }

func openStory(t *testing.T, body string) *ir.Document {
	t.Helper()
	d, r, e := lean.OpenDOCX(storyFixture(t, body))
	require.NoError(t, e)
	require.True(t, r.Editable, r.Unsupported)
	return d
}

func TestStoryPreservation(t *testing.T) {
	for name, tc := range map[string][2]string{
		"hidden":  {`<w:r><w:rPr><w:vanish/></w:rPr><w:t>Ouch</w:t></w:r>`, "<w:vanish"},
		"tooltip": {`<w:hyperlink w:anchor="A" w:tooltip="Tip">` + textRun + "</w:hyperlink>", `w:tooltip="Tip"`},
		"empty":   {"<w:r><w:t/></w:r>", "<w:p>"},
		"break":   {`<w:r><w:br w:clear="none"/></w:r>`, "<w:br"},
		"links":   {strings.Repeat(`<w:hyperlink w:anchor="A">`+textRun+"</w:hyperlink>", 2), `w:anchor="A"`},
	} {
		t.Run(name, func(t *testing.T) {
			out, _ := roundTripEdit(t, storyFixture(t, "<w:p>"+tc[0]+"</w:p>"))
			xml := editingPart(t, out, "word/document.xml")
			require.Contains(t, xml, tc[1])
			if name == "links" {
				require.Equal(t, 2, strings.Count(xml, "Ouch"))
			}
			if name == "hidden" {
				require.Contains(t, xml, `<w:vanish w:val="1"/>`)
				require.Contains(t, xml, "Ouch")
			}
		})
	}
	t.Run("restart", func(t *testing.T) {
		src := rewriteParts(t, storyFixture(t, "<w:p>"+textRun+"</w:p>"), func(_, s string) string {
			return strings.Replace(s, "</w:sectPr>", `<w:pgNumType w:start="42"/></w:sectPr>`, 1)
		})
		out, _ := roundTripEdit(t, src)
		require.Contains(t, editingPart(t, out, "word/document.xml"), `w:start="42"`)
	})
}

func TestNestedInstruction(t *testing.T) {
	inner := beginField + instructionRun(" REF Target ") + separateField + textRun + endField
	d := openStory(t, "<w:p>"+beginField+instructionRun(` HYPERLINK "https://example.org/`)+inner+instructionRun(`" `)+separateField+textRun+endField+`</w:p><w:p><w:bookmarkStart w:id="1" w:name="Target"/>`+textRun+`<w:bookmarkEnd w:id="1"/></w:p>`)
	_, e := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{{ID: "field.update", Block: "p1"}})
	require.ErrorContains(t, e, "nested field instruction")
}

func TestREFEndpoint(t *testing.T) {
	src := storyFixture(t, `<w:p><w:bookmarkStart w:id="1" w:name="A"/>`+textRun+`<w:bookmarkEnd w:id="1"/></w:p>`)
	for _, id := range []string{"field.insert", "field.update", "field.update"} {
		cmd := lean.DocumentCommand{ID: id, Block: "p1", At: 4}
		if id == "field.insert" {
			cmd.Instruction = "REF A"
		}
		src, _ = roundTripEdit(t, src, cmd)
		require.Equal(t, 2, strings.Count(editingPart(t, src, "word/document.xml"), "Ouch"))
	}
}

func TestDirtyPage(t *testing.T) {
	for _, field := range []string{`<w:fldSimple w:instr="PAGE" w:dirty="1">` + pageNine + "</w:fldSimple>", strings.Replace(beginField, "/>", ` w:dirty="1"/>`, 1) + instructionRun("PAGE") + separateField + pageNine + endField} {
		out, _ := roundTripEdit(t, storyFixture(t, "<w:p>"+field+"</w:p>"), lean.DocumentCommand{ID: "field.update", Block: "p1"})
		require.Contains(t, editingPart(t, out, "word/document.xml"), `w:dirty="1"`)
	}
}

func TestTOCSplitPageAndControls(t *testing.T) {
	toc := "<w:p>" + beginField + instructionRun(" TOC ") + separateField
	page := beginField + instructionRun(" PAGE") + instructionRun("REF _Toc1 ") + separateField + pageNine + endField
	heading := `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr>`
	cmd := lean.DocumentCommand{ID: "field.update", Block: "p1"}
	t.Run("page", func(t *testing.T) {
		out, _ := roundTripEdit(t, storyFixture(t, toc+page+endField+"</w:p>"+heading+`<w:bookmarkStart w:id="1" w:name="_Toc1"/>`+textRun+`<w:bookmarkEnd w:id="1"/></w:p>`), cmd)
		require.Contains(t, editingPart(t, out, "word/document.xml"), ">9</w:t>")
	})
	for name, h := range map[string]string{"inline": heading + controlXML("", textRun) + "</w:p>", "block": controlXML("", heading+textRun+"</w:p>")} {
		t.Run(name, func(t *testing.T) {
			d := openStory(t, toc+endField+"</w:p>"+h)
			_, e := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{cmd})
			require.ErrorContains(t, e, "TOC heading")
		})
	}
}

func controlXML(lock, s string) string {
	if lock != "" {
		lock = `<w:lock w:val="` + lock + `"/>`
	}
	return "<w:sdt><w:sdtPr>" + lock + "</w:sdtPr><w:sdtContent>" + s + "</w:sdtContent></w:sdt>"
}

func TestInlineBoundary(t *testing.T) {
	for _, cmd := range []lean.DocumentCommand{{ID: "text.replace", Start: 4, End: 5, Text: "A"}, {ID: "paragraph.split", At: 4}, {ID: "text.suggest", Start: 1, End: 6, Text: "A", Change: &ir.Change{Author: "A", Date: "2025-02-13T16:07:00Z"}}} {
		t.Run(cmd.ID, func(t *testing.T) {
			cmd.Block = "p1"
			lock := "contentLocked"
			if cmd.ID == "text.suggest" {
				lock = "sdtLocked"
			}
			d := openStory(t, "<w:p>"+controlXML(lock, textRun)+textRun+"</w:p>")
			after, e := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{cmd})
			if cmd.ID == "text.suggest" {
				require.Error(t, e)
				return
			}
			require.NoError(t, e)
			_, r, e := lean.SaveDOCX(after)
			require.NoError(t, e, r.Unsupported)
		})
	}
}

func TestBodyParaID(t *testing.T) {
	t.Run("import", func(t *testing.T) {
		out, _ := roundTripEdit(t, storyFixture(t, `<w:p xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="12345678">`+textRun+"</w:p>"))
		require.Contains(t, editingPart(t, out, "word/document.xml"), `w14:paraId="12345678"`)
	})
	t.Run("split", func(t *testing.T) {
		d := lean.NewDOCX("Ouch")
		d.Sections[0].Blocks[0].(*ir.Paragraph).ParaID = "12345678"
		out, _ := savedEdit(t, d, lean.DocumentCommand{ID: "paragraph.split", At: 2, Block: "p1"})
		require.Equal(t, 1, strings.Count(editingPart(t, out, "word/document.xml"), `w14:paraId="12345678"`))
	})
}

func TestCommentSafety(t *testing.T) {
	add := lean.DocumentCommand{ID: "comment.add", Block: "p1", Start: 1, End: 3, Author: "A", Text: "New discussion"}
	t.Run("stale", func(t *testing.T) {
		d, e := lean.ApplyDOCXCommands(lean.NewDOCX("Ouch"), []lean.DocumentCommand{add})
		require.NoError(t, e)
		_, e = lean.ApplyDOCXCommands(d, []lean.DocumentCommand{{ID: "comment.delete", CommentID: "0"}, add, {ID: "comment.reply", CommentID: "0", Author: "B", Text: "Reply"}})
		require.Error(t, e)
	})
	t.Run("tab", func(t *testing.T) {
		cmd := add
		cmd.Text = "x\ty"
		_, d := savedEdit(t, lean.NewDOCX("Ouch"), cmd)
		require.Equal(t, cmd.Text, d.Comments[0].Paragraphs[0].Runs[1].Text)
	})
	data, d := savedEdit(t, lean.NewDOCX("Ouch"), add, add)
	a, b := d.Comments[0], d.Comments[1]
	p, q := a.Paragraphs[0].ParaID, b.Paragraphs[0].ParaID
	for name, sub := range map[string][]string{
		"decimal": {`w:id="1"`, `w:id="00"`},
		"para":    {p, "000000AB", q, "000000ab"}, "durable": {a.DurableID, "000000AB", b.DurableID, "000000ab"},
		"paraLimit": {p, "80000000"}, "durableLimit": {a.DurableID, "7FFFFFFF"},
	} {
		t.Run(name, func(t *testing.T) {
			src := rewriteParts(t, data, func(_, s string) string { return strings.NewReplacer(sub...).Replace(s) })
			_, r, e := lean.OpenDOCX(src)
			require.NoError(t, e)
			require.False(t, r.Editable)
		})
	}
}

func TestSourceLossBlocksSave(t *testing.T) {
	for _, body := range []string{
		`<w:p><w:r><w:t>visible</w:t><w:br w:clear="all"/></w:r></w:p>`,
		`<w:p><w:r><w:rPr><w:specVanish/></w:rPr><w:t>hidden</w:t></w:r></w:p>`,
		`<w:p><w:hyperlink w:anchor="A" w:tgtFrame="_blank">` + textRun + `</w:hyperlink></w:p>`,
		`<w:p xmlns:x="urn:extension" x:unknown="value">` + textRun + `</w:p>`,
		`<w:p><w:r><w:t>A</w:t><w:br/><w:t>B</w:t></w:r></w:p>`,
		strings.Repeat(`<w:p xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="12345678"/>`, 2),
	} {
		d, r, e := lean.OpenDOCX(storyFixture(t, body))
		require.NoError(t, e)
		require.False(t, r.Editable, body)
		require.Contains(t, strings.Join(r.Unsupported, ","), "roundtrip:")
		_, _, e = lean.SaveDOCX(d)
		require.ErrorIs(t, e, lean.ErrUnsupportedDocument)
	}
}

func TestRetainedDefinitions(t *testing.T) {
	src := referenceDOCX(t, "docx-rs/override")
	out, _ := roundTripEdit(t, src, lean.DocumentCommand{ID: "text.replace", Block: "p1", Text: "Edited "})
	for _, name := range []string{"styles", "numbering", "settings"} {
		part := "word/" + name + ".xml"
		require.Equal(t, editingPart(t, src, part), editingPart(t, out, part))
	}
	require.Contains(t, editingPart(t, out, "word/document.xml"), "Edited ")
}

func TestCollapsedComment(t *testing.T) {
	out, d := savedEdit(t, lean.NewDOCX("Ouch"), lean.DocumentCommand{ID: "comment.add", Author: "A", Text: "Keep me", Start: 1, End: 3, Block: "p1"}, lean.DocumentCommand{ID: "text.replace", Block: "p1", Start: 1, End: 3})
	require.Len(t, d.Comments, 1)
	require.Contains(t, editingPart(t, out, "word/document.xml"), `<w:commentRangeStart w:id="0"/><w:commentRangeEnd w:id="0"/>`)
	require.Contains(t, editingPart(t, out, "word/comments.xml"), "Keep me")
}

func TestFieldAtPointBookmark(t *testing.T) {
	src := storyFixture(t, `<w:p><w:bookmarkStart w:id="1" w:name="Point"/><w:bookmarkEnd w:id="1"/>`+textRun+"</w:p>")
	roundTripEdit(t, src, lean.DocumentCommand{ID: "field.insert", Block: "p1", Instruction: "PAGE", Text: "9"})
}

func TestSourceLossOutsideBody(t *testing.T) {
	for part, fixture := range map[string]string{"header1": "docx-rs/page_num_in_header", "endnotes": notesDoc, "footnotes": "mammoth.js/footnote-hyperlink", "comments": "mammoth.js/comments"} {
		t.Run(part, func(t *testing.T) {
			src := modifyReference(t, fixture, part, func(s string) string { return strings.Replace(s, "</w:p>", "<w:unmodeled/></w:p>", 1) })
			d, r, e := lean.OpenDOCX(src)
			require.NoError(t, e)
			require.False(t, r.Editable)
			_, _, e = lean.SaveDOCX(d)
			require.ErrorIs(t, e, lean.ErrUnsupportedDocument)
		})
	}
}

func TestDOCXSectionDefaultsAndOrder(t *testing.T) {
	d := lean.NewDOCX("Draft")
	enabled := true
	distance := 18.0
	d.Sections[0].Properties = ir.PageProperties{HeaderDistance: &distance, EndnoteFormat: "decimal", PageNumber: &ir.PageNumber{Start: "2"}, FormProtection: "1", DifferentFirstPage: &enabled, TextDirection: "lrTb", BiDi: &enabled, Grid: &ir.DocumentGrid{LinePitch: "360"}}
	d.Sections[0].Break = "nextPage"
	d.Sections[0].Columns = []ir.Column{{Width: 200}, {Width: 200}}
	d.Sections = append(d.Sections, ir.Section{Blocks: []ir.Block{editingParagraph("last", "Last")}})
	out, r, err := lean.SaveDOCX(d)
	require.NoError(t, err, r.Unsupported)
	xml := editingPart(t, out, "word/document.xml")
	require.Equal(t, 2, strings.Count(xml, `<w:pgSz w:w="12240" w:h="15840"/>`))
	_, sect, found := strings.Cut(xml, "<w:sectPr>")
	require.True(t, found)
	sect, _, _ = strings.Cut(sect, "</w:sectPr>")
	for _, name := range strings.Fields("endnotePr type pgSz pgMar pgNumType cols formProt titlePg textDirection bidi docGrid") {
		_, sect, found = strings.Cut(sect, "<w:"+name)
		require.True(t, found, name)
	}
}

func TestDOCXDrawingMetadata(t *testing.T) {
	src, err := os.ReadFile("testdata/reference-layouts/nested-textbox.docx")
	require.NoError(t, err)
	const shape = `<wp:docPr id="1" name="Shape 1" descr="" title="Box" hidden="0"/>`
	const picture = `<wp:docPr id="0" name="" descr="" title="" hidden="true"/>`
	src = rewriteParts(t, src, func(part, xml string) string {
		if part != "word/document.xml" {
			return xml
		}
		xml = strings.Replace(xml, `<wp:docPr id="1" name="Shape 1" descr=""/>`, shape, 1)
		return strings.Replace(xml, `<wp:docPr id="2" name="Original blue rectangle"/>`, picture, 1)
	})
	out, _ := roundTripEdit(t, src, lean.DocumentCommand{ID: "shape.insert", Shape: &ir.Shape{ID: "added", Geometry: "rect", Width: 40, Height: 20}})
	xml := editingPart(t, out, "word/document.xml")
	require.Contains(t, xml, shape)
	require.Contains(t, xml, picture)
	require.Contains(t, xml, `<wp:docPr id="2" name="added"/>`)
}

func TestDOCXStyleCommandBorders(t *testing.T) {
	style := &ir.Style{ID: "Ocean", Name: "Ocean", Table: &ir.TableStyle{Conditions: map[string]ir.TableCellStyle{"firstRow": {Shading: ir.Color{R: 21, G: 96, B: 130}}}}}
	c := lean.DocumentCommand{ID: "style.set", StyleDefinition: style}
	data, err := json.Marshal(c)
	require.NoError(t, err)
	require.Equal(t, 1, bytes.Count(data, []byte(`"inside_h"`)))
	require.Equal(t, 1, bytes.Count(data, []byte(`"inside_v"`)))
	style.Table.Cell.Borders.InsideH = ir.Border{Style: "single", Width: 1}
	data, err = json.Marshal(c)
	require.NoError(t, err)
	var decoded lean.DocumentCommand
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Equal(t, style.Table.Cell.Borders, decoded.StyleDefinition.Table.Cell.Borders)
}

func TestDOCXAddToRetainedDefinitions(t *testing.T) {
	src := referenceDOCX(t, "docx-rs/override")
	out, after := roundTripEdit(t, src,
		lean.DocumentCommand{ID: "style.set", StyleDefinition: &ir.Style{ID: "Callout", Name: "Callout", RunAttrs: ir.RunAttrs{Italic: true}}},
		lean.DocumentCommand{ID: "list.set", Block: "p1", Numbering: &ir.NumberingDef{ID: "actions", Levels: []ir.NumberingLevel{{Format: ir.NumFormatDecimal, Text: "%1.", Start: 1}}}},
	)
	require.True(t, after.Styles.Named["Callout"].RunAttrs.Italic)
	styles := editingPart(t, src, "word/styles.xml")
	require.True(t, strings.HasPrefix(editingPart(t, out, "word/styles.xml"), strings.TrimSuffix(styles, "</w:styles>")))
	original := editingPart(t, src, "word/numbering.xml")
	updated := editingPart(t, out, "word/numbering.xml")
	firstInstance := strings.Index(original, "<w:num ")
	require.Positive(t, firstInstance)
	require.True(t, strings.HasPrefix(updated, original[:firstInstance]))
	require.Contains(t, updated, strings.TrimSuffix(original[firstInstance:], "</w:numbering>"))
	require.Equal(t, strings.Count(original, "<w:num ")+1, strings.Count(updated, "<w:num "))
	_, err := lean.ApplyDOCXCommands(after, []lean.DocumentCommand{{ID: "style.set", StyleDefinition: &ir.Style{ID: "a", Name: "Replacement"}}})
	require.ErrorIs(t, err, lean.ErrUnsupportedDocument)
}

func TestCellMarginOrder(t *testing.T) {
	const margins = `<w:top w:w="20" w:type="dxa"/><w:bottom w:w="40" w:type="dxa"/><w:left w:w="60" w:type="dxa"/><w:right w:w="80" w:type="dxa"/>`
	for _, tc := range []struct {
		name, edges string
		editable    bool
	}{
		{"reordered", margins, true},
		{"dropped zero width", strings.Replace(margins, `w:w="40"`, `w:w="0"`, 1), false},
		{"changed unit", strings.Replace(margins, "dxa", "pct", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<w:tbl><w:tr><w:tc><w:tcPr><w:tcMar>` + tc.edges + `</w:tcMar></w:tcPr><w:p>` + textRun + `</w:p></w:tc></w:tr></w:tbl>`
			doc, report, err := lean.OpenDOCX(storyFixture(t, body))
			require.NoError(t, err)
			require.Equal(t, tc.editable, report.Editable, report.Unsupported)
			if !tc.editable {
				require.Contains(t, strings.Join(report.Unsupported, ","), "roundtrip:document:")
				return
			}
			saved, _, err := lean.SaveDOCX(doc)
			require.NoError(t, err)
			require.Contains(t, editingPart(t, saved, "word/document.xml"), `<w:tcMar><w:top w:w="20" w:type="dxa"/><w:left w:w="60" w:type="dxa"/><w:bottom w:w="40" w:type="dxa"/><w:right w:w="80" w:type="dxa"/></w:tcMar>`)
		})
	}
}
