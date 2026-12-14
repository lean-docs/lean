package ir

import (
	"encoding/xml"
	"strings"
)

type ContentControl struct {
	ID            string          `json:"id,omitempty"`
	Type          string          `json:"type"`
	Gallery       string          `json:"gallery,omitempty"`
	Tag           string          `json:"tag,omitempty"`
	Alias         string          `json:"alias,omitempty"`
	Lock          string          `json:"lock,omitempty"`
	Placeholder   string          `json:"placeholder,omitempty"`
	DataBinding   string          `json:"data_binding,omitempty"`
	Properties    string          `json:"properties,omitempty"`
	EndProperties string          `json:"end_properties,omitempty"`
	Count         int             `json:"count,omitempty"`
	Nested        *ContentControl `json:"nested,omitempty"`
}

type Frame struct {
	Wrap    string `json:"wrap,omitempty" xml:"wrap,attr"`
	VAnchor string `json:"v_anchor,omitempty" xml:"vAnchor,attr"`
	HAnchor string `json:"h_anchor,omitempty" xml:"hAnchor,attr"`
	XAlign  string `json:"x_align,omitempty" xml:"xAlign,attr"`
	Y       string `json:"y,omitempty" xml:"y,attr"`
}

type ControlRange struct {
	Control     *ContentControl `json:"control,omitempty"`
	ControlID   string          `json:"control_id,omitempty"`
	ControlEnds int             `json:"control_ends,omitempty"`
}

func BlockControls(b Block) *ControlRange {
	switch v := b.(type) {
	case *Paragraph:
		return &v.ControlRange
	case *Table:
		return &v.ControlRange
	}
	return nil
}

func ControlProperties(raw string) ContentControl {
	c := ContentControl{Type: "richText", Properties: raw}
	d := xml.NewDecoder(strings.NewReader(raw))
	depth := 0
	for {
		start := d.InputOffset()
		t, e := d.Token()
		if e != nil {
			break
		}
		switch el := t.(type) {
		case xml.StartElement:
			depth++
			var value string
			for _, a := range el.Attr {
				if a.Name.Local == "val" {
					value = a.Value
				}
			}
			if depth == 2 {
				switch el.Name.Local {
				case "docPartGallery":
					c.Gallery = value
				case "docPart":
					c.Placeholder = value
				}
			}
			if depth != 1 {
				continue
			}
			switch el.Name.Local {
			case "id":
				c.ID = value
			case "alias":
				c.Alias = value
			case "tag":
				c.Tag = value
			case "lock":
				c.Lock = value
			case "dataBinding":
				if d.Skip() != nil {
					return c
				}
				c.DataBinding = raw[start:d.InputOffset()]
				depth--
			case "text", "richText", "date", "picture", "docPartObj", "docPartList", "dropDownList", "comboBox", "group", "citation", "equation", "bibliography", "checkbox", "repeatingSection", "repeatingSectionItem":
				c.Type = el.Name.Local
			}
		case xml.EndElement:
			depth--
		}
	}
	return c
}
