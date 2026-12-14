package lean

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

type sourceFeatures struct {
	controls, comments, bookmarks, bookmarkEnds, symbols, alternates int
	footnotes, endnotes, footnoteRefs, endnoteRefs                   int
}

func (f *sourceFeatures) check(doc *ir.Document, report *FidelityReport) {
	seen := map[string]bool{}
	visit := func(block ir.Block) {
		switch v := block.(type) {
		case *ir.Bookmark:
			f.bookmarks--
			if v.End != nil {
				f.bookmarkEnds--
			}
		case *ir.Shape:
			if v.Alternate {
				f.alternates--
			}
		case *ir.Table:
			for c := v.Control; c != nil; c = c.Nested {
				f.controls--
			}
		case *ir.Paragraph:
			for c := v.Control; c != nil; c = c.Nested {
				f.controls--
			}
			for part, notes := range map[string][]ir.Footnote{"footnotes": v.Footnotes, "endnotes": v.Endnotes} {
				for _, note := range notes {
					key := part + note.ID
					if seen[key] {
						report.addUnsupported(part)
					}
					seen[key] = true
				}
			}
			f.footnotes -= len(v.Footnotes)
			f.endnotes -= len(v.Endnotes)
			f.footnoteRefs -= len(v.Footnotes)
			f.endnoteRefs -= len(v.Endnotes)
			for _, run := range v.Runs {
				if run.Control != nil {
					f.controls--
				}
				if run.Comment != nil {
					f.comments--
				}
				if run.Symbol != nil {
					f.symbols--
					if run.Symbol.Alternate {
						f.alternates--
					}
				}
				if run.Attrs.SymbolFonts != nil {
					f.alternates--
				}
			}
		}
	}
	for _, section := range doc.Sections {
		walkStructuralBlocks(section.Blocks, visit)
		for _, part := range slices.Concat([]*ir.HeaderFooter{section.Header, section.Footer}, section.Headers, section.Footers) {
			if part != nil {
				walkStructuralBlocks(part.Blocks, visit)
			}
		}
	}
	if f.controls != 0 {
		report.addUnsupported("content-controls")
	}
	if f.comments != 0 {
		report.addUnsupported("comments")
	}
	if f.bookmarks != 0 || f.bookmarkEnds != 0 {
		report.addUnsupported("bookmark-ranges")
	}
	if f.symbols != 0 {
		report.addUnsupported("symbols")
	}
	if f.alternates > 0 {
		report.addUnsupported("alternate-content")
	}
	if f.footnotes != 0 || f.footnoteRefs != 0 {
		report.addUnsupported("footnotes")
	}
	if f.endnotes != 0 || f.endnoteRefs != 0 {
		report.addUnsupported("endnotes")
	}
}

func (f *sourceFeatures) inspect(content []byte, part string, report *FidelityReport) {
	if part == "word/styles.xml" {
		return
	}
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var choice, fallback []string
	var branch *[]string
	inAlternate, box := false, false
	for {
		token, err := decoder.Token()
		if err != nil {
			return
		}
		if end, ok := token.(xml.EndElement); ok {
			switch end.Name.Local {
			case "AlternateContent":
				if box && !slices.Equal(choice, fallback) {
					report.addUnsupported("alternate-content")
				}
				inAlternate = false
				branch = nil
			case "Choice", "Fallback":
				branch = nil
			}
			continue
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		name := start.Name.Local
		if branch != nil {
			switch name {
			case "txbxContent", "p", "tab", "br":
				if name == "txbxContent" {
					box = true
				}
				*branch = append(*branch, name)
			case "t":
				var text string
				if decoder.DecodeElement(&text, &start) != nil {
					report.addUnsupported("alternate-content")
					return
				}
				*branch = append(*branch, "text:"+text)
			case "blip", "imagedata":
				for _, a := range start.Attr {
					if a.Name.Local == "embed" || name == "imagedata" && a.Name.Local == "id" {
						*branch = append(*branch, "image:"+a.Value)
					}
				}
			}
		}
		switch name {
		case "Choice":
			if choice != nil {
				report.addUnsupported("alternate-content")
			}
			choice = []string{}
			branch = &choice
		case "Fallback":
			branch = &fallback
		case "sdt":
			f.controls++
		case "bookmarkStart":
			f.bookmarks++
		case "bookmarkEnd":
			f.bookmarkEnds++
		case "sym", "symEx":
			f.symbols++
		case "AlternateContent":
			f.alternates++
			if inAlternate {
				report.addUnsupported("alternate-content")
			}
			inAlternate = true
			choice, fallback, box = nil, nil, false
		case "footnoteReference":
			f.footnoteRefs++
		case "endnoteReference":
			f.endnoteRefs++
		case "footnote", "endnote":
			if !slices.ContainsFunc(start.Attr, func(a xml.Attr) bool { return a.Name.Local == "type" && a.Value != "normal" }) {
				if name == "footnote" {
					f.footnotes++
				} else {
					f.endnotes++
				}
			}
		case "commentReference", "commentRangeStart", "commentRangeEnd":
			f.comments++
		}
		if part != "word/comments.xml" {
			continue
		}
		switch name {
		case "comments", "comment", "p", "pPr", "pStyle", "r", "rPr", "sz", "szCs", "b", "i", "u", "color", "lang", "rFonts", "rStyle", "t", "tab", "annotationRef":
		default:
			report.addUnsupported("comments")
		}
		for _, attr := range start.Attr {
			if attr.Name.Space == "xmlns" {
				continue
			}
			switch attr.Name.Local {
			case "Ignorable", "id", "author", "initials", "date", "rsidR", "rsidRDefault", "paraId", "textId", "rsidP", "rsidRPr", "rsidDel", "val", "space":
			default:
				report.addUnsupported("comments")
			}
		}
	}
}

func validateComments(doc *ir.Document, report *FidelityReport) {
	ids := map[string]bool{}
	parents := map[string]string{}
	paraIDs, durable := map[string]bool{}, map[string]bool{}
	numbers := map[int]bool{}
	validID := func(id string, seen map[string]bool, limit uint64) bool {
		id = strings.ToUpper(id)
		n, err := strconv.ParseUint(id, 16, 32)
		if len(id) != 8 || err != nil || n == 0 || n >= limit || seen[id] {
			return false
		}
		seen[id] = true
		return true
	}
	for _, c := range doc.Comments {
		n, err := strconv.Atoi(c.ID)
		if err != nil || n < 0 || numbers[n] || len(c.Paragraphs) == 0 {
			report.addUnsupported("comments")
		}
		numbers[n] = true
		ids[c.ID] = true
		parents[c.ID] = c.ParentID
		if c.DurableID != "" && !validID(c.DurableID, durable, 0x7fffffff) || c.DateUTC != "" && c.DurableID == "" || !c.Extended && (c.Done || c.ParentID != "") {
			report.addUnsupported("comment-thread")
		}
		if n := len(c.Paragraphs); n > 0 && (c.Extended || c.DurableID != "") && (c.Paragraphs[n-1] == nil || c.Paragraphs[n-1].ParaID == "") {
			report.addUnsupported("comment-thread")
		}
		for _, p := range c.Paragraphs {
			if p == nil {
				report.addUnsupported("comments")
				continue
			}
			if p.ParaID != "" && !validID(p.ParaID, paraIDs, 0x80000000) {
				report.addUnsupported("comment-thread")
			}
			for _, r := range p.Runs {
				if r.Hyperlink != nil || r.Comment != nil && r.Comment.Type != "annotationRef" {
					report.addUnsupported("comments")
				}
			}
		}
	}
	starts, ends, refs := map[string]int{}, map[string]int{}, map[string]int{}
	for _, section := range doc.Sections {
		walkStructuralBlocks(section.Blocks, func(block ir.Block) {
			p, ok := block.(*ir.Paragraph)
			if !ok {
				return
			}
			for _, run := range p.Runs {
				m := run.Comment
				if m == nil {
					continue
				}
				if !ids[m.ID] || run.Text != "" || run.Field != nil || run.Hyperlink != nil {
					report.addUnsupported("comments")
				}
				switch m.Type {
				case "commentRangeStart":
					starts[m.ID]++
				case "commentRangeEnd":
					ends[m.ID]++
					if starts[m.ID] == 0 {
						report.addUnsupported("comments")
					}
				case "commentReference":
					refs[m.ID]++
				default:
					report.addUnsupported("comments")
				}
			}
		})
	}
	for id := range ids {
		for n, parent := 0, parents[id]; parent != ""; parent = parents[parent] {
			if n >= len(ids) || !ids[parent] {
				report.addUnsupported("comment-thread")
				break
			}
			n++
		}
		if parents[id] != "" && refs[id]+starts[id]+ends[id] == 0 {
			continue
		}
		if starts[id] != ends[id] || starts[id] > 1 || refs[id] != 1 {
			report.addUnsupported("comments")
		}
	}
}
