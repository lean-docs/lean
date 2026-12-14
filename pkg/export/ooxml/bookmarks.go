package ooxml

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/lean-docs/lean/pkg/ir"
)

type bookmarkEvent struct {
	markers  int
	order    int
	link     *ir.Hyperlink
	after    string
	image    *ir.Image
	shape    *ir.Shape
	noteID   int
	offset   int
	id, name string
	end      bool
}

func paragraphTextLength(paragraph *ir.Paragraph) int {
	size := 0
	for _, run := range paragraph.Runs {
		size += len(utf16.Encode([]rune(run.Text)))
		if run.Break != ir.BreakNone {
			size++
		}
	}
	return size
}
func (state *packageState) prepareBookmarks() {
	state.bookmarkEvents = make(map[*ir.Paragraph][]bookmarkEvent)
	state.anchoredBookmarks = make(map[*ir.Bookmark]bool)
	state.anchoredImages = make(map[*ir.Image]bool)
	state.anchoredShapes = make(map[*ir.Shape]bool)
	collect := func(blocks []ir.Block) {
		used := map[string]bool{}
		next := 0
		paragraphs := map[string]*ir.Paragraph{}
		var first, previous *ir.Paragraph
		walkBlocks(blocks, func(block ir.Block) {
			if p, ok := block.(*ir.Paragraph); ok {
				paragraphs[p.ID] = p
				if first == nil {
					first = p
				}
			}
		})
		walkBlocks(blocks, func(block ir.Block) {
			if shape, ok := block.(*ir.Shape); ok && shape.Anchor != nil && shape.Anchor.ParagraphID != "" {
				if paragraph := paragraphs[shape.Anchor.ParagraphID]; paragraph != nil {
					state.anchoredShapes[shape] = true
					state.bookmarkEvents[paragraph] = append(state.bookmarkEvents[paragraph], bookmarkEvent{offset: shape.Anchor.Offset, shape: shape})
				}
			}
			if image, ok := block.(*ir.Image); ok && image.Anchor != nil && image.Anchor.ParagraphID != "" {
				if paragraph := paragraphs[image.Anchor.ParagraphID]; paragraph != nil {
					state.anchoredImages[image] = true
					state.bookmarkEvents[paragraph] = append(state.bookmarkEvents[paragraph], bookmarkEvent{offset: image.Anchor.Offset, image: image})
				}
			}
		})
		walkBlocks(blocks, func(block ir.Block) {
			if p, ok := block.(*ir.Paragraph); ok {
				previous = p
				return
			}
			bookmark, ok := block.(*ir.Bookmark)
			if !ok {
				return
			}
			start, end := bookmark.Start, bookmark.End
			if start == nil {
				target := previous
				offset := 0
				if target == nil {
					target = first
				} else {
					offset = paragraphTextLength(target)
				}
				if target == nil {
					return
				}
				start = &ir.BookmarkPosition{ParagraphID: target.ID, Offset: offset}
				end = start
			}
			if end == nil {
				return
			}
			a, b := paragraphs[start.ParagraphID], paragraphs[end.ParagraphID]
			if a == nil || b == nil {
				return
			}
			id := bookmark.ID
			if _, err := strconv.Atoi(id); err != nil || used[id] {
				for {
					next++
					id = strconv.Itoa(next)
					if !used[id] {
						break
					}
				}
			}
			used[id] = true
			state.bookmarkEvents[a] = append(state.bookmarkEvents[a], bookmarkEvent{markers: start.MarkersBefore, order: 2 * start.NotesBefore, link: start.Hyperlink, offset: start.Offset, id: id, name: bookmark.Name})
			state.bookmarkEvents[b] = append(state.bookmarkEvents[b], bookmarkEvent{markers: end.MarkersBefore, order: 2 * end.NotesBefore, after: end.After, link: end.Hyperlink, offset: end.Offset, id: id, end: true})
			state.anchoredBookmarks[bookmark] = true
		})
	}
	var body []ir.Block
	for _, section := range state.doc.Sections {
		body = append(body, section.Blocks...)
	}
	collect(body)
	for _, part := range state.auxiliary {
		collect(part.value.Blocks)
	}
	for _, note := range state.notes {
		collect(note.Blocks)
	}
	for paragraph, ids := range state.noteIDs {
		counts := map[int]int{}
		for _, id := range ids {
			offset := paragraphTextLength(paragraph)
			if state.notes[id-1].Offset != nil {
				offset = *state.notes[id-1].Offset
			}
			event := bookmarkEvent{order: 2*counts[offset] + 1, offset: offset, noteID: id}
			counts[offset]++
			if ref := state.notes[id-1].Reference; ref != nil {
				event.link = ref.Hyperlink
				event.markers = ref.MarkersBefore
			}
			state.bookmarkEvents[paragraph] = append(state.bookmarkEvents[paragraph], event)
		}
	}
	for paragraph, events := range state.bookmarkEvents {
		sort.SliceStable(events, func(a, b int) bool {
			if events[a].offset == events[b].offset {
				if events[a].markers != events[b].markers {
					return events[a].markers < events[b].markers
				}
				return events[a].order < events[b].order
			}
			return events[a].offset < events[b].offset
		})
		state.bookmarkEvents[paragraph] = events
	}
}
func (state *packageState) writeBookmarkedRuns(output *strings.Builder, paragraph *ir.Paragraph) {
	events := state.bookmarkEvents[paragraph]
	next, offset := 0, 0
	var active *ir.Hyperlink
	link := func(target *ir.Hyperlink) {
		if active == target || active != nil && target != nil && *active == *target {
			return
		}
		if active != nil {
			output.WriteString("</w:hyperlink>")
		}
		active = target
		if target != nil {
			if target.URL != "" {
				output.WriteString(`<w:hyperlink r:id="rIdHyperlink` + strconv.Itoa(state.hyperlinkIDs[target.URL]) + `"` + linkAttributes(target) + `>`)
			} else {
				output.WriteString(`<w:hyperlink w:anchor="` + escape(target.Bookmark) + `"` + linkAttributes(target) + `>`)
			}
		}
	}
	write := func(run ir.Run) { link(run.Hyperlink); run.Hyperlink = nil; writeRun(output, run, state) }
	defer link(nil)
	markers := 0
	emit := func(force bool) {
		for next < len(events) && events[next].offset == offset {
			event := events[next]
			if !force && event.markers > markers {
				return
			}
			if event.after != "" {
				next++
				continue
			}
			link(event.link)
			if event.shape != nil {
				writeShapeRun(output, event.shape, state)
			} else if event.image != nil {
				writeDrawingRun(output, event.image, state.imageIDs[event.image], state)
			} else if event.noteID > 0 {
				note := state.notes[event.noteID-1]
				output.WriteString("<w:r>")
				if ref := note.Reference; ref != nil {
					writeRunProperties(output, ref.Attrs, ref.Style)
				}
				output.WriteString(`<w:` + note.element + `Reference w:id="` + strconv.Itoa(note.id) + `"/></w:r>`)
			} else if event.end {
				output.WriteString(`<w:bookmarkEnd w:id="` + event.id + `"/>`)
			} else {
				output.WriteString(`<w:bookmarkStart w:id="` + event.id + `" w:name="` + escape(event.name) + `"/>`)
			}
			next++
		}
	}
	emit(false)
	for _, run := range paragraph.Runs {
		if run.Text == "" && run.Break == ir.BreakNone {
			if len(events) == 0 || run.Control != nil || run.ControlEnd || run.Comment != nil || run.Field != nil || run.NoteMarker != "" || run.Symbol != nil || run.Watermark != nil {
				write(run)
				if run.Control != nil || run.ControlEnd || run.Field != nil || run.Comment != nil {
					markers++
					emit(false)
				}
			}
			continue
		}
		emit(true)
		markers = 0
		text := utf16.Encode([]rune(run.Text))
		start := 0
		for next < len(events) && events[next].offset < offset+len(text)-start {
			if events[next].offset < offset {
				next++
				continue
			}
			end := start + events[next].offset - offset
			if end > start {
				part := run
				part.Text = string(utf16.Decode(text[start:end]))
				part.Break = ir.BreakNone
				write(part)
				offset += end - start
				start = end
			}
			emit(true)
		}
		if start < len(text) {
			part := run
			part.Text = string(utf16.Decode(text[start:]))
			part.Break = ir.BreakNone
			write(part)
			offset += len(text) - start
		}
		emit(false)
		if run.Break != ir.BreakNone {
			emit(true)
			part := run
			part.Text = ""
			write(part)
			offset++
			emit(false)
		}
	}
	emit(true)
}

func (state *packageState) writeEnds(output *strings.Builder, p *ir.Paragraph, after string) {
	if state == nil {
		return
	}
	for _, event := range state.bookmarkEvents[p] {
		if event.after == after {
			output.WriteString(`<w:bookmarkEnd w:id="` + event.id + `"/>`)
		}
	}
}

func linkAttributes(link *ir.Hyperlink) string {
	var attrs string
	if link.Tooltip != "" {
		attrs += ` w:tooltip="` + escape(link.Tooltip) + `"`
	}
	if link.History != "" {
		attrs += ` w:history="` + escape(link.History) + `"`
	}
	return attrs
}
