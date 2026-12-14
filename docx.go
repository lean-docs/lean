package lean

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"math"
	"slices"
	"strings"

	ooxmlexport "github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/lean-docs/lean/pkg/ir"
	ooxmlparser "github.com/lean-docs/lean/pkg/parser/ooxml"
)

var ErrUnsupportedDocument = errors.New("lean: document contains unsupported features")

type FidelityReport struct {
	Format      string   `json:"format"`
	Editable    bool     `json:"editable"`
	Preserved   []string `json:"preserved"`
	Unsupported []string `json:"unsupported"`
}

func NewDOCX(title string) *ir.Document {
	document := ir.NewDocument()
	document.Meta.Title = title
	for _, id := range []string{"Normal", "Title", "Subtitle", "Heading1", "Heading2", "Heading3", "Heading4", "Heading5", "Heading6"} {
		style, _ := ir.BuiltinStyle(id)
		document.Styles.Named[id] = style
	}
	document.Sections[0].Blocks = []ir.Block{&ir.Paragraph{ID: "p1", Runs: []ir.Run{{Text: title}}}}
	return document
}

func OpenDOCX(input []byte) (*ir.Document, FidelityReport, error) {
	document, err := ooxmlparser.Parse(input)
	if err != nil {
		return nil, FidelityReport{Format: "docx"}, err
	}
	report, err := inspectDOCX(input, document)
	if err != nil {
		return nil, report, err
	}

	validation := inspectDocument(document)
	for _, feature := range validation.Unsupported {
		report.addUnsupported(feature)
	}
	if len(report.Unsupported) == 0 {
		compareDOCX(input, document, &report)
	}
	document.UnsupportedDOCX = slices.Clone(report.Unsupported)
	report.Editable = len(report.Unsupported) == 0
	slices.Sort(report.Unsupported)
	return document, report, nil
}

func SaveDOCX(document *ir.Document) ([]byte, FidelityReport, error) {
	report := inspectDocument(document)
	if !report.Editable {
		return nil, report, ErrUnsupportedDocument
	}
	content, err := ooxmlexport.Export(document)
	if err != nil {
		return nil, report, err
	}
	_, reopened, err := OpenDOCX(content)
	if err != nil {
		return nil, report, err
	}
	if !reopened.Editable {
		return nil, reopened, ErrUnsupportedDocument
	}
	return content, report, nil
}

func preservedDOCXFeatures() []string {
	return []string{"text", "run-formatting", "explicit-run-toggles", "explicit-run-values", "underline-variants", "paragraph-formatting", "explicit-paragraph-values", "explicit-run-colour", "lists", "page-layout", "sections", "headers", "footers", "footnotes", "endnotes", "rtl", "symbols", "comments", "content-controls", "page-columns", "list-restarts", "bookmarks", "hyperlinks", "tables", "images", "drawing-anchors", "shapes", "text-boxes", "character-styles", "table-styles", "fields", "run-shading", "text-watermarks", "image-watermarks", "tracked-changes"}
}

func inspectDOCX(input []byte, document *ir.Document) (FidelityReport, error) {
	report := FidelityReport{Format: "docx", Preserved: preservedDOCXFeatures()}
	reader, err := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		return report, err
	}
	var auxiliaryXML strings.Builder
	var features sourceFeatures
	for _, file := range reader.File {
		switch file.Name {
		case "word/settings.xml", "word/numbering.xml", "word/webSettings.xml", "word/stylesWithEffects.xml", "word/theme/theme1.xml", "word/fontTable.xml":
			data, e := partBytes(file)
			if e != nil {
				return report, e
			}
			ooxmlexport.RetainDefinition(document, file.Name, data)
		}
		switch {
		case file.Name == "word/document.xml" || file.Name == "word/styles.xml" || strings.HasPrefix(file.Name, "word/header") || strings.HasPrefix(file.Name, "word/footer") || file.Name == "word/footnotes.xml" || file.Name == "word/endnotes.xml" || file.Name == "word/comments.xml":
			content, readErr := partBytes(file)
			if readErr != nil {
				return report, readErr
			}
			if file.Name == "word/styles.xml" {
				ooxmlexport.RetainDefinition(document, file.Name, content)
			} else {
				if uris := ignorableNamespaces(content); len(uris) > 0 {
					if document.IgnorableNamespaces == nil {
						document.IgnorableNamespaces = map[string][]string{}
					}
					document.IgnorableNamespaces[file.Name] = uris
				}
			}
			features.inspect(content, file.Name, &report)
			inspectUnderlineProperties(content, &report)
			inspectDrawingFeatures(content, &report)
			auxiliaryXML.Write(content)
		case file.Name == "word/commentsExtended.xml" || file.Name == "word/commentsIds.xml" || file.Name == "word/commentsExtensible.xml" || file.Name == "word/people.xml":
			continue
		case strings.HasPrefix(file.Name, "word/comments") || file.Name == "word/_rels/comments.xml.rels":
			report.addUnsupported("comments")
		}
	}
	features.check(document, &report)
	inspectTrackedText(auxiliaryXML.String(), &report)
	report.Editable = len(report.Unsupported) == 0
	slices.Sort(report.Unsupported)
	return report, nil
}

func inspectDocument(document *ir.Document) FidelityReport {
	report := FidelityReport{Format: "docx", Editable: document != nil, Preserved: preservedDOCXFeatures()}
	if document == nil {
		report.addUnsupported("document")
		return report
	}
	report.Unsupported = slices.Clone(document.UnsupportedDOCX)
	inspectDocumentStructure(document, &report)
	validateComments(document, &report)
	inspectRichContent(document, &report)
	inspectRunValues(document.Styles.Defaults, &report)
	for _, style := range document.Styles.Named {
		inspectRunValues(style.RunAttrs, &report)
	}
	for _, section := range document.Sections {
		if !ooxmlexport.ValidContentControls(section.Blocks) {
			report.addUnsupported("content-controls")
		}
		for _, column := range section.Columns {
			if column.Width <= 0 || column.Spacing < 0 || !finite(column.Width) || !finite(column.Spacing) {
				report.addUnsupported("page-columns")
			}
		}
		for _, group := range [][]*ir.HeaderFooter{append([]*ir.HeaderFooter{section.Header}, section.Headers...), append([]*ir.HeaderFooter{section.Footer}, section.Footers...)} {
			seen := map[ir.HeaderFooterType]bool{}
			for _, part := range group {
				if part == nil {
					continue
				}
				if part.Type < ir.HeaderFooterDefault || part.Type > ir.HeaderFooterEven || seen[part.Type] {
					report.addUnsupported("header-footer-variants")
					continue
				}
				seen[part.Type] = true
				if !ooxmlexport.ValidContentControls(part.Blocks) {
					report.addUnsupported("content-controls")
				}
				walkDocumentBlocks(part.Blocks, &report)
			}
		}
		walkDocumentBlocks(section.Blocks, &report)
	}
	report.Editable = len(report.Unsupported) == 0
	slices.Sort(report.Unsupported)
	return report
}

func walkDocumentBlocks(blocks []ir.Block, report *FidelityReport) {
	for _, block := range blocks {
		switch value := block.(type) {
		case *ir.Shape:
			if !finite(value.Width) || !finite(value.Height) || value.Width <= 0 || value.Height <= 0 || !slices.Contains([]string{"rect", "roundRect", "ellipse", "line"}, value.Geometry) {
				report.addUnsupported("shape-geometry")
			}
			walkDocumentBlocks(value.Blocks, report)
		case *ir.Image:
			if len(value.Data) == 0 || !finite(value.Width) || !finite(value.Height) || value.Width <= 0 || value.Height <= 0 || value.Format < ir.ImagePNG || value.Format > ir.ImageSVG {
				report.addUnsupported("images")
			}
		case *ir.Bookmark:
			if value.Start != nil && (value.End == nil || value.Start.Offset < 0 || value.End.Offset < 0) {
				report.addUnsupported("bookmark-ranges")
			}
		case *ir.Paragraph:
			for _, note := range slices.Concat(value.Footnotes, value.Endnotes) {
				walkDocumentBlocks(note.Blocks, report)
			}
			for _, run := range value.Runs {
				inspectRunValues(run.Attrs, report)
				if run.Attrs.Highlight != (ir.Color{}) && !supportedHighlight(run.Attrs.Highlight) {
					report.addUnsupported("highlighting")
				}
			}
		case *ir.Table:
			for _, row := range value.Rows {
				for _, cell := range row.Cells {
					walkDocumentBlocks(cell.Blocks, report)
				}
			}
		}
	}
}

func supportedHighlight(color ir.Color) bool {
	if color.None {
		return true
	}
	for _, supported := range []ir.Color{
		{R: 255, G: 255, B: 0}, {R: 0, G: 255, B: 0}, {R: 0, G: 255, B: 255},
		{R: 255, G: 0, B: 255}, {R: 0, G: 0, B: 255}, {R: 255, G: 0, B: 0},
		{R: 0, G: 0, B: 0}, {R: 255, G: 255, B: 255}, {R: 0, G: 0, B: 139},
		{R: 0, G: 139, B: 139}, {R: 0, G: 100, B: 0}, {R: 139, G: 0, B: 139},
		{R: 139, G: 0, B: 0}, {R: 128, G: 128, B: 0}, {R: 169, G: 169, B: 169},
		{R: 211, G: 211, B: 211},
	} {
		if color == supported {
			return true
		}
	}
	return false
}

func (report *FidelityReport) addUnsupported(feature string) {
	if !slices.Contains(report.Unsupported, feature) {
		report.Unsupported = append(report.Unsupported, feature)
	}
}

func inspectRunValues(attrs ir.RunAttrs, report *FidelityReport) {
	if attrs.Underline < ir.UnderlineNone || attrs.Underline > ir.UnderlineWavyDouble {
		report.addUnsupported("underline-styles")
	}
	if math.IsNaN(attrs.Tracking) || math.IsInf(attrs.Tracking, 0) {
		report.addUnsupported("character-spacing")
	}
}

func inspectUnderlineProperties(content []byte, report *FidelityReport) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	for {
		token, err := decoder.Token()
		if err != nil {
			return
		}
		element, ok := token.(xml.StartElement)
		if !ok || element.Name.Local != "u" {
			continue
		}
		for _, attribute := range element.Attr {
			if attribute.Name.Space == "xmlns" || attribute.Name.Local == "xmlns" {
				continue
			}
			if attribute.Name.Local != "val" {
				report.addUnsupported("underline-properties")
				continue
			}
			switch attribute.Value {
			case "", "none", "single", "double", "wave", "wavy", "dash", "words", "thick", "dotted", "dottedHeavy", "dashedHeavy", "dashLong", "dashLongHeavy", "dotDash", "dashDotHeavy", "dotDotDash", "dashDotDotHeavy", "wavyHeavy", "wavyDouble":
			default:
				report.addUnsupported("underline-styles")
			}
		}
	}
}
