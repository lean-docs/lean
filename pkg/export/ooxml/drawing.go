package ooxml

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

func drawingEMU(value float64) string { return strconv.FormatInt(int64(math.Round(value*12700)), 10) }
func drawingFlag(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
func writeDrawingPosition(output *strings.Builder, axis string, position ir.DrawingPosition, fallback string) {
	relative := position.Relative
	if relative == "" {
		relative = fallback
	}
	output.WriteString(`<wp:position` + axis + ` relativeFrom="` + escape(relative) + `">`)
	if position.Align != "" {
		output.WriteString(`<wp:align>` + escape(position.Align) + `</wp:align>`)
	} else {
		output.WriteString(`<wp:posOffset>` + drawingEMU(position.Offset) + `</wp:posOffset>`)
	}
	output.WriteString(`</wp:position` + axis + `>`)
}
func docPrAttributes(props *ir.DrawingProperties, description *string) string {
	var attrs string
	if description != nil {
		attrs += ` descr="` + escape(*description) + `"`
	}
	if props.Title != nil {
		attrs += ` title="` + escape(*props.Title) + `"`
	}
	if props.Hidden != nil {
		attrs += ` hidden="` + escape(*props.Hidden) + `"`
	}
	return attrs
}

func writeDrawingRun(output *strings.Builder, image *ir.Image, index int, states ...*packageState) {
	drawingID := index
	if len(states) > 0 && states[0] != nil {
		drawingID = states[0].drawingIDs[image]
	}
	anchor := image.Anchor
	if anchor == nil {
		anchor = &ir.DrawingAnchor{}
		if image.Float != ir.FloatNone {
			anchor.Floating = true
			anchor.Wrap = "square"
			anchor.Horizontal.Align = "left"
			if image.Float == ir.FloatRight {
				anchor.Horizontal.Align = "right"
			}
		}
	}
	extent := `<wp:extent cx="` + drawingEMU(image.Width) + `" cy="` + drawingEMU(image.Height) + `"/>`
	props := image.Drawing
	if props == nil {
		props = &ir.DrawingProperties{}
	}
	extent += effectExtent(props)
	distance := drawingIdentity(props) + ` distT="` + drawingEMU(anchor.Distance.Top) + `" distB="` + drawingEMU(anchor.Distance.Bottom) + `" distL="` + drawingEMU(anchor.Distance.Left) + `" distR="` + drawingEMU(anchor.Distance.Right) + `"`
	output.WriteString("<w:r>")
	if f := anchor.Formatting; f != nil {
		writeRunProperties(output, f.Attrs, f.Style)
	}
	output.WriteString("<w:drawing>")
	if anchor.Floating {
		output.WriteString(`<wp:anchor` + distance + ` simplePos="0" relativeHeight="` + strconv.FormatUint(uint64(anchor.ZOrder), 10) + `" behindDoc="` + drawingFlag(anchor.Behind) + `" locked="0" layoutInCell="` + drawingFlag(anchor.LayoutInCell) + `" allowOverlap="` + drawingFlag(anchor.AllowOverlap) + `"><wp:simplePos x="` + strconv.FormatInt(props.SimpleX, 10) + `" y="` + strconv.FormatInt(props.SimpleY, 10) + `"/>`)
		writeDrawingPosition(output, "H", anchor.Horizontal, "column")
		writeDrawingPosition(output, "V", anchor.Vertical, "paragraph")
		output.WriteString(extent)
		writeDrawingWrap(output, anchor)
	} else {
		output.WriteString(`<wp:inline` + distance + `>` + extent)
	}
	name, description := props.Name, &image.Alt
	if image.Drawing == nil || name == "" && props.ID == 0 && !props.ExplicitZeroID {
		name = fmt.Sprintf("Image %d", drawingID)
	} else if props.Description == nil && image.Alt == name {
		description = nil
	}
	descr := docPrAttributes(props, description)
	picID, picName := props.PictureID, props.PictureName
	if picID == "" {
		picID = "0"
		picName = name
	}
	output.WriteString(fmt.Sprintf(`<wp:docPr id="%d" name="%s"%s/><wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%s" name="%s"%s/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rIdImage%d"%s`, drawingID, escape(name), descr, escape(picID), escape(picName), drawingAttr("descr", props.PictureDescription), index, drawingAttr("cstate", props.Compression)))
	if props.DPI != "" {
		output.WriteString(`><a:extLst><a:ext uri="{28A0092B-C50C-407E-A947-70E740481C1C}"><a14:useLocalDpi xmlns:a14="http://schemas.microsoft.com/office/drawing/2010/main" val="` + escape(props.DPI) + `"/></a:ext></a:extLst></a:blip>`)
	} else {
		output.WriteString("/>")
	}
	if anchor.Crop != (ir.Padding{}) {
		percent := func(value float64) string { return strconv.FormatInt(int64(value*100000), 10) }
		output.WriteString(`<a:srcRect l="` + percent(anchor.Crop.Left) + `" t="` + percent(anchor.Crop.Top) + `" r="` + percent(anchor.Crop.Right) + `" b="` + percent(anchor.Crop.Bottom) + `"/>`)
	}
	cx, cy := drawingEMU(image.Width), drawingEMU(image.Height)
	if props.TransformWidth != "" {
		cx, cy = escape(props.TransformWidth), escape(props.TransformHeight)
	}
	output.WriteString(`<a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm rot="` + strconv.FormatInt(int64(anchor.Rotation*60000), 10) + `" flipH="` + drawingFlag(anchor.FlipHorizontal) + `" flipV="` + drawingFlag(anchor.FlipVertical) + `"><a:off x="0" y="0"/><a:ext cx="` + cx + `" cy="` + cy + `"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic>`)
	if anchor.Floating {
		output.WriteString(`</wp:anchor>`)
	} else {
		output.WriteString(`</wp:inline>`)
	}
	output.WriteString(`</w:drawing></w:r>`)
}

func writeDrawingWrap(output *strings.Builder, anchor *ir.DrawingAnchor) {
	side := anchor.WrapSide
	if side == "" {
		side = "bothSides"
	}
	switch anchor.Wrap {
	case "square":
		output.WriteString(`<wp:wrapSquare wrapText="` + escape(side) + `"/>`)
	case "topAndBottom":
		output.WriteString(`<wp:wrapTopAndBottom/>`)
	case "tight", "through":
		tag := "wrapTight"
		if anchor.Wrap == "through" {
			tag = "wrapThrough"
		}
		polygon := anchor.Polygon
		if polygon == nil {
			polygon = &ir.DrawingPolygon{Points: [][2]int64{{0, 0}, {0, 21600}, {21600, 21600}, {21600, 0}}}
		}
		output.WriteString(`<wp:` + tag + ` wrapText="` + escape(side) + `"><wp:wrapPolygon edited="` + drawingFlag(polygon.Edited) + `">`)
		for index, point := range append(append([][2]int64{}, polygon.Points...), polygon.Points[0]) {
			name := "lineTo"
			if index == 0 {
				name = "start"
			}
			output.WriteString(`<wp:` + name + ` x="` + strconv.FormatInt(point[0], 10) + `" y="` + strconv.FormatInt(point[1], 10) + `"/>`)
		}
		output.WriteString(`</wp:wrapPolygon></wp:` + tag + `>`)
	default:
		output.WriteString(`<wp:wrapNone/>`)
	}
}

func drawingParagraph(output *strings.Builder, d *ir.DrawingProperties) {
	if d != nil && d.ParaID != "" {
		output.WriteString(`<w:p xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" w14:paraId="` + escape(d.ParaID) + `">`)
	} else {
		output.WriteString("<w:p>")
	}
}
func drawingAttr(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + escape(value) + `"`
}
func drawingIdentity(d *ir.DrawingProperties) string {
	if d.AnchorID == "" && d.EditID == "" {
		return ""
	}
	return ` xmlns:wp14="http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing"` + drawingAttr("wp14:anchorId", d.AnchorID) + drawingAttr("wp14:editId", d.EditID)
}
func effectExtent(d *ir.DrawingProperties) string {
	if d == nil || d.Effect == nil {
		return ""
	}
	e := d.Effect
	return "<wp:effectExtent" + drawingAttr("l", e.Left) + drawingAttr("t", e.Top) + drawingAttr("r", e.Right) + drawingAttr("b", e.Bottom) + "/>"
}
