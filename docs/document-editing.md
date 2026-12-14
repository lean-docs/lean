# Document editing

`ApplyDOCXCommands` applies a batch to a cloned document. A rejected command or unsupported result leaves the input unchanged. `DOCXCommands` lists the operation IDs and their fidelity capabilities.

```go
document := lean.NewDOCX("Meeting notes")
paragraphID := document.Sections[0].Blocks[0].BlockID()
edited, err := lean.ApplyDOCXCommands(document, []lean.DocumentCommand{
    {ID: "paragraph.style", Block: paragraphID, Style: "Title"},
    {ID: "paragraph.insert", At: 1, Text: "First action"},
    {ID: "table.insert", At: 2, Rows: 2, Columns: 3},
})
```

Check the error before exporting the result. `SaveDOCX` refuses canonical saves when the result contains unsupported features.

## Command line

```sh
lean docx commands
lean docx inspect input.docx
lean docx apply input.docx commands.json output.docx
```

The command file contains a JSON array:

```json
[
  {"id": "paragraph.style", "block": "p1", "style": "Heading1"},
  {"id": "paragraph.insert", "at": 1, "text": "New paragraph"}
]
```

The output must not exist. Inspect the input first to obtain its paragraph and table IDs. Inputs with unsupported content remain available for reading but cannot be edited through this command.

## Operations

| Area | Operations |
| --- | --- |
| Text | `text.replace`, `text.format`, `text.link` |
| Paragraphs | `paragraph.insert`, `paragraph.delete`, `paragraph.split`, `paragraph.join`, `paragraph.style`, `paragraph.format` |
| Styles | `style.set`, `style.remove` |
| Numbering | `list.set`, `list.remove` |
| Tables | `table.insert`, `table.delete`, `table.row.insert`, `table.row.delete`, `table.column.insert`, `table.column.delete` |
| Layout | `page.layout`, `page.columns`, `section.insert`, `section.delete`, `section.break` |
| Auxiliary parts | `header.set`, `header.remove`, `footer.set`, `footer.remove` |
| Comments | `comment.add`, `comment.reply`, `comment.edit`, `comment.resolve`, `comment.reopen`, `comment.delete` |
| Fields | `field.insert`, `field.update` |
| References | `bookmark.set`, `bookmark.remove`, `footnote.set`, `footnote.remove` |

A block target is selected within its section and part. The default section is zero and the default part is the document body. Header/footer commands can select default, first or even variants. Nested table cell blocks retain their IDs and can be targeted directly.

Text ranges use UTF-16 offsets. A supplementary character counts as two units and an inline break counts as one. Ranges cannot split a supplementary character. `paragraph.insert` uses a zero-based block index. Its optional `style` takes a named paragraph style ID or a built-in paragraph style such as `Heading1`. Both `paragraph.insert` and `paragraph.style` reject unknown IDs, character styles and table styles. The paragraph keeps its style when saved and reopened as DOCX.

All layout measurements use points. Page margins must leave a content area. Column widths and gaps must fit that area. Sections retain continuous, next-page, odd-page, even-page and next-column breaks, plus header/footer distances and gutter margins.

Formatting setters distinguish inherited values from explicit off, zero or black values. Named paragraph styles resolve their parent chain; cyclic definitions and removing a style still in use are rejected.

Bookmark and footnote anchors follow text replacements and paragraph splits and joins. Footnote offsets are optional; an omitted offset places the reference at the paragraph end. Existing bookmark ranges must have valid paragraph anchors and cannot split a supplementary character.

Fields, character-style references, named table styles, watermarks, and supported tracked revisions are preserved. See [Tracked document changes](tracked-changes.md) for the supported revision subset. Unsupported drawing or revision structures still require additional preservation support. Applications must inspect the fidelity report rather than infer editability from a successful parse.

See [DOCX preservation](docx-preservation.md) for the JSON format, field and comment commands, section boundaries and content control locks.

## Editing merged tables

Row and column commands use zero-based positions. Count each grid column separately, even when one cell covers several columns. Insertions go before the selected row or column. Use the row or column count to append.

- `table.row.insert` creates empty cells with the horizontal spans of the row at the insertion point, or the last row when appending. Only an insertion strictly inside a vertical merge extends it.
- `table.row.delete` shortens vertical merges that cover the deleted row. If the merge starts there, its first cell moves to the next row with its content and block IDs.
- `table.column.insert` widens a cell only when the insertion falls inside it. At either edge it adds an empty cell. The new column copies the width on its left, or the first width at position zero.
- `table.column.delete` removes the selected grid width. A cell spanning multiple columns narrows and keeps its content. A single-column cell is removed.

DOCX export and reopening preserve the resulting spans and grid widths. Resolve pending tracked changes before making direct structural edits. These commands cannot delete the last row or column. See [Tracked document changes](tracked-changes.md) for row suggestions.
