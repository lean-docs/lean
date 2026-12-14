package ooxml

import (
	"encoding/xml"
	"slices"
	"strconv"

	"github.com/lean-docs/lean/pkg/ir"
)

type xmlNumbering struct {
	Abstract []xmlAbstractNumbering `xml:"abstractNum"`
	Concrete []xmlConcreteNumbering `xml:"num"`
}

type xmlAbstractNumbering struct {
	ID     string              `xml:"abstractNumId,attr"`
	Levels []xmlNumberingLevel `xml:"lvl"`
}

type xmlConcreteNumbering struct {
	ID        string                 `xml:"numId,attr"`
	Abstract  *xmlValAttr            `xml:"abstractNumId"`
	Overrides []xmlNumberingOverride `xml:"lvlOverride"`
}

type xmlNumberingOverride struct {
	Definition *xmlNumberingLevel `xml:"lvl"`
	Level      int                `xml:"ilvl,attr"`
	Start      *xmlValAttr        `xml:"startOverride"`
}

type xmlNumberingLevel struct {
	Style      *xmlValAttr   `xml:"pStyle"`
	Level      string        `xml:"ilvl,attr"`
	Start      *xmlValAttr   `xml:"start"`
	Format     *xmlValAttr   `xml:"numFmt"`
	Text       *xmlValAttr   `xml:"lvlText"`
	Alignment  *xmlValAttr   `xml:"lvlJc"`
	Properties *xmlParaProps `xml:"pPr"`
	Run        *xmlRunProps  `xml:"rPr"`
}

func parseNumbering(content []byte, document *ir.Document) error {
	var numbering xmlNumbering
	if err := xml.Unmarshal(content, &numbering); err != nil {
		return err
	}
	levelFromXML := func(source xmlNumberingLevel) ir.NumberingLevel {
		level := convertLevel(source)
		if source.Format != nil && source.Format.Val != "bullet" && level.Format == ir.NumFormatBullet && !slices.Contains(document.UnsupportedDOCX, "roundtrip:numbering:numFmt/numFmt") {
			document.UnsupportedDOCX = append(document.UnsupportedDOCX, "roundtrip:numbering:numFmt/numFmt")
		}
		return level
	}
	abstract := make(map[string][]ir.NumberingLevel, len(numbering.Abstract))
	for _, definition := range numbering.Abstract {
		levels := make([]ir.NumberingLevel, 0, len(definition.Levels))
		for _, source := range definition.Levels {
			converted := levelFromXML(source)
			levels = append(levels, converted)
		}
		abstract[definition.ID] = levels
		document.Styles.AbstractNumbering = append(document.Styles.AbstractNumbering, ir.NumberingDef{ID: definition.ID, Levels: levels})
	}
	for _, concrete := range numbering.Concrete {
		if concrete.Abstract == nil {
			continue
		}
		levels := append([]ir.NumberingLevel(nil), abstract[concrete.Abstract.Val]...)
		if document.Styles.NumberingSources == nil {
			document.Styles.NumberingSources = map[string]string{}
		}
		document.Styles.NumberingSources[concrete.ID] = concrete.Abstract.Val
		definition := ir.NumberingDef{ID: concrete.ID}
		for _, override := range concrete.Overrides {
			value := ir.NumberingOverride{Level: override.Level}
			index := slices.IndexFunc(levels, func(l ir.NumberingLevel) bool { return l.Level == value.Level })
			if override.Definition != nil {
				level := levelFromXML(*override.Definition)
				level.Level = value.Level
				value.Definition = &level
				if index < 0 {
					index = len(levels)
					levels = append(levels, level)
				} else {
					levels[index] = level
				}
			}
			if override.Start != nil {
				if start, err := strconv.Atoi(override.Start.Val); err == nil {
					value.Start = &start
					if index >= 0 {
						levels[index].Start = start
					}
				}
			}
			definition.Overrides = append(definition.Overrides, value)
		}
		definition.Levels = levels
		document.Styles.Numbering = append(document.Styles.Numbering, definition)
	}
	return nil
}

func numberingFormat(value string) ir.NumberFormat {
	switch value {
	case "aiueoFullWidth":
		return ir.NumFormatAiueoFullWidth
	case "decimalEnclosedCircle":
		return ir.NumFormatDecimalEnclosedCircle
	case "decimalFullWidth":
		return ir.NumFormatDecimalFullWidth
	case "none":
		return ir.NumFormatNone
	case "decimal":
		return ir.NumFormatDecimal
	case "lowerLetter":
		return ir.NumFormatLowerAlpha
	case "upperLetter":
		return ir.NumFormatUpperAlpha
	case "lowerRoman":
		return ir.NumFormatLowerRoman
	case "upperRoman":
		return ir.NumFormatUpperRoman
	default:
		return ir.NumFormatBullet
	}
}

func convertLevel(source xmlNumberingLevel) ir.NumberingLevel {
	level, _ := strconv.Atoi(source.Level)
	converted := ir.NumberingLevel{Level: level, Start: 1}
	if source.Style != nil {
		converted.ParagraphStyle = source.Style.Val
	}
	if source.Start != nil {
		converted.Start, _ = strconv.Atoi(source.Start.Val)
	}
	if source.Format != nil {
		converted.Format = numberingFormat(source.Format.Val)
	}
	if source.Text != nil {
		converted.Text = source.Text.Val
	}
	if source.Alignment != nil {
		converted.Align = alignFromVal(source.Alignment.Val)
	}
	if source.Properties != nil {
		if source.Properties.Indent != nil {
			converted.Indent.Left = twipAttr(source.Properties.Indent.Left)
			converted.Indent.Right = twipAttr(source.Properties.Indent.Right)
			converted.Indent.FirstLine = twipAttr(source.Properties.Indent.FirstLine)
			converted.Indent.Hanging = twipAttr(source.Properties.Indent.Hanging)
		}
	}
	if source.Run != nil {
		applyRunProps(&converted.RunAttrs, source.Run)
	}
	return converted
}
