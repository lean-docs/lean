package ooxml

import (
	"strconv"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

const alternateStart = `<mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"`

func writeShapeRun(output *strings.Builder, shape *ir.Shape, state *packageState) {
	anchor := shape.Anchor
	if anchor == nil {
		anchor = &ir.DrawingAnchor{}
	}
	output.WriteString("<w:r>")
	if f := anchor.Formatting; f != nil {
		writeRunProperties(output, f.Attrs, f.Style)
	}
	if shape.Alternate {
		output.WriteString(alternateStart + `><mc:Choice Requires="wps">`)
	}
	output.WriteString("<w:drawing>")
	tag := "inline"
	if anchor.Floating {
		tag = "anchor"
		output.WriteString(`<wp:anchor simplePos="0" relativeHeight="` + strconv.FormatUint(uint64(anchor.ZOrder), 10) + `" behindDoc="` + drawingFlag(anchor.Behind) + `" locked="0" layoutInCell="` + drawingFlag(anchor.LayoutInCell) + `" allowOverlap="` + drawingFlag(anchor.AllowOverlap) + `" distT="` + drawingEMU(anchor.Distance.Top) + `" distB="` + drawingEMU(anchor.Distance.Bottom) + `" distL="` + drawingEMU(anchor.Distance.Left) + `" distR="` + drawingEMU(anchor.Distance.Right) + `"><wp:simplePos x="0" y="0"/>`)
		writeDrawingPosition(output, "H", anchor.Horizontal, "column")
		writeDrawingPosition(output, "V", anchor.Vertical, "paragraph")
	} else {
		output.WriteString(`<wp:inline>`)
	}
	output.WriteString(`<wp:extent cx="` + drawingEMU(shape.Width) + `" cy="` + drawingEMU(shape.Height) + `"/>`)
	output.WriteString(effectExtent(shape.Drawing))
	if anchor.Floating {
		writeDrawingWrap(output, anchor)
	}
	id := 1
	if state != nil {
		id = state.drawingIDs[shape]
	}
	name, descr, frame := shape.ID, "", ""
	if d := shape.Drawing; d != nil {
		name = d.Name
		descr = docPrAttributes(d, d.Description)
		if d.Frame {
			frame = "<wp:cNvGraphicFramePr/>"
		}
	}
	output.WriteString(`<wp:docPr id="` + strconv.Itoa(id) + `" name="` + escape(name) + `"` + descr + `/>` + frame + `<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr txBox="` + drawingFlag(shape.TextBox) + `"/><wps:spPr><a:xfrm rot="` + strconv.FormatInt(int64(anchor.Rotation*60000), 10) + `" flipH="` + drawingFlag(anchor.FlipHorizontal) + `" flipV="` + drawingFlag(anchor.FlipVertical) + `"><a:off x="0" y="0"/><a:ext cx="` + drawingEMU(shape.Width) + `" cy="` + drawingEMU(shape.Height) + `"/></a:xfrm><a:prstGeom prst="` + escape(shape.Geometry) + `"><a:avLst/></a:prstGeom>`)
	if shape.Fill != nil {
		output.WriteString(`<a:solidFill><a:srgbClr val="` + color(*shape.Fill) + `"/></a:solidFill>`)
	} else if shape.FillScheme != "" {
		output.WriteString(`<a:solidFill><a:schemeClr val="` + escape(shape.FillScheme) + `"/></a:solidFill>`)
	} else {
		output.WriteString(`<a:noFill/>`)
	}
	if shape.Stroke != nil && shape.StrokePreset != "" {
		output.WriteString(`<a:ln w="` + drawingEMU(shape.Stroke.Width) + `"><a:solidFill><a:prstClr val="` + escape(shape.StrokePreset) + `"/></a:solidFill></a:ln>`)
	} else if shape.Stroke != nil {
		output.WriteString(`<a:ln w="` + drawingEMU(shape.Stroke.Width) + `"><a:solidFill><a:srgbClr val="` + color(shape.Stroke.Color) + `"/></a:solidFill></a:ln>`)
	} else {
		output.WriteString(`<a:ln><a:noFill/></a:ln>`)
	}
	output.WriteString(`</wps:spPr>`)
	if shape.TextBox || len(shape.Blocks) > 0 {
		output.WriteString(`<wps:txbx><w:txbxContent>`)
		imageIndex := 0
		for _, block := range shape.Blocks {
			writeBlock(output, block, &imageIndex, state)
		}
		if len(shape.Blocks) == 0 {
			output.WriteString(`<w:p/>`)
		}
		output.WriteString(`</w:txbxContent></wps:txbx>`)
	}
	output.WriteString(`<wps:bodyPr lIns="` + drawingEMU(shape.Padding.Left) + `" tIns="` + drawingEMU(shape.Padding.Top) + `" rIns="` + drawingEMU(shape.Padding.Right) + `" bIns="` + drawingEMU(shape.Padding.Bottom) + `"`)
	if shape.VerticalAlignment != "" {
		output.WriteString(` anchor="` + escape(shape.VerticalAlignment) + `"`)
	}
	for _, key := range strings.Fields("rot spcFirstLastPara vertOverflow horzOverflow vert wrap numCol spcCol rtlCol fromWordArt anchorCtr forceAA compatLnSpc") {
		output.WriteString(drawingAttr(key, shape.BodyOptions[key]))
	}
	output.WriteString(`>`)
	if shape.Warp != "" {
		output.WriteString(`<a:prstTxWarp prst="` + escape(shape.Warp) + `"><a:avLst/></a:prstTxWarp>`)
	}
	if shape.NoAutoFit {
		output.WriteString("<a:noAutofit/>")
	}
	if shape.AutoFit {
		output.WriteString(`<a:spAutoFit/>`)
	}
	output.WriteString(`</wps:bodyPr></wps:wsp></a:graphicData></a:graphic></wp:` + tag + `></w:drawing>`)
	if shape.Alternate {
		output.WriteString(`</mc:Choice><mc:Fallback><w:pict xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office">`)
		if v := shape.Fallback; v != nil {
			output.WriteString(`<v:shapetype id="_x0000_t202" coordsize="21600,21600" o:spt="202" path="m,l,21600r21600,l21600,xe"><v:stroke joinstyle="miter"/><v:path gradientshapeok="t" o:connecttype="rect"/></v:shapetype>`)
			output.WriteString("<v:shape" + drawingAttr("id", v.ID) + drawingAttr("o:spid", v.ShapeID) + drawingAttr("type", v.Type) + drawingAttr("style", v.Style) + drawingAttr("o:gfxdata", v.Data) + drawingAttr("fillcolor", v.Fill) + drawingAttr("strokeweight", v.StrokeWeight) + ">")
		} else {
			output.WriteString(`<v:shape id="` + escape(shape.ID) + `" style="position:absolute;margin-left:` + points(anchor.Horizontal.Offset) + `;margin-top:` + points(anchor.Vertical.Offset) + `;width:` + points(shape.Width) + `;height:` + points(shape.Height) + `">`)
		}
		output.WriteString("<v:textbox><w:txbxContent>")
		imageIndex := 0
		for _, block := range shape.Blocks {
			writeBlock(output, block, &imageIndex, state)
		}
		output.WriteString("</w:txbxContent></v:textbox></v:shape></w:pict></mc:Fallback></mc:AlternateContent>")
	}
	output.WriteString("</w:r>")
}
func points(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64) + "pt"
}
