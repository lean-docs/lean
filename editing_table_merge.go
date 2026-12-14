package lean

import (
	"errors"
	"github.com/lean-docs/lean/pkg/ir"
	"slices"
)

type TableCellRange struct {
	Row     int `json:"row"`
	Column  int `json:"column"`
	Rows    int `json:"rows"`
	Columns int `json:"columns"`
}

func applyTableMerge(table *ir.Table, area *TableCellRange, split bool) error {
	if area == nil || area.Row < 0 || area.Column < 0 || area.Row >= len(table.Rows) {
		return errors.New("select a valid cell range")
	}
	if hasPendingChanges([]ir.Block{table}) {
		return errors.New("resolve tracked changes before merging cells")
	}
	if split {
		for rowIndex, row := range table.Rows[:area.Row] {
			logical := 0
			for _, cell := range row.Cells {
				if rowIndex+cell.RowSpan > area.Row && area.Column >= logical && area.Column < logical+max(1, cell.ColSpan) {
					return errors.New("select the origin of a merged cell")
				}
				logical += max(1, cell.ColSpan)
			}
		}

		cells := table.Rows[area.Row].Cells
		index, column := tableCellAtColumn(cells, area.Column)
		if index == len(cells) || column != area.Column {
			return errors.New("select the origin of a merged cell")
		}
		cell := table.Rows[area.Row].Cells[index]
		height, width := max(1, cell.RowSpan), max(1, cell.ColSpan)
		if area.Row+height > len(table.Rows) {
			return errors.New("invalid merged cell extent")
		}
		for row := area.Row; row < area.Row+height; row++ {
			rowCells := table.Rows[row].Cells
			position, logical := tableCellAtColumn(rowCells, area.Column)
			if position == len(rowCells) || logical != area.Column || max(1, rowCells[position].ColSpan) != width {
				return errors.New("invalid merged cell continuation")
			}
			cells := make([]ir.TableCell, width)
			for i := range cells {
				cells[i] = newEditingCell()
			}
			if row == area.Row {
				cells[0] = cell
				cells[0].RowSpan = 1
				cells[0].ColSpan = 1
			}
			table.Rows[row].Cells = slices.Replace(table.Rows[row].Cells, position, position+1, cells...)
		}
		return nil
	}
	if area.Rows < 1 || area.Columns < 1 || area.Row+area.Rows > len(table.Rows) {
		return errors.New("select a nonempty rectangular range")
	}
	for _, row := range table.Rows {
		for _, cell := range row.Cells {
			if cell.ColSpan > 1 || cell.RowSpan > 1 {
				return errors.New("split existing merged cells before merging a new range")
			}
		}
	}
	var content []ir.Block
	for row := area.Row; row < area.Row+area.Rows; row++ {
		if area.Column+area.Columns > len(table.Rows[row].Cells) {
			return errors.New("cell range exceeds the table")
		}
		for _, cell := range table.Rows[row].Cells[area.Column : area.Column+area.Columns] {
			content = append(content, cell.Blocks...)
		}
	}
	for row := area.Row; row < area.Row+area.Rows; row++ {
		cell := table.Rows[row].Cells[area.Column]
		cell.ColSpan = area.Columns
		cell.RowSpan = 1
		cell.Blocks = []ir.Block{newEditingParagraph("")}
		if row == area.Row {
			cell.RowSpan = area.Rows
			cell.Blocks = content
		}
		table.Rows[row].Cells = slices.Replace(table.Rows[row].Cells, area.Column, area.Column+area.Columns, cell)
	}
	return nil
}

func adjustCrossingMerges(table *ir.Table, at, delta int) {
	for i, row := range table.Rows[:at] {
		for j := range row.Cells {
			if row.Cells[j].RowSpan > at-i {
				row.Cells[j].RowSpan += delta
			}
		}
	}
}

func deleteTableRow(table *ir.Table, at int) {
	adjustCrossingMerges(table, at, -1)
	if at+1 < len(table.Rows) {
		next := table.Rows[at+1].Cells
		column, nextColumn, j := 0, 0, 0
		for _, cell := range table.Rows[at].Cells {
			if cell.RowSpan > 1 {
				for j < len(next) && nextColumn < column {
					nextColumn += max(1, next[j].ColSpan)
					j++
				}
				if j < len(next) && nextColumn == column {
					cell.RowSpan--
					next[j] = cell
				}
			}
			column += max(1, cell.ColSpan)
		}
	}
	table.Rows = slices.Delete(table.Rows, at, at+1)
}

func tableCellAtColumn(cells []ir.TableCell, at int) (index, start int) {
	for i, cell := range cells {
		end := start + max(1, cell.ColSpan)
		if at < end {
			return i, start
		}
		start = end
	}
	return len(cells), start
}

func tableColumnCount(row ir.TableRow) int {
	count := 0
	for _, cell := range row.Cells {
		count += max(1, cell.ColSpan)
	}
	return count
}

func editTableColumn(table *ir.Table, at int, insert bool) error {
	count := tableColumnCount(table.Rows[0])
	if count == 0 || at < 0 || at > count || !insert && (at == count || count == 1) {
		return errors.New("invalid table column")
	}
	for i := range table.Rows {
		row := &table.Rows[i]
		if tableColumnCount(*row) != count {
			return errors.New("table rows have different column counts")
		}
		j, column := tableCellAtColumn(row.Cells, at)
		switch {
		case insert && at == column:
			row.Cells = slices.Insert(row.Cells, j, newEditingCell())
		case insert:
			row.Cells[j].ColSpan++
		case row.Cells[j].ColSpan > 1:
			row.Cells[j].ColSpan--
		default:
			row.Cells = slices.Delete(row.Cells, j, j+1)
		}
	}
	if len(table.ColumnWidths) == count {
		if insert {
			table.ColumnWidths = slices.Insert(table.ColumnWidths, at, table.ColumnWidths[max(0, at-1)])
		} else {
			table.ColumnWidths = slices.Delete(table.ColumnWidths, at, at+1)
		}
	}
	return nil
}
