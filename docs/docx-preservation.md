# DOCX preservation

Open with `OpenDOCX` and check `FidelityReport.Editable` before enabling edits.
Show `Unsupported` when a document is read-only. The source restrictions travel
with the JSON document in `unsupported_docx`. `SaveDOCX` checks the IR and
reopens its output. It returns `ErrUnsupportedDocument` for unsupported
documents. Use the host API for this protection. The lower-level OOXML
exporter does fewer checks.

## What the open check compares

For a candidate editable document, Lean exports the unedited IR in memory.
`ooxml.ExportParts` builds the same named parts used by `ooxml.Export` before
ZIP compression. Treat the returned bytes as read-only because images can
share storage with the document. The check compares the source with those
parts without another compression pass.

The comparison covers every XML part under `word/`, including the body,
headers, footers, footnotes, endnotes, comments, thread metadata, people,
styles, numbering, settings, font table and theme. Each element contributes
its expanded name, attributes, ordered children and closing boundary.
Unrecognized elements and attributes participate in the comparison.
Printer settings, custom XML and embedded images are compared by content.
A difference makes the document read-only. For example,
`roundtrip:document:br/t` means the source has a break where the export has
text. Matching names on either side of the slash can indicate an attribute
change. The report gives the first difference per part.

Saving writes positive cell margins in twips in top, left, bottom, right
order. A dropped zero margin or changed unit makes the document read-only.
Logical edges (`start` and `end`) remain distinct from `left` and `right`.
The comparison accepts reordered logical edges and page borders only when
export preserves them. The table and section writers currently omit them.

### Normalization rules

These are the exceptions to exact tree equality. The rules for grouping
text and links describe Lean's content comparison. They do not guarantee
that Word exposes the same number of runs or links to a macro.

| Difference | Comparison and reference |
| --- | --- |
| Property order | Compare supported Word properties by name within `tcMar`, `tblCellMar`, `tblBorders`, `tcBorders`, `pBdr`, `pgBorders`, `pPr`, `rPr`, `numPr`, `tblPr`, `trPr`, `tcPr`, `sectPr`, `style`, `tblStylePr`, `lvl` and `lvlOverride`. Save can reorder these properties. Keep duplicate properties, attributes and subtrees. Runs, paragraphs, rows and cells keep their order. |
| XML serialization | Compare [expanded names](https://www.w3.org/TR/xml-names/) and unordered attributes. Ignore declarations, comments, processing instructions, indentation between elements and `xml:space` spelling. Keep decoded text, including spaces in text and field instructions. Resolve `mc:Ignorable` and `mc:Choice/@Requires` prefixes to namespace URIs. See [XML 1.0 §§2.10 and 3.1](https://www.w3.org/TR/xml/) and [ECMA-376 Part 3](https://ecma-international.org/publications-and-standards/standards/ecma-376/). |
| Editing and layout metadata | Ignore the Word attributes `rsidR`, `rsidP`, `rsidRPr`, `rsidRDefault`, `rsidDel`, `rsidSect`, `rsidTr`, and paragraph or row [text version IDs](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-docx/b7eeddec-7c50-47fb-88b6-1feec3ed832c). Ignore empty [proofing markers](https://learn.microsoft.com/en-us/dotnet/api/documentformat.openxml.wordprocessing.prooferror) and [last rendered page breaks](https://learn.microsoft.com/en-us/dotnet/api/documentformat.openxml.wordprocessing.lastrenderedpagebreak). [Revision session IDs](https://c-rex.net/samples/ooxml/e1/Part4/OOXML_P4_DOCX_sectPr_topic_ID0EXOHT.html) are separate from tracked change IDs. |
| Text and wrappers | Omit attribute-free empty `t`, `r`, `rPr`, `pPr` and `trPr`. Join adjacent text elements with identical attributes, sibling [runs](https://learn.microsoft.com/en-us/office/open-xml/word/structure-of-a-wordprocessingml-document) with identical attributes and complete run properties, and adjacent [hyperlinks](https://learn.microsoft.com/en-us/dotnet/api/documentformat.openxml.wordprocessing.hyperlink) with identical attributes and targets. Keep all child content in order. |
| Defaults | Omitted [vertical merge value](https://learn.microsoft.com/en-us/dotnet/api/documentformat.openxml.wordprocessing.verticalmerge.val) means `continue`. A [break](https://c-rex.net/samples/ooxml/e1/Part4/OOXML_P4_DOCX_br_topic_ID0EAO5O.html) defaults to `textWrapping` and `clear="none"`. A [tab stop](https://c-rex.net/samples/ooxml/e1/Part4/OOXML_P4_DOCX_tab_topic_ID0EM6AO.html) defaults to no leader. |
| Boolean values | Treat `true/on/1` and `false/off/0` alike. An omitted value on an existing `b`, `i`, `bCs`, `iCs`, `rtl`, `bidi`, `noProof`, `webHidden`, `vanish`, `keepLines`, `keepNext`, `pageBreakBefore`, `widowControl`, `titlePg`, `cantSplit`, `strike`, `caps` or `smallCaps` means on. Omitted field lock and dirty flags mean off. See [ECMA-376 Part 1, CT_OnOff and §17.16](https://ecma-international.org/publications-and-standards/standards/ecma-376/) and [field flags](https://c-rex.net/samples/ooxml/e1/Part4/OOXML_P4_DOCX_fldSimple_topic_ID0EPAV1.html). |
| Drawing values | A [2D transform](https://c-rex.net/samples/ooxml/e1/Part4/OOXML_P4_DOCX_xfrm_topic_ID0EP5KMB.html) defaults to zero rotation and no flips. Compare equivalent decimal spellings of [VML](https://c-rex.net/samples/ooxml/e1/part4/OOXML_P4_DOCX_VML_topic_ID0EZAUTB.html) fill opacity, point widths, heights and top or left margins. Zero length may omit the unit. |
| Relationships | Resolve relationship IDs within their part. Compare image bytes and hyperlink targets even when shared or renumbered. Compare headers and footers by content and reference type, allowing reordered section references and renamed parts. See [ECMA-376 Part 2, relationships, and Part 1 §17.10](https://ecma-international.org/publications-and-standards/standards/ecma-376/). |

### Preserved properties and limits

DOCX export keeps hidden run formatting (`vanish`), hyperlink tooltips and
history, font hints and theme references, logical alignment and indentation,
widow control and omitted spacing values. Table export retains preferred
width, indent, margins, explicit look flags, row split restrictions and
inside cell borders. Section properties retain page number starts and
formats, paper codes, equal column spacing, grid, form protection and text
direction. The engine does not paginate or render a visibility preview.

A relationship target that starts with `/` resolves from the package root.
Images, headers and footers addressed this way, including images stored
outside `word/`, open and save with the document. Linked images
(`TargetMode="External"`) are not imported, so a document that uses them
stays read-only with `roundtrip:relationships:image/`.

An image or hyperlink relationship that no element references draws
nothing. Saving leaves it out, and the document stays editable.

A section without a page size element opens with Lean's default page size
and saves without the element while the size stays at that default. Setting
any other size writes it.

When both page dimensions are zero, export uses Lean's default page size
of 612 by 792 points. Section properties follow the
[ECMA-376 section sequence](https://raw.githubusercontent.com/QtExcel/ecma-376-5th/master/ECMA-376/OfficeOpenXML-XMLSchema-Transitional/wml.xsd),
with page size before margins. A page layout edit keeps the existing
printer reference when the command omits it. If a header or footer contains
a content control, a section split lets the new section inherit the headers
and footers to avoid duplicating control IDs.

`OpenDOCX` uses `ooxml.RetainDefinition` to retain original XML when
rebuilding a definition would lose details. Keep `docx_definitions` and
`ignorable_namespaces` intact through JSON edits. The exporter keeps styles,
styles with effects, numbering, settings, web settings, the font table and
theme. Changing the even and odd header option updates the setting in place.
New styles and lists can be added alongside retained definitions. Lean
rejects edits that would replace retained entries and lose their properties.
`style.set` still accepts the same table style input. In JSON, cell borders
omit unset `inside_h` and `inside_v` values and keep explicit borders.
The check does not validate the full schema, package metadata outside the
compared parts, or the appearance of a document in a particular viewer.

Run `go test . -run TestDOCXCorpusRoundTrip -v` for the local fixtures.
Run `go test . -run TestDOCXCommandRoundTrips` to exercise every command
on a new document and each editable fixture. The test compares the saved
package with the package exported after reopening it.
Set `LEAN_DOCX_REFERENCE_LAYOUTS` to include the Desk reference directory.
Run `go test . -run '^$' -bench BenchmarkDOCXComparison -benchmem` for the
main story comparison and complete open path. Bytes per operation measure
cumulative allocation, excluding benchmark setup.

## Sections and bookmarks

Paragraphs keep their [Word paragraph IDs](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-docx/a0e7d2e2-2246-44c6-96e8-1cf009823615).
A split keeps the ID on the first paragraph and leaves the new one unnumbered.
Duplicate IDs in a part and values outside 1 through `7FFFFFFF` block saving.
Lean can reject repeated IDs even across compatibility branches.

A section ending in a paragraph with anchored bookmarks or drawings keeps
its section break on that paragraph. A section ending in a table or block
control needs a separate break paragraph.

Bookmarks can start or end inside a hyperlink. Positions retain the link
target and UTF-16 offset. An end marker following a paragraph in the body
or a row in a table is attached to the last paragraph at that boundary.
Export writes it after the paragraph or row. Note paragraphs use separate
IDs from body paragraphs. Missing endpoints, ambiguous anchors and reversed
ranges prevent saving. Both endpoints of a point bookmark move together
when a field is inserted at that position.

## Drawings, symbols and direction

A floating WordprocessingShape text box in a compatibility choice has one
set of IR blocks. Export writes the blocks into both the modern shape and
a VML fallback. Different text or image references between branches,
including fallback-only VML images, prevent saving. Supported text boxes
retain the legacy shape attributes, theme fill, preset stroke and text body
options. Layout changes to a retained legacy text box are restricted.
Pictures and shapes retain drawing IDs, names, descriptions, titles and
hidden flags. New drawings receive IDs after existing IDs are reserved.
An explicitly empty picture description stays empty. Only a missing
description falls back to the drawing name for alternative text.
Pictures also retain effect extents, transform dimensions, compression
and local DPI settings. Rendering in older viewers can differ.

Runs preserve symbol font and character codes. Extended symbols keep their
Unicode fallback text and alternate font settings. Adjacent text stays outside
the fallback. An edit cannot split a symbol. Run RTL and paragraph and
section bidi flags retain explicit false values. Export may normalize boolean
spellings. These flags do not guarantee identical shaping or pagination.

## Numbering and notes

The stylesheet keeps abstract lists and the mapping from concrete lists.
A concrete list exposes effective levels and retains overrides for export.
A replacement level can specify a label and start value. An explicit
`startOverride` takes precedence. The formats `aiueoFullWidth`,
`decimalEnclosedCircle`, `decimalFullWidth` and `none` survive export.
Formats that the exporter would change, including `ordinal`, block saving.

Paragraphs store endnotes and footnotes separately. Both carry reference
offsets, reference formatting and note blocks. Text replacement, paragraph
split and join adjust both sets of offsets. DOCX export writes separate
parts, relationships, separators and reference markers. It preserves section
endnote numbering format and links in notes. Duplicate references to the
same note prevent overwriting the source. Footnote commands target footnotes
only. There are no endnote authoring commands.

## Content controls

Block controls wrap ordinary paragraphs and tables. Inline controls surround
runs. Controls can nest. Edit text and formatting by paragraph ID. Splitting
and joining paragraphs inside the same block control updates its span.
A section break after a control stays outside its content. A split or
replacement starting immediately after a locked inline control leaves its
closing marker with the protected content. Tracked text and formatting
suggestions inside or across inline controls are rejected.

`sdtLocked` protects the wrapper and permits content edits. `contentLocked`
and `sdtContentLocked` reject changes to the content. There is no command to
remove a wrapper. Commands that would erase a whole control, replace text
across inline boundaries or leave an invalid span fail atomically. Use
`ApplyDOCXCommands` for lock enforcement. A caller replacing the entire IR
directly has no original document against which to check locks.

Control properties and end formatting are preserved separately from content.
Bindings are copied verbatim. Lean does not evaluate XPath, update a bound
data store, refresh placeholders or implement control-specific widgets.
Empty block controls, unsupported child blocks, row and cell wrappers and
unrepresented extension properties can make a document read-only.
`poi/60316.docx` contains Word 2012 appearance and repeating section
properties, a WordprocessingGroup drawing and compatibility choices requiring
`wpg` and `wp14`. These remain outside editable support.

## Fields

Use a UTF-16 `at` offset for insertion or the start of an existing field for
update. The instruction is Word field code without braces. Omit it on
update to reuse the code. Use `simple: true` on insertion for a simple
field. Complex fields are the default. The `run` property sets cached text
formatting. Updating a field preserves its representation. Locked fields
reject updates. Text operations treat complete fields as units. An update
rejects a nested instruction before changing the field. Inserting REF at
the end of its bookmark leaves the result outside the bookmark. A REF
that would read its own result is rejected. PAGE and NUMPAGES retain
their [dirty flag](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-oi29500/34477fff-355a-497e-a2bf-4b9c3f80b093)
when no refreshed text is supplied.

```json
[
  {"id":"field.insert","block":"p1","at":0,"instruction":"PAGE","text":"3"},
  {"id":"field.update","block":"p1","at":0,"text":"4"}
]
```

| Instruction | Cached result |
| --- | --- |
| PAGE, NUMPAGES | Use supplied text or keep the existing value. New fields can have an empty result. |
| DATE | Use supplied text or today's local date in YYYY-MM-DD format. |
| REF Test | Read the text in the named bookmark. Join paragraphs with spaces. |
| HYPERLINK "https://example.org/" | Use supplied text, the current label or the target. |
| TOC | Rebuild a complex field in a dedicated body paragraph. |

For a TOC, use an empty paragraph or the first paragraph of an existing
standalone TOC. For example, use
`{"id":"field.insert","block":"p1","instruction":"TOC \\o \"1-3\" \\h"}`
with the instruction escaped as JSON. Lean reads direct and inherited
outline levels in top-level body headings outside controls. Levels 1 through
3 are included by default. It reuses or creates `_Toc` bookmarks and writes
linked entries with nested PAGEREF fields. Cached page strings are retained
by bookmark even when PAGEREF spans instruction runs. Rebuilding fails
if a matching heading contains an inline control or lies within a block
control, including one without a Word ID. New entries have no calculated page number because
`pkg/layout.Layout` is unimplemented. Refresh fields in Word for pagination.
Rebuilding replaces the cached entries. Custom entry styling, heading
number labels, arbitrary switches and Word date pictures are not calculated.
Updating an annotated field result or replacing a nested field tree outside
a TOC is restricted.

## Comments

Anchor a range with `start` and `end` in UTF-16 units. Use equal offsets for
a point. Add and reply require an author and text. Initials and an RFC 3339
date are optional. An omitted date uses the current UTC time. Read the new
string ID from `comments` before addressing it in later commands.

```json
[
  {"id":"comment.add","block":"p1","start":0,"end":4,"author":"Lee","initials":"L","text":"Check this."},
  {"id":"comment.reply","comment_id":"0","author":"Sam","text":"Checked."},
  {"id":"comment.edit","comment_id":"1","text":"Confirmed."},
  {"id":"comment.resolve","comment_id":"0"},
  {"id":"comment.reopen","comment_id":"0"},
  {"id":"comment.delete","comment_id":"0"}
]
```

Editing replaces the comment body with plain paragraphs. Tabs survive
as Word tab elements. The document's `next_comment_id` counter prevents
reuse after deletion across commands and JSON copies. Reopening DOCX starts
a new editing session. Read IDs again from the reopened document.
Decimal comment IDs compare numerically. Hexadecimal paragraph and
[durable IDs](https://learn.microsoft.com/en-us/openspecs/office_standards/ms-docx/9c360cd7-653f-4d82-82be-7bda2488c0c1)
compare without regard to case. Durable IDs range from 1 through `7FFFFFFE`.

Deleting a parent also deletes its replies. Markers travel with text through replacements,
splits, joins and table edits. Deleting the selected text retains a collapsed
range, its reference and the discussion. A structural deletion that removes
all anchor markers and the reference removes the thread. When only one
endpoint survives a structural deletion, the range
extends to the corresponding boundary of the surviving paragraph.

Classic comments retain authors, dates, initials, supported styled
paragraphs, annotation marks and reference runs. Thread export uses
`commentsExtended.xml` for parent paragraph IDs and resolution,
`commentsIds.xml` for durable IDs, `commentsExtensible.xml` for UTC dates
and `people.xml` for authors and existing presence information. Authoring
can upgrade classic comments to threaded metadata. Missing root references,
unmatched ranges, duplicate IDs and rich bodies containing tables or
drawings block saving. Mentions, identity lookup and collaboration services
are outside this support.

## JSON integration

Keep the complete document when applying commands. The following are
selected fields, not complete block envelopes.

* Paragraphs and tables use `control`, `control_id` and `control_ends`.
  The first block has the control and its block count. The last stores
  the number of wrappers to close. `nested` chains controls starting on the
  same block. Inline runs use `control` and `control_end`. The former
  `control.xml` and `control.digest` are removed. Reopen older snapshots
  from the source DOCX. Keep `properties` and `end_properties` with the
  parsed `id`, `type`, `gallery`, `tag`, `alias`, `lock`, `placeholder` and
  `data_binding`. Treat these properties as read-only.
* Simple fields use `{"field":{"type":"begin","simple":true,"instruction":"PAGE"}}`,
  cached runs and `{"field":{"type":"end","simple":true}}`. Complex fields
  use begin, instruction, optional separate, cached runs and end.
* A reply can have `{"id":"1","parent_id":"0","extended":true,"durable_id":"603D14EB","date_utc":"2025-02-13T16:07:00Z"}`.
  `done` records resolution. Comment paragraphs carry `para_id`.
  Document `people` entries use `author`, `provider_id` and `user_id`.
* Bookmark positions use `notes_before` and `markers_before`. Note reference
  runs can also have `markers_before`. These counts distinguish events at
  the same offset. Control and comment markers have zero text length.
* Paragraphs can carry `frame` and `mark`. Drawing anchors can carry
  `formatting`. Both `mark` and `formatting` use `style` and `attrs`.
  Run attributes include `no_proof`, `web_hidden`, `bold_cs`, `italic_cs`
  and `size_cs`. Numbering levels can have `paragraph_style`.
* Document `custom_xml` and `printer_settings` map part names to base64
  bytes. Page properties use `printer` to reference a saved settings part.

Tracked deletions containing fields and revisions to paragraph marks remain
read-only. See [Tracked document changes](tracked-changes.md).
