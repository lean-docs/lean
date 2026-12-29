package ooxml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/lean-docs/lean/pkg/ir"
	"github.com/lean-docs/lean/pkg/units"
)

// ---------------------------------------------------------------------------
// XML shape (only what the current scope needs)
// ---------------------------------------------------------------------------

type xmlParagraph struct {
	ParaID    string        `xml:"-"`
	Props     *xmlParaProps `xml:"pPr"`
	Runs      []xmlRun      `xml:"r"`
	Bookmarks []xmlBookmark `xml:"-"`
}

type xmlBookmark struct {
	Tooltip, History string `xml:"-"`
	MarkersBefore    int    `xml:"-"`
	NotesBefore      int    `xml:"-"`
	HyperlinkID      string `xml:"-"`
	HyperlinkAnchor  string `xml:"-"`
	Offset           int    `xml:"-"`
	End              bool   `xml:"-"`
	ID               string `xml:"id,attr"`
	Name             string `xml:"name,attr"`
}

func (paragraph *xmlParagraph) UnmarshalXML(decoder *xml.Decoder, start xml.StartElement) error {
	for _, a := range start.Attr {
		if a.Name.Local == "paraId" {
			paragraph.ParaID = a.Value
		}
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "pPr":
				var properties xmlParaProps
				if err := decoder.DecodeElement(&properties, &element); err != nil {
					return err
				}
				paragraph.Props = &properties
			case "r":
				var run xmlRun
				if err := decoder.DecodeElement(&run, &element); err != nil {
					return err
				}
				paragraph.Runs = append(paragraph.Runs, run.Earlier...)
				run.Earlier = nil
				paragraph.Runs = append(paragraph.Runs, run)
			case "ins", "del":
				var change struct {
					ID     int      `xml:"id,attr"`
					Author string   `xml:"author,attr"`
					Date   string   `xml:"date,attr"`
					Runs   []xmlRun `xml:"r"`
				}
				if err := decoder.DecodeElement(&change, &element); err != nil {
					return err
				}
				revisionType := "insert"
				if element.Name.Local == "del" {
					revisionType = "delete"
				}
				for _, run := range change.Runs {
					run.Change = &ir.Change{ID: change.ID, Type: revisionType, Author: change.Author, Date: change.Date}
					paragraph.Runs = append(paragraph.Runs, run)
				}
			case "hyperlink":
				var hyperlink xmlParagraph
				if err := decoder.DecodeElement(&hyperlink, &element); err != nil {
					return err
				}
				var id, anchor, tooltip, history string
				for _, attr := range element.Attr {
					switch attr.Name.Local {
					case "id":
						id = attr.Value
					case "anchor":
						anchor = attr.Value
					case "tooltip":
						tooltip = attr.Value
					case "history":
						history = attr.Value
					}
				}
				for index := range hyperlink.Runs {
					hyperlink.Runs[index].Tooltip = tooltip
					hyperlink.Runs[index].History = history
					hyperlink.Runs[index].HyperlinkID = id
					hyperlink.Runs[index].HyperlinkAnchor = anchor
				}
				for _, bookmark := range hyperlink.Bookmarks {
					bookmark.Tooltip = tooltip
					bookmark.History = history
					bookmark.HyperlinkID = id
					bookmark.HyperlinkAnchor = anchor
					bookmark.Offset += paragraph.length()
					paragraph.Bookmarks = append(paragraph.Bookmarks, bookmark)
				}
				paragraph.Runs = append(paragraph.Runs, hyperlink.Runs...)
			case "sdt":
				var x xmlControl
				if e := decoder.DecodeElement(&x, &element); e != nil {
					return e
				}
				var inner xmlParagraph
				if e := xml.Unmarshal([]byte("<w:sdtContent>"+x.Content.Raw+"</w:sdtContent>"), &inner); e != nil {
					return e
				}
				paragraph.Runs = append(paragraph.Runs, xmlRun{Control: x.model()})
				paragraph.Runs = append(paragraph.Runs, inner.Runs...)
				paragraph.Runs = append(paragraph.Runs, xmlRun{ControlEnd: true})
			case "fldSimple":
				var field xmlParagraph
				if err := decoder.DecodeElement(&field, &element); err != nil {
					return err
				}
				begin := &ir.FieldElement{Type: "begin", Simple: true}
				for _, a := range element.Attr {
					switch a.Name.Local {
					case "instr":
						begin.Instruction = a.Value
					case "dirty":
						begin.Dirty = toggleOn(&xmlToggle{Val: a.Value})
					case "fldLock":
						begin.Locked = toggleOn(&xmlToggle{Val: a.Value})
					}
				}
				paragraph.Runs = append(paragraph.Runs, xmlRun{Field: begin})
				paragraph.Runs = append(paragraph.Runs, field.Runs...)
				paragraph.Runs = append(paragraph.Runs, xmlRun{Field: &ir.FieldElement{Type: "end", Simple: true}})
			case "commentRangeStart", "commentRangeEnd":
				var id xmlIDAttr
				if err := decoder.DecodeElement(&id, &element); err != nil {
					return err
				}
				paragraph.Runs = append(paragraph.Runs, xmlRun{Comment: &ir.CommentMarker{Type: element.Name.Local, ID: id.ID}})
			case "bookmarkStart", "bookmarkEnd":
				var bookmark xmlBookmark
				if err := decoder.DecodeElement(&bookmark, &element); err != nil {
					return err
				}
				bookmark.End = element.Name.Local == "bookmarkEnd"
				bookmark.Offset = paragraph.length()
				for i := len(paragraph.Runs) - 1; i >= 0; i-- {
					r := paragraph.Runs[i]
					if len(r.Text)+len(r.Breaks) > 0 {
						break
					}
					if r.NoteReference != nil {
						bookmark.NotesBefore++
					} else if r.Control != nil || r.ControlEnd || r.Field != nil || r.Comment != nil {
						bookmark.MarkersBefore++
					}
				}
				paragraph.Bookmarks = append(paragraph.Bookmarks, bookmark)
			default:
				if err := decoder.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if element.Name.Local == start.Name.Local {
				return nil
			}
		}
	}
}

func (paragraph *xmlParagraph) length() int {
	offset := 0
	for _, run := range paragraph.Runs {
		for _, text := range run.Text {
			offset += len(utf16.Encode([]rune(text.Value)))
		}
		offset += len(run.Breaks)
	}
	return offset
}

type xmlParaProps struct {
	Widow           *xmlToggle       `xml:"widowControl"`
	Mark            *xmlRunProps     `xml:"rPr"`
	Frame           *ir.Frame        `xml:"framePr"`
	Style           *xmlValAttr      `xml:"pStyle"`
	Numbering       *xmlNumPr        `xml:"numPr"`
	Align           *xmlValAttr      `xml:"jc"`
	Spacing         *xmlSpacing      `xml:"spacing"`
	Indent          *xmlIndent       `xml:"ind"`
	Tabs            *xmlTabs         `xml:"tabs"`
	KeepLines       *xmlToggle       `xml:"keepLines"`
	KeepNext        *xmlToggle       `xml:"keepNext"`
	PageBreakBefore *xmlToggle       `xml:"pageBreakBefore"`
	OutlineLevel    *xmlValAttr      `xml:"outlineLvl"`
	Borders         *xmlBorders      `xml:"pBdr"`
	Shading         *xmlShading      `xml:"shd"`
	BiDi            *xmlToggle       `xml:"bidi"`
	Section         *xmlSectionProps `xml:"sectPr"`
}

type xmlNumPr struct {
	Level *xmlValAttr `xml:"ilvl"`
	ID    *xmlValAttr `xml:"numId"`
}

type xmlSpacing struct {
	Before   string `xml:"before,attr"`
	After    string `xml:"after,attr"`
	Line     string `xml:"line,attr"`
	LineRule string `xml:"lineRule,attr"`
}

type xmlIndent struct {
	Start     string `xml:"start,attr"`
	End       string `xml:"end,attr"`
	LeftChars string `xml:"leftChars,attr"`
	Left      string `xml:"left,attr"`
	Right     string `xml:"right,attr"`
	FirstLine string `xml:"firstLine,attr"`
	Hanging   string `xml:"hanging,attr"`
}

type xmlTabs struct {
	Tabs []xmlTab `xml:"tab"`
}

type xmlTab struct {
	Val    string `xml:"val,attr"`
	Pos    string `xml:"pos,attr"`
	Leader string `xml:"leader,attr"`
}

type xmlRun struct {
	TextBox           *ir.LegacyTextBox  `xml:"-"`
	Tooltip, History  string             `xml:"-"`
	Control           *ir.ContentControl `xml:"-"`
	ControlEnd        bool               `xml:"-"`
	Earlier           []xmlRun           `xml:"-"`
	Comment           *ir.CommentMarker  `xml:"-"`
	Symbol            *ir.Symbol         `xml:"-"`
	Change            *ir.Change         `xml:"-"`
	WatermarkImageID  string             `xml:"-"`
	WatermarkImageAlt string             `xml:"-"`
	Watermark         *ir.Watermark      `xml:"-"`
	LegacyDrawing     bool               `xml:"-"`
	Field             *ir.FieldElement   `xml:"-"`
	DrawingOffsets    []int              `xml:"-"`
	Props             *xmlRunProps       `xml:"rPr"`
	Text              []xmlText          `xml:"t"`
	Breaks            []xmlBreak         `xml:"br"`
	Drawings          []xmlDrawing       `xml:"drawing"`
	NoteReference     *xmlIDAttr         `xml:"-"`
	NoteType          string             `xml:"-"`
	NoteMarker        string             `xml:"-"`
	HyperlinkID       string             `xml:"-"`
	HyperlinkAnchor   string             `xml:"-"`
}

type xmlDrawing struct {
	Fallback  *ir.LegacyTextBox    `xml:"-"`
	Alternate bool                 `xml:"-"`
	Inline    *xmlDrawingContainer `xml:"inline"`
	Anchor    *xmlDrawingContainer `xml:"anchor"`
}

type xmlDrawingContainer struct {
	AnchorID       string            `xml:"anchorId,attr"`
	EditID         string            `xml:"editId,attr"`
	Effect         *ir.DrawingEffect `xml:"effectExtent"`
	Simple         xmlDrawingPoint   `xml:"simplePos"`
	Frame          *struct{}         `xml:"cNvGraphicFramePr"`
	DistanceTop    string            `xml:"distT,attr"`
	DistanceBottom string            `xml:"distB,attr"`
	DistanceLeft   string            `xml:"distL,attr"`
	DistanceRight  string            `xml:"distR,attr"`
	Behind         string            `xml:"behindDoc,attr"`
	Overlap        string            `xml:"allowOverlap,attr"`
	InCell         string            `xml:"layoutInCell,attr"`
	ZOrder         uint32            `xml:"relativeHeight,attr"`
	PositionV      *xmlPosition      `xml:"positionV"`
	WrapNone       *struct{}         `xml:"wrapNone"`
	WrapTopBottom  *struct{}         `xml:"wrapTopAndBottom"`
	Extent         *xmlExtent        `xml:"extent"`
	DocPr          *xmlDocPr         `xml:"docPr"`
	PositionH      *xmlPosition      `xml:"positionH"`
	WrapSquare     *xmlDrawingWrap   `xml:"wrapSquare"`
	WrapTight      *xmlDrawingWrap   `xml:"wrapTight"`
	WrapThrough    *xmlDrawingWrap   `xml:"wrapThrough"`
	Graphic        xmlGraphic        `xml:"graphic"`
}

type xmlPosition struct {
	Relative string `xml:"relativeFrom,attr"`
	Offset   string `xml:"posOffset"`
	Align    string `xml:"align"`
}

type xmlDrawingPoint struct {
	X int64 `xml:"x,attr"`
	Y int64 `xml:"y,attr"`
}
type xmlDrawingPolygon struct {
	Edited string            `xml:"edited,attr"`
	Start  xmlDrawingPoint   `xml:"start"`
	Lines  []xmlDrawingPoint `xml:"lineTo"`
}
type xmlDrawingWrap struct {
	Polygon *xmlDrawingPolygon `xml:"wrapPolygon"`
	Text    string             `xml:"wrapText,attr"`
}

type xmlExtent struct {
	CX string `xml:"cx,attr"`
	CY string `xml:"cy,attr"`
}

type xmlDocPr struct {
	ID          string  `xml:"id,attr"`
	Name        string  `xml:"name,attr"`
	Description *string `xml:"descr,attr"`
	Title       *string `xml:"title,attr"`
	Hidden      *string `xml:"hidden,attr"`
}

type xmlGraphic struct {
	Data xmlGraphicData `xml:"graphicData"`
}

type xmlGraphicData struct {
	Shape   *xmlWordShape `xml:"wsp"`
	Picture xmlPicture    `xml:"pic"`
}

type xmlPicture struct {
	Name       xmlDocPr              `xml:"nvPicPr>cNvPr"`
	Properties *xmlPictureProperties `xml:"spPr"`
	BlipFill   xmlBlipFill           `xml:"blipFill"`
}

type xmlPictureProperties struct {
	Transform *xmlPictureTransform `xml:"xfrm"`
}
type xmlPictureTransform struct {
	Extent   *xmlExtent `xml:"ext"`
	Rotation string     `xml:"rot,attr"`
	FlipH    string     `xml:"flipH,attr"`
	FlipV    string     `xml:"flipV,attr"`
}
type xmlCrop struct {
	Left   string `xml:"l,attr"`
	Right  string `xml:"r,attr"`
	Top    string `xml:"t,attr"`
	Bottom string `xml:"b,attr"`
}
type xmlBlipFill struct {
	Crop *xmlCrop `xml:"srcRect"`
	Blip xmlBlip  `xml:"blip"`
}

type xmlBlip struct {
	Compression string      `xml:"cstate,attr"`
	DPI         *xmlValAttr `xml:"extLst>ext>useLocalDpi"`
	Embed       string      `xml:"embed,attr"`
}

type xmlBreak struct {
	Type string `xml:"type,attr"`
}

type xmlText struct {
	Space string `xml:"space,attr"`
	Value string `xml:",chardata"`
}

type xmlRunPropertiesChange struct {
	ID     int          `xml:"id,attr"`
	Author string       `xml:"author,attr"`
	Date   string       `xml:"date,attr"`
	Props  *xmlRunProps `xml:"rPr"`
}

type xmlRunProps struct {
	Vanish         *xmlToggle  `xml:"vanish"`
	NoProof        *xmlToggle  `xml:"noProof"`
	WebHidden      *xmlToggle  `xml:"webHidden"`
	BoldCS         *xmlToggle  `xml:"bCs"`
	ItalicCS       *xmlToggle  `xml:"iCs"`
	SizeCS         *xmlValAttr `xml:"szCs"`
	AlternateFonts *struct {
		Choice   *xmlRunFonts `xml:"Choice>rFonts"`
		Fallback *xmlRunFonts `xml:"Fallback>rFonts"`
	} `xml:"AlternateContent"`
	RTL       *xmlToggle              `xml:"rtl"`
	Change    *xmlRunPropertiesChange `xml:"rPrChange"`
	Shading   *xmlShading             `xml:"shd"`
	Style     *xmlValAttr             `xml:"rStyle"`
	Bold      *xmlToggle              `xml:"b"`
	Italic    *xmlToggle              `xml:"i"`
	Underline *xmlValAttr             `xml:"u"`
	Strike    *xmlToggle              `xml:"strike"`
	SmallCaps *xmlToggle              `xml:"smallCaps"`
	AllCaps   *xmlToggle              `xml:"caps"`
	Vert      *xmlValAttr             `xml:"vertAlign"`
	Size      *xmlValAttr             `xml:"sz"`
	Fonts     *ir.RunFonts            `xml:"rFonts"`
	Color     *xmlValAttr             `xml:"color"`
	Highlight *xmlValAttr             `xml:"highlight"`
	Spacing   *xmlValAttr             `xml:"spacing"`
	Language  *xmlValAttr             `xml:"lang"`
}

type xmlToggle struct {
	Val string `xml:"val,attr"`
}

type xmlValAttr struct {
	Val string `xml:"val,attr"`
}

type xmlIDAttr struct {
	ID string `xml:"id,attr"`
}

type xmlRunFonts struct {
	Hint     string `xml:"hint,attr"`
	CS       string `xml:"cs,attr"`
	ASCII    string `xml:"ascii,attr"`
	HAnsi    string `xml:"hAnsi,attr"`
	EastAsia string `xml:"eastAsia,attr"`
}

// --- table ---

func (c *parseCtx) closeBookmark(id string, blocks []ir.Block, after string) {
	bookmark := c.bookmarks[id]
	if bookmark == nil {
		return
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		if paragraph, ok := blocks[i].(*ir.Paragraph); ok {
			position := &ir.BookmarkPosition{ParagraphID: paragraph.ID, After: after}
			for _, run := range paragraph.Runs {
				position.Offset += len(utf16.Encode([]rune(run.Text)))
				if run.Break != ir.BreakNone {
					position.Offset++
				}
			}
			bookmark.End = position
			return
		}
	}
}

type xmlTable struct {
	Ends  map[int][]string `xml:"-"`
	Props *xmlTblProps     `xml:"tblPr"`
	Grid  *xmlTblGrid      `xml:"tblGrid"`
	Rows  []xmlTableRow    `xml:"tr"`
}

func (table *xmlTable) UnmarshalXML(dec *xml.Decoder, start xml.StartElement) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if el.Name == start.Name {
				return nil
			}
		case xml.StartElement:
			switch el.Name.Local {
			case "tblPr":
				err = dec.DecodeElement(&table.Props, &el)
			case "tblGrid":
				err = dec.DecodeElement(&table.Grid, &el)
			case "tr":
				var row xmlTableRow
				err = dec.DecodeElement(&row, &el)
				table.Rows = append(table.Rows, row)
			case "bookmarkEnd":
				var end xmlBookmark
				err = dec.DecodeElement(&end, &el)
				if table.Ends == nil {
					table.Ends = map[int][]string{}
				}
				table.Ends[len(table.Rows)] = append(table.Ends[len(table.Rows)], end.ID)
			default:
				err = dec.Skip()
			}
			if err != nil {
				return err
			}
		}
	}
}

type xmlTblProps struct {
	CellMargin     *xmlTcMar        `xml:"tblCellMar"`
	PreferredWidth *ir.TableMeasure `xml:"tblW"`
	Indent         *ir.TableMeasure `xml:"tblInd"`
	Look           *xmlTableLook    `xml:"tblLook"`
	RowBandSize    *xmlValAttr      `xml:"tblStyleRowBandSize"`
	ColumnBandSize *xmlValAttr      `xml:"tblStyleColBandSize"`
	Style          *xmlValAttr      `xml:"tblStyle"`
	Align          *xmlValAttr      `xml:"jc"`
	Borders        *xmlBorders      `xml:"tblBorders"`
	Shading        *xmlShading      `xml:"shd"`
}

type xmlTableLook struct {
	Value       string `xml:"val,attr"`
	FirstRow    string `xml:"firstRow,attr"`
	LastRow     string `xml:"lastRow,attr"`
	FirstColumn string `xml:"firstColumn,attr"`
	LastColumn  string `xml:"lastColumn,attr"`
	NoHBand     string `xml:"noHBand,attr"`
	NoVBand     string `xml:"noVBand,attr"`
}

type xmlTblGrid struct {
	Cols []xmlGridCol `xml:"gridCol"`
}

type xmlGridCol struct {
	W string `xml:"w,attr"`
}

type xmlTableRow struct {
	ParaID string         `xml:"paraId,attr"`
	Props  *xmlRowProps   `xml:"trPr"`
	Cells  []xmlTableCell `xml:"tc"`
}

type xmlRowProps struct {
	CantSplit *xmlToggle              `xml:"cantSplit"`
	Insert    *xmlRunPropertiesChange `xml:"ins"`
	Delete    *xmlRunPropertiesChange `xml:"del"`
	Header    *xmlToggle              `xml:"tblHeader"`
	Height    *xmlValAttr             `xml:"trHeight"`
}

type xmlTableCell struct {
	Props   *xmlCellProps `xml:"tcPr"`
	Content string        `xml:",innerxml"`
}

type xmlCellProps struct {
	Width    *xmlCellW   `xml:"tcW"`
	GridSpan *xmlValAttr `xml:"gridSpan"`
	VMerge   *xmlVMerge  `xml:"vMerge"`
	VAlign   *xmlValAttr `xml:"vAlign"`
	Borders  *xmlBorders `xml:"tcBorders"`
	Shading  *xmlShading `xml:"shd"`
	Margin   *xmlTcMar   `xml:"tcMar"`
}

type xmlCellW struct {
	W    string `xml:"w,attr"`
	Type string `xml:"type,attr"`
}

type xmlVMerge struct {
	Val string `xml:"val,attr"` // "restart" or absent (= continue)
}

type xmlBorders struct {
	Top     *xmlBorder `xml:"top"`
	Bottom  *xmlBorder `xml:"bottom"`
	Left    *xmlBorder `xml:"left"`
	Right   *xmlBorder `xml:"right"`
	InsideH *xmlBorder `xml:"insideH"`
	InsideV *xmlBorder `xml:"insideV"`
}

type xmlBorder struct {
	Space string `xml:"space,attr"`
	Val   string `xml:"val,attr"`
	Sz    string `xml:"sz,attr"` // eighths of a point
	Color string `xml:"color,attr"`
}

type xmlShading struct {
	Fill  string `xml:"fill,attr"`
	Color string `xml:"color,attr"`
	Val   string `xml:"val,attr"`
}

type xmlTcMar struct {
	Top    *xmlMarEdge `xml:"top"`
	Bottom *xmlMarEdge `xml:"bottom"`
	Left   *xmlMarEdge `xml:"left"`
	Right  *xmlMarEdge `xml:"right"`
}

type xmlMarEdge struct {
	W string `xml:"w,attr"`
}

type xmlSectionProps struct {
	PageNumber     *ir.PageNumber   `xml:"pgNumType"`
	Grid           *ir.DocumentGrid `xml:"docGrid"`
	FormProtection xmlValAttr       `xml:"formProt"`
	TextDirection  xmlValAttr       `xml:"textDirection"`
	Printer        xmlIDAttr        `xml:"printerSettings"`
	BiDi           *xmlToggle       `xml:"bidi"`
	EndnoteFormat  *xmlValAttr      `xml:"endnotePr>numFmt"`
	TitlePage      *xmlValAttr      `xml:"titlePg"`
	Break          *xmlValAttr      `xml:"type"`
	Columns        *xmlColumns      `xml:"cols"`
	Size           *xmlPageSize     `xml:"pgSz"`
	Margins        *xmlPageMargins  `xml:"pgMar"`
	Headers        []xmlSectionRef  `xml:"headerReference"`
	Footers        []xmlSectionRef  `xml:"footerReference"`
}

type xmlColumns struct {
	Count   int         `xml:"num,attr"`
	Space   string      `xml:"space,attr"`
	Columns []xmlColumn `xml:"col"`
}
type xmlColumn struct {
	Width string `xml:"w,attr"`
	Space string `xml:"space,attr"`
}

type xmlSectionRef struct {
	Type string `xml:"type,attr"`
	ID   string `xml:"id,attr"`
}

type xmlPageSize struct {
	Code        string `xml:"code,attr"`
	Width       string `xml:"w,attr"`
	Height      string `xml:"h,attr"`
	Orientation string `xml:"orient,attr"`
}

type xmlPageMargins struct {
	Header string `xml:"header,attr"`
	Footer string `xml:"footer,attr"`
	Gutter string `xml:"gutter,attr"`
	Top    string `xml:"top,attr"`
	Right  string `xml:"right,attr"`
	Bottom string `xml:"bottom,attr"`
	Left   string `xml:"left,attr"`
}

type imageResource struct {
	Data   []byte
	Format ir.ImageFormat
}

// ---------------------------------------------------------------------------
// Parsing
// ---------------------------------------------------------------------------

// parseDocument reads document.xml and appends a populated Section to doc.
// Body children (w:p, w:tbl) are handled in order; unknown elements skipped.
const wNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

func parseDocument(xmlBytes []byte, doc *ir.Document, images map[string]imageResource, hyperlinks map[string]string, headers, footers map[string]*ir.HeaderFooter, styleNumbering map[string]*ir.NumberingRef, notes map[string]map[string]ir.Footnote) error {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	if err := advanceToNS(dec, wNS, "document"); err != nil {
		return fmt.Errorf("ooxml: could not find <w:document>: %w", err)
	}
	if err := advanceToNS(dec, wNS, "body"); err != nil {
		return fmt.Errorf("ooxml: could not find <w:body>: %w", err)
	}

	section := ir.Section{Properties: ir.NewDocument().Sections[0].Properties}
	ctx := &parseCtx{section: &section, images: images, hyperlinks: hyperlinks, headers: headers, footers: footers, styleNumbering: styleNumbering, notes: notes}
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("ooxml: read body: %w", err)
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "bookmarkEnd":
				var end xmlBookmark
				if err := dec.DecodeElement(&end, &element); err != nil {
					return err
				}
				ctx.closeBookmark(end.ID, section.Blocks, "paragraph")
			case "p":
				var paragraph xmlParagraph
				if err := dec.DecodeElement(&paragraph, &element); err != nil {
					return err
				}
				section.Blocks = append(section.Blocks, convertParagraphBlocks(paragraph, ctx)...)
				if paragraph.Props != nil && paragraph.Props.Section != nil {
					applySectionProps(&section, paragraph.Props.Section, ctx)
					doc.Sections = append(doc.Sections, section)
					section = ir.Section{Properties: section.Properties}
					ctx.section = &section
				}
			case "tbl":
				var table xmlTable
				if err := dec.DecodeElement(&table, &element); err != nil {
					return err
				}
				section.Blocks = append(section.Blocks, convertTable(table, ctx))
			case "sectPr":
				var properties xmlSectionProps
				if err := dec.DecodeElement(&properties, &element); err != nil {
					return err
				}
				applySectionProps(&section, &properties, ctx)
			case "sdt":
				if err := parseControl(dec, element, &section.Blocks, ctx); err != nil {
					return err
				}
			case "sdtContent", "customXml", "ins":
				if err := parseBlocks(dec, element.Name.Local, &section.Blocks, ctx); err != nil {
					return err
				}
			default:
				if err := dec.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if element.Name.Local == "body" {
				doc.Sections = append(doc.Sections, section)
				return ctx.cellError
			}
		}
	}
	doc.Sections = append(doc.Sections, section)
	return nil
}

// parseCtx carries counters used for block ID generation.
type parseCtx struct {
	cellError      error
	paraSeq        int
	tableSeq       int
	imageSeq       int
	section        *ir.Section
	images         map[string]imageResource
	hyperlinks     map[string]string
	headers        map[string]*ir.HeaderFooter
	footers        map[string]*ir.HeaderFooter
	styleNumbering map[string]*ir.NumberingRef
	notes          map[string]map[string]ir.Footnote
	idPrefix       string
	bookmarks      map[string]*ir.Bookmark
}

func (c *parseCtx) nextParaID() string {
	c.paraSeq++
	return fmt.Sprintf("%sp%d", c.idPrefix, c.paraSeq)
}
func (c *parseCtx) nextTableID() string {
	c.tableSeq++
	return fmt.Sprintf("t%d", c.tableSeq)
}

func (c *parseCtx) nextImageID() string {
	c.imageSeq++
	return fmt.Sprintf("image%d", c.imageSeq)
}

// advanceToNS consumes tokens until a StartElement with the given namespace
// and local name is seen. An empty ns matches any namespace.
func advanceToNS(dec *xml.Decoder, ns, local string) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("ooxml: no <%s>: %w", local, err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == local {
			if ns == "" || se.Name.Space == ns {
				return nil
			}
		}
	}
}

// parseBlocks walks children of the current element, emitting IR blocks.
// `parentLocal` is the local name of the element whose children we consume;
// we stop at its matching end token.
func parseBlocks(dec *xml.Decoder, parentLocal string, blocks *[]ir.Block, ctx *parseCtx) error {
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("ooxml: read %s children: %w", parentLocal, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				var xp xmlParagraph
				if err := dec.DecodeElement(&xp, &t); err != nil {
					return err
				}
				*blocks = append(*blocks, convertParagraphBlocks(xp, ctx)...)
			case "tbl":
				var xt xmlTable
				if err := dec.DecodeElement(&xt, &t); err != nil {
					return err
				}
				*blocks = append(*blocks, convertTable(xt, ctx))
			case "sectPr":
				var properties xmlSectionProps
				if err := dec.DecodeElement(&properties, &t); err != nil {
					return err
				}
				applySectionProps(ctx.section, &properties, ctx)
			case "sdt":
				if err := parseControl(dec, t, blocks, ctx); err != nil {
					return err
				}
			case "sdtContent", "customXml", "ins":
				if err := parseBlocks(dec, t.Name.Local, blocks, ctx); err != nil {
					return err
				}
			default:
				if err := dec.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if t.Name.Local == parentLocal {
				return ctx.cellError
			}
		}
	}
}

func applySectionProps(section *ir.Section, properties *xmlSectionProps, context *parseCtx) {
	if section == nil || properties == nil {
		return
	}
	section.Properties.PageNumber = properties.PageNumber
	section.Properties.Grid = properties.Grid
	section.Properties.FormProtection = properties.FormProtection.Val
	section.Properties.TextDirection = properties.TextDirection.Val
	section.Properties.EqualColumns = nil
	section.Properties.BiDi = nil
	if properties.BiDi != nil {
		value := toggleOn(properties.BiDi)
		section.Properties.BiDi = &value
	}
	section.Properties.Printer = properties.Printer.ID
	section.Properties.EndnoteFormat = ""
	if properties.EndnoteFormat != nil {
		section.Properties.EndnoteFormat = properties.EndnoteFormat.Val
	}
	differentFirst := properties.TitlePage != nil && properties.TitlePage.Val != "0" && properties.TitlePage.Val != "false" && properties.TitlePage.Val != "off"
	section.Properties.DifferentFirstPage = &differentFirst
	if properties.Break != nil {
		section.Break = properties.Break.Val
	}
	section.Properties.ImplicitSize = properties.Size == nil
	if properties.Size != nil {
		section.Properties.PaperCode = properties.Size.Code
		section.Properties.Orientation = ir.Portrait
		section.Properties.Width = twipAttr(properties.Size.Width)
		section.Properties.Height = twipAttr(properties.Size.Height)
		if properties.Size.Orientation == "landscape" {
			section.Properties.Orientation = ir.Landscape
		}
	}
	if properties.Margins != nil {
		section.Properties.HeaderDistance, section.Properties.FooterDistance = nil, nil
		if properties.Margins.Header != "" {
			value := twipAttr(properties.Margins.Header)
			section.Properties.HeaderDistance = &value
		}
		if properties.Margins.Footer != "" {
			value := twipAttr(properties.Margins.Footer)
			section.Properties.FooterDistance = &value
		}
		section.Properties.Gutter = twipAttr(properties.Margins.Gutter)
		section.Properties.MarginTop = twipAttr(properties.Margins.Top)
		section.Properties.MarginRight = twipAttr(properties.Margins.Right)
		section.Properties.MarginBottom = twipAttr(properties.Margins.Bottom)
		section.Properties.MarginLeft = twipAttr(properties.Margins.Left)
	}
	if properties.Columns != nil {
		section.Columns = nil
		for _, column := range properties.Columns.Columns {
			section.Columns = append(section.Columns, ir.Column{Width: twipAttr(column.Width), Spacing: twipAttr(column.Space)})
		}
		if len(section.Columns) == 0 {
			section.Properties.EqualColumns = &ir.EqualColumns{Count: properties.Columns.Count, Space: properties.Columns.Space}
		}
		if len(section.Columns) == 0 && properties.Columns.Count > 1 {
			gap := twipAttr(properties.Columns.Space)
			count := properties.Columns.Count
			width := (section.Properties.Width - section.Properties.MarginLeft - section.Properties.MarginRight - section.Properties.Gutter - float64(count-1)*gap) / float64(count)
			section.Properties.EqualColumns.Width = width
			section.Properties.EqualColumns.Spacing = gap
			for i := 0; i < count; i++ {
				section.Columns = append(section.Columns, ir.Column{Width: width, Spacing: gap})
			}
		}
	}
	section.Headers = otherHeaderFooters(properties.Headers, context.headers)
	section.Footers = otherHeaderFooters(properties.Footers, context.footers)
	section.Header = preferredHeaderFooter(properties.Headers, context.headers)
	section.Footer = preferredHeaderFooter(properties.Footers, context.footers)
}

func otherHeaderFooters(references []xmlSectionRef, parts map[string]*ir.HeaderFooter) []*ir.HeaderFooter {
	preferred := preferredHeaderFooter(references, parts)
	var result []*ir.HeaderFooter
	for _, reference := range references {
		current := preferredHeaderFooter([]xmlSectionRef{reference}, parts)
		if current != nil && (preferred == nil || current.Type != preferred.Type) {
			result = append(result, current)
		}
	}
	return result
}

func preferredHeaderFooter(references []xmlSectionRef, parts map[string]*ir.HeaderFooter) *ir.HeaderFooter {
	for _, preferred := range []string{"default", "first", "even"} {
		for _, reference := range references {
			if reference.Type == preferred && parts[reference.ID] != nil {
				value := *parts[reference.ID]
				switch preferred {
				case "first":
					value.Type = ir.HeaderFooterFirst
				case "even":
					value.Type = ir.HeaderFooterEven
				default:
					value.Type = ir.HeaderFooterDefault
				}
				return &value
			}
		}
	}
	return nil
}

func parseHeaderFooter(content []byte, root string, partType ir.HeaderFooterType, resources ...*parseCtx) (*ir.HeaderFooter, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	if err := advanceToNS(decoder, wNS, root); err != nil {
		return nil, err
	}
	value := &ir.HeaderFooter{Type: partType}
	context := &parseCtx{}
	if len(resources) > 0 {
		context = resources[0]
	}
	if err := parseBlocks(decoder, root, &value.Blocks, context); err != nil {
		return nil, err
	}
	return value, nil
}

func convertParagraph(xp xmlParagraph, id string, context *parseCtx) *ir.Paragraph {
	p := &ir.Paragraph{ID: id, ParaID: xp.ParaID}
	if xp.Props != nil {
		p.Mark = runFormatting(xp.Props.Mark)
		p.Frame = xp.Props.Frame
		if xp.Props.Style != nil {
			p.Style = xp.Props.Style.Val
		}
		if xp.Props.Numbering != nil && xp.Props.Numbering.ID != nil {
			level := 0
			if xp.Props.Numbering.Level != nil {
				level, _ = strconv.Atoi(xp.Props.Numbering.Level.Val)
			}
			p.Numbering = &ir.NumberingRef{ID: xp.Props.Numbering.ID.Val, Level: level}
		}
		applyParaProps(&p.Para, xp.Props)
	}
	if p.Numbering == nil && p.Style != "" && context.styleNumbering[p.Style] != nil {
		value := *context.styleNumbering[p.Style]
		value.Inherited = true
		p.Numbering = &value
	}
	offset, markers := 0, 0
	for _, xr := range xp.Runs {
		run := convertRun(xr, context)
		if xr.NoteReference != nil {
			if note, ok := context.notes[xr.NoteType][xr.NoteReference.ID]; ok {
				position := offset
				note.Offset = &position
				reference := run
				reference.MarkersBefore = markers
				reference.Text = ""
				reference.Break = ir.BreakNone
				note.Reference = &reference
				if xr.NoteType == "endnote" {
					p.Endnotes = append(p.Endnotes, note)
				} else {
					p.Footnotes = append(p.Footnotes, note)
				}
				if run.Text == "" && run.Break == ir.BreakNone {
					continue
				}
			}
		}
		if run.Text != "" || run.Break != ir.BreakNone {
			markers = 0
		} else if run.Control != nil || run.ControlEnd || run.Field != nil || run.Comment != nil {
			markers++
		}
		p.Runs = append(p.Runs, run)
		offset += len(utf16.Encode([]rune(run.Text)))
		if run.Break != ir.BreakNone {
			offset++
		}
	}
	return p
}

func convertParagraphBlocks(paragraph xmlParagraph, context *parseCtx) []ir.Block {
	blocks := make([]ir.Block, 0, 1)
	count := 0
	for _, run := range paragraph.Runs {
		count += len(run.Drawings)
	}
	if len(paragraph.Bookmarks) > 0 || paragraph.Props != nil || paragraphHasText(paragraph) || count != 1 {
		blocks = append(blocks, convertParagraph(paragraph, context.nextParaID(), context))
	}
	offset := 0
	for _, run := range paragraph.Runs {
		for drawingIndex, drawing := range run.Drawings {
			drawingOffset := offset
			if drawingIndex < len(run.DrawingOffsets) {
				drawingOffset += run.DrawingOffsets[drawingIndex]
			}
			if shape := convertShape(drawing, context); shape != nil {
				shape.Anchor.Formatting = runFormatting(run.Props)
				if len(blocks) == 0 {
					shape.Drawing.ParaID = paragraph.ParaID
				}
				if len(blocks) > 0 {
					if paragraph, ok := blocks[0].(*ir.Paragraph); ok {
						shape.Anchor.ParagraphID = paragraph.ID
						shape.Anchor.Offset = drawingOffset
					}
				}
				blocks = append(blocks, shape)
			}
			if image := convertDrawing(drawing, context); image != nil {
				image.Anchor.Formatting = runFormatting(run.Props)
				if len(blocks) == 0 {
					image.Drawing.ParaID = paragraph.ParaID
				}
				if len(blocks) > 0 {
					if p, ok := blocks[0].(*ir.Paragraph); ok {
						image.Anchor.ParagraphID = p.ID
						image.Anchor.Offset = drawingOffset
					}
				}
				blocks = append(blocks, image)
			}
		}
		for _, text := range run.Text {
			offset += len(utf16.Encode([]rune(text.Value)))
		}
		if len(run.Breaks) > 0 {
			offset++
		}
	}
	if context.bookmarks == nil {
		context.bookmarks = make(map[string]*ir.Bookmark)
	}
	var paragraphID string
	if len(blocks) > 0 {
		if value, ok := blocks[0].(*ir.Paragraph); ok {
			paragraphID = value.ID
		}
	}
	for _, bookmark := range paragraph.Bookmarks {
		position := &ir.BookmarkPosition{ParagraphID: paragraphID, MarkersBefore: bookmark.MarkersBefore, NotesBefore: bookmark.NotesBefore, Offset: bookmark.Offset}
		if bookmark.HyperlinkID != "" || bookmark.HyperlinkAnchor != "" {
			position.Hyperlink = convertRun(xmlRun{Tooltip: bookmark.Tooltip, History: bookmark.History, HyperlinkID: bookmark.HyperlinkID, HyperlinkAnchor: bookmark.HyperlinkAnchor}, context).Hyperlink
		}
		if bookmark.End {
			if opened := context.bookmarks[bookmark.ID]; opened != nil {
				opened.End = position
			}
			continue
		}
		if bookmark.Name != "" {
			value := &ir.Bookmark{ID: bookmark.ID, Name: bookmark.Name, Start: position}
			context.bookmarks[bookmark.ID] = value
			blocks = append(blocks, value)
		}
	}
	return blocks
}

func paragraphHasText(paragraph xmlParagraph) bool {
	for _, run := range paragraph.Runs {
		if len(run.Text) > 0 || len(run.Breaks) > 0 || run.NoteReference != nil || run.Comment != nil || run.Symbol != nil || run.Field != nil {
			return true
		}
	}
	return false
}

func convertDrawing(drawing xmlDrawing, context *parseCtx) *ir.Image {
	container := drawing.Inline
	float := ir.FloatNone
	if container == nil {
		container = drawing.Anchor
		float = drawingFloat(container)
	}
	if container == nil {
		return nil
	}
	resource, ok := context.images[container.Graphic.Data.Picture.BlipFill.Blip.Embed]
	if !ok {
		return nil
	}
	image := &ir.Image{Drawing: drawingProperties(container), ID: context.nextImageID(), Data: resource.Data, Format: resource.Format, Float: float, Anchor: drawingAnchor(drawing, container)}
	if container.DocPr != nil {
		if container.DocPr.Description != nil {
			image.Alt = *container.DocPr.Description
		} else {
			image.Alt = container.DocPr.Name
		}
	}
	if container.Extent != nil {
		image.Width = emuAttr(container.Extent.CX)
		image.Height = emuAttr(container.Extent.CY)
	}
	return image
}

func drawingFloat(container *xmlDrawingContainer) ir.FloatMode {
	if container.PositionH != nil {
		switch container.PositionH.Align {
		case "right", "outside":
			return ir.FloatRight
		case "left", "inside":
			return ir.FloatLeft
		}
	}
	for _, wrap := range []*xmlDrawingWrap{container.WrapSquare, container.WrapTight, container.WrapThrough} {
		if wrap == nil {
			continue
		}
		switch wrap.Text {
		case "right":
			return ir.FloatRight
		case "left":
			return ir.FloatLeft
		}
	}
	return ir.FloatLeft
}

func runFormatting(props *xmlRunProps) *ir.RunFormatting {
	if props == nil {
		return nil
	}
	var format ir.RunFormatting
	if props.Style != nil {
		format.Style = props.Style.Val
	}
	applyRunProps(&format.Attrs, props)
	if format == (ir.RunFormatting{}) {
		return nil
	}
	return &format
}
func convertRun(xr xmlRun, context *parseCtx) ir.Run {
	var run ir.Run
	run.Control, run.ControlEnd = xr.Control, xr.ControlEnd
	run.Comment = xr.Comment
	run.NoteMarker = xr.NoteMarker
	run.Symbol = xr.Symbol
	run.Change = xr.Change
	run.Field = xr.Field
	run.Watermark, run.LegacyDrawing = xr.Watermark, xr.LegacyDrawing
	if run.Watermark != nil && xr.WatermarkImageID != "" {
		if image, ok := context.images[xr.WatermarkImageID]; ok {
			run.Watermark.Image = &ir.Image{Data: image.Data, Format: image.Format, Width: run.Watermark.Width, Height: run.Watermark.Height, Alt: xr.WatermarkImageAlt}
		} else {
			run.LegacyDrawing = true
		}
	}
	var text strings.Builder
	for _, t := range xr.Text {
		text.WriteString(t.Value)
	}
	run.Text = text.String()
	if len(xr.Breaks) > 0 {
		run.Break = breakTypeFromVal(xr.Breaks[len(xr.Breaks)-1].Type)
	}
	if xr.Props != nil {
		applyRunProps(&run.Attrs, xr.Props)
		if change := xr.Props.Change; change != nil {
			previous := ir.RunAttrs{}
			previousStyle := ""
			if change.Props != nil {
				applyRunProps(&previous, change.Props)
				if change.Props.Style != nil {
					previousStyle = change.Props.Style.Val
				}
			}
			run.Change = &ir.Change{ID: change.ID, Type: "format", Author: change.Author, Date: change.Date, Previous: &previous, PreviousStyle: previousStyle}
		}
		if xr.Props.Style != nil {
			run.Style = xr.Props.Style.Val
		}
	}
	if xr.HyperlinkID != "" {
		if target := context.hyperlinks[xr.HyperlinkID]; target != "" {
			run.Hyperlink = &ir.Hyperlink{URL: target, Tooltip: xr.Tooltip, History: xr.History}
		}
	} else if xr.HyperlinkAnchor != "" {
		run.Hyperlink = &ir.Hyperlink{Bookmark: xr.HyperlinkAnchor, Tooltip: xr.Tooltip, History: xr.History}
	}
	return run
}

func toggleOn(t *xmlToggle) bool {
	if t == nil {
		return false
	}
	switch t.Val {
	case "", "1", "true", "on":
		return true
	}
	return false
}

func applyRunProps(a *ir.RunAttrs, p *xmlRunProps) {
	for _, item := range []struct {
		src *xmlToggle
		dst **bool
	}{{p.Vanish, &a.Vanish}, {p.NoProof, &a.NoProof}, {p.WebHidden, &a.WebHidden}, {p.BoldCS, &a.BoldCS}, {p.ItalicCS, &a.ItalicCS}} {
		if item.src != nil {
			value := toggleOn(item.src)
			*item.dst = &value
		}
	}
	if p.SizeCS != nil {
		a.SizeCS = p.SizeCS.Val
	}
	if fonts := p.AlternateFonts; fonts != nil && fonts.Fallback != nil {
		f := fonts.Fallback
		a.SymbolFonts = &ir.SymbolFonts{ASCII: f.ASCII, HAnsi: f.HAnsi, EastAsia: f.EastAsia, CS: f.CS}
		if fonts.Choice != nil {
			a.SymbolFonts.Hint = fonts.Choice.Hint
		}
	}
	if p.RTL != nil {
		value := toggleOn(p.RTL)
		a.RTL = &value
	}
	if p.Shading != nil {
		a.ShadingForeground = ir.Color{None: true}
		if color, ok := parseHexColor(p.Shading.Color); ok {
			a.ShadingForeground = color
		}
		a.ShadingPattern = p.Shading.Val
		if a.ShadingPattern == "" {
			a.ShadingPattern = "clear"
		}
		if color, ok := parseHexColor(p.Shading.Fill); ok {
			a.Shading = color
		} else if p.Shading.Fill == "auto" {
			a.Shading = ir.Color{None: true}
		}
	}
	if p.Bold != nil {
		a.SetBold(toggleOn(p.Bold))
	}
	if p.Italic != nil {
		a.SetItalic(toggleOn(p.Italic))
	}
	if p.Underline != nil {
		a.SetUnderline(underlineFromVal(p.Underline.Val))
	}
	if p.Strike != nil {
		a.SetStrike(toggleOn(p.Strike))
	}
	if p.SmallCaps != nil {
		a.SetSmallCaps(toggleOn(p.SmallCaps))
	}
	if p.AllCaps != nil {
		a.SetAllCaps(toggleOn(p.AllCaps))
	}
	if p.Vert != nil {
		a.SetBaseline(baselineFromVal(p.Vert.Val))
	}
	if p.Size != nil {
		if hp, err := strconv.ParseFloat(p.Size.Val, 64); err == nil {
			a.FontSize = units.HalfPointsToPoints(hp)
		}
	}
	if p.Fonts != nil {
		switch {
		case p.Fonts.ASCII != "":
			a.FontName = p.Fonts.ASCII
		case p.Fonts.HAnsi != "":
			a.FontName = p.Fonts.HAnsi
		case p.Fonts.EastAsia != "":
			a.FontName = p.Fonts.EastAsia
		}
		if *p.Fonts != (ir.RunFonts{ASCII: a.FontName, HAnsi: a.FontName}) {
			a.Fonts = p.Fonts
		}
	}
	if p.Color != nil && p.Color.Val != "" && p.Color.Val != "auto" {
		if c, ok := parseHexColor(p.Color.Val); ok {
			a.SetColor(c)
		}
	}
	if p.Highlight != nil && p.Highlight.Val != "" {
		a.Highlight = highlightFromName(p.Highlight.Val)
		if p.Highlight.Val == "none" {
			a.Highlight = ir.Color{None: true}
		}
	}
	if p.Spacing != nil {
		if twentieths, err := strconv.ParseFloat(p.Spacing.Val, 64); err == nil {
			a.SetTracking(twentieths / 20)
		}
	}
	if p.Language != nil {
		a.Language = p.Language.Val
	}
}

func applyParaProps(a *ir.ParaAttrs, p *xmlParaProps) {
	if p.Align != nil {
		a.SetAlignment(alignFromVal(p.Align.Val))
		a.LogicalAlignment = p.Align.Val == "start" || p.Align.Val == "end"
	}
	if p.Spacing != nil {
		a.Spacing.Omitted = omitted(p.Spacing.Before, p.Spacing.After, p.Spacing.Line, p.Spacing.LineRule)
		a.Spacing.Before = twipAttr(p.Spacing.Before)
		a.Spacing.After = twipAttr(p.Spacing.After)
		a.Spacing.Line = twipAttr(p.Spacing.Line)
		a.Spacing.LineRule = lineRuleFromVal(p.Spacing.LineRule)
		a.SetSpacing(a.Spacing)
	}
	if p.Indent != nil {
		a.Indent.LeftChars = p.Indent.LeftChars
		left, right := p.Indent.Left, p.Indent.Right
		if p.Indent.Start != "" || p.Indent.End != "" {
			left, right = p.Indent.Start, p.Indent.End
			a.Indent.Logical = true
		}
		a.Indent.Omitted = omitted(left, right, p.Indent.FirstLine, p.Indent.Hanging)
		a.Indent.Left = twipAttr(left)
		a.Indent.Right = twipAttr(right)
		a.Indent.FirstLine = twipAttr(p.Indent.FirstLine)
		a.Indent.Hanging = twipAttr(p.Indent.Hanging)
		a.SetIndent(a.Indent)
	}
	if p.Tabs != nil {
		for _, t := range p.Tabs.Tabs {
			a.TabStops = append(a.TabStops, ir.TabStop{
				Position:  twipAttr(t.Pos),
				Alignment: tabAlignFromVal(t.Val),
				Leader:    tabLeaderFromVal(t.Leader),
			})
		}
	}
	if p.Widow != nil {
		v := toggleOn(p.Widow)
		a.WidowControl = &v
	}
	if p.KeepLines != nil {
		a.SetKeepTogether(toggleOn(p.KeepLines))
	}
	if p.KeepNext != nil {
		a.SetKeepWithNext(toggleOn(p.KeepNext))
	}
	if p.PageBreakBefore != nil {
		a.SetPageBreakBefore(toggleOn(p.PageBreakBefore))
	}
	if p.OutlineLevel != nil {
		if level, err := strconv.Atoi(p.OutlineLevel.Val); err == nil {
			a.SetOutlineLevel(level)
		}
	}
	if p.Borders != nil {
		a.Borders.Top = borderFrom(p.Borders.Top)
		a.Borders.Bottom = borderFrom(p.Borders.Bottom)
		a.Borders.Left = borderFrom(p.Borders.Left)
		a.Borders.Right = borderFrom(p.Borders.Right)
	}
	if p.Shading != nil {
		if color, ok := parseHexColor(p.Shading.Fill); ok {
			a.Shading = color
		}
	}
	if p.BiDi != nil {
		a.SetBiDi(toggleOn(p.BiDi))
	}
}

// --- table conversion ---

func convertTable(xt xmlTable, ctx *parseCtx) *ir.Table {
	tbl := &ir.Table{ID: ctx.nextTableID()}
	if xt.Props != nil {
		applyTableProps(tbl, xt.Props)
	}
	if xt.Grid != nil {
		for _, c := range xt.Grid.Cols {
			tbl.ColumnWidths = append(tbl.ColumnWidths, twipAttr(c.W))
		}
	}
	for _, xr := range xt.Rows {
		row := ir.TableRow{ParaID: xr.ParaID}
		if xr.Props != nil {
			if change := xr.Props.Insert; change != nil {
				row.Change = &ir.Change{ID: change.ID, Type: "insert", Author: change.Author, Date: change.Date}
			}
			if change := xr.Props.Delete; change != nil {
				row.Change = &ir.Change{ID: change.ID, Type: "delete", Author: change.Author, Date: change.Date}
			}
			if xr.Props.CantSplit != nil {
				v := toggleOn(xr.Props.CantSplit)
				row.CantSplit = &v
			}
			if toggleOn(xr.Props.Header) {
				row.IsHeader = true
			}
			if xr.Props.Height != nil && xr.Props.Height.Val != "" {
				h := twipAttr(xr.Props.Height.Val)
				row.Height = &h
			}
		}
		for _, xc := range xr.Cells {
			row.Cells = append(row.Cells, convertCell(xc, ctx))
		}
		tbl.Rows = append(tbl.Rows, row)
		if len(row.Cells) > 0 {
			for _, id := range xt.Ends[len(tbl.Rows)] {
				ctx.closeBookmark(id, row.Cells[len(row.Cells)-1].Blocks, "row")
			}
		}
	}
	applyRowSpans(tbl, xt.Rows)
	return tbl
}

// applyRowSpans fills RowSpan on origin cells (vMerge="restart") by counting
// subsequent rows where the same grid column continues the merge. Grid column
// is computed by summing gridSpan values left of each cell, so rows with mixed
// column spans are handled correctly.
func applyRowSpans(tbl *ir.Table, rows []xmlTableRow) {
	gridCol := func(row, cellIdx int) int {
		col := 0
		for c := 0; c < cellIdx && c < len(rows[row].Cells); c++ {
			span := cellGridSpan(rows[row].Cells[c])
			col += span
		}
		return col
	}

	verticalMergeType := func(c xmlTableCell) string {
		if c.Props == nil || c.Props.VMerge == nil {
			return ""
		}
		if c.Props.VMerge.Val == "" {
			return "continue"
		}
		return c.Props.VMerge.Val
	}

	// Build a map from grid column → cell index for each row.
	cellAtGridCol := func(row, targetCol int) (int, bool) {
		col := 0
		for c := range rows[row].Cells {
			if col == targetCol {
				return c, true
			}
			col += cellGridSpan(rows[row].Cells[c])
			if col > targetCol {
				return 0, false
			}
		}
		return 0, false
	}

	for i := range rows {
		for j := range rows[i].Cells {
			if verticalMergeType(rows[i].Cells[j]) != "restart" {
				continue
			}
			col := gridCol(i, j)
			span := 1
			for k := i + 1; k < len(rows); k++ {
				ci, ok := cellAtGridCol(k, col)
				if !ok || verticalMergeType(rows[k].Cells[ci]) != "continue" {
					break
				}
				span++
			}
			tbl.Rows[i].Cells[j].RowSpan = span
		}
	}
}

func cellGridSpan(c xmlTableCell) int {
	if c.Props != nil && c.Props.GridSpan != nil {
		if n, err := strconv.Atoi(c.Props.GridSpan.Val); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

func applyTableProps(t *ir.Table, p *xmlTblProps) {
	if p.CellMargin != nil {
		t.CellMargin = padFromTcMar(p.CellMargin)
	}
	t.PreferredWidth = p.PreferredWidth
	t.Indent = p.Indent
	if p.Look != nil {
		t.ExplicitLook = p.Look.FirstRow != ""
		parsed, _ := strconv.ParseUint(p.Look.Value, 16, 16)
		value := uint16(parsed)
		for _, option := range []struct {
			value string
			bit   uint16
		}{{p.Look.FirstRow, 0x20}, {p.Look.LastRow, 0x40}, {p.Look.FirstColumn, 0x80}, {p.Look.LastColumn, 0x100}, {p.Look.NoHBand, 0x200}, {p.Look.NoVBand, 0x400}} {
			if option.value == "" {
				continue
			}
			if option.value == "1" || option.value == "true" || option.value == "on" {
				value |= option.bit
			} else {
				value &^= option.bit
			}
		}
		t.Look = &value
	}
	if p.Style != nil {
		t.Style = p.Style.Val
	}
	if p.Align != nil {
		t.Align = alignFromVal(p.Align.Val)
		t.ExplicitLeft = p.Align.Val == "left"
	}
	if p.Borders != nil {
		t.Borders.Top = borderFrom(p.Borders.Top)
		t.Borders.Bottom = borderFrom(p.Borders.Bottom)
		t.Borders.Left = borderFrom(p.Borders.Left)
		t.Borders.Right = borderFrom(p.Borders.Right)
		t.Borders.InsideH = borderFrom(p.Borders.InsideH)
		t.Borders.InsideV = borderFrom(p.Borders.InsideV)
	}
	if p.Shading != nil {
		if c, ok := parseHexColor(p.Shading.Fill); ok {
			t.Shading = c
		}
	}
}

func convertCell(xc xmlTableCell, ctx *parseCtx) ir.TableCell {
	cell := ir.TableCell{ColSpan: 1, RowSpan: 1}
	if xc.Props != nil {
		applyCellProps(&cell, xc.Props)
	}
	decoder := xml.NewDecoder(strings.NewReader(`<w:tc xmlns:w="` + wNS + `">` + xc.Content + "</w:tc>"))
	if err := advanceToNS(decoder, wNS, "tc"); err != nil {
		ctx.cellError = err
	} else if err := parseBlocks(decoder, "tc", &cell.Blocks, ctx); err != nil {
		ctx.cellError = err
	}
	return cell
}

func applyCellProps(c *ir.TableCell, p *xmlCellProps) {
	if p.Width != nil {
		c.Width = twipAttr(p.Width.W)
	}
	if p.GridSpan != nil {
		if n, err := strconv.Atoi(p.GridSpan.Val); err == nil && n > 0 {
			c.ColSpan = n
		}
	}
	if p.VAlign != nil {
		c.VAlign = vAlignFromVal(p.VAlign.Val)
	}
	if p.Borders != nil {
		c.Borders.InsideH = borderFrom(p.Borders.InsideH)
		c.Borders.InsideV = borderFrom(p.Borders.InsideV)
		c.Borders.Top = borderFrom(p.Borders.Top)
		c.Borders.Bottom = borderFrom(p.Borders.Bottom)
		c.Borders.Left = borderFrom(p.Borders.Left)
		c.Borders.Right = borderFrom(p.Borders.Right)
	}
	if p.Shading != nil {
		if col, ok := parseHexColor(p.Shading.Fill); ok {
			c.Shading = col
		} else if p.Shading.Fill == "auto" {
			c.Shading.None = true
		}
	}
	if p.Margin != nil {
		c.Padding = padFromTcMar(p.Margin)
	}
}

func padFromTcMar(m *xmlTcMar) ir.Padding {
	pad := ir.Padding{}
	if m.Top != nil {
		pad.Top = twipAttr(m.Top.W)
	}
	if m.Bottom != nil {
		pad.Bottom = twipAttr(m.Bottom.W)
	}
	if m.Left != nil {
		pad.Left = twipAttr(m.Left.W)
	}
	if m.Right != nil {
		pad.Right = twipAttr(m.Right.W)
	}
	return pad
}

func borderFrom(b *xmlBorder) ir.Border {
	if b == nil {
		return ir.Border{}
	}
	out := ir.Border{Style: b.Val}
	out.Space, _ = strconv.ParseFloat(b.Space, 64)
	if b.Sz != "" {
		if eighths, err := strconv.ParseFloat(b.Sz, 64); err == nil {
			out.Width = eighths / 8.0 // sz in eighths of a point
		}
	}
	if c, ok := parseHexColor(b.Color); ok {
		out.Color = c
	}
	return out
}

func alignFromVal(v string) ir.Alignment {
	switch v {
	case "center":
		return ir.AlignCenter
	case "right", "end":
		return ir.AlignRight
	case "both", "distribute", "justify":
		return ir.AlignJustify
	}
	return ir.AlignLeft
}

func lineRuleFromVal(v string) ir.LineRule {
	switch v {
	case "exact":
		return ir.LineRuleExact
	case "atLeast":
		return ir.LineRuleAtLeast
	}
	return ir.LineRuleAuto
}

func tabAlignFromVal(v string) ir.TabAlignment {
	switch v {
	case "right":
		return ir.TabAlignRight
	case "center":
		return ir.TabAlignCenter
	case "decimal":
		return ir.TabAlignDecimal
	}
	return ir.TabAlignLeft
}

func tabLeaderFromVal(v string) ir.TabLeader {
	switch v {
	case "dot":
		return ir.TabLeaderDot
	case "hyphen":
		return ir.TabLeaderDash
	case "underscore":
		return ir.TabLeaderUnderscore
	}
	return ir.TabLeaderNone
}

func vAlignFromVal(v string) ir.VAlignment {
	switch v {
	case "center":
		return ir.VAlignCenter
	case "bottom":
		return ir.VAlignBottom
	}
	return ir.VAlignTop
}

func twipAttr(s string) float64 {
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return units.TwipsToPoints(v)
}

func emuAttr(value string) float64 {
	emu, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return emu / 12700
}

func breakTypeFromVal(v string) ir.BreakType {
	switch v {
	case "page":
		return ir.BreakPage
	case "column":
		return ir.BreakColumn
	}
	return ir.BreakLine
}

func underlineFromVal(value string) ir.UnderlineStyle {
	switch value {
	case "", "single":
		return ir.UnderlineSingle
	case "wavy":
		return ir.UnderlineWavy
	case "none":
		return ir.UnderlineNone
	case "double":
		return ir.UnderlineDouble
	case "wave":
		return ir.UnderlineWavy
	case "dash":
		return ir.UnderlineDash
	case "words":
		return ir.UnderlineWords
	case "thick":
		return ir.UnderlineThick
	case "dotted":
		return ir.UnderlineDotted
	case "dottedHeavy":
		return ir.UnderlineDottedHeavy
	case "dashedHeavy":
		return ir.UnderlineDashedHeavy
	case "dashLong":
		return ir.UnderlineDashLong
	case "dashLongHeavy":
		return ir.UnderlineDashLongHeavy
	case "dotDash":
		return ir.UnderlineDotDash
	case "dashDotHeavy":
		return ir.UnderlineDashDotHeavy
	case "dotDotDash":
		return ir.UnderlineDotDotDash
	case "dashDotDotHeavy":
		return ir.UnderlineDashDotDotHeavy
	case "wavyHeavy":
		return ir.UnderlineWavyHeavy
	case "wavyDouble":
		return ir.UnderlineWavyDouble
	}
	return ir.UnderlineSingle
}

func baselineFromVal(v string) ir.BaselineShift {
	switch v {
	case "superscript":
		return ir.BaselineSuperscript
	case "subscript":
		return ir.BaselineSubscript
	}
	return ir.BaselineNone
}

func parseHexColor(s string) (ir.Color, bool) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return ir.Color{}, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return ir.Color{}, false
	}
	return ir.Color{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}, true
}

func highlightFromName(name string) ir.Color {
	switch name {
	case "yellow":
		return ir.Color{R: 255, G: 255, B: 0}
	case "green":
		return ir.Color{R: 0, G: 255, B: 0}
	case "cyan":
		return ir.Color{R: 0, G: 255, B: 255}
	case "magenta":
		return ir.Color{R: 255, G: 0, B: 255}
	case "blue":
		return ir.Color{R: 0, G: 0, B: 255}
	case "red":
		return ir.Color{R: 255, G: 0, B: 0}
	case "darkBlue":
		return ir.Color{R: 0, G: 0, B: 139}
	case "darkCyan":
		return ir.Color{R: 0, G: 139, B: 139}
	case "darkGreen":
		return ir.Color{R: 0, G: 100, B: 0}
	case "darkMagenta":
		return ir.Color{R: 139, G: 0, B: 139}
	case "darkRed":
		return ir.Color{R: 139, G: 0, B: 0}
	case "darkYellow":
		return ir.Color{R: 128, G: 128, B: 0}
	case "darkGray":
		return ir.Color{R: 169, G: 169, B: 169}
	case "lightGray":
		return ir.Color{R: 211, G: 211, B: 211}
	case "black":
		return ir.Color{R: 0, G: 0, B: 0}
	case "white":
		return ir.Color{R: 255, G: 255, B: 255}
	case "none":
		return ir.Color{None: true}
	}
	return ir.Color{}
}

func omitted(values ...string) uint8 {
	var mask uint8
	for i, v := range values {
		if v == "" {
			mask |= 1 << i
		}
	}
	return mask
}
