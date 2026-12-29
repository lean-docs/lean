package ooxml

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

var ErrNilDocument = errors.New("ooxml exporter: document is nil")

type packageNote struct {
	separator string
	ir.Footnote
	element string
	id      int
}
type packageState struct {
	threads                   []threadPart
	anchoredShapes            map[*ir.Shape]bool
	usedDrawingIDs            map[int]bool
	newDrawings               []ir.Block
	drawingIDs                map[ir.Block]int
	anchoredImages            map[*ir.Image]bool
	bookmarkEvents            map[*ir.Paragraph][]bookmarkEvent
	anchoredBookmarks         map[*ir.Bookmark]bool
	doc                       *ir.Document
	images                    []*ir.Image
	hyperlinks                []string
	hyperlinkIDs              map[string]int
	hasFootnotes, hasEndnotes bool
	auxiliary                 []auxiliaryPart
	noteIDs                   map[*ir.Paragraph][]int
	notes                     []packageNote
	imageIDs                  map[*ir.Image]int
	numbering                 []ir.NumberingDef
	numberingIDs              map[*ir.Paragraph]string
}

var customPart = regexp.MustCompile(`^customXml/(item(Props)?[0-9]+[.]xml|_rels/item[0-9]+[.]xml[.]rels)$`)
var printerPart = regexp.MustCompile(`^printerSettings/printerSettings[0-9]+[.]bin$`)

func ExportParts(doc *ir.Document) (map[string][]byte, error) {
	if doc == nil {
		return nil, ErrNilDocument
	}
	for _, section := range doc.Sections {
		if !ValidContentControls(section.Blocks) {
			return nil, errors.New("ooxml: modified or unsupported content control")
		}
		for _, part := range slices.Concat([]*ir.HeaderFooter{section.Header, section.Footer}, section.Headers, section.Footers) {
			if part != nil && !ValidContentControls(part.Blocks) {
				return nil, errors.New("ooxml: modified or unsupported content control")
			}
		}
	}
	state := inspect(doc)
	state.threads = threadParts(doc)

	parts := map[string]string{
		"[Content_Types].xml":          state.contentTypes(),
		"_rels/.rels":                  rootRelationships,
		"word/document.xml":            state.documentXML(),
		"word/_rels/document.xml.rels": state.documentRelationships(),
	}
	if len(state.numbering) > 0 || len(state.doc.Styles.AbstractNumbering) > 0 {
		parts["word/numbering.xml"] = numberingXML(state.numbering, doc.Styles)
	}
	if len(doc.Styles.Named) > 0 || doc.Styles.Defaults != (ir.RunAttrs{}) {
		parts["word/styles.xml"] = stylesXML(doc.Styles)
	}
	for _, part := range state.auxiliary {
		parts["word/"+part.filename] = headerFooterXML(part.element, part.value, state)
		parts["word/_rels/"+part.filename+".rels"] = state.contentRelationships()
	}
	if len(doc.Comments) > 0 {
		parts["word/comments.xml"] = commentsXML(doc.Comments)
		for _, part := range state.threads {
			parts["word/"+part.name+".xml"] = part.content
		}
	}
	if state.hasFootnotes {
		parts["word/footnotes.xml"] = state.notesXML("footnote")
		parts["word/_rels/footnotes.xml.rels"] = state.contentRelationships()
	}
	if state.hasEndnotes {
		parts["word/endnotes.xml"] = state.notesXML("endnote")
		parts["word/_rels/endnotes.xml.rels"] = state.contentRelationships()
	}
	if state.hasEvenVariant() {
		parts["word/settings.xml"] = evenSettings
	}
	if err := state.restoreDefinitions(parts); err != nil {
		return nil, err
	}
	for name, data := range doc.PrinterSettings {
		if !printerPart.MatchString(name) {
			return nil, errors.New("invalid printer part")
		}
		parts["word/"+name] = string(data)
	}
	for name, data := range doc.CustomXML {
		if !customPart.MatchString(name) {
			return nil, errors.New("invalid custom XML part")
		}
		parts[name] = string(data)
	}
	result := make(map[string][]byte, len(parts)+len(state.images))
	for name, content := range parts {
		if uris := doc.IgnorableNamespaces[name]; len(uris) > 0 && doc.DOCXDefinitions[name].Source == nil {
			content = withIgnorableNamespaces(content, uris)
		}
		result[name] = []byte(content)
	}
	for i, img := range state.images {
		result[fmt.Sprintf("word/media/image%d.%s", i+1, imageExtension(img.Format))] = img.Data
	}
	return result, nil
}
func buildPackage(doc *ir.Document) ([]byte, error) {
	parts, err := ExportParts(doc)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for name, data := range parts {
		if err := writePart(writer, name, data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("ooxml exporter: close package: %w", err)
	}
	return output.Bytes(), nil
}

func inspect(doc *ir.Document) *packageState {
	state := &packageState{usedDrawingIDs: map[int]bool{}, drawingIDs: make(map[ir.Block]int), doc: doc, hyperlinkIDs: make(map[string]int), noteIDs: make(map[*ir.Paragraph][]int), imageIDs: make(map[*ir.Image]int)}
	for _, separator := range doc.NoteSeparators {
		element := "footnote"
		if separator.Endnote {
			element = "endnote"
			state.hasEndnotes = true
		} else {
			state.hasFootnotes = true
		}
		id, _ := strconv.Atoi(separator.Note.ID)
		state.notes = append(state.notes, packageNote{Footnote: separator.Note, element: element, id: id, separator: separator.Type})
	}
	for sectionIndex, section := range doc.Sections {
		state.collectBlocks(section.Blocks)
		state.addAuxiliary(sectionIndex, "hdr", section.Header, section.Headers)
		state.addAuxiliary(sectionIndex, "ftr", section.Footer, section.Footers)
	}
	for index := 0; index < len(state.notes); index++ {
		state.collectBlocks(state.notes[index].Blocks)
	}

	// Reserve imported IDs before assigning IDs to new drawings in document order.
	nextID := 1
	for _, block := range state.newDrawings {
		for state.usedDrawingIDs[nextID] {
			nextID++
		}
		state.drawingIDs[block] = nextID
		nextID++
	}
	state.prepareNumbering()
	state.prepareBookmarks()

	return state
}

func walkBlocks(blocks []ir.Block, visit func(ir.Block)) {
	for _, block := range blocks {
		visit(block)
		if shape, ok := block.(*ir.Shape); ok {
			walkBlocks(shape.Blocks, visit)
		}
		if table, ok := block.(*ir.Table); ok {
			for _, row := range table.Rows {
				for _, cell := range row.Cells {
					walkBlocks(cell.Blocks, visit)
				}
			}
		}
	}
}

func (state *packageState) anchored(block ir.Block) bool {
	switch value := block.(type) {
	case *ir.Bookmark:
		return state.anchoredBookmarks[value]
	case *ir.Image:
		return state.anchoredImages[value]
	case *ir.Shape:
		return state.anchoredShapes[value]
	}
	return false
}

func (state *packageState) documentXML() string {
	var body strings.Builder
	imageIndex := 0
	for sectionIndex, section := range state.doc.Sections {
		var properties strings.Builder
		writeSectionProperties(&properties, section, state.auxiliaryReferences(sectionIndex))
		last := len(section.Blocks) - 1
		for last >= 0 && state.anchored(section.Blocks[last]) {
			last--
		}
		for index, block := range section.Blocks {
			if sectionIndex < len(state.doc.Sections)-1 && index == last {
				if paragraph, ok := block.(*ir.Paragraph); ok && paragraph.ControlEnds == 0 {
					writeParagraph(&body, paragraph, state, properties.String())
					continue
				}
			}
			writeBlock(&body, block, &imageIndex, state)
		}
		if sectionIndex == len(state.doc.Sections)-1 {
			body.WriteString(properties.String())
		} else if last < 0 || section.Blocks[last].BlockType() != ir.BlockParagraph || section.Blocks[last].(*ir.Paragraph).ControlEnds > 0 {
			body.WriteString("<w:p><w:pPr>" + properties.String() + "</w:pPr></w:p>")
		}
	}

	if len(state.doc.Sections) == 0 {
		body.WriteString("<w:sectPr/>")
	}
	return xmlDeclaration + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><w:body>` + body.String() + `</w:body></w:document>`
}

func writeBlock(output *strings.Builder, block ir.Block, imageIndex *int, state *packageState) {
	if state != nil && state.anchored(block) {
		return
	}
	switch value := block.(type) {
	case *ir.Paragraph:
		writeParagraph(output, value, state)
	case *ir.Table:
		for c := value.Control; c != nil; c = c.Nested {
			writeControl(output, c)
		}
		writeTable(output, value, imageIndex, state)
		for range value.ControlEnds {
			output.WriteString(controlEnd)
		}
	case *ir.Image:

		*imageIndex = *imageIndex + 1
		index := *imageIndex
		if state != nil {
			index = state.imageIDs[value]
		}
		writeImage(output, value, index, state)
	case *ir.Shape:

		drawingParagraph(output, value.Drawing)
		writeShapeRun(output, value, state)
		output.WriteString("</w:p>")
	case *ir.Bookmark:

		output.WriteString(`<w:p><w:bookmarkStart w:id="` + escape(value.ID) + `" w:name="` + escape(value.Name) + `"/><w:bookmarkEnd w:id="` + escape(value.ID) + `"/></w:p>`)
	}
}

func writeParagraph(output *strings.Builder, paragraph *ir.Paragraph, state *packageState, section ...string) {
	for c := paragraph.Control; c != nil; c = c.Nested {
		writeControl(output, c)
	}
	defer func() {
		for range paragraph.ControlEnds {
			output.WriteString(controlEnd)
		}
	}()
	if paragraph.ParaID != "" {
		output.WriteString(`<w:p xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="` + escape(paragraph.ParaID) + `">`)
	} else {
		output.WriteString("<w:p>")
	}
	var properties strings.Builder
	formatted := *paragraph
	if state != nil && paragraph.Numbering != nil {
		reference := *paragraph.Numbering
		reference.ID = state.numberingIDs[paragraph]
		formatted.Numbering = &reference
	}
	writeParagraphProperties(&properties, &formatted)
	content := properties.String()
	if len(section) > 0 {
		if content == "" {
			content = "<w:pPr>" + section[0] + "</w:pPr>"
		} else {
			content = strings.Replace(content, "</w:pPr>", section[0]+"</w:pPr>", 1)
		}
	}
	if content == "" && state != nil && paragraphTextLength(paragraph) == 0 {
		for _, event := range state.bookmarkEvents[paragraph] {
			if event.image != nil || event.shape != nil {
				content = "<w:pPr/>"
				break
			}
		}
	}
	output.WriteString(content)
	groupLinks := false
	for i, r := range paragraph.Runs {
		if i > 0 && r.Hyperlink != nil && paragraph.Runs[i-1].Hyperlink != nil && *r.Hyperlink == *paragraph.Runs[i-1].Hyperlink {
			groupLinks = true
			break
		}
	}
	if state != nil && (len(state.bookmarkEvents[paragraph]) > 0 || paragraph.ControlID != "" || groupLinks) {
		state.writeBookmarkedRuns(output, paragraph)
	} else {
		for _, run := range paragraph.Runs {
			writeRun(output, run, state)
		}
	}
	output.WriteString("</w:p>")
	state.writeEnds(output, paragraph, "paragraph")
}

func writeParagraphProperties(output *strings.Builder, paragraph *ir.Paragraph) {
	attrs := paragraph.Para
	if paragraph.Mark == nil && paragraph.Frame == nil && paragraph.Style == "" && paragraph.Numbering == nil && !hasParagraphProperties(attrs) {
		return
	}
	output.WriteString("<w:pPr>")
	if paragraph.Style != "" {
		output.WriteString(`<w:pStyle w:val="` + escape(paragraph.Style) + `"/>`)
	}
	if attrs.KeepWithNextSpecified() {
		if attrs.KeepWithNext {
			output.WriteString("<w:keepNext/>")
		} else {
			output.WriteString(`<w:keepNext w:val="0"/>`)
		}
	}
	if attrs.KeepTogetherSpecified() {
		if attrs.KeepTogether {
			output.WriteString("<w:keepLines/>")
		} else {
			output.WriteString(`<w:keepLines w:val="0"/>`)
		}
	}
	if attrs.PageBreakBeforeSpecified() {
		if attrs.PageBreakBefore {
			output.WriteString("<w:pageBreakBefore/>")
		} else {
			output.WriteString(`<w:pageBreakBefore w:val="0"/>`)
		}
	}
	if f := paragraph.Frame; f != nil {
		output.WriteString("<w:framePr")
		for _, a := range [][2]string{{"wrap", f.Wrap}, {"vAnchor", f.VAnchor}, {"hAnchor", f.HAnchor}, {"xAlign", f.XAlign}, {"y", f.Y}} {
			if a[1] != "" {
				output.WriteString(` w:` + a[0] + `="` + escape(a[1]) + `"`)
			}
		}
		output.WriteString("/>")
	}
	if attrs.WidowControl != nil {
		output.WriteString("<w:widowControl" + wordAttrs("val", drawingFlag(*attrs.WidowControl)) + "/>")
	}
	if paragraph.Numbering != nil && !paragraph.Numbering.Inherited {
		output.WriteString(`<w:numPr><w:ilvl w:val="` + strconv.Itoa(paragraph.Numbering.Level) + `"/><w:numId w:val="` + escape(paragraph.Numbering.ID) + `"/></w:numPr>`)
	}
	writeParagraphBorders(output, attrs.Borders)
	if attrs.Shading != (ir.Color{}) {
		output.WriteString(`<w:shd w:val="clear" w:fill="` + color(attrs.Shading) + `"/>`)
	}
	if len(attrs.TabStops) > 0 {
		output.WriteString("<w:tabs>")
		for _, tab := range attrs.TabStops {
			output.WriteString(`<w:tab w:val="` + tabAlignment(tab.Alignment) + `" w:pos="` + twips(tab.Position) + `" w:leader="` + tabLeader(tab.Leader) + `"/>`)
		}
		output.WriteString("</w:tabs>")
	}
	if attrs.BiDiSpecified() {
		if attrs.BiDi {
			output.WriteString("<w:bidi/>")
		} else {
			output.WriteString(`<w:bidi w:val="0"/>`)
		}
	}
	if attrs.SpacingSpecified() {
		sp := attrs.Spacing
		output.WriteString("<w:spacing" + optionalAttrs(sp.Omitted, "before", twips(sp.Before), "after", twips(sp.After), "line", twips(sp.Line), "lineRule", lineRule(sp.LineRule)) + "/>")
	}
	if attrs.IndentSpecified() {
		ind := attrs.Indent
		l, r := "left", "right"
		if ind.Logical {
			l, r = "start", "end"
		}
		output.WriteString("<w:ind" + optionalAttrs(ind.Omitted, l, twips(ind.Left), r, twips(ind.Right), "firstLine", twips(ind.FirstLine), "hanging", twips(ind.Hanging)) + wordAttrs("leftChars", ind.LeftChars) + "/>")
	}
	if attrs.AlignmentSpecified() {
		val := alignment(attrs.Align)
		if attrs.LogicalAlignment {
			if val == "left" {
				val = "start"
			} else if val == "right" {
				val = "end"
			}
		}
		output.WriteString(`<w:jc w:val="` + val + `"/>`)
	}
	if attrs.OutlineLevelSpecified() {
		output.WriteString(`<w:outlineLvl w:val="` + strconv.Itoa(attrs.OutlineLevel) + `"/>`)
	}
	if f := paragraph.Mark; f != nil {
		writeRunProperties(output, f.Attrs, f.Style)
	}
	output.WriteString("</w:pPr>")
}

func hasParagraphProperties(attrs ir.ParaAttrs) bool {
	return attrs.WidowControl != nil || attrs.AlignmentSpecified() || attrs.SpacingSpecified() || attrs.IndentSpecified() || len(attrs.TabStops) > 0 || attrs.KeepTogetherSpecified() || attrs.KeepWithNextSpecified() || attrs.PageBreakBeforeSpecified() || attrs.OutlineLevelSpecified() || attrs.Borders != (ir.ParaBorders{}) || attrs.Shading != (ir.Color{}) || attrs.BiDiSpecified()
}

func writeRun(output *strings.Builder, run ir.Run, state *packageState) {
	if f := run.Field; f != nil && f.Simple {
		if f.Type == "end" {
			output.WriteString("</w:fldSimple>")
			return
		}
		output.WriteString(`<w:fldSimple w:instr="` + escape(f.Instruction) + `"`)
		if f.Dirty {
			output.WriteString(` w:dirty="1"`)
		}
		if f.Locked {
			output.WriteString(` w:fldLock="1"`)
		}
		output.WriteString(">")
		return
	}
	if run.Control != nil {
		writeControl(output, run.Control)
		return
	}
	if run.ControlEnd {
		output.WriteString(controlEnd)
		return
	}
	if marker := run.Comment; marker != nil && (marker.Type == "commentRangeStart" || marker.Type == "commentRangeEnd") {
		output.WriteString("<w:" + marker.Type + ` w:id="` + escape(marker.ID) + `"/>`)
		return
	}
	if run.Change != nil && run.Change.Type != "format" {
		element := "ins"
		if run.Change.Type == "delete" {
			element = "del"
		}
		output.WriteString(`<w:` + element + ` w:id="` + strconv.Itoa(run.Change.ID) + `" w:author="` + escape(run.Change.Author) + `" w:date="` + escape(run.Change.Date) + `">`)
		defer output.WriteString(`</w:` + element + `>`)
	}

	if run.Hyperlink != nil {
		if run.Hyperlink.URL != "" && state != nil {
			if id := state.hyperlinkIDs[run.Hyperlink.URL]; id > 0 {
				output.WriteString(`<w:hyperlink r:id="rIdHyperlink` + strconv.Itoa(id) + `"` + linkAttributes(run.Hyperlink) + `>`)
				writeRunContent(output, run, state)
				output.WriteString(`</w:hyperlink>`)
				return
			}
		} else if run.Hyperlink.Bookmark != "" {
			output.WriteString(`<w:hyperlink w:anchor="` + escape(run.Hyperlink.Bookmark) + `"` + linkAttributes(run.Hyperlink) + `>`)
			writeRunContent(output, run, state)
			output.WriteString(`</w:hyperlink>`)
			return
		}
	}
	writeRunContent(output, run, state)
}

func writeRunContent(output *strings.Builder, run ir.Run, states ...*packageState) {
	var state *packageState
	if len(states) > 0 {
		state = states[0]
	}
	output.WriteString("<w:r>")
	if run.Change != nil && run.Change.Type == "format" && run.Change.Previous != nil {
		var current, previous strings.Builder
		writeRunProperties(&current, run.Attrs, run.Style)
		writeRunProperties(&previous, *run.Change.Previous, run.Change.PreviousStyle)
		output.WriteString(strings.TrimSuffix(current.String(), "</w:rPr>"))
		output.WriteString(`<w:rPrChange w:id="` + strconv.Itoa(run.Change.ID) + `" w:author="` + escape(run.Change.Author) + `" w:date="` + escape(run.Change.Date) + `">` + previous.String() + `</w:rPrChange></w:rPr>`)
	} else {
		writeRunProperties(output, run.Attrs, run.Style)
	}
	if marker := run.Comment; marker != nil {
		switch marker.Type {
		case "annotationRef":
			output.WriteString("<w:annotationRef/>")
		case "commentReference":
			output.WriteString(`<w:commentReference w:id="` + escape(marker.ID) + `"/>`)
		}
	}
	if slices.Contains([]string{"footnoteRef", "endnoteRef", "separator", "continuationSeparator"}, run.NoteMarker) {
		output.WriteString("<w:" + run.NoteMarker + "/>")
	}
	if run.Watermark != nil {
		writeWatermark(output, run.Watermark, state)
	}
	if run.Field != nil {
		if run.Field.Type == "instruction" {
			tag := "instrText"
			if run.Change != nil && run.Change.Type == "delete" {
				tag = "delInstrText"
			}
			output.WriteString("<w:" + tag + ` xml:space="preserve">` + escape(run.Field.Instruction) + "</w:" + tag + ">")
		} else {
			output.WriteString(`<w:fldChar w:fldCharType="` + escape(run.Field.Type) + `"`)
			if run.Field.Locked {
				output.WriteString(` w:fldLock="1"`)
			}
			if run.Field.Dirty {
				output.WriteString(` w:dirty="1"`)
			}
			output.WriteString(`/>`)
		}
	}
	if symbol := run.Symbol; symbol != nil {
		prefix, tag := "w", "sym"
		if symbol.Extended {
			prefix, tag = "w16se", "symEx"
		}
		if symbol.Alternate {
			output.WriteString(alternateStart + ` xmlns:w16se="http://schemas.microsoft.com/office/word/2015/wordml/symex"><mc:Choice Requires="` + prefix + `">`)
		}
		output.WriteString("<" + prefix + ":" + tag)
		if symbol.Extended && !symbol.Alternate {
			output.WriteString(` xmlns:w16se="http://schemas.microsoft.com/office/word/2015/wordml/symex"`)
		}
		output.WriteString(" " + prefix + `:font="` + escape(symbol.Font) + `" ` + prefix + `:char="` + escape(symbol.Char) + `"/>`)
		if symbol.Alternate {
			output.WriteString("</mc:Choice><mc:Fallback>")
		}
	}
	if run.Text != "" {
		for index, text := range strings.Split(run.Text, "\t") {
			if index > 0 {
				output.WriteString("<w:tab/>")
			}
			if text != "" {
				element := "t"
				if run.Change != nil && run.Change.Type == "delete" {
					element = "delText"
				}
				output.WriteString(`<w:` + element + ` xml:space="preserve">` + escape(text) + `</w:` + element + `>`)
			}
		}
	}
	if run.Symbol != nil && run.Symbol.Alternate {
		output.WriteString("</mc:Fallback></mc:AlternateContent>")
	}
	if run.Break != ir.BreakNone {
		output.WriteString(`<w:br w:type="` + breakType(run.Break) + `"/>`)
	}
	output.WriteString("</w:r>")
}

func writeRunProperties(output *strings.Builder, attrs ir.RunAttrs, styles ...string) {
	style := ""
	if len(styles) > 0 {
		style = styles[0]
	}
	if attrs == (ir.RunAttrs{}) && style == "" {
		return
	}
	output.WriteString("<w:rPr>")
	if style != "" {
		output.WriteString(`<w:rStyle w:val="` + escape(style) + `"/>`)
	}
	if f := attrs.Fonts; f != nil {
		output.WriteString("<w:rFonts" + wordAttrs("ascii", f.ASCII, "hAnsi", f.HAnsi, "hint", f.Hint, "cs", f.CS, "eastAsia", f.EastAsia, "asciiTheme", f.ASCIITheme, "hAnsiTheme", f.HAnsiTheme, "eastAsiaTheme", f.EastAsiaTheme, "cstheme", f.CSTheme) + "/>")
	} else if attrs.FontName != "" {
		output.WriteString(`<w:rFonts w:ascii="` + escape(attrs.FontName) + `" w:hAnsi="` + escape(attrs.FontName) + `"/>`)
	}
	if fonts := attrs.SymbolFonts; fonts != nil {
		output.WriteString(alternateStart + ` xmlns:w16se="http://schemas.microsoft.com/office/word/2015/wordml/symex"><mc:Choice Requires="w16se">`)
		if fonts.Hint != "" {
			output.WriteString(`<w:rFonts w:hint="` + escape(fonts.Hint) + `"/>`)
		}
		output.WriteString(`</mc:Choice><mc:Fallback><w:rFonts w:ascii="` + escape(fonts.ASCII) + `" w:eastAsia="` + escape(fonts.EastAsia) + `" w:hAnsi="` + escape(fonts.HAnsi) + `" w:cs="` + escape(fonts.CS) + `"/></mc:Fallback></mc:AlternateContent>`)
	}
	toggle := func(name string, value *bool) {
		if value != nil {
			output.WriteString("<w:" + name + ` w:val="` + drawingFlag(*value) + `"/>`)
		}
	}
	if attrs.BoldSpecified() {
		if attrs.Bold {
			output.WriteString("<w:b/>")
		} else {
			output.WriteString(`<w:b w:val="0"/>`)
		}
	}
	toggle("bCs", attrs.BoldCS)
	if attrs.ItalicSpecified() {
		if attrs.Italic {
			output.WriteString("<w:i/>")
		} else {
			output.WriteString(`<w:i w:val="0"/>`)
		}
	}
	toggle("iCs", attrs.ItalicCS)
	toggle("noProof", attrs.NoProof)
	toggle("vanish", attrs.Vanish)
	toggle("webHidden", attrs.WebHidden)
	if attrs.UnderlineSpecified() {
		output.WriteString(`<w:u w:val="` + underline(attrs.Underline) + `"/>`)
	}
	if attrs.StrikeSpecified() {
		if attrs.Strike {
			output.WriteString("<w:strike/>")
		} else {
			output.WriteString(`<w:strike w:val="0"/>`)
		}
	}
	if attrs.SmallCapsSpecified() {
		if attrs.SmallCaps {
			output.WriteString("<w:smallCaps/>")
		} else {
			output.WriteString(`<w:smallCaps w:val="0"/>`)
		}
	}
	if attrs.AllCapsSpecified() {
		if attrs.AllCaps {
			output.WriteString("<w:caps/>")
		} else {
			output.WriteString(`<w:caps w:val="0"/>`)
		}
	}
	if attrs.FontSize > 0 {
		output.WriteString(`<w:sz w:val="` + strconv.FormatFloat(attrs.FontSize*2, 'f', -1, 64) + `"/>`)
	}
	if attrs.SizeCS != "" {
		output.WriteString(`<w:szCs w:val="` + escape(attrs.SizeCS) + `"/>`)
	}
	if attrs.ColorSpecified() {
		output.WriteString(`<w:color w:val="` + color(attrs.Color) + `"/>`)
	}
	if attrs.BaselineSpecified() {
		output.WriteString(`<w:vertAlign w:val="` + baseline(attrs.Baseline) + `"/>`)
	}
	if attrs.Highlight != (ir.Color{}) {
		output.WriteString(`<w:highlight w:val="` + highlight(attrs.Highlight) + `"/>`)
	}
	if attrs.ShadingPattern != "" || attrs.Shading != (ir.Color{}) {
		pattern := attrs.ShadingPattern
		if pattern == "" {
			pattern = "clear"
		}
		fill := color(attrs.Shading)
		if attrs.Shading.None {
			fill = "auto"
		}
		foreground := color(attrs.ShadingForeground)
		if attrs.ShadingForeground.None {
			foreground = "auto"
		}
		output.WriteString(`<w:shd w:val="` + escape(pattern) + `" w:fill="` + fill + `" w:color="` + foreground + `"/>`)
	}
	if attrs.TrackingSpecified() {
		output.WriteString(`<w:spacing w:val="` + strconv.FormatInt(int64(attrs.Tracking*20), 10) + `"/>`)
	}
	if attrs.RTL != nil {
		output.WriteString(`<w:rtl w:val="` + drawingFlag(*attrs.RTL) + `"/>`)
	}
	if attrs.Language != "" {
		output.WriteString(`<w:lang w:val="` + escape(attrs.Language) + `"/>`)
	}
	output.WriteString("</w:rPr>")
}

func writeTable(output *strings.Builder, table *ir.Table, imageIndex *int, state *packageState) {
	output.WriteString("<w:tbl>")
	if table.ExplicitLeft || table.CellMargin != (ir.Padding{}) || table.PreferredWidth != nil || table.Indent != nil || table.Style != "" || table.Look != nil || table.Align != ir.AlignLeft || table.Borders != (ir.TableBorders{}) || table.Shading != (ir.Color{}) {
		output.WriteString("<w:tblPr>")
		if table.Style != "" {
			output.WriteString(`<w:tblStyle w:val="` + escape(table.Style) + `"/>`)
		}
		if m := table.PreferredWidth; m != nil {
			output.WriteString("<w:tblW" + wordAttrs("w", m.W, "type", m.Type) + "/>")
		}
		if table.ExplicitLeft || table.Align != ir.AlignLeft {
			output.WriteString(`<w:jc w:val="` + alignment(table.Align) + `"/>`)
		}
		if m := table.Indent; m != nil {
			output.WriteString("<w:tblInd" + wordAttrs("w", m.W, "type", m.Type) + "/>")
		}
		writeTableBorders(output, table.Borders)
		if table.Shading != (ir.Color{}) {
			output.WriteString(`<w:shd w:val="clear" w:fill="` + color(table.Shading) + `"/>`)
		}
		writePadding(output, "tblCellMar", table.CellMargin)
		if table.Look != nil {
			output.WriteString(fmt.Sprintf(`<w:tblLook w:val="%04X"`, *table.Look))
			if table.ExplicitLook {
				for i, k := range []string{"firstRow", "lastRow", "firstColumn", "lastColumn", "noHBand", "noVBand"} {
					output.WriteString(wordAttrs(k, drawingFlag(*table.Look&(0x20<<i) != 0)))
				}
			}
			output.WriteString("/>")
		}
		output.WriteString("</w:tblPr>")
	}
	if len(table.ColumnWidths) > 0 {
		output.WriteString("<w:tblGrid>")
		for _, width := range table.ColumnWidths {
			output.WriteString(`<w:gridCol w:w="` + twips(width) + `"/>`)
		}
		output.WriteString("</w:tblGrid>")
	}
	activeMerges := map[int]int{}
	for rowIndex, row := range table.Rows {
		if row.ParaID != "" {
			output.WriteString(`<w:tr xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="` + escape(row.ParaID) + `">`)
		} else {
			output.WriteString("<w:tr>")
		}
		if row.CantSplit != nil || row.IsHeader || row.Height != nil || row.Change != nil {
			output.WriteString("<w:trPr>")
			if change := row.Change; change != nil {
				element := "ins"
				if change.Type == "delete" {
					element = "del"
				}
				output.WriteString(`<w:` + element + ` w:id="` + strconv.Itoa(change.ID) + `" w:author="` + escape(change.Author) + `" w:date="` + escape(change.Date) + `"/>`)
			}
			if row.CantSplit != nil {
				output.WriteString("<w:cantSplit" + wordAttrs("val", drawingFlag(*row.CantSplit)) + "/>")
			}
			if row.IsHeader {
				output.WriteString("<w:tblHeader/>")
			}
			if row.Height != nil {
				output.WriteString(`<w:trHeight w:val="` + twips(*row.Height) + `"/>`)
			}
			output.WriteString("</w:trPr>")
		}
		gridColumn := 0
		for _, cell := range row.Cells {
			continuation := activeMerges[gridColumn] > rowIndex
			if cell.RowSpan > 1 {
				activeMerges[gridColumn] = rowIndex + cell.RowSpan
			}
			gridColumn += max(1, cell.ColSpan)
			output.WriteString("<w:tc>")
			if continuation || cell.RowSpan > 1 || cell.ColSpan > 1 || cell.Width > 0 || cell.VAlign != ir.VAlignTop || cell.Borders != (ir.CellBorders{}) || cell.Shading != (ir.Color{}) || cell.Padding != (ir.Padding{}) {
				output.WriteString("<w:tcPr>")
				if cell.Width > 0 {
					output.WriteString(`<w:tcW w:w="` + twips(cell.Width) + `" w:type="dxa"/>`)
				}
				if cell.ColSpan > 1 {
					output.WriteString(`<w:gridSpan w:val="` + strconv.Itoa(cell.ColSpan) + `"/>`)
				}
				if continuation {
					output.WriteString(`<w:vMerge/>`)
				} else if cell.RowSpan > 1 {
					output.WriteString(`<w:vMerge w:val="restart"/>`)
				}
				writeCellBorders(output, cell.Borders)
				if cell.Shading != (ir.Color{}) {
					fill := color(cell.Shading)
					if cell.Shading.None {
						fill = "auto"
					}
					output.WriteString(`<w:shd w:val="clear" w:fill="` + fill + `"/>`)
				}
				writeCellPadding(output, cell.Padding)
				if cell.VAlign != ir.VAlignTop {
					output.WriteString(`<w:vAlign w:val="` + verticalAlignment(cell.VAlign) + `"/>`)
				}
				output.WriteString("</w:tcPr>")
			}
			for _, block := range cell.Blocks {
				writeBlock(output, block, imageIndex, state)
			}
			if len(cell.Blocks) == 0 {
				output.WriteString("<w:p/>")
			}
			output.WriteString("</w:tc>")
		}
		output.WriteString("</w:tr>")
		for _, cell := range row.Cells {
			for _, block := range cell.Blocks {
				if paragraph, ok := block.(*ir.Paragraph); ok {
					state.writeEnds(output, paragraph, "row")
				}
			}
		}
	}
	output.WriteString("</w:tbl>")
}

func writeImage(output *strings.Builder, image *ir.Image, index int, state *packageState) {
	drawingParagraph(output, image.Drawing)
	writeDrawingRun(output, image, index, state)
	output.WriteString("</w:p>")
}

func writeSectionProperties(output *strings.Builder, section ir.Section, references string) {
	output.WriteString("<w:sectPr>" + references)
	if format := section.Properties.EndnoteFormat; format != "" {
		output.WriteString(`<w:endnotePr><w:numFmt w:val="` + escape(format) + `"/></w:endnotePr>`)
	}
	if section.Break != "" {
		output.WriteString(`<w:type w:val="` + escape(section.Break) + `"/>`)
	}
	properties := section.Properties
	defaults := ir.NewDocument().Sections[0].Properties
	if properties.Width == 0 && properties.Height == 0 {
		properties.Width, properties.Height = defaults.Width, defaults.Height
	}
	implicit := properties.ImplicitSize && properties.Width == defaults.Width && properties.Height == defaults.Height && properties.PaperCode == "" && properties.Orientation != ir.Landscape
	if !implicit {
		orientation := wordAttrs("code", properties.PaperCode)
		if properties.Orientation == ir.Landscape {
			orientation += ` w:orient="landscape"`
		}
		output.WriteString(`<w:pgSz w:w="` + twips(properties.Width) + `" w:h="` + twips(properties.Height) + `"` + orientation + `/>`)
	}
	distances := ` w:gutter="` + twips(properties.Gutter) + `"`
	if properties.HeaderDistance != nil {
		distances += ` w:header="` + twips(*properties.HeaderDistance) + `"`
	}
	if properties.FooterDistance != nil {
		distances += ` w:footer="` + twips(*properties.FooterDistance) + `"`
	}
	output.WriteString(`<w:pgMar w:top="` + twips(properties.MarginTop) + `" w:right="` + twips(properties.MarginRight) + `" w:bottom="` + twips(properties.MarginBottom) + `" w:left="` + twips(properties.MarginLeft) + `"` + distances + `/>`)
	if n := properties.PageNumber; n != nil {
		output.WriteString("<w:pgNumType" + wordAttrs("start", n.Start, "fmt", n.Format, "chapStyle", n.ChapterStyle, "chapSep", n.ChapterSeparator) + "/>")
	}
	if c := properties.EqualColumns; c != nil && equalColumns(c, section.Columns) {
		count := ""
		if c.Count > 0 {
			count = strconv.Itoa(c.Count)
		}
		output.WriteString("<w:cols" + wordAttrs("num", count, "space", c.Space) + "/>")
	} else if len(section.Columns) > 0 {
		output.WriteString(`<w:cols w:num="` + strconv.Itoa(len(section.Columns)) + `" w:equalWidth="0">`)
		for _, column := range section.Columns {
			output.WriteString(`<w:col w:w="` + twips(column.Width) + `" w:space="` + twips(column.Spacing) + `"/>`)
		}
		output.WriteString(`</w:cols>`)
	}
	if properties.FormProtection != "" {
		output.WriteString("<w:formProt" + wordAttrs("val", properties.FormProtection) + "/>")
	}
	differentFirst := false
	if properties.DifferentFirstPage != nil {
		differentFirst = *properties.DifferentFirstPage
	} else {
		for _, value := range append(append([]*ir.HeaderFooter{section.Header, section.Footer}, section.Headers...), section.Footers...) {
			if value != nil && value.Type == ir.HeaderFooterFirst {
				differentFirst = true
				break
			}
		}
	}
	if differentFirst {
		output.WriteString("<w:titlePg/>")
	}

	if properties.TextDirection != "" {
		output.WriteString("<w:textDirection" + wordAttrs("val", properties.TextDirection) + "/>")
	}
	if bidi := section.Properties.BiDi; bidi != nil {
		output.WriteString(`<w:bidi w:val="` + drawingFlag(*bidi) + `"/>`)
	}
	if g := properties.Grid; g != nil {
		output.WriteString("<w:docGrid" + wordAttrs("type", g.Type, "linePitch", g.LinePitch, "charSpace", g.CharSpace) + "/>")
	}
	if name := properties.Printer; name != "" {
		output.WriteString(`<w:printerSettings r:id="` + escape(strings.TrimPrefix(name, "printerSettings/")) + `"/>`)
	}
	output.WriteString("</w:sectPr>")
}

func (state *packageState) contentTypes() string {
	var content strings.Builder
	content.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>`)
	if state.doc.DOCXDefinitions["word/numbering.xml"].Source != nil || len(state.numbering) > 0 || len(state.doc.Styles.AbstractNumbering) > 0 {
		content.WriteString(`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/styles.xml"].Source != nil || len(state.doc.Styles.Named) > 0 || state.doc.Styles.Defaults != (ir.RunAttrs{}) {
		content.WriteString(`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>`)
	}
	for _, part := range state.auxiliary {
		content.WriteString(`<Override PartName="/word/` + part.filename + `" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.` + part.partType + `+xml"/>`)
	}
	if state.hasEvenVariant() || state.doc.DOCXDefinitions["word/settings.xml"].Source != nil {
		content.WriteString(`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/>`)
	}
	if state.hasFootnotes {
		content.WriteString(`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/>`)
	}
	if len(state.doc.Comments) > 0 {
		for _, part := range state.threads {
			content.WriteString(`<Override PartName="/word/` + part.name + `.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.` + part.name + `+xml"/>`)
		}
		content.WriteString(`<Override PartName="/word/comments.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.comments+xml"/>`)
	}
	if state.hasEndnotes {
		content.WriteString(`<Override PartName="/word/endnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.endnotes+xml"/>`)
	}
	for _, image := range state.images {
		extension := imageExtension(image.Format)
		content.WriteString(`<Default Extension="` + extension + `" ContentType="` + imageContentType(extension) + `"/>`)
	}
	for name := range state.doc.CustomXML {
		if strings.HasPrefix(name, "customXml/itemProps") {
			content.WriteString(`<Override PartName="/` + escape(name) + `" ContentType="application/vnd.openxmlformats-officedocument.customXmlProperties+xml"/>`)
		}
	}
	if len(state.doc.PrinterSettings) > 0 {
		content.WriteString(`<Default Extension="bin" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.printerSettings"/>`)
	}
	if state.doc.DOCXDefinitions["word/theme/theme1.xml"].Source != nil {
		content.WriteString(`<Override PartName="/word/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/fontTable.xml"].Source != nil {
		content.WriteString(`<Override PartName="/word/fontTable.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/stylesWithEffects.xml"].Source != nil {
		content.WriteString(`<Override PartName="/word/stylesWithEffects.xml" ContentType="application/vnd.ms-word.stylesWithEffects+xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/webSettings.xml"].Source != nil {
		content.WriteString(`<Override PartName="/word/webSettings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.webSettings+xml"/>`)
	}
	return xmlDeclaration + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` + content.String() + `</Types>`
}

func (state *packageState) documentRelationships() string {
	var content strings.Builder
	if state.doc.DOCXDefinitions["word/numbering.xml"].Source != nil || len(state.numbering) > 0 || len(state.doc.Styles.AbstractNumbering) > 0 {
		content.WriteString(`<Relationship Id="rIdNumbering" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/styles.xml"].Source != nil || len(state.doc.Styles.Named) > 0 || state.doc.Styles.Defaults != (ir.RunAttrs{}) {
		content.WriteString(`<Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`)
	}
	for _, part := range state.auxiliary {
		content.WriteString(`<Relationship Id="` + part.relationship + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/` + part.partType + `" Target="` + part.filename + `"/>`)
	}
	if state.hasEvenVariant() || state.doc.DOCXDefinitions["word/settings.xml"].Source != nil {
		content.WriteString(`<Relationship Id="rIdSettings" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/>`)
	}
	if state.hasFootnotes {
		content.WriteString(`<Relationship Id="rIdFootnotes" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes" Target="footnotes.xml"/>`)
	}
	if len(state.doc.Comments) > 0 {
		for _, part := range state.threads {
			content.WriteString(`<Relationship Id="rId` + part.name + `" Type="http://schemas.microsoft.com/office/` + part.year + `/relationships/` + part.name + `" Target="` + part.name + `.xml"/>`)
		}
		content.WriteString(`<Relationship Id="rIdComments" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/comments" Target="comments.xml"/>`)
	}
	if state.hasEndnotes {
		content.WriteString(`<Relationship Id="rIdEndnotes" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/endnotes" Target="endnotes.xml"/>`)
	}
	for name := range state.doc.CustomXML {
		if strings.HasPrefix(name, "customXml/item") && !strings.HasPrefix(name, "customXml/itemProps") {
			content.WriteString(`<Relationship Id="rId` + escape(strings.TrimPrefix(name, "customXml/")) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/customXml" Target="../` + escape(name) + `"/>`)
		}
	}
	for name := range state.doc.PrinterSettings {
		content.WriteString(`<Relationship Id="` + escape(strings.TrimPrefix(name, "printerSettings/")) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/printerSettings" Target="` + escape(name) + `"/>`)
	}
	if state.doc.DOCXDefinitions["word/theme/theme1.xml"].Source != nil {
		content.WriteString(`<Relationship Id="rIdTheme" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="theme/theme1.xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/fontTable.xml"].Source != nil {
		content.WriteString(`<Relationship Id="rIdFonts" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/fontTable" Target="fontTable.xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/stylesWithEffects.xml"].Source != nil {
		content.WriteString(`<Relationship Id="rIdStyleEffects" Type="http://schemas.microsoft.com/office/2007/relationships/stylesWithEffects" Target="stylesWithEffects.xml"/>`)
	}
	if state.doc.DOCXDefinitions["word/webSettings.xml"].Source != nil {
		content.WriteString(`<Relationship Id="rIdWebSettings" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/webSettings" Target="webSettings.xml"/>`)
	}
	content.WriteString(state.contentRelationshipEntries())
	return relationshipXML(content.String())
}
func (state *packageState) contentRelationshipEntries() string {
	var content strings.Builder
	for index := range state.images {
		content.WriteString(`<Relationship Id="rIdImage` + strconv.Itoa(index+1) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image` + strconv.Itoa(index+1) + `.` + imageExtension(state.images[index].Format) + `"/>`)
	}
	for index, target := range state.hyperlinks {
		content.WriteString(`<Relationship Id="rIdHyperlink` + strconv.Itoa(index+1) + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="` + escape(target) + `" TargetMode="External"/>`)
	}
	return content.String()
}
func relationshipXML(content string) string {
	return xmlDeclaration + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + content + `</Relationships>`
}
func (state *packageState) contentRelationships() string {
	return relationshipXML(state.contentRelationshipEntries())
}

func stylesXML(sheet ir.StyleSheet) string {
	var content strings.Builder
	if sheet.Defaults != (ir.RunAttrs{}) {
		content.WriteString("<w:docDefaults><w:rPrDefault>")
		writeRunProperties(&content, sheet.Defaults)
		content.WriteString("</w:rPrDefault></w:docDefaults>")
	}
	ids := make([]string, 0, len(sheet.Named))
	for id := range sheet.Named {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		style := sheet.Named[id]
		styleType := "paragraph"
		if style.IsChar {
			styleType = "character"
		}
		if style.Table != nil {
			styleType = "table"
		}
		content.WriteString(`<w:style w:type="` + styleType + `" w:styleId="` + escape(style.ID) + `">`)
		if style.Name != "" {
			content.WriteString(`<w:name w:val="` + escape(style.Name) + `"/>`)
		}
		if style.BasedOn != "" {
			content.WriteString(`<w:basedOn w:val="` + escape(style.BasedOn) + `"/>`)
		}
		properties := style.ParaAttrs
		if !style.IsChar && strings.EqualFold(style.ID, "Heading1") && !properties.OutlineLevelSpecified() {
			properties.SetOutlineLevel(0)
		}
		writeParagraphProperties(&content, &ir.Paragraph{Para: properties})
		writeRunProperties(&content, style.RunAttrs)
		if style.Table != nil {
			writeTableStyle(&content, style.Table)
		}
		content.WriteString("</w:style>")
	}
	return xmlDeclaration + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` + content.String() + `</w:styles>`
}

func headerFooterXML(element string, value *ir.HeaderFooter, state *packageState) string {
	var content strings.Builder
	if value != nil {
		index := 0
		for _, block := range value.Blocks {
			writeBlock(&content, block, &index, state)
		}
	}
	return xmlDeclaration + `<w:` + element + ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape">` + content.String() + `</w:` + element + `>`
}

func commentsXML(comments []ir.Comment) string {
	var out strings.Builder
	out.WriteString(xmlDeclaration + `<w:comments xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	for _, comment := range comments {
		out.WriteString(`<w:comment w:id="` + escape(comment.ID) + `" w:author="` + escape(comment.Author) + `"`)
		if comment.Date != "" {
			out.WriteString(` w:date="` + escape(comment.Date) + `"`)
		}
		if comment.Initials != "" {
			out.WriteString(` w:initials="` + escape(comment.Initials) + `"`)
		}
		out.WriteString(">")
		for _, paragraph := range comment.Paragraphs {
			writeParagraph(&out, paragraph, nil)
		}
		out.WriteString("</w:comment>")
	}
	out.WriteString("</w:comments>")
	return out.String()
}
func (state *packageState) notesXML(element string) string {
	var content strings.Builder
	for _, note := range state.notes {
		if note.element != element {
			continue
		}
		content.WriteString(`<w:` + element + ` w:id="` + strconv.Itoa(note.id) + `"`)
		if note.separator != "" {
			content.WriteString(` w:type="` + escape(note.separator) + `"`)
		}
		content.WriteString(">")
		image := 0
		for _, block := range note.Blocks {
			writeBlock(&content, block, &image, state)
		}
		content.WriteString("</w:" + element + ">")
	}
	return xmlDeclaration + `<w:` + element + `s xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape">` + content.String() + "</w:" + element + "s>"
}

func writePart(writer *zip.Writer, name string, data []byte) error {
	part, err := writer.Create(name)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}
func escape(value string) string {
	var output bytes.Buffer
	_ = xml.EscapeText(&output, []byte(value))
	return output.String()
}
func twips(points float64) string { return strconv.FormatInt(int64(points*20), 10) }
func imageExtension(value ir.ImageFormat) string {
	if value == ir.ImageJPEG {
		return "jpg"
	}
	if value == ir.ImageGIF {
		return "gif"
	}
	if value == ir.ImageSVG {
		return "svg"
	}
	return "png"
}
func imageContentType(extension string) string {
	if extension == "jpg" {
		return "image/jpeg"
	}
	if extension == "gif" {
		return "image/gif"
	}
	if extension == "svg" {
		return "image/svg+xml"
	}
	return "image/png"
}
func alignment(value ir.Alignment) string {
	if value == ir.AlignCenter {
		return "center"
	}
	if value == ir.AlignRight {
		return "right"
	}
	if value == ir.AlignJustify {
		return "both"
	}
	return "left"
}
func tabAlignment(value ir.TabAlignment) string {
	if value == ir.TabAlignRight {
		return "right"
	}
	if value == ir.TabAlignCenter {
		return "center"
	}
	if value == ir.TabAlignDecimal {
		return "decimal"
	}
	return "left"
}
func tabLeader(value ir.TabLeader) string {
	if value == ir.TabLeaderDot {
		return "dot"
	}
	if value == ir.TabLeaderDash {
		return "hyphen"
	}
	if value == ir.TabLeaderUnderscore {
		return "underscore"
	}
	return "none"
}
func underline(value ir.UnderlineStyle) string {
	switch value {
	case ir.UnderlineNone:
		return "none"
	case ir.UnderlineSingle:
		return "single"
	case ir.UnderlineDouble:
		return "double"
	case ir.UnderlineWavy:
		return "wave"
	case ir.UnderlineDash:
		return "dash"
	case ir.UnderlineWords:
		return "words"
	case ir.UnderlineThick:
		return "thick"
	case ir.UnderlineDotted:
		return "dotted"
	case ir.UnderlineDottedHeavy:
		return "dottedHeavy"
	case ir.UnderlineDashedHeavy:
		return "dashedHeavy"
	case ir.UnderlineDashLong:
		return "dashLong"
	case ir.UnderlineDashLongHeavy:
		return "dashLongHeavy"
	case ir.UnderlineDotDash:
		return "dotDash"
	case ir.UnderlineDashDotHeavy:
		return "dashDotHeavy"
	case ir.UnderlineDotDotDash:
		return "dotDotDash"
	case ir.UnderlineDashDotDotHeavy:
		return "dashDotDotHeavy"
	case ir.UnderlineWavyHeavy:
		return "wavyHeavy"
	case ir.UnderlineWavyDouble:
		return "wavyDouble"
	}
	return "single"
}

func baseline(value ir.BaselineShift) string {
	if value == ir.BaselineNone {
		return "baseline"
	}
	if value == ir.BaselineSubscript {
		return "subscript"
	}
	return "superscript"
}
func lineRule(value ir.LineRule) string {
	if value == ir.LineRuleExact {
		return "exact"
	}
	if value == ir.LineRuleAtLeast {
		return "atLeast"
	}
	return "auto"
}
func verticalAlignment(value ir.VAlignment) string {
	if value == ir.VAlignCenter {
		return "center"
	}
	if value == ir.VAlignBottom {
		return "bottom"
	}
	return "top"
}
func highlight(value ir.Color) string {
	if value.None {
		return "none"
	}
	colors := map[ir.Color]string{
		{R: 255, G: 255, B: 0}:   "yellow",
		{R: 0, G: 255, B: 0}:     "green",
		{R: 0, G: 255, B: 255}:   "cyan",
		{R: 255, G: 0, B: 255}:   "magenta",
		{R: 0, G: 0, B: 255}:     "blue",
		{R: 255, G: 0, B: 0}:     "red",
		{R: 0, G: 0, B: 0}:       "black",
		{R: 255, G: 255, B: 255}: "white",
		{R: 0, G: 0, B: 139}:     "darkBlue",
		{R: 0, G: 139, B: 139}:   "darkCyan",
		{R: 0, G: 100, B: 0}:     "darkGreen",
		{R: 139, G: 0, B: 139}:   "darkMagenta",
		{R: 139, G: 0, B: 0}:     "darkRed",
		{R: 128, G: 128, B: 0}:   "darkYellow",
		{R: 169, G: 169, B: 169}: "darkGray",
		{R: 211, G: 211, B: 211}: "lightGray",
	}
	if name, ok := colors[value]; ok {
		return name
	}
	return "yellow"
}
func writeParagraphBorders(output *strings.Builder, borders ir.ParaBorders) {
	if borders == (ir.ParaBorders{}) {
		return
	}
	output.WriteString("<w:pBdr>")
	writeBorder(output, "top", borders.Top)
	writeBorder(output, "left", borders.Left)
	writeBorder(output, "bottom", borders.Bottom)
	writeBorder(output, "right", borders.Right)
	output.WriteString("</w:pBdr>")
}
func writeTableBorders(output *strings.Builder, borders ir.TableBorders) {
	if borders == (ir.TableBorders{}) {
		return
	}
	output.WriteString("<w:tblBorders>")
	writeBorder(output, "top", borders.Top)
	writeBorder(output, "left", borders.Left)
	writeBorder(output, "bottom", borders.Bottom)
	writeBorder(output, "right", borders.Right)
	writeBorder(output, "insideH", borders.InsideH)
	writeBorder(output, "insideV", borders.InsideV)
	output.WriteString("</w:tblBorders>")
}
func writeCellBorders(output *strings.Builder, borders ir.CellBorders) {
	if borders == (ir.CellBorders{}) {
		return
	}
	output.WriteString("<w:tcBorders>")
	writeBorder(output, "top", borders.Top)
	writeBorder(output, "left", borders.Left)
	writeBorder(output, "bottom", borders.Bottom)
	writeBorder(output, "right", borders.Right)
	writeBorder(output, "insideH", borders.InsideH)
	writeBorder(output, "insideV", borders.InsideV)
	output.WriteString("</w:tcBorders>")
}
func writeBorder(output *strings.Builder, edge string, border ir.Border) {
	if border == (ir.Border{}) {
		return
	}
	style := border.Style
	if style == "" {
		style = "single"
	}
	width := border.Width * 8
	if width == 0 {
		width = 4
	}
	output.WriteString(`<w:` + edge + ` w:val="` + escape(style) + `" w:sz="` + strconv.FormatFloat(width, 'f', -1, 64) + `" w:space="` + strconv.FormatFloat(border.Space, 'f', -1, 64) + `" w:color="` + color(border.Color) + `"/>`)
}
func writeCellPadding(output *strings.Builder, padding ir.Padding) {
	writePadding(output, "tcMar", padding)
}
func writePadding(output *strings.Builder, tag string, padding ir.Padding) {
	if padding == (ir.Padding{}) {
		return
	}
	output.WriteString("<w:" + tag + ">")
	for _, edge := range []struct {
		name  string
		value float64
	}{{"top", padding.Top}, {"left", padding.Left}, {"bottom", padding.Bottom}, {"right", padding.Right}} {
		if edge.value > 0 {
			output.WriteString(`<w:` + edge.name + ` w:w="` + twips(edge.value) + `" w:type="dxa"/>`)
		}
	}
	output.WriteString("</w:" + tag + ">")
}
func breakType(value ir.BreakType) string {
	if value == ir.BreakPage {
		return "page"
	}
	if value == ir.BreakColumn {
		return "column"
	}
	return "textWrapping"
}
func color(value ir.Color) string { return fmt.Sprintf("%02X%02X%02X", value.R, value.G, value.B) }
func numberFormat(value ir.NumberFormat) string {
	switch value {
	case ir.NumFormatAiueoFullWidth:
		return "aiueoFullWidth"
	case ir.NumFormatDecimalEnclosedCircle:
		return "decimalEnclosedCircle"
	case ir.NumFormatDecimalFullWidth:
		return "decimalFullWidth"
	case ir.NumFormatNone:
		return "none"
	case ir.NumFormatDecimal:
		return "decimal"
	case ir.NumFormatLowerAlpha:
		return "lowerLetter"
	case ir.NumFormatUpperAlpha:
		return "upperLetter"
	case ir.NumFormatLowerRoman:
		return "lowerRoman"
	case ir.NumFormatUpperRoman:
		return "upperRoman"
	default:
		return "bullet"
	}
}

const xmlDeclaration = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
const rootRelationships = xmlDeclaration + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`

func equalColumns(c *ir.EqualColumns, cols []ir.Column) bool {
	if c.Count < 2 {
		return len(cols) == 0
	}
	return len(cols) == c.Count && !slices.ContainsFunc(cols, func(col ir.Column) bool { return col.Width != c.Width || col.Spacing != c.Spacing })
}
func wordAttrs(attrs ...string) string { return optionalAttrs(0, attrs...) }
func optionalAttrs(omit uint8, attrs ...string) string {
	var b strings.Builder
	for i := 0; i < len(attrs); i += 2 {
		if attrs[i+1] != "" && omit&(1<<(i/2)) == 0 {
			b.WriteString(" w:" + attrs[i] + `="` + escape(attrs[i+1]) + `"`)
		}
	}
	return b.String()
}
