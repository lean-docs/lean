package ir

type DrawingPosition struct {
	Relative string  `json:"relative"`
	Offset   float64 `json:"offset"`
	Align    string  `json:"align,omitempty"`
}

type DrawingPolygon struct {
	Edited bool       `json:"edited,omitempty"`
	Points [][2]int64 `json:"points"`
}

type DrawingAnchor struct {
	Formatting     *RunFormatting  `json:"formatting,omitempty"`
	Polygon        *DrawingPolygon `json:"polygon,omitempty"`
	ParagraphID    string          `json:"paragraph_id,omitempty"`
	Offset         int             `json:"offset"`
	Floating       bool            `json:"floating,omitempty"`
	Horizontal     DrawingPosition `json:"horizontal"`
	Vertical       DrawingPosition `json:"vertical"`
	Wrap           string          `json:"wrap,omitempty"`
	WrapSide       string          `json:"wrap_side,omitempty"`
	Distance       Padding         `json:"distance"`
	Behind         bool            `json:"behind,omitempty"`
	AllowOverlap   bool            `json:"allow_overlap,omitempty"`
	LayoutInCell   bool            `json:"layout_in_cell,omitempty"`
	ZOrder         uint32          `json:"z_order,omitempty"`
	Rotation       float64         `json:"rotation,omitempty"`
	FlipHorizontal bool            `json:"flip_horizontal,omitempty"`
	FlipVertical   bool            `json:"flip_vertical,omitempty"`
	Crop           Padding         `json:"crop"`
}

type DrawingProperties struct {
	ParaID             string         `json:"para_id,omitempty"`
	ID                 int            `json:"id"`
	ExplicitZeroID     bool           `json:"explicit_zero_id,omitempty"`
	Name               string         `json:"name"`
	Title              *string        `json:"title,omitempty"`
	Hidden             *string        `json:"hidden,omitempty"`
	Description        *string        `json:"description,omitempty"`
	AnchorID           string         `json:"anchor_id,omitempty"`
	EditID             string         `json:"edit_id,omitempty"`
	Effect             *DrawingEffect `json:"effect,omitempty"`
	SimpleX            int64          `json:"simple_x,omitempty"`
	SimpleY            int64          `json:"simple_y,omitempty"`
	Frame              bool           `json:"frame,omitempty"`
	PictureID          string         `json:"picture_id,omitempty"`
	PictureName        string         `json:"picture_name,omitempty"`
	PictureDescription string         `json:"picture_description,omitempty"`
	Compression        string         `json:"compression,omitempty"`
	DPI                string         `json:"dpi,omitempty"`
	TransformWidth     string         `json:"transform_width,omitempty"`
	TransformHeight    string         `json:"transform_height,omitempty"`
}

type DrawingEffect struct {
	Left   string `xml:"l,attr" json:"left"`
	Right  string `xml:"r,attr" json:"right"`
	Top    string `xml:"t,attr" json:"top"`
	Bottom string `xml:"b,attr" json:"bottom"`
}
