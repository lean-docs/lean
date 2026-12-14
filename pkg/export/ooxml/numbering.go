package ooxml

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

func (state *packageState) prepareNumbering() {
	state.numberingIDs = make(map[*ir.Paragraph]string)
	used := map[string]bool{}
	for _, definition := range state.doc.Styles.Numbering {
		if value, err := strconv.Atoi(definition.ID); err == nil && value > 0 {
			used[definition.ID] = true
		}
	}
	next := 1
	allocate := func() string {
		for used[strconv.Itoa(next)] {
			next++
		}
		id := strconv.Itoa(next)
		used[id] = true
		next++
		return id
	}
	mapped := map[string]string{}
	definitions := map[string]ir.NumberingDef{}
	for _, definition := range state.doc.Styles.Numbering {
		copy := definition
		if value, err := strconv.Atoi(copy.ID); err != nil || value <= 0 {
			copy.ID = allocate()
		}
		mapped[definition.ID] = copy.ID
		definitions[definition.ID] = copy
		state.numbering = append(state.numbering, copy)
	}
	active := map[string]string{}
	visit := func(block ir.Block) {
		paragraph, ok := block.(*ir.Paragraph)
		if !ok || paragraph.Numbering == nil {
			return
		}
		reference := paragraph.Numbering
		id := active[reference.ID]
		if id == "" {
			id = mapped[reference.ID]
		}
		if reference.Restart != nil {
			definition := definitions[reference.ID]
			definition.ID = allocate()
			definition.Overrides = nil
			definition.Levels = append([]ir.NumberingLevel(nil), definition.Levels...)
			for index := range definition.Levels {
				if definition.Levels[index].Level == reference.Level {
					definition.Levels[index].Start = *reference.Restart
				}
			}
			state.numbering = append(state.numbering, definition)
			id = definition.ID
			active[reference.ID] = id
		}
		state.numberingIDs[paragraph] = id
	}
	for _, section := range state.doc.Sections {
		walkBlocks(section.Blocks, visit)
	}
	for _, part := range state.auxiliary {
		walkBlocks(part.value.Blocks, visit)
	}
	for _, note := range state.notes {
		walkBlocks(note.Blocks, visit)
	}
}

func writeLevel(content *strings.Builder, level ir.NumberingLevel) {
	content.WriteString(`<w:lvl w:ilvl="` + strconv.Itoa(level.Level) + `"><w:start w:val="` + strconv.Itoa(level.Start) + `"/><w:numFmt w:val="` + numberFormat(level.Format) + `"/>`)
	if level.ParagraphStyle != "" {
		content.WriteString(`<w:pStyle w:val="` + escape(level.ParagraphStyle) + `"/>`)
	}
	content.WriteString(`<w:lvlText w:val="` + escape(level.Text) + `"/><w:lvlJc w:val="` + alignment(level.Align) + `"/>`)
	writeParagraphProperties(content, &ir.Paragraph{Para: ir.ParaAttrs{Indent: level.Indent}})
	writeRunProperties(content, level.RunAttrs)
	content.WriteString(`</w:lvl>`)
}

func writeOverrides(out *strings.Builder, definition ir.NumberingDef, base []ir.NumberingLevel) {
	effective := map[int]ir.NumberingLevel{}
	for _, level := range definition.Levels {
		effective[level.Level] = level
	}
	write := func(override ir.NumberingOverride) {
		out.WriteString(`<w:lvlOverride w:ilvl="` + strconv.Itoa(override.Level) + `">`)
		level, exists := effective[override.Level]
		if override.Start != nil {
			start := *override.Start
			if exists {
				start = level.Start
			}
			out.WriteString(`<w:startOverride w:val="` + strconv.Itoa(start) + `"/>`)
		}
		if override.Definition != nil {
			if !exists {
				level = *override.Definition
			}
			if override.Start != nil {
				level.Start = override.Definition.Start
			}
			writeLevel(out, level)
		} else if exists && !slices.ContainsFunc(base, func(original ir.NumberingLevel) bool {
			if override.Start != nil {
				original.Start = level.Start
			}
			return reflect.DeepEqual(original, level)
		}) {
			writeLevel(out, level)
		}
		out.WriteString("</w:lvlOverride>")
		delete(effective, override.Level)
	}
	for _, o := range definition.Overrides {
		write(o)
	}
	for _, level := range definition.Levels {
		if _, ok := effective[level.Level]; ok && !slices.ContainsFunc(base, func(original ir.NumberingLevel) bool { return reflect.DeepEqual(original, level) }) {
			write(ir.NumberingOverride{Level: level.Level, Definition: &level})
		}
	}
}

func numberingXML(definitions []ir.NumberingDef, sheet ir.StyleSheet) string {
	var content, instances strings.Builder
	bases := map[string][]ir.NumberingLevel{}
	writeBase := func(id string, levels []ir.NumberingLevel) {
		bases[id] = levels
		content.WriteString(`<w:abstractNum w:abstractNumId="` + escape(id) + `">`)
		for _, level := range levels {
			writeLevel(&content, level)
		}
		content.WriteString("</w:abstractNum>")
	}
	for _, base := range sheet.AbstractNumbering {
		writeBase(base.ID, base.Levels)
	}
	next := 1
	for _, definition := range definitions {
		id := sheet.NumberingSources[definition.ID]
		if _, ok := bases[id]; !ok {
			for {
				id = strconv.Itoa(next)
				next++
				if _, used := bases[id]; !used {
					break
				}
			}
			writeBase(id, definition.Levels)
		}
		instances.WriteString(`<w:num w:numId="` + escape(definition.ID) + `"><w:abstractNumId w:val="` + escape(id) + `"/>`)
		writeOverrides(&instances, definition, bases[id])
		instances.WriteString("</w:num>")
	}
	return xmlDeclaration + `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` + content.String() + instances.String() + "</w:numbering>"
}
