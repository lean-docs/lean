package lean

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

func TestDOCXCommandRoundTrips(t *testing.T) {
	t.Run("NewDOCX", func(t *testing.T) { exerciseCommands(t, NewDOCX("Draft")) })
	walkCorpus(t, exerciseCommands)
}

func exerciseCommands(t *testing.T, source *ir.Document) {
	type command = DocumentCommand
	seen := map[string]bool{}
	check := func(d *ir.Document, id string) {
		t.Helper()
		out, r, err := SaveDOCX(d)
		require.NoError(t, err, "%s: %v", id, r.Unsupported)
		reopened, after, err := OpenDOCX(out)
		require.NoError(t, err)
		require.True(t, after.Editable, "%s: %v", id, after.Unsupported)
		again, err := ooxml.Export(reopened)
		require.NoError(t, err)
		first, err := signature(out)
		require.NoError(t, err)
		second, err := signature(again)
		require.NoError(t, err)
		require.Equal(t, first, second, id)
	}
	check(source, "initial")
	apply := func(d *ir.Document, c command) *ir.Document {
		t.Helper()
		next, err := ApplyDOCXCommands(d, []command{c})
		require.NoError(t, err, c.ID)
		check(next, c.ID)
		seen[c.ID] = true
		return next
	}
	base := apply(source, command{ID: "paragraph.insert", Text: "Sample text"})
	p := base.Sections[0].Blocks[0].BlockID()
	change := &ir.Change{Author: "Reviewer", Date: "2026-10-31T13:00:00Z"}
	yes := true
	for _, c := range []command{
		{ID: "text.replace", End: 2, Text: "New"},
		{ID: "text.format", End: 2, Run: &ir.RunAttrs{Bold: true}},
		{ID: "text.link", End: 2, Hyperlink: &ir.Hyperlink{URL: "https://example.org"}},
		{ID: "paragraph.format", Paragraph: &ir.ParaAttrs{Align: ir.AlignCenter}},
		{ID: "paragraph.delete"},
	} {
		c.Block = p
		apply(base, c)
	}
	split := apply(base, command{ID: "paragraph.split", Block: p, At: 3})
	apply(split, command{ID: "paragraph.join", Block: p})
	for _, c := range []command{{ID: "text.suggest", Block: p, Text: "New", Change: change}, {ID: "text.format.suggest", Block: p, End: 2, Run: &ir.RunAttrs{Italic: true}, Change: change}} {
		d := apply(base, c)
		revision := d.Sections[0].Blocks[0].(*ir.Paragraph).Runs[0].Change
		require.NotNil(t, revision)
		apply(d, command{ID: "change.accept", ChangeID: &revision.ID})
		apply(d, command{ID: "change.reject", ChangeID: &revision.ID})
	}
	d := apply(base, command{ID: "comment.add", Block: p, End: 3, Author: "Editor", Text: "Check"})
	cid := d.Comments[len(d.Comments)-1].ID
	for _, id := range []string{"comment.edit", "comment.reply", "comment.resolve", "comment.reopen", "comment.delete"} {
		c := command{ID: id, CommentID: cid}
		if id == "comment.edit" || id == "comment.reply" {
			c.Author = "Editor"
			c.Text = "Checked"
		}
		d = apply(d, c)
	}
	d = apply(base, command{ID: "field.insert", Block: p, Instruction: "PAGE", Text: "1"})
	apply(d, command{ID: "field.update", Block: p, Text: "2"})
	d = apply(base, command{ID: "bookmark.set", Bookmark: &ir.Bookmark{ID: "matrix", Name: "SampleMark", Start: &ir.BookmarkPosition{ParagraphID: p}, End: &ir.BookmarkPosition{ParagraphID: p, Offset: 3}}})
	apply(d, command{ID: "bookmark.remove", Block: "matrix"})
	offset := 2
	d = apply(base, command{ID: "footnote.set", Block: p, Footnote: &ir.Footnote{ID: "sample-note", Offset: &offset, Blocks: []ir.Block{&ir.Paragraph{ID: "sample-ref", Runs: []ir.Run{{Text: "Reference"}}}}}})
	apply(d, command{ID: "footnote.remove", Block: p, Footnote: &ir.Footnote{ID: "sample-note"}})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 1))))
	d = apply(base, command{ID: "image.insert", Image: &ir.Image{ID: "sample-chart", Data: buf.Bytes(), Format: ir.ImagePNG, Width: 40, Height: 20}})
	alt := "Chart"
	d = apply(d, command{ID: "drawing.layout", Block: "sample-chart", Drawing: &DrawingLayout{Alt: &alt}})
	d = apply(d, command{ID: "shape.insert", Shape: &ir.Shape{ID: "sample-box", Geometry: "rect", Width: 60, Height: 30}})
	apply(d, command{ID: "drawing.delete", Block: "sample-box"})
	d = apply(base, command{ID: "page.layout", Page: &ir.PageProperties{Width: 612, Height: 792, MarginTop: 72, MarginLeft: 72, MarginBottom: 72, MarginRight: 72}})
	apply(d, command{ID: "page.columns", ColumnsLayout: []ir.Column{{Width: 200, Spacing: 10}, {Width: 200}}})
	d = apply(base, command{ID: "section.insert", At: len(base.Sections[0].Blocks)})
	d = apply(d, command{ID: "section.break", SectionBreak: "nextPage"})
	apply(d, command{ID: "section.delete", Section: 1})
	apply(base, command{ID: "header.options", DifferentFirstPage: &yes, EvenAndOddHeaders: &yes})
	for _, part := range []string{"header", "footer"} {
		d = apply(base, command{ID: part + ".set", HeaderFooter: &ir.HeaderFooter{Type: ir.HeaderFooterFirst, Blocks: []ir.Block{&ir.Paragraph{ID: "sample-part", Runs: []ir.Run{{Text: "Sample"}}}}}})
		apply(d, command{ID: part + ".remove", Variant: ir.HeaderFooterFirst})
	}
	d = apply(base, command{ID: "watermark.set", Watermark: &ir.Watermark{Text: "Draft", FontName: "Source Serif 4", Width: 200, Height: 50, Opacity: 0.2, HorizontalAlign: "absolute", VerticalAlign: "absolute", HorizontalRelative: "page", VerticalRelative: "page", Left: 18, Top: 36}})
	apply(d, command{ID: "watermark.remove"})
	apply(base, command{ID: "table.insert.suggest", Rows: 2, Columns: 2, Change: change})
	table := apply(base, command{ID: "table.insert", Rows: 2, Columns: 2})
	tid := table.Sections[0].Blocks[0].BlockID()
	for _, c := range []command{
		{ID: "table.delete"}, {ID: "table.format", TableFormat: &TableFormat{RepeatHeader: &yes}},
		{ID: "table.row.insert"}, {ID: "table.row.delete"}, {ID: "table.column.insert"}, {ID: "table.column.delete"},
		{ID: "table.row.insert.suggest", Change: change}, {ID: "table.row.delete.suggest", Change: change},
	} {
		c.Block = tid
		apply(table, c)
	}
	d = apply(table, command{ID: "table.merge", Block: tid, CellRange: &TableCellRange{Rows: 1, Columns: 2}})
	apply(d, command{ID: "table.split", Block: tid, CellRange: &TableCellRange{}})
	d = apply(base, command{ID: "style.set", StyleDefinition: &ir.Style{ID: "SampleStyle", Name: "SampleStyle", RunAttrs: ir.RunAttrs{Italic: true}}})
	apply(d, command{ID: "paragraph.style", Block: p, Style: "SampleStyle"})
	apply(d, command{ID: "style.remove", Style: "SampleStyle"})
	d = apply(table, command{ID: "style.set", StyleDefinition: &ir.Style{ID: "SampleGrid", Name: "SampleGrid", Table: &ir.TableStyle{}}})
	apply(d, command{ID: "table.style", Block: tid, Style: "SampleGrid"})
	d = apply(base, command{ID: "list.set", Block: p, Numbering: &ir.NumberingDef{ID: "sample-list", Levels: []ir.NumberingLevel{{Format: ir.NumFormatDecimal, Text: "%1.", Start: 1}}}})
	apply(d, command{ID: "list.remove", Block: p})
	for _, c := range DOCXCommands() {
		require.True(t, seen[c.ID], c.ID)
	}
}
