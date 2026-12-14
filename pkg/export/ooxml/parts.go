package ooxml

import (
	"slices"
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

type auxiliaryPart struct {
	section                                   int
	partType, element, filename, relationship string
	value                                     *ir.HeaderFooter
}

func (state *packageState) collectDrawing(block ir.Block, props *ir.DrawingProperties) {
	if _, seen := state.drawingIDs[block]; seen {
		return
	}
	if props != nil && (props.ID > 0 || props.ExplicitZeroID) && !state.usedDrawingIDs[props.ID] {
		state.drawingIDs[block] = props.ID
		state.usedDrawingIDs[props.ID] = true
		return
	}
	state.drawingIDs[block] = 0
	state.newDrawings = append(state.newDrawings, block)
}

func (state *packageState) collectBlocks(blocks []ir.Block) {
	walkBlocks(blocks, func(block ir.Block) {
		switch value := block.(type) {
		case *ir.Bookmark:
			for _, pos := range []*ir.BookmarkPosition{value.Start, value.End} {
				if pos != nil {
					state.addHyperlink(pos.Hyperlink)
				}
			}
		case *ir.Shape:
			state.collectDrawing(value, value.Drawing)
		case *ir.Image:
			state.collectDrawing(value, value.Drawing)
			if state.imageIDs[value] == 0 {
				state.images = append(state.images, value)
				state.imageIDs[value] = len(state.images)
			}
		case *ir.Paragraph:
			for _, note := range value.Footnotes {
				state.addNote(value, note, "footnote")
			}
			for _, note := range value.Endnotes {
				state.addNote(value, note, "endnote")
			}
			for _, run := range value.Runs {
				if run.Watermark != nil && run.Watermark.Image != nil && state.imageIDs[run.Watermark.Image] == 0 {
					state.images = append(state.images, run.Watermark.Image)
					state.imageIDs[run.Watermark.Image] = len(state.images)
				}
				state.addHyperlink(run.Hyperlink)
			}
		}
	})
}

func (state *packageState) addAuxiliary(section int, element string, primary *ir.HeaderFooter, others []*ir.HeaderFooter) {
	values := append([]*ir.HeaderFooter{primary}, others...)
	for _, value := range values {
		if value == nil {
			continue
		}
		partType := "header"
		if element == "ftr" {
			partType = "footer"
		}
		index := 0
		for _, part := range state.auxiliary {
			if part.partType == partType {
				index++
			}
		}
		id := strconv.Itoa(index + 1)
		state.auxiliary = append(state.auxiliary, auxiliaryPart{section: section, partType: partType, element: element, filename: partType + id + ".xml", relationship: "rId" + map[string]string{"header": "Header", "footer": "Footer"}[partType] + id, value: value})
		state.collectBlocks(value.Blocks)
	}
}
func (state *packageState) auxiliaryReferences(section int) string {
	var content strings.Builder
	for _, part := range state.auxiliary {
		if part.section != section {
			continue
		}
		partType := []string{"default", "first", "even"}[part.value.Type]
		content.WriteString(`<w:` + part.partType + `Reference w:type="` + partType + `" r:id="` + part.relationship + `"/>`)
	}
	return content.String()
}
func (state *packageState) hasEvenVariant() bool {
	if state.doc.EvenAndOddHeaders != nil {
		return *state.doc.EvenAndOddHeaders
	}
	for _, part := range state.auxiliary {
		if part.value.Type == ir.HeaderFooterEven {
			return true
		}
	}
	return false
}

func (state *packageState) addNote(p *ir.Paragraph, note ir.Footnote, element string) {
	if element == "endnote" {
		state.hasEndnotes = true
	} else {
		state.hasFootnotes = true
	}
	if note.Reference != nil {
		state.addHyperlink(note.Reference.Hyperlink)
	}
	id, err := strconv.Atoi(note.ID)
	if err != nil || id < 0 {
		id = 1
	}
	for slices.ContainsFunc(state.notes, func(other packageNote) bool { return other.element == element && other.id == id }) {
		id++
	}
	state.noteIDs[p] = append(state.noteIDs[p], len(state.notes)+1)
	state.notes = append(state.notes, packageNote{Footnote: note, element: element, id: id})
}

func (state *packageState) addHyperlink(link *ir.Hyperlink) {
	if link == nil || link.URL == "" || state.hyperlinkIDs[link.URL] != 0 {
		return
	}
	state.hyperlinks = append(state.hyperlinks, link.URL)
	state.hyperlinkIDs[link.URL] = len(state.hyperlinks)
}
