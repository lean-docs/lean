package ooxml

import (
	"encoding/xml"
	"strings"
	"unicode/utf16"

	"github.com/lean-docs/lean/pkg/ir"
)

func (run *xmlRun) UnmarshalXML(decoder *xml.Decoder, start xml.StartElement) error {
	*run = xmlRun{}
	offset := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch element := token.(type) {
		case xml.EndElement:
			if element.Name == start.Name {
				return nil
			}
		case xml.StartElement:
			atomic := run.NoteReference != nil || run.Comment != nil || run.Symbol != nil || run.Field != nil
			switch element.Name.Local {
			case "AlternateContent", "sym", "symEx", "commentReference", "endnoteReference", "footnoteReference", "fldChar", "instrText":
				atomic = atomic || len(run.Text)+len(run.Breaks) > 0
			}
			if atomic {
				previous := *run
				previous.Earlier = nil
				*run = xmlRun{Earlier: append(run.Earlier, previous), Props: run.Props}
				offset = 0
			}
			switch element.Name.Local {
			case "AlternateContent":
				var alternate struct {
					Choices  []xmlRun `xml:"Choice"`
					Fallback xmlRun   `xml:"Fallback"`
				}
				if err := decoder.DecodeElement(&alternate, &element); err != nil {
					return err
				}
				for _, choice := range alternate.Choices {
					if choice.Symbol != nil {
						run.Symbol = choice.Symbol
						run.Symbol.Alternate = true
						run.Text = append(run.Text, alternate.Fallback.Text...)
						for _, text := range alternate.Fallback.Text {
							offset += len(utf16.Encode([]rune(text.Value)))
						}
						break
					}
					if len(choice.Drawings) > 0 {
						for _, drawing := range choice.Drawings {
							drawing.Alternate = true
							drawing.Fallback = alternate.Fallback.TextBox
							run.Drawings = append(run.Drawings, drawing)
							run.DrawingOffsets = append(run.DrawingOffsets, offset)
						}
						break
					}
				}
			case "sym", "symEx":
				var symbol struct {
					Font string `xml:"font,attr"`
					Char string `xml:"char,attr"`
				}
				if err := decoder.DecodeElement(&symbol, &element); err != nil {
					return err
				}
				run.Symbol = &ir.Symbol{Font: symbol.Font, Char: symbol.Char, Extended: element.Name.Local == "symEx"}
			case "pict":
				var picture xmlLegacyPicture
				if err := decoder.DecodeElement(&picture, &element); err != nil {
					return err
				}
				picture.Shapes = append(picture.Shapes, picture.Rectangles...)
				run.Watermark, run.LegacyDrawing = picture.watermark()
				if len(picture.Shapes) == 1 && picture.Shapes[0].Type == "#_x0000_t202" {
					v := picture.Shapes[0]
					run.TextBox = &ir.LegacyTextBox{ID: v.ID, ShapeID: v.ShapeID, Type: v.Type, Style: v.Style, Data: v.Data, Fill: v.FillColor, StrokeWeight: v.StrokeWeight}
				}
				if len(picture.Shapes) == 1 && picture.Shapes[0].ImageData != nil {
					run.WatermarkImageID = picture.Shapes[0].ImageData.ID
					run.WatermarkImageAlt = picture.Shapes[0].ImageData.Title
				}
			case "fldChar":
				var marker struct {
					Type   string `xml:"fldCharType,attr"`
					Locked string `xml:"fldLock,attr"`
					Dirty  string `xml:"dirty,attr"`
				}
				if err := decoder.DecodeElement(&marker, &element); err != nil {
					return err
				}
				run.Field = &ir.FieldElement{Type: marker.Type, Locked: marker.Locked == "on" || marker.Locked == "true" || marker.Locked == "1", Dirty: marker.Dirty == "on" || marker.Dirty == "true" || marker.Dirty == "1"}
			case "instrText", "delInstrText":
				var instruction xmlText
				if err := decoder.DecodeElement(&instruction, &element); err != nil {
					return err
				}
				run.Field = &ir.FieldElement{Type: "instruction", Instruction: instruction.Value}
			case "rPr":
				var properties xmlRunProps
				if err := decoder.DecodeElement(&properties, &element); err != nil {
					return err
				}
				run.Props = &properties
			case "t", "delText":
				var text xmlText
				if err := decoder.DecodeElement(&text, &element); err != nil {
					return err
				}
				run.Text = append(run.Text, text)
				offset += len(utf16.Encode([]rune(text.Value)))
			case "tab":
				run.Text = append(run.Text, xmlText{Value: "\t"})
				offset++
				if err := decoder.Skip(); err != nil {
					return err
				}
			case "br":
				var value xmlBreak
				if err := decoder.DecodeElement(&value, &element); err != nil {
					return err
				}
				run.Breaks = append(run.Breaks, value)
				offset++
			case "drawing":
				var drawing xmlDrawing
				if err := decoder.DecodeElement(&drawing, &element); err != nil {
					return err
				}
				run.Drawings = append(run.Drawings, drawing)
				run.DrawingOffsets = append(run.DrawingOffsets, offset)
			case "commentReference", "annotationRef":
				var id xmlIDAttr
				if err := decoder.DecodeElement(&id, &element); err != nil {
					return err
				}
				run.Comment = &ir.CommentMarker{Type: element.Name.Local, ID: id.ID}
			case "footnoteRef", "endnoteRef", "separator", "continuationSeparator":
				run.NoteMarker = element.Name.Local
				if err := decoder.Skip(); err != nil {
					return err
				}
			case "footnoteReference", "endnoteReference":
				var reference xmlIDAttr
				if err := decoder.DecodeElement(&reference, &element); err != nil {
					return err
				}
				run.NoteReference = &reference
				run.NoteType = strings.TrimSuffix(element.Name.Local, "Reference")
			default:
				if err := decoder.Skip(); err != nil {
					return err
				}
			}
		}
	}
}
