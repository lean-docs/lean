package lean

import (
	"encoding/json"
	"slices"

	"github.com/lean-docs/lean/pkg/ir"
)

func protectedControls(doc *ir.Document) []string {
	var result []string
	record := func(v any) { b, _ := json.Marshal(v); result = append(result, string(b)) }
	visit := func(blocks []ir.Block) {
		depth := 0
		var locked []bool
		walkStructuralBlocks(blocks, func(b ir.Block) {
			p := ir.BlockControls(b)
			if p == nil {
				return
			}
			for c := p.Control; c != nil; c = c.Nested {
				record(c.Properties)
				lock := c.Lock == "contentLocked" || c.Lock == "sdtContentLocked"
				locked = append(locked, lock)
				if lock {
					depth++
				}
			}
			if depth > 0 {
				record(b)
			}
			for i := 0; i < p.ControlEnds && len(locked) > 0; i++ {
				if locked[len(locked)-1] {
					depth--
				}
				locked = locked[:len(locked)-1]
			}
			para, ok := b.(*ir.Paragraph)
			if !ok {
				return
			}
			var starts []int
			for i, r := range para.Runs {
				if r.Control != nil {
					record(r.Control.Properties)
					starts = append(starts, i)
				}
				if r.ControlEnd && len(starts) > 0 {
					j := starts[len(starts)-1]
					starts = starts[:len(starts)-1]
					c := para.Runs[j].Control
					if c.Lock == "contentLocked" || c.Lock == "sdtContentLocked" {
						record(para.Runs[j : i+1])
					}
				}
			}
		})
	}
	for _, s := range doc.Sections {
		visit(s.Blocks)
		for _, part := range slices.Concat([]*ir.HeaderFooter{s.Header, s.Footer}, s.Headers, s.Footers) {
			if part != nil {
				visit(part.Blocks)
			}
		}
	}
	return result
}

func resizeControls(blocks []ir.Block, index, delta int) {
	for i, b := range blocks[:index+1] {
		if group := ir.BlockControls(b); group != nil {
			for c := group.Control; c != nil; c = c.Nested {
				if i+c.Count > index {
					c.Count += delta
				}
			}
		}
	}
}

func inlineDepth(runs []ir.Run) int {
	depth := 0
	for _, r := range runs {
		if r.Control != nil {
			depth++
		}
		if r.ControlEnd {
			depth--
		}
	}
	return depth
}

func closeInlineControls(before, after []ir.Run) ([]ir.Run, []ir.Run) {
	for len(after) > 0 && after[0].ControlEnd {
		before = append(before, after[0])
		after = after[1:]
	}
	return before, after
}
