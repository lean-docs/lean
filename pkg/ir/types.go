// Package ir defines the internal document representation.
//
// The IR is the source of truth for all document operations.
// All parsers produce it; all renderers and exporters consume it.
// It is fully serializable to/from JSON without loss.
package ir

import "time"

type BlockType int

const (
	BlockParagraph BlockType = iota
	BlockTable
	BlockImage
	BlockBookmark
	BlockShape
)

// Orientation represents page orientation.
type Orientation int

const (
	Portrait Orientation = iota
	Landscape
)

// Alignment represents text or element alignment.
type Alignment int

const (
	AlignLeft Alignment = iota
	AlignCenter
	AlignRight
	AlignJustify
)

// VAlignment represents vertical alignment.
type VAlignment int

const (
	VAlignTop VAlignment = iota
	VAlignCenter
	VAlignBottom
)

// UnderlineStyle represents underline variants.
type UnderlineStyle int

const (
	UnderlineNone UnderlineStyle = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineWavy
	UnderlineDash
	UnderlineWords
	UnderlineThick
	UnderlineDotted
	UnderlineDottedHeavy
	UnderlineDashedHeavy
	UnderlineDashLong
	UnderlineDashLongHeavy
	UnderlineDotDash
	UnderlineDashDotHeavy
	UnderlineDotDotDash
	UnderlineDashDotDotHeavy
	UnderlineWavyHeavy
	UnderlineWavyDouble
)

// BaselineShift represents superscript/subscript.
type BaselineShift int

const (
	BaselineNone BaselineShift = iota
	BaselineSuperscript
	BaselineSubscript
)

// BreakType represents inline break types.
type BreakType int

const (
	BreakNone BreakType = iota
	BreakLine
	BreakPage
	BreakColumn
)

// LineRule represents line spacing rule.
type LineRule int

const (
	LineRuleAuto LineRule = iota
	LineRuleExact
	LineRuleAtLeast
)

// TabAlignment represents tab stop alignment.
type TabAlignment int

const (
	TabAlignLeft TabAlignment = iota
	TabAlignRight
	TabAlignCenter
	TabAlignDecimal
)

// TabLeader represents tab leader character.
type TabLeader int

const (
	TabLeaderNone TabLeader = iota
	TabLeaderDot
	TabLeaderDash
	TabLeaderUnderscore
)

type HeaderFooterType int

const (
	HeaderFooterDefault HeaderFooterType = iota
	HeaderFooterFirst
	HeaderFooterEven
)

// NumberFormat represents numbering formats.
type NumberFormat int

const (
	NumFormatBullet NumberFormat = iota
	NumFormatDecimal
	NumFormatLowerAlpha
	NumFormatUpperAlpha
	NumFormatLowerRoman
	NumFormatUpperRoman
	NumFormatNone
	NumFormatDecimalFullWidth
	NumFormatDecimalEnclosedCircle
	NumFormatAiueoFullWidth
)

// ImageFormat represents image file formats.
type ImageFormat int

const (
	ImagePNG ImageFormat = iota
	ImageJPEG
	ImageGIF
	ImageSVG
)

// FloatMode represents image float behavior.
type FloatMode int

const (
	FloatNone FloatMode = iota
	FloatLeft
	FloatRight
)

type Person struct {
	Author     string `json:"author"`
	ProviderID string `json:"provider_id,omitempty"`
	UserID     string `json:"user_id,omitempty"`
}
type Comment struct {
	ParentID   string       `json:"parent_id,omitempty"`
	DurableID  string       `json:"durable_id,omitempty"`
	DateUTC    string       `json:"date_utc,omitempty"`
	Done       bool         `json:"done,omitempty"`
	Extended   bool         `json:"extended,omitempty"`
	ID         string       `json:"id"`
	Author     string       `json:"author"`
	Initials   string       `json:"initials,omitempty"`
	Date       string       `json:"date,omitempty"`
	Paragraphs []*Paragraph `json:"paragraphs"`
}
type CommentMarker struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
type NoteSeparator struct {
	Type    string   `json:"type"`
	Endnote bool     `json:"endnote,omitempty"`
	Note    Footnote `json:"note"`
}

// Document is the root of the IR.
type Document struct {
	IgnorableNamespaces map[string][]string       `json:"ignorable_namespaces,omitempty"`
	DOCXDefinitions     map[string]DOCXDefinition `json:"docx_definitions,omitempty"`
	NextCommentID       int                       `json:"next_comment_id,omitempty"`
	People              []Person                  `json:"people,omitempty"`
	PrinterSettings     map[string][]byte         `json:"printer_settings,omitempty"`
	CustomXML           map[string][]byte         `json:"custom_xml,omitempty"`
	NoteSeparators      []NoteSeparator           `json:"note_separators,omitempty"`
	UnsupportedDOCX     []string                  `json:"unsupported_docx,omitempty"`
	Comments            []Comment                 `json:"comments,omitempty"`
	EvenAndOddHeaders   *bool                     `json:"even_and_odd_headers,omitempty"`
	Meta                DocumentMeta              `json:"meta"`
	Styles              StyleSheet                `json:"styles"`
	Sections            []Section                 `json:"sections"`
}

// DocumentMeta contains document metadata.
type DocumentMeta struct {
	IRVersion  string    `json:"ir_version"`
	Title      string    `json:"title"`
	Author     string    `json:"author"`
	Language   string    `json:"language"`
	CreatedAt  time.Time `json:"created_at"`
	ModifiedAt time.Time `json:"modified_at"`
}

// StyleSheet holds document styles.
type StyleSheet struct {
	NumberingSources  map[string]string `json:"numbering_sources,omitempty"`
	AbstractNumbering []NumberingDef    `json:"abstract_numbering,omitempty"`
	Defaults          RunAttrs          `json:"defaults"`
	Named             map[string]Style  `json:"named"`
	Theme             Theme             `json:"theme"`
	Numbering         []NumberingDef    `json:"numbering"`
}

// Theme holds theme colors and fonts.
type Theme struct {
	Colors map[string]Color `json:"colors"`
	Fonts  ThemeFonts       `json:"fonts"`
}

// ThemeFonts holds theme font definitions.
type ThemeFonts struct {
	Major string `json:"major"`
	Minor string `json:"minor"`
}

// Style represents a named style.
type Style struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	BasedOn   string      `json:"based_on,omitempty"`
	ParaAttrs ParaAttrs   `json:"para_attrs"`
	RunAttrs  RunAttrs    `json:"run_attrs"`
	IsChar    bool        `json:"is_char"`
	Table     *TableStyle `json:"table,omitempty"`
}

type TableStyle struct {
	Borders        TableBorders              `json:"borders"`
	Cell           TableCellStyle            `json:"cell"`
	Conditions     map[string]TableCellStyle `json:"conditions,omitempty"`
	RowBandSize    int                       `json:"row_band_size,omitempty"`
	ColumnBandSize int                       `json:"column_band_size,omitempty"`
}

type TableCellStyle struct {
	RunAttrs  RunAttrs    `json:"run_attrs"`
	ParaAttrs ParaAttrs   `json:"para_attrs"`
	Borders   CellBorders `json:"borders"`
	Shading   Color       `json:"shading"`
	Padding   Padding     `json:"padding"`
}

// Section represents a document section.
type Section struct {
	Break      string          `json:"break,omitempty"`
	Properties PageProperties  `json:"properties"`
	Columns    []Column        `json:"columns"`
	Header     *HeaderFooter   `json:"header,omitempty"`
	Headers    []*HeaderFooter `json:"headers,omitempty"`
	Footer     *HeaderFooter   `json:"footer,omitempty"`
	Footers    []*HeaderFooter `json:"footers,omitempty"`
	Blocks     []Block         `json:"blocks"`
}

// Column represents a column definition.
type Column struct {
	Width   float64 `json:"width"`
	Spacing float64 `json:"spacing"`
}

// PageProperties defines page dimensions and margins.
type PageProperties struct {
	PageNumber         *PageNumber   `json:"page_number,omitempty"`
	PaperCode          string        `json:"paper_code,omitempty"`
	Grid               *DocumentGrid `json:"grid,omitempty"`
	FormProtection     string        `json:"form_protection,omitempty"`
	TextDirection      string        `json:"text_direction,omitempty"`
	EqualColumns       *EqualColumns `json:"equal_columns,omitempty"`
	Printer            string        `json:"printer,omitempty"`
	BiDi               *bool         `json:"bidi,omitempty"`
	EndnoteFormat      string        `json:"endnote_format,omitempty"`
	DifferentFirstPage *bool         `json:"different_first_page,omitempty"`
	HeaderDistance     *float64      `json:"header_distance,omitempty"`
	FooterDistance     *float64      `json:"footer_distance,omitempty"`
	Gutter             float64       `json:"gutter,omitempty"`
	Width              float64       `json:"width"`
	Height             float64       `json:"height"`
	MarginTop          float64       `json:"margin_top"`
	MarginBottom       float64       `json:"margin_bottom"`
	MarginLeft         float64       `json:"margin_left"`
	MarginRight        float64       `json:"margin_right"`
	Orientation        Orientation   `json:"orientation"`
	// ImplicitSize records a source section without a page size element. Width
	// and Height then hold the default size, and the writer leaves the element
	// out while they still do.
	ImplicitSize bool `json:"implicit_size,omitempty"`
}

// HeaderFooter represents header or footer content.
type HeaderFooter struct {
	Blocks []Block          `json:"blocks"`
	Type   HeaderFooterType `json:"type"`
}

// Block is the interface for block-level elements.
type Block interface {
	BlockType() BlockType
	BlockID() string
}

// Paragraph is a block of text runs.
type Paragraph struct {
	Mark *RunFormatting `json:"mark,omitempty"`
	ControlRange
	ParaID    string        `json:"para_id,omitempty"`
	Frame     *Frame        `json:"frame,omitempty"`
	Endnotes  []Footnote    `json:"endnotes,omitempty"`
	ID        string        `json:"id"`
	Style     string        `json:"style,omitempty"`
	Runs      []Run         `json:"runs"`
	Para      ParaAttrs     `json:"para"`
	Numbering *NumberingRef `json:"numbering,omitempty"`
	Footnotes []Footnote    `json:"footnotes,omitempty"`
}

func (p *Paragraph) BlockType() BlockType { return BlockParagraph }
func (p *Paragraph) BlockID() string      { return p.ID }

// ParaAttrs holds paragraph formatting attributes.
type ParaAttrs struct {
	WidowControl       *bool       `json:"widow_control,omitempty"`
	LogicalAlignment   bool        `json:"logical_alignment,omitempty"`
	Align              Alignment   `json:"align"`
	Spacing            Spacing     `json:"spacing"`
	Indent             Indent      `json:"indent"`
	TabStops           []TabStop   `json:"tab_stops,omitempty"`
	KeepTogether       bool        `json:"keep_together,omitempty"`
	KeepWithNext       bool        `json:"keep_with_next,omitempty"`
	PageBreakBefore    bool        `json:"page_break_before,omitempty"`
	OutlineLevel       int         `json:"outline_level,omitempty"`
	Borders            ParaBorders `json:"borders"`
	Shading            Color       `json:"shading"`
	BiDi               bool        `json:"bidi,omitempty"`
	explicitProperties uint8
}

// ParaBorders holds paragraph border definitions.
type ParaBorders struct {
	Top    Border `json:"top"`
	Bottom Border `json:"bottom"`
	Left   Border `json:"left"`
	Right  Border `json:"right"`
}

// Border represents a single border edge.
type Border struct {
	Space float64 `json:"space,omitempty"`
	Style string  `json:"style,omitempty"`
	Width float64 `json:"width,omitempty"`
	Color Color   `json:"color"`
}

type SymbolFonts struct {
	Hint     string `json:"hint,omitempty"`
	ASCII    string `json:"ascii,omitempty"`
	EastAsia string `json:"east_asia,omitempty"`
	HAnsi    string `json:"h_ansi,omitempty"`
	CS       string `json:"cs,omitempty"`
}
type Symbol struct {
	Font      string `json:"font"`
	Char      string `json:"char"`
	Extended  bool   `json:"extended,omitempty"`
	Alternate bool   `json:"alternate,omitempty"`
}

// Run is an inline text segment with formatting.
type Run struct {
	MarkersBefore int             `json:"markers_before,omitempty"`
	Control       *ContentControl `json:"control,omitempty"`
	ControlEnd    bool            `json:"control_end,omitempty"`
	Comment       *CommentMarker  `json:"comment,omitempty"`
	NoteMarker    string          `json:"note_marker,omitempty"`
	Symbol        *Symbol         `json:"symbol,omitempty"`
	Change        *Change         `json:"change,omitempty"`
	Watermark     *Watermark      `json:"watermark,omitempty"`
	LegacyDrawing bool            `json:"legacy_drawing,omitempty"`
	Text          string          `json:"text"`
	Style         string          `json:"style,omitempty"`
	Field         *FieldElement   `json:"field,omitempty"`
	Attrs         RunAttrs        `json:"attrs"`
	Hyperlink     *Hyperlink      `json:"hyperlink,omitempty"`
	Break         BreakType       `json:"break,omitempty"`
}

type Change struct {
	Previous      *RunAttrs `json:"previous,omitempty"`
	PreviousStyle string    `json:"previous_style,omitempty"`
	ID            int       `json:"id"`
	Type          string    `json:"type"`
	Author        string    `json:"author"`
	Date          string    `json:"date"`
}

type Watermark struct {
	Image              *Image  `json:"image,omitempty"`
	Text               string  `json:"text"`
	FontName           string  `json:"font_name"`
	Width              float64 `json:"width"`
	Height             float64 `json:"height"`
	Rotation           float64 `json:"rotation"`
	Color              Color   `json:"color"`
	Opacity            float64 `json:"opacity"`
	HorizontalAlign    string  `json:"horizontal_align"`
	VerticalAlign      string  `json:"vertical_align"`
	HorizontalRelative string  `json:"horizontal_relative"`
	VerticalRelative   string  `json:"vertical_relative"`
	Left               float64 `json:"left"`
	Top                float64 `json:"top"`
}

type RunFormatting struct {
	Style string   `json:"style,omitempty"`
	Attrs RunAttrs `json:"attrs"`
}
type FieldElement struct {
	Simple      bool   `json:"simple,omitempty"`
	Type        string `json:"type"`
	Instruction string `json:"instruction,omitempty"`
	Locked      bool   `json:"locked,omitempty"`
	Dirty       bool   `json:"dirty,omitempty"`
}

// RunAttrs holds character formatting attributes.
type RunAttrs struct {
	Fonts             *RunFonts      `json:"fonts,omitempty"`
	Vanish            *bool          `json:"vanish,omitempty"`
	NoProof           *bool          `json:"no_proof,omitempty"`
	WebHidden         *bool          `json:"web_hidden,omitempty"`
	BoldCS            *bool          `json:"bold_cs,omitempty"`
	ItalicCS          *bool          `json:"italic_cs,omitempty"`
	SizeCS            string         `json:"size_cs,omitempty"`
	SymbolFonts       *SymbolFonts   `json:"symbol_fonts,omitempty"`
	RTL               *bool          `json:"rtl,omitempty"`
	Bold              bool           `json:"bold,omitempty"`
	Italic            bool           `json:"italic,omitempty"`
	Underline         UnderlineStyle `json:"underline,omitempty"`
	Strike            bool           `json:"strike,omitempty"`
	SmallCaps         bool           `json:"small_caps,omitempty"`
	AllCaps           bool           `json:"all_caps,omitempty"`
	FontSize          float64        `json:"font_size,omitempty"`
	FontName          string         `json:"font_name,omitempty"`
	Color             Color          `json:"color"`
	Highlight         Color          `json:"highlight"`
	Shading           Color          `json:"shading"`
	ShadingPattern    string         `json:"shading_pattern,omitempty"`
	ShadingForeground Color          `json:"shading_foreground"`
	Baseline          BaselineShift  `json:"baseline,omitempty"`
	Tracking          float64        `json:"tracking,omitempty"`
	Language          string         `json:"language,omitempty"`

	explicitZero uint16
}

// Color represents an RGB color.
type Color struct {
	R    uint8 `json:"r"`
	G    uint8 `json:"g"`
	B    uint8 `json:"b"`
	None bool  `json:"none,omitempty"`
}

// Hyperlink represents a link target.
type Hyperlink struct {
	Tooltip  string `json:"tooltip,omitempty"`
	History  string `json:"history,omitempty"`
	URL      string `json:"url,omitempty"`
	Bookmark string `json:"bookmark,omitempty"`
}

// TabStop represents a tab stop definition.
type TabStop struct {
	Position  float64      `json:"position"`
	Alignment TabAlignment `json:"alignment"`
	Leader    TabLeader    `json:"leader"`
}

// Spacing represents paragraph spacing.
type Spacing struct {
	Omitted  uint8    `json:"omitted,omitempty"`
	Before   float64  `json:"before"`
	After    float64  `json:"after"`
	Line     float64  `json:"line"`
	LineRule LineRule `json:"line_rule"`
}

// Indent represents paragraph indentation.
type Indent struct {
	Omitted   uint8   `json:"omitted,omitempty"`
	LeftChars string  `json:"left_chars,omitempty"`
	Logical   bool    `json:"logical,omitempty"`
	Left      float64 `json:"left"`
	Right     float64 `json:"right"`
	FirstLine float64 `json:"first_line"`
	Hanging   float64 `json:"hanging"`
}

// NumberingRef references a numbering definition from a paragraph.
type NumberingRef struct {
	Inherited bool   `json:"inherited,omitempty"`
	ID        string `json:"id"`
	Level     int    `json:"level"`
	Restart   *int   `json:"restart,omitempty"`
}

type NumberingOverride struct {
	Level      int             `json:"level"`
	Start      *int            `json:"start,omitempty"`
	Definition *NumberingLevel `json:"definition,omitempty"`
}

// NumberingDef defines a numbering scheme.
type NumberingDef struct {
	Overrides []NumberingOverride `json:"overrides,omitempty"`
	ID        string              `json:"id"`
	Levels    []NumberingLevel    `json:"levels"`
}

// NumberingLevel defines a single level of a numbering scheme.
type NumberingLevel struct {
	ParagraphStyle string       `json:"paragraph_style,omitempty"`
	Level          int          `json:"level"`
	Format         NumberFormat `json:"format"`
	Text           string       `json:"text"`
	Align          Alignment    `json:"align"`
	Indent         Indent       `json:"indent"`
	RunAttrs       RunAttrs     `json:"run_attrs"`
	Start          int          `json:"start"`
}

// Table is a block-level table element.
type Table struct {
	ExplicitLeft   bool          `json:"explicit_left,omitempty"`
	CellMargin     Padding       `json:"cell_margin,omitempty"`
	PreferredWidth *TableMeasure `json:"preferred_width,omitempty"`
	Indent         *TableMeasure `json:"indent,omitempty"`
	ExplicitLook   bool          `json:"explicit_look,omitempty"`
	ControlRange
	ID           string       `json:"id"`
	Rows         []TableRow   `json:"rows"`
	ColumnWidths []float64    `json:"column_widths"`
	Align        Alignment    `json:"align"`
	Borders      TableBorders `json:"borders"`
	Shading      Color        `json:"shading"`
	Style        string       `json:"style,omitempty"`
	Look         *uint16      `json:"look,omitempty"`
}

func (t *Table) BlockType() BlockType { return BlockTable }
func (t *Table) BlockID() string      { return t.ID }

// TableBorders holds table-level borders.
type TableBorders struct {
	Top     Border `json:"top"`
	Bottom  Border `json:"bottom"`
	Left    Border `json:"left"`
	Right   Border `json:"right"`
	InsideH Border `json:"inside_h"`
	InsideV Border `json:"inside_v"`
}

// TableRow represents a row in a table.
type TableRow struct {
	ParaID    string      `json:"para_id,omitempty"`
	CantSplit *bool       `json:"cant_split,omitempty"`
	Change    *Change     `json:"change,omitempty"`
	Cells     []TableCell `json:"cells"`
	IsHeader  bool        `json:"is_header,omitempty"`
	Height    *float64    `json:"height,omitempty"`
}

// TableCell represents a cell in a table row.
type TableCell struct {
	Blocks  []Block     `json:"blocks"`
	Borders CellBorders `json:"borders"`
	Shading Color       `json:"shading"`
	ColSpan int         `json:"col_span"`
	RowSpan int         `json:"row_span"`
	VAlign  VAlignment  `json:"v_align"`
	Width   float64     `json:"width"`
	Padding Padding     `json:"padding"`
}

// CellBorders holds cell-level borders.
type CellBorders struct {
	InsideH Border `json:"inside_h,omitzero"`
	InsideV Border `json:"inside_v,omitzero"`
	Top     Border `json:"top"`
	Bottom  Border `json:"bottom"`
	Left    Border `json:"left"`
	Right   Border `json:"right"`
}

// Padding represents padding values.
type Padding struct {
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
}

// Image is a block-level image element.
type Image struct {
	Drawing *DrawingProperties `json:"drawing,omitempty"`
	Anchor  *DrawingAnchor     `json:"anchor,omitempty"`
	ID      string             `json:"id"`
	Data    []byte             `json:"data"`
	Format  ImageFormat        `json:"format"`
	Width   float64            `json:"width"`
	Height  float64            `json:"height"`
	Float   FloatMode          `json:"float"`
	Alt     string             `json:"alt,omitempty"`
}

func (i *Image) BlockType() BlockType { return BlockImage }
func (i *Image) BlockID() string      { return i.ID }

// Footnote represents a footnote.
type Footnote struct {
	Reference *Run    `json:"reference,omitempty"`
	Offset    *int    `json:"offset,omitempty"`
	ID        string  `json:"id"`
	Blocks    []Block `json:"blocks"`
}

type BookmarkPosition struct {
	MarkersBefore int        `json:"markers_before,omitempty"`
	NotesBefore   int        `json:"notes_before,omitempty"`
	After         string     `json:"after,omitempty"`
	Hyperlink     *Hyperlink `json:"hyperlink,omitempty"`
	ParagraphID   string     `json:"paragraph_id"`
	Offset        int        `json:"offset"`
}

// Bookmark represents a document bookmark.
type Bookmark struct {
	Start *BookmarkPosition `json:"start,omitempty"`
	End   *BookmarkPosition `json:"end,omitempty"`
	ID    string            `json:"id"`
	Name  string            `json:"name"`
}

func (b *Bookmark) BlockType() BlockType { return BlockBookmark }
func (b *Bookmark) BlockID() string      { return b.ID }

type DOCXDefinition struct {
	Source []byte `json:"source"`
	Digest string `json:"digest"`
}

type PageNumber struct {
	Start            string `xml:"start,attr" json:"start,omitempty"`
	Format           string `xml:"fmt,attr" json:"fmt,omitempty"`
	ChapterStyle     string `xml:"chapStyle,attr" json:"chapStyle,omitempty"`
	ChapterSeparator string `xml:"chapSep,attr" json:"chapSep,omitempty"`
}

type DocumentGrid struct {
	Type      string `xml:"type,attr" json:"type,omitempty"`
	LinePitch string `xml:"linePitch,attr" json:"linePitch,omitempty"`
	CharSpace string `xml:"charSpace,attr" json:"charSpace,omitempty"`
}

type TableMeasure struct {
	W    string `xml:"w,attr" json:"w,omitempty"`
	Type string `xml:"type,attr" json:"type,omitempty"`
}

type RunFonts struct {
	Hint          string `xml:"hint,attr" json:"hint,omitempty"`
	ASCII         string `xml:"ascii,attr" json:"ascii,omitempty"`
	HAnsi         string `xml:"hAnsi,attr" json:"hAnsi,omitempty"`
	EastAsia      string `xml:"eastAsia,attr" json:"eastAsia,omitempty"`
	CS            string `xml:"cs,attr" json:"cs,omitempty"`
	ASCIITheme    string `xml:"asciiTheme,attr" json:"asciiTheme,omitempty"`
	HAnsiTheme    string `xml:"hAnsiTheme,attr" json:"hAnsiTheme,omitempty"`
	EastAsiaTheme string `xml:"eastAsiaTheme,attr" json:"eastAsiaTheme,omitempty"`
	CSTheme       string `xml:"cstheme,attr" json:"cstheme,omitempty"`
}
type EqualColumns struct {
	Count   int     `json:"count"`
	Space   string  `json:"space"`
	Width   float64 `json:"width"`
	Spacing float64 `json:"spacing"`
}
