package lean_test

import (
	"encoding/json"
	"strings"
	"testing"

	lean "github.com/lean-docs/lean"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

func savedEdit(t *testing.T, d *ir.Document, cmds ...lean.DocumentCommand) ([]byte, *ir.Document) {
	t.Helper()
	edited, e := lean.ApplyDOCXCommands(d, cmds)
	require.NoError(t, e)
	data, e := json.Marshal(edited)
	require.NoError(t, e)
	var clone ir.Document
	require.NoError(t, json.Unmarshal(data, &clone))
	out, r, e := lean.SaveDOCX(&clone)
	require.NoError(t, e, r.Unsupported)
	after, r, e := lean.OpenDOCX(out)
	require.NoError(t, e)
	require.True(t, r.Editable, r.Unsupported)
	require.Equal(t, edited.Comments, after.Comments)
	require.Equal(t, edited.People, after.People)
	for i, section := range edited.Sections {
		var original, restored [][]ir.Run
		collect := func(blocks []ir.Block, dst *[][]ir.Run) {
			for _, b := range blocks {
				if p, ok := b.(*ir.Paragraph); ok {
					*dst = append(*dst, p.Runs)
				}
			}
		}
		collect(section.Blocks, &original)
		collect(after.Sections[i].Blocks, &restored)
		require.Equal(t, original, restored)
	}
	return out, after
}

func TestThreadLifecycle(t *testing.T) {
	d := lean.NewDOCX("A😀BCD")
	out, d := savedEdit(t, d,
		lean.DocumentCommand{ID: "comment.add", Block: "p1", Start: 1, End: 5, Text: "First", Author: "A", Initials: "AA", Date: "2025-02-13T16:07:00Z"},
		lean.DocumentCommand{ID: "comment.reply", CommentID: "0", Author: "B", Text: "Reply"},
		lean.DocumentCommand{ID: "comment.resolve", CommentID: "0"})
	require.True(t, d.Comments[0].Done)
	require.Equal(t, "0", d.Comments[1].ParentID)
	require.Contains(t, editingPart(t, out, "word/commentsExtended.xml"), `w15:paraIdParent="`+d.Comments[0].Paragraphs[0].ParaID+`"`)
	require.Contains(t, editingPart(t, out, "word/commentsExtended.xml"), `w15:done="1"`)
	for _, part := range []string{"commentsExtended", "commentsIds", "commentsExtensible", "people"} {
		require.Contains(t, editingPart(t, out, "word/_rels/document.xml.rels"), "relationships/"+part)
		require.Contains(t, editingPart(t, out, "[Content_Types].xml"), "/word/"+part+".xml")
	}
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "comment.reopen", CommentID: "0"}, lean.DocumentCommand{ID: "comment.edit", CommentID: "1", Text: "Updated\ntext"}, lean.DocumentCommand{ID: "paragraph.split", Block: "p1", At: 3})
	require.False(t, d.Comments[0].Done)
	require.Len(t, d.Comments[1].Paragraphs, 2)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "paragraph.join", Block: "p1"}, lean.DocumentCommand{ID: "text.replace", Block: "p1", Start: 0, End: 6, Text: "changed"})
	require.Len(t, d.Comments, 2)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "comment.delete", CommentID: "0"})
	require.Empty(t, d.Comments)
}

func TestCommentDeletionAndTables(t *testing.T) {
	_, d := savedEdit(t, lean.NewDOCX("abc"), lean.DocumentCommand{ID: "comment.add", Author: "A", Text: "test", Block: "p1", End: 3}, lean.DocumentCommand{ID: "paragraph.split", Block: "p1", At: 1})
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "paragraph.delete", Block: "p1"})
	require.Len(t, d.Comments, 1)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "paragraph.delete", Block: "p1"}, lean.DocumentCommand{ID: "table.insert", At: 1, Rows: 2, Columns: 2})
	require.Empty(t, d.Comments)
	table := d.Sections[0].Blocks[1].(*ir.Table)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "comment.add", Author: "A", Text: "point", Block: table.Rows[0].Cells[1].Blocks[0].BlockID()}, lean.DocumentCommand{ID: "table.row.insert", Block: table.ID, At: 0})
	require.Len(t, d.Comments, 1)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "table.column.delete", Block: table.ID, At: 1})
	require.Empty(t, d.Comments)
}

func TestEditableControls(t *testing.T) {
	for _, lock := range []string{"sdtLocked", "contentLocked", "sdtContentLocked"} {
		t.Run(lock, func(t *testing.T) {
			src := modifyReference(t, notesDoc, "document", func(s string) string {
				start := strings.Index(s, "<w:p>")
				end := strings.Index(s, "</w:p>") + 6
				inner := strings.Replace(s[start:end], `<w:r><w:rPr></w:rPr><w:t>Ouch</w:t></w:r>`, `<w:sdt><w:sdtPr><w:alias w:val="Your Name"/><w:lock w:val="`+lock+`"/><w:tag w:val="name"/><w:id w:val="177164487"/><w:placeholder><w:docPart w:val="FB042F6C38E0425EB0FDCB9A1B043328"/></w:placeholder><w:text w:multiLine="1"/></w:sdtPr><w:sdtContent><w:r><w:t>Ouch</w:t></w:r></w:sdtContent></w:sdt>`, 1)
				return s[:start] + `<w:sdt><w:sdtPr><w:id w:val="646868152"/></w:sdtPr><w:sdtContent><w:sdt><w:sdtPr><w:id w:val="1159116203"/></w:sdtPr><w:sdtContent>` + inner + `</w:sdtContent></w:sdt></w:sdtContent></w:sdt>` + s[end:]
			})
			d, r, e := lean.OpenDOCX(src)
			require.NoError(t, e)
			require.True(t, r.Editable, r.Unsupported)
			p := d.Sections[0].Blocks[0].(*ir.Paragraph)
			require.NotNil(t, p.Control.Nested)
			require.Equal(t, "name", p.Runs[0].Control.Tag)
			cmd := lean.DocumentCommand{ID: "text.replace", Block: "p1", Start: 1, End: 3, Text: "oo"}
			if lock == "sdtLocked" {
				_, after := savedEdit(t, d, cmd)
				require.Equal(t, "oo", after.Sections[0].Blocks[0].(*ir.Paragraph).Runs[2].Text)
				require.Equal(t, p.Control, after.Sections[0].Blocks[0].(*ir.Paragraph).Control)
			} else {
				_, e = lean.ApplyDOCXCommands(d, []lean.DocumentCommand{cmd})
				require.ErrorContains(t, e, "locked")
			}
		})
	}
}

func TestFieldAuthoring(t *testing.T) {
	for _, code := range []string{"PAGE", "NUMPAGES", "DATE", `HYPERLINK "https://example.org/"`, "REF Test"} {
		for _, simple := range []bool{false, true} {
			t.Run(code, func(t *testing.T) {
				d := lean.NewDOCX("Test")
				bm := &ir.Bookmark{ID: "1", Name: "Test", Start: &ir.BookmarkPosition{ParagraphID: "p1"}, End: &ir.BookmarkPosition{ParagraphID: "p1", Offset: 4}}
				_, d = savedEdit(t, d, lean.DocumentCommand{ID: "bookmark.set", Bookmark: bm}, lean.DocumentCommand{ID: "paragraph.insert", At: 1, Text: "!"})
				cmd := lean.DocumentCommand{ID: "field.insert", Block: "p2", Instruction: code, Simple: simple, Text: "1", Run: &ir.RunAttrs{Bold: true}}
				out, d := savedEdit(t, d, cmd)
				require.Equal(t, simple, strings.Contains(editingPart(t, out, "word/document.xml"), "<w:fldSimple"))
				_, d = savedEdit(t, d, lean.DocumentCommand{ID: "field.update", Block: "p2", Text: "2"})
				runs := d.Sections[0].Blocks[2].(*ir.Paragraph).Runs
				want := "2"
				if code == "REF Test" {
					want = "Test"
				}
				require.Equal(t, want, runs[len(runs)-3].Text)
				require.True(t, runs[len(runs)-3].Attrs.Bold)
			})
		}
	}
}

func TestTOCCommands(t *testing.T) {
	src := referenceDOCX(t, "docx-rs/toc1")
	out, d := roundTripEdit(t, src, lean.DocumentCommand{ID: "field.update", Block: "p1"})
	xml := editingPart(t, out, "word/document.xml")
	require.Contains(t, xml, "PAGEREF _Toc89816785")
	require.Contains(t, xml, `>2</w:t>`)
	require.NotNil(t, d.Sections[0].Blocks[0].(*ir.Paragraph).Control)
	out, d = savedEdit(t, lean.NewDOCX("Title"), lean.DocumentCommand{ID: "paragraph.style", Block: "p1", Style: "Heading1"}, lean.DocumentCommand{ID: "paragraph.insert", At: 0})
	out, d = savedEdit(t, d, lean.DocumentCommand{ID: "field.insert", Block: "p1", Instruction: `TOC \o "1-3" \h`})
	xml = editingPart(t, out, "word/document.xml")
	require.Contains(t, xml, `w:anchor="_Toc`)
	require.Contains(t, xml, `w:name="_Toc`)
	_, _ = savedEdit(t, d, lean.DocumentCommand{ID: "field.update", Block: "p1"})
}

func TestControlTableAndBinding(t *testing.T) {
	src := referenceDOCX(t, "poi/60316")
	raw := editingPart(t, src, "word/document.xml")
	start := strings.Index(raw, "<w:dataBinding ")
	binding := raw[start : start+strings.Index(raw[start:], "/>")+2]
	input := modifyReference(t, "poi/table_footnotes", "document", func(s string) string {
		s = strings.Replace(s, "<w:tbl>", `<w:sdt><w:sdtPr><w:id w:val="646868152"/></w:sdtPr><w:sdtContent><w:tbl>`, 1)
		s = strings.Replace(s, "</w:tbl>", "</w:tbl></w:sdtContent></w:sdt>", 1)
		s = strings.Replace(s, "</w:tcPr>", `</w:tcPr><w:sdt><w:sdtPr><w:id w:val="177164487"/>`+binding+`<w:text/></w:sdtPr><w:sdtContent>`, 1)
		return strings.Replace(s, "</w:tc>", "</w:sdtContent></w:sdt></w:tc>", 1)
	})
	out, d := roundTripEdit(t, input, lean.DocumentCommand{ID: "text.replace", Block: "p1", Start: 1, End: 2, Text: "A"})
	table := d.Sections[0].Blocks[0].(*ir.Table)
	require.NotNil(t, table.Control)
	p := table.Rows[0].Cells[0].Blocks[0].(*ir.Paragraph)
	require.Equal(t, binding, p.Control.DataBinding)
	require.Contains(t, editingPart(t, out, "word/document.xml"), binding)
	require.Equal(t, "A", p.Runs[1].Text)
}

func TestControlBlockEditing(t *testing.T) {
	input := modifyReference(t, notesDoc, "document", func(s string) string {
		s = strings.Replace(s, "<w:p>", `<w:sdt><w:sdtPr><w:id w:val="646868152"/></w:sdtPr><w:sdtContent><w:p>`, 1)
		return strings.Replace(s, "</w:p>", "</w:p></w:sdtContent></w:sdt>", 1)
	})
	_, d := roundTripEdit(t, input, lean.DocumentCommand{ID: "paragraph.split", Block: "p1", At: 2})
	require.Equal(t, 2, d.Sections[0].Blocks[0].(*ir.Paragraph).Control.Count)
	_, d = savedEdit(t, d, lean.DocumentCommand{ID: "paragraph.join", Block: "p1"})
	require.Equal(t, 1, d.Sections[0].Blocks[0].(*ir.Paragraph).Control.Count)
}

func TestSourceSignature(t *testing.T) {
	for _, tag := range []string{"softHyphen", "noBreakHyphen", "cr"} {
		t.Run(tag, func(t *testing.T) {
			src := modifyReference(t, notesDoc, "document", func(s string) string { return strings.Replace(s, "</w:t>", "</w:t><w:"+tag+"/>", 1) })
			d, r, e := lean.OpenDOCX(src)
			require.NoError(t, e)
			require.False(t, r.Editable)
			require.Contains(t, strings.Join(r.Unsupported, ","), "roundtrip:document:"+tag)
			raw, e := json.Marshal(d)
			require.NoError(t, e)
			var clone ir.Document
			require.NoError(t, json.Unmarshal(raw, &clone))
			_, _, e = lean.SaveDOCX(&clone)
			require.ErrorIs(t, e, lean.ErrUnsupportedDocument)
		})
	}
}

func TestAuthoringSchema(t *testing.T) {
	for id, fields := range map[string][]string{"comment.add": {"start", "end", "author", "date", "initials", "text"}, "comment.reply": {"comment_id", "author", "date", "initials", "text"}, "comment.edit": {"comment_id", "text"}, "comment.resolve": {"comment_id"}, "comment.reopen": {"comment_id"}, "comment.delete": {"comment_id"}, "field.insert": {"at", "instruction", "text", "simple", "run"}, "field.update": {"at", "instruction", "text", "run"}} {
		var schema map[string]any
		for _, c := range lean.DOCXCommands() {
			if c.ID == id {
				schema = c.InputSchema
			}
		}
		require.NotNil(t, schema, id)
		for _, field := range fields {
			require.Contains(t, schema["properties"], field)
		}
	}
}

func TestHeaderFieldUpdate(t *testing.T) {
	d, report, e := lean.OpenDOCX(referenceDOCX(t, "docx-rs/page_num_in_header"))
	require.NoError(t, e)
	require.True(t, report.Editable, report.Unsupported)
	h := d.Sections[0].Header
	p := h.Blocks[0].(*ir.Paragraph)
	_, after := savedEdit(t, d, lean.DocumentCommand{ID: "field.update", Part: "header", Variant: h.Type, Block: p.ID, Text: "7"})
	updated := after.Sections[0].Header.Blocks[0].(*ir.Paragraph)
	require.Equal(t, p.Frame, updated.Frame)
	require.Equal(t, p.Control, updated.Control)
	require.Equal(t, p.Runs[0], updated.Runs[0])
	require.Equal(t, "7", updated.Runs[len(updated.Runs)-2].Text)
}

func TestLockedSimpleField(t *testing.T) {
	src := modifyReference(t, notesDoc, "document", func(s string) string {
		return strings.Replace(s, "<w:r><w:rPr></w:rPr><w:t>Ouch</w:t></w:r>", `<w:fldSimple w:instr="PAGE" w:fldLock="1"><w:r><w:t>Ouch</w:t></w:r></w:fldSimple>`, 1)
	})
	_, d := roundTripEdit(t, src)
	_, e := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{{ID: "field.update", Block: "p1", Text: "2"}})
	require.ErrorContains(t, e, "locked")
}
