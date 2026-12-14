package lean

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/lean-docs/lean/pkg/ir"
)

func fieldMarker(t string) ir.Run { return ir.Run{Field: &ir.FieldElement{Type: t}} }
func fieldRuns(instruction string, simple bool, result []ir.Run) []ir.Run {
	begin, end := fieldMarker("begin"), fieldMarker("end")
	begin.Field.Simple = simple
	end.Field.Simple = simple
	if simple {
		begin.Field.Instruction = instruction
		return slices.Concat([]ir.Run{begin}, result, []ir.Run{end})
	}
	code := fieldMarker("instruction")
	code.Field.Instruction = instruction
	return slices.Concat([]ir.Run{begin, code, fieldMarker("separate")}, result, []ir.Run{end})
}

func visibleText(runs []ir.Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
		if r.Break != ir.BreakNone {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func textUnits(s string) int { return len(utf16.Encode([]rune(s))) }
func bookmarkText(d *ir.Document, name string, field *ir.Paragraph, at, size int) (string, error) {
	var target *ir.Bookmark
	var paragraphs []*ir.Paragraph
	for _, s := range d.Sections {
		walkStructuralBlocks(s.Blocks, func(b ir.Block) {
			switch v := b.(type) {
			case *ir.Bookmark:
				if v.Name == name {
					target = v
				}
			case *ir.Paragraph:
				paragraphs = append(paragraphs, v)
			}
		})
	}
	if target != nil && target.Start != nil && target.End != nil {
		var parts []string
		for _, p := range paragraphs {
			if parts == nil && p.ID != target.Start.ParagraphID {
				continue
			}
			units := utf16.Encode([]rune(visibleText(p.Runs)))
			a, b := 0, len(units)
			if p.ID == target.Start.ParagraphID {
				a = target.Start.Offset
			}
			if p.ID == target.End.ParagraphID {
				b = target.End.Offset
			}
			if a < 0 || b < a || b > len(units) {
				break
			}
			if p == field && (at < b || p.ID != target.End.ParagraphID) && (at+size > a || p.ID != target.Start.ParagraphID) {
				return "", errors.New("REF cannot reference its own result")
			}
			parts = append(parts, string(utf16.Decode(units[a:b])))
			if p.ID == target.End.ParagraphID {
				return strings.Join(parts, " "), nil
			}
		}
	}
	return "", errors.New("REF requires an existing bookmark")
}

type fieldSpan struct {
	first, last, block int
	instruction        string
	cached             []ir.Run
	simple             bool
}

func locateField(blocks []ir.Block, index, at int) (fieldSpan, error) {
	span := fieldSpan{first: -1}
	depth, pos := 0, 0
	result := false
	var code strings.Builder
	for j := index; j < len(blocks); j++ {
		p, ok := blocks[j].(*ir.Paragraph)
		if !ok {
			break
		}
		for i, r := range p.Runs {
			f := r.Field
			if depth == 0 {
				if pos != at || f == nil || f.Type != "begin" {
					pos += textUnits(visibleText([]ir.Run{r}))
					continue
				}
				if f.Locked {
					return span, errors.New("field is locked")
				}
				span.first = i
				span.simple = f.Simple
				code.WriteString(f.Instruction)
				result = f.Simple
				depth++
				continue
			}
			if f != nil {
				switch f.Type {
				case "begin":
					if !result {
						return span, errors.New("cannot overwrite a nested field instruction")
					}
					depth++
				case "instruction":
					if depth == 1 {
						code.WriteString(f.Instruction)
						continue
					}
				case "separate":
					if depth == 1 {
						result = true
						continue
					}
				case "end":
					depth--
					if depth == 0 {
						span.instruction = code.String()
						span.last = i
						span.block = j
						return span, nil
					}
				}
			}
			if result {
				span.cached = append(span.cached, r)
			}
		}
		if depth == 0 {
			break
		}
	}
	return span, errors.New("no complete field at this UTF-16 offset")
}

func applyField(d *ir.Document, cmd DocumentCommand, parent *[]ir.Block, index int, p *ir.Paragraph) error {
	var before, after, cache []ir.Run
	var err error
	var span fieldSpan
	span.block = index
	if cmd.ID == "field.update" {
		span, err = locateField(*parent, index, cmd.At)
		if err != nil {
			return err
		}
		if cmd.Instruction == "" {
			cmd.Instruction = span.instruction
		}
		cmd.Simple = span.simple
		cache = span.cached
		before = p.Runs[:span.first]
		after = (*parent)[span.block].(*ir.Paragraph).Runs[span.last+1:]
	} else {
		before, after, err = splitEditingRuns(p.Runs, cmd.At)
		before, after = closeInlineControls(before, after)
		if err != nil {
			return err
		}
	}
	words := strings.Fields(cmd.Instruction)
	if len(words) == 0 || strings.ContainsAny(cmd.Instruction+cmd.Text, "\r\n") {
		return errors.New("a single field instruction is required")
	}
	for _, r := range cache {
		if r.Comment != nil || r.Control != nil || r.ControlEnd || r.Change != nil || r.Symbol != nil || r.Watermark != nil {
			return errors.New("annotated field result cannot be replaced")
		}
	}
	if strings.EqualFold(words[0], "TOC") {
		if cmd.ID == "field.insert" && len(after) == 1 && after[0] == (ir.Run{}) {
			after = nil
		}
		if cmd.Simple || len(before)+len(after) > 0 || cmd.Part != "" && cmd.Part != "body" {
			return errors.New("TOC requires a dedicated body paragraph")
		}
		return rebuildTOC(d, cmd, parent, index, span.block, cache)
	}
	if slices.ContainsFunc(cache, func(r ir.Run) bool { return r.Field != nil }) {
		return errors.New("cannot overwrite nested fields")
	}
	if span.block != index {
		return errors.New("cannot replace a multi-paragraph field")
	}
	result := cmd.Text
	switch strings.ToUpper(words[0]) {
	case "PAGE", "NUMPAGES":
		if result == "" {
			result = visibleText(cache)
		}
	case "DATE":
		if result == "" {
			result = time.Now().Format("2006-01-02")
		}
	case "REF":
		if len(words) < 2 {
			return errors.New("REF requires a bookmark")
		}
		result, err = bookmarkText(d, strings.Trim(words[1], "\""), p, cmd.At, textUnits(visibleText(cache)))
		if err != nil {
			return err
		}
	case "HYPERLINK":
		if len(words) < 2 {
			return errors.New("HYPERLINK requires a target")
		}
		if result == "" {
			result = visibleText(cache)
			if result == "" {
				result = strings.Trim(words[1], "\"")
			}
		}
	default:
		return errors.New("unsupported field instruction")
	}
	var runs []ir.Run
	if result == visibleText(cache) && cmd.Run == nil {
		runs = cache
	} else if result != "" {
		r := ir.Run{Text: result}
		if len(cache) > 0 {
			r.Attrs = cache[0].Attrs
			r.Style = cache[0].Style
		}
		if cmd.Run != nil {
			r.Attrs = r.Attrs.Overlay(*cmd.Run)
		}
		runs = []ir.Run{r}
	}
	end := cmd.At + textUnits(visibleText(cache))
	size := textUnits(result)
	if end-cmd.At != size {
		blocks, _ := commandBlocks(d, cmd)
		updateEditingBookmarks(*blocks, func(pos *ir.BookmarkPosition, right bool) {
			if pos.ParagraphID != p.ID {
				return
			}
			if pos.Offset > end || pos.Offset == end && !right {
				pos.Offset += size - (end - cmd.At)
			} else if pos.Offset > cmd.At {
				pos.Offset = cmd.At + size
			}
		})
		for _, note := range slices.Concat(p.Footnotes, p.Endnotes) {
			if note.Offset != nil && *note.Offset >= cmd.At {
				*note.Offset = max(cmd.At+size, *note.Offset+size-(end-cmd.At))
			}
		}
	}
	replacement := fieldRuns(cmd.Instruction, cmd.Simple, runs)
	if cmd.ID == "field.update" {
		old := p.Runs[span.first : span.last+1]
		if cmd.Text == "" && (strings.EqualFold(words[0], "PAGE") || strings.EqualFold(words[0], "NUMPAGES") || strings.EqualFold(words[0], "HYPERLINK")) {
			replacement[0].Field.Dirty = old[0].Field.Dirty || cmd.Instruction != span.instruction
		}
		for i, r := range replacement {
			if r.Field == nil {
				continue
			}
			for _, source := range old {
				if source.Field == nil || source.Field.Type != r.Field.Type {
					continue
				}
				replacement[i].Style = source.Style
				replacement[i].Attrs = source.Attrs
				replacement[i].Hyperlink = source.Hyperlink
				break
			}
		}
	}
	p.Runs = slices.Concat(before, replacement, after)
	return nil
}

func rebuildTOC(d *ir.Document, cmd DocumentCommand, parent *[]ir.Block, index, last int, cache []ir.Run) error {
	original := (*parent)[index].(*ir.Paragraph)
	if cmd.ID == "field.update" {
		span, e := locateField(*parent, index, cmd.At)
		if e != nil || !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(span.instruction)), "TOC") {
			return errors.New("expected a TOC field")
		}
	}
	for _, b := range (*parent)[index : last+1] {
		p := b.(*ir.Paragraph)
		if len(p.Footnotes)+len(p.Endnotes) > 0 || p != original && p.Control != nil || p.ControlID != original.ControlID {
			return errors.New("TOC crosses protected content")
		}
	}
	if original.Control != nil && (original.Control.Count != last-index+1 || original.Control.Nested != nil) {
		return errors.New("TOC does not cover its control")
	}
	minLevel, maxLevel := 1, 3
	if _, tail, ok := strings.Cut(cmd.Instruction, `\o`); ok {
		if _, e := fmt.Sscanf(strings.TrimLeft(tail, " \""), "%d-%d", &minLevel, &maxLevel); e != nil || minLevel < 1 || maxLevel > 9 || minLevel > maxLevel {
			return errors.New("invalid TOC levels")
		}
	}
	pages := map[string]string{}
	var target string
	var instruction, page strings.Builder
	inResult := false
	for _, r := range cache {
		if f := r.Field; f != nil {
			switch f.Type {
			case "begin":
				instruction.Reset()
				page.Reset()
				instruction.WriteString(f.Instruction)
				if !f.Simple {
					continue
				}
			case "instruction":
				instruction.WriteString(f.Instruction)
				continue
			case "end":
				if target != "" {
					pages[target] = page.String()
				}
				target = ""
				inResult = false
				continue
			}
			words := strings.Fields(instruction.String())
			if len(words) > 1 && strings.EqualFold(words[0], "PAGEREF") {
				target = strings.Trim(words[1], "\"")
			}
			inResult = true
		} else if inResult && target != "" {
			page.WriteString(r.Text)
		}
	}
	names := map[string]string{}
	used := map[string]bool{}
	next := 0
	for _, s := range d.Sections {
		walkStructuralBlocks(s.Blocks, func(b ir.Block) {
			if bm, ok := b.(*ir.Bookmark); ok {
				if n, e := strconv.Atoi(bm.ID); e == nil && n >= next {
					next = n + 1
				}
				used[bm.Name] = true
				if bm.Start != nil && strings.HasPrefix(bm.Name, "_Toc") {
					names[bm.Start.ParagraphID] = bm.Name
				}
			}
		})
	}
	var entries []ir.Block
	for i := range d.Sections {
		sec := &d.Sections[i]
		var bookmarks []ir.Block
		controlEnd := 0
		for index, b := range sec.Blocks {
			if group := ir.BlockControls(b); group != nil && group.Control != nil {
				controlEnd = max(controlEnd, index+group.Control.Count)
			}
			p, ok := b.(*ir.Paragraph)
			if !ok || p == original {
				continue
			}
			style, _ := d.Styles.ResolveStyle(p.Style)
			a := style.ParaAttrs.Overlay(p.Para)
			level := a.OutlineLevel + 1
			title := visibleText(p.Runs)
			if !a.OutlineLevelSpecified() || level < minLevel || level > maxLevel || strings.TrimSpace(title) == "" {
				continue
			}
			if index < controlEnd || p.ControlID != "" || slices.ContainsFunc(p.Runs, func(r ir.Run) bool { return r.Control != nil }) {
				return errors.New("TOC heading inside a content control is unsupported")
			}
			name := names[p.ID]
			if name == "" {
				for used["_Toc"+strconv.Itoa(next)] {
					next++
				}
				name = "_Toc" + strconv.Itoa(next)
				bookmarks = append(bookmarks, &ir.Bookmark{ID: strconv.Itoa(next), Name: name, Start: &ir.BookmarkPosition{ParagraphID: p.ID}, End: &ir.BookmarkPosition{ParagraphID: p.ID, Offset: textUnits(title)}})
				next++
			}
			link := &ir.Hyperlink{Bookmark: name}
			entry := &ir.Paragraph{ID: rand.Text(), Style: "TOC" + strconv.Itoa(level), ControlRange: ir.ControlRange{ControlID: original.ControlID}, Runs: []ir.Run{{Text: title, Hyperlink: link}, {Text: "\t", Hyperlink: link}}}
			var cached []ir.Run
			if page := pages[name]; page != "" {
				cached = []ir.Run{{Text: page}}
			}
			for _, r := range fieldRuns(" PAGEREF "+name+` \h `, false, cached) {
				r.Hyperlink = link
				entry.Runs = append(entry.Runs, r)
			}
			entries = append(entries, entry)
		}
		sec.Blocks = append(sec.Blocks, bookmarks...)
	}
	if len(entries) == 0 {
		entries = append(entries, &ir.Paragraph{ControlRange: ir.ControlRange{ControlID: original.ControlID}})
	}
	first := entries[0].(*ir.Paragraph)
	first.ID = original.ID
	first.ParaID = original.ParaID
	first.Control = original.Control
	if first.Control != nil {
		first.Control.Count = len(entries)
	}
	prefix := fieldRuns(cmd.Instruction, false, nil)
	if cmd.ID == "field.update" {
		prefix[0].Field.Dirty = original.Runs[0].Field.Dirty
	}
	first.Runs = slices.Concat(prefix[:3], first.Runs)
	final := entries[len(entries)-1].(*ir.Paragraph)
	final.ControlEnds = (*parent)[last].(*ir.Paragraph).ControlEnds
	final.Runs = append(final.Runs, fieldMarker("end"))
	*parent = slices.Replace(*parent, index, last+1, entries...)
	return nil
}
