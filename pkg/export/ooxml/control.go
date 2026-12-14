package ooxml

import (
	"encoding/xml"
	"io"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

const controlStart = `<w:sdt xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml">`
const controlEnd = "</w:sdtContent></w:sdt>"

func writeControl(b *strings.Builder, c *ir.ContentControl) {
	b.WriteString(controlStart + "<w:sdtPr>" + c.Properties + "</w:sdtPr>")
	if c.EndProperties != "" {
		b.WriteString("<w:sdtEndPr>" + c.EndProperties + "</w:sdtEndPr>")
	}
	b.WriteString("<w:sdtContent>")
}

func validProperties(raw string) bool {
	d := xml.NewDecoder(strings.NewReader(controlStart + raw + "</w:sdt>"))
	depth := 0
	for {
		t, e := d.Token()
		if e == io.EOF {
			return depth == 0
		}
		if e != nil {
			return false
		}
		switch el := t.(type) {
		case xml.StartElement:
			if depth == 0 && d.InputOffset() != int64(len(controlStart)) {
				return false
			}
			depth++
			if el.Name.Space != "http://schemas.openxmlformats.org/wordprocessingml/2006/main" && el.Name.Space != "http://schemas.microsoft.com/office/word/2010/wordml" {
				return false
			}
			switch el.Name.Local {
			case "sdtContent", "p", "r", "tbl", "drawing", "object", "altChunk":
				return false
			}
			for _, a := range el.Attr {
				if a.Name.Space != el.Name.Space && a.Name.Space != "xmlns" && a.Name.Space != "http://www.w3.org/XML/1998/namespace" {
					return false
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if strings.TrimSpace(string(el)) != "" {
				return false
			}
		default:
			return false
		}
	}
}

func validControl(c *ir.ContentControl) bool {
	if !validProperties(c.Properties) || !validProperties(c.EndProperties) {
		return false
	}
	switch c.Lock {
	case "", "unlocked", "contentLocked", "sdtLocked", "sdtContentLocked":
	default:
		return false
	}
	props := ir.ControlProperties(c.Properties)
	props.Count, props.Nested, props.EndProperties = c.Count, c.Nested, c.EndProperties
	return props == *c
}

func ValidContentControls(blocks []ir.Block) bool {
	var ends []int
	for i, b := range blocks {
		p := ir.BlockControls(b)
		if table, ok := b.(*ir.Table); ok {
			for _, row := range table.Rows {
				for _, cell := range row.Cells {
					if !ValidContentControls(cell.Blocks) {
						return false
					}
				}
			}
		}
		if shape, ok := b.(*ir.Shape); ok && !ValidContentControls(shape.Blocks) {
			return false
		}
		if p == nil {
			if len(ends) > 0 {
				return false
			}
			continue
		}
		for c := p.Control; c != nil; c = c.Nested {
			if c.Count <= 0 || c.Count > len(blocks)-i || !validControl(c) {
				return false
			}
			ends = append(ends, i+c.Count-1)
		}
		if len(ends) == 0 && p.ControlID != "" || p.ControlEnds < 0 || p.ControlEnds > len(ends) {
			return false
		}
		for range p.ControlEnds {
			if ends[len(ends)-1] != i {
				return false
			}
			ends = ends[:len(ends)-1]
		}
		para, ok := b.(*ir.Paragraph)
		if !ok {
			continue
		}
		depth := 0
		for _, r := range para.Runs {
			if (r.Control != nil || r.ControlEnd) && (r.Text != "" || r.Field != nil || r.Comment != nil || r.Symbol != nil || r.Break != ir.BreakNone || r.Control != nil && r.ControlEnd) {
				return false
			}
			if r.Control != nil {
				if !validControl(r.Control) {
					return false
				}
				depth++
			}
			if r.ControlEnd {
				depth--
				if depth < 0 {
					return false
				}
			}
		}
		if depth != 0 {
			return false
		}
	}
	return len(ends) == 0
}
