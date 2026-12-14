package lean_test

import (
	lean "github.com/lean-docs/lean"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestTableMergeSplitSurviveDOCX(t *testing.T) {
	doc := ir.NewDocument()
	doc.Sections[0].Blocks = []ir.Block{editingParagraph("intro", "Table")}
	doc, err := lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{{ID: "table.insert", At: 1, Rows: 3, Columns: 3}})
	require.NoError(t, err)
	table := doc.Sections[0].Blocks[1].(*ir.Table)
	var edits []lean.DocumentCommand
	for row := 0; row < 2; row++ {
		for column := 0; column < 2; column++ {
			edits = append(edits, lean.DocumentCommand{ID: "text.replace", Block: table.Rows[row].Cells[column].Blocks[0].BlockID(), Text: "Cell content"})
		}
	}
	edits = append(edits, lean.DocumentCommand{ID: "table.merge", Block: table.ID, CellRange: &lean.TableCellRange{Row: 0, Column: 0, Rows: 2, Columns: 2}})
	merged, err := lean.ApplyDOCXCommands(doc, edits)
	require.NoError(t, err)
	require.Len(t, table.Rows[0].Cells, 3)
	content, report, err := lean.SaveDOCX(merged)
	require.NoError(t, err)
	require.True(t, report.Editable, report.Unsupported)
	reopened, _, err := lean.OpenDOCX(content)
	require.NoError(t, err)
	restored := reopened.Sections[0].Blocks[1].(*ir.Table)
	require.Equal(t, 2, restored.Rows[0].Cells[0].RowSpan)
	require.Equal(t, 2, restored.Rows[0].Cells[0].ColSpan)
	require.Len(t, restored.Rows[0].Cells[0].Blocks, 4)
	_, err = lean.ApplyDOCXCommands(reopened, []lean.DocumentCommand{{ID: "table.split", Block: restored.ID, CellRange: &lean.TableCellRange{Row: 1, Column: 0}}})
	require.Error(t, err)
	split, err := lean.ApplyDOCXCommands(reopened, []lean.DocumentCommand{{ID: "table.split", Block: restored.ID, CellRange: &lean.TableCellRange{Row: 0, Column: 0}}})
	require.NoError(t, err)
	after := split.Sections[0].Blocks[1].(*ir.Table)
	require.Len(t, after.Rows[0].Cells, 3)
	require.Len(t, after.Rows[1].Cells, 3)
	require.Len(t, after.Rows[0].Cells[0].Blocks, 4)
	_, err = lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{{ID: "table.merge", Block: table.ID, CellRange: &lean.TableCellRange{Row: 0, Column: 2, Rows: 2, Columns: 2}}})
	require.Error(t, err)
}

func mergedEditingTable(t *testing.T) *ir.Document {
	t.Helper()
	doc, err := lean.ApplyDOCXCommands(ir.NewDocument(), []lean.DocumentCommand{{ID: "table.insert", Rows: 4, Columns: 4}})
	require.NoError(t, err)
	table := doc.Sections[0].Blocks[0].(*ir.Table)
	widths := []float64{60, 80, 90, 100}
	doc, err = lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{
		{ID: "table.format", Block: table.ID, TableFormat: &lean.TableFormat{ColumnWidths: &widths}},
		{ID: "text.replace", Block: table.Rows[0].Cells[1].Blocks[0].BlockID(), Text: "Origin"},
		{ID: "table.merge", Block: table.ID, CellRange: &lean.TableCellRange{Column: 1, Rows: 3, Columns: 2}},
	})
	require.NoError(t, err)
	return doc
}

func reopenEditingTable(t *testing.T, doc *ir.Document) *ir.Document {
	t.Helper()
	content, report, err := lean.SaveDOCX(doc)
	require.NoError(t, err)
	require.True(t, report.Editable, report.Unsupported)
	reopened, report, err := lean.OpenDOCX(content)
	require.NoError(t, err)
	require.True(t, report.Editable, report.Unsupported)
	return reopened
}

func TestMergedTableRowEdits(t *testing.T) {
	doc := mergedEditingTable(t)
	table := doc.Sections[0].Blocks[0].(*ir.Table)
	origin := table.Rows[0].Cells[1].Blocks[0].BlockID()
	for _, tc := range []struct {
		name, command         string
		at, rows, start, span int
	}{
		{"before", "table.row.insert", 0, 5, 1, 3},
		{"inside", "table.row.insert", 1, 5, 0, 4},
		{"after", "table.row.insert", 3, 5, 0, 3},
		{"append", "table.row.insert", 4, 5, 0, 3},
		{"origin", "table.row.delete", 0, 3, 0, 2},
		{"continuation", "table.row.delete", 1, 3, 0, 2},
		{"outside", "table.row.delete", 3, 3, 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited, err := lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{{ID: tc.command, Block: table.ID, At: tc.at}})
			require.NoError(t, err)
			require.Equal(t, origin, edited.Sections[0].Blocks[0].(*ir.Table).Rows[tc.start].Cells[1].Blocks[0].BlockID())
			for _, d := range []*ir.Document{edited, reopenEditingTable(t, edited)} {
				rows := d.Sections[0].Blocks[0].(*ir.Table).Rows
				require.Len(t, rows, tc.rows)
				for i, row := range rows {
					span := 1
					if i == tc.start {
						span = tc.span
						require.Equal(t, "Origin", mergedCellText(row.Cells[1]))
					}
					require.Equal(t, span, row.Cells[1].RowSpan)
					if i < tc.start+tc.span {
						require.Len(t, row.Cells, 3)
						require.Equal(t, 2, row.Cells[1].ColSpan)
					} else {
						require.Len(t, row.Cells, 4)
					}
				}
			}
		})
	}
}

func TestMergedTableColumnEdits(t *testing.T) {
	doc := mergedEditingTable(t)
	table := doc.Sections[0].Blocks[0].(*ir.Table)
	for _, tc := range []struct {
		name, command   string
		at, start, span int
		widths          []float64
	}{
		{"before", "table.column.insert", 1, 2, 2, []float64{60, 60, 80, 90, 100}},
		{"inside", "table.column.insert", 2, 1, 3, []float64{60, 80, 80, 90, 100}},
		{"after", "table.column.insert", 3, 1, 2, []float64{60, 80, 90, 90, 100}},
		{"append", "table.column.insert", 4, 1, 2, []float64{60, 80, 90, 100, 100}},
		{"first", "table.column.delete", 1, 1, 1, []float64{60, 90, 100}},
		{"last", "table.column.delete", 2, 1, 1, []float64{60, 80, 100}},
		{"outside", "table.column.delete", 3, 1, 2, []float64{60, 80, 90}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited, err := lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{{ID: tc.command, Block: table.ID, At: tc.at}})
			require.NoError(t, err)
			for _, d := range []*ir.Document{edited, reopenEditingTable(t, edited)} {
				got := d.Sections[0].Blocks[0].(*ir.Table)
				require.Equal(t, tc.widths, got.ColumnWidths)
				require.Len(t, got.Rows[3].Cells, len(tc.widths))
				for i, row := range got.Rows[:3] {
					cell := row.Cells[tc.start]
					require.Equal(t, tc.span, cell.ColSpan)
					if i == 0 {
						require.Equal(t, 3, cell.RowSpan)
						require.Equal(t, "Origin", mergedCellText(cell))
					} else {
						require.Equal(t, 1, cell.RowSpan)
					}
				}
			}
		})
	}
}

func TestMergedTableRowSuggestions(t *testing.T) {
	doc := mergedEditingTable(t)
	table := doc.Sections[0].Blocks[0].(*ir.Table)
	for _, tc := range []struct {
		name, command         string
		at, pending, accepted int
	}{
		{"inside", "table.row.insert.suggest", 1, 4, 4},
		{"origin", "table.row.delete.suggest", 0, 3, 2},
		{"continuation", "table.row.delete.suggest", 2, 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited, err := lean.ApplyDOCXCommands(doc, []lean.DocumentCommand{{ID: tc.command, Block: table.ID, At: tc.at, Change: &ir.Change{Author: "Reviewer", Date: "2026-10-31T13:00:00Z"}}})
			require.NoError(t, err)
			pending := reopenEditingTable(t, edited)
			got := pending.Sections[0].Blocks[0].(*ir.Table)
			require.Equal(t, tc.pending, got.Rows[0].Cells[1].RowSpan)
			require.NotNil(t, got.Rows[tc.at].Change)
			for _, command := range []string{"table.row.insert", "table.row.delete", "table.column.insert", "table.column.delete"} {
				_, err := lean.ApplyDOCXCommands(pending, []lean.DocumentCommand{{ID: command, Block: got.ID}})
				require.ErrorIs(t, err, lean.ErrInvalidCommand)
			}
			for command, span := range map[string]int{"change.accept": tc.accepted, "change.reject": 3} {
				resolved, err := lean.ApplyDOCXCommands(pending, []lean.DocumentCommand{{ID: command, ChangeID: &got.Rows[tc.at].Change.ID}})
				require.NoError(t, err)
				rows := reopenEditingTable(t, resolved).Sections[0].Blocks[0].(*ir.Table).Rows
				require.Len(t, rows, span+1)
				require.Equal(t, span, rows[0].Cells[1].RowSpan)
				require.Equal(t, "Origin", mergedCellText(rows[0].Cells[1]))
				for _, row := range rows[:span] {
					require.Nil(t, row.Change)
					require.Equal(t, 2, row.Cells[1].ColSpan)
				}
			}
		})
	}
}

func mergedCellText(cell ir.TableCell) string {
	var text string
	for _, block := range cell.Blocks {
		for _, run := range block.(*ir.Paragraph).Runs {
			text += run.Text
		}
	}
	return text
}
