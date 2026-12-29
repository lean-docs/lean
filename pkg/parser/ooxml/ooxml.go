// Package ooxml parses .docx files into Lean's intermediate representation.
package ooxml

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

var (
	ErrEmptyInput         = errors.New("ooxml: empty input")
	ErrInvalidZip         = errors.New("ooxml: not a valid .docx (zip) archive")
	ErrMissingDocumentXML = errors.New("ooxml: word/document.xml missing")
)

// Parse parses .docx bytes into an IR Document.
func Parse(input []byte) (*ir.Document, error) {
	if len(input) == 0 {
		return nil, ErrEmptyInput
	}

	r, err := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidZip, err)
	}

	docXML, err := readEntry(r, "word/document.xml")
	if err != nil {
		return nil, err
	}

	doc := ir.NewDocument()
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "customXml/") && !f.FileInfo().IsDir() {
			data, e := readEntry(r, f.Name)
			if e != nil {
				return nil, e
			}
			if doc.CustomXML == nil {
				doc.CustomXML = map[string][]byte{}
			}
			doc.CustomXML[f.Name] = data
		}
	}
	if content, err := readOptionalEntry(r, "word/comments.xml"); err != nil {
		return nil, err
	} else if len(content) > 0 {
		var source struct {
			Comments []struct {
				ID         string         `xml:"id,attr"`
				Author     string         `xml:"author,attr"`
				Initials   string         `xml:"initials,attr"`
				Date       string         `xml:"date,attr"`
				Paragraphs []xmlParagraph `xml:"p"`
			} `xml:"comment"`
		}
		if err := xml.Unmarshal(content, &source); err != nil {
			return nil, err
		}
		ctx := &parseCtx{idPrefix: "comment-"}
		for _, item := range source.Comments {
			comment := ir.Comment{ID: item.ID, Author: item.Author, Initials: item.Initials, Date: item.Date}
			for _, p := range item.Paragraphs {
				comment.Paragraphs = append(comment.Paragraphs, convertParagraph(p, ctx.nextParaID(), ctx))
			}
			doc.Comments = append(doc.Comments, comment)
		}
	}
	if err := parseThreads(r, doc); err != nil {
		return nil, err
	}
	styleNumbering := make(map[string]*ir.NumberingRef)
	if coreXML, coreErr := readOptionalEntry(r, "docProps/core.xml"); coreErr != nil {
		return nil, coreErr
	} else if len(coreXML) > 0 {
		parseCoreProperties(coreXML, doc)
	}
	if numberingXML, numberingErr := readOptionalEntry(r, "word/numbering.xml"); numberingErr != nil {
		return nil, numberingErr
	} else if len(numberingXML) > 0 {
		if err := parseNumbering(numberingXML, doc); err != nil {
			return nil, fmt.Errorf("ooxml: parse numbering: %w", err)
		}
	}
	if stylesXML, stylesErr := readOptionalEntry(r, "word/styles.xml"); stylesErr != nil {
		return nil, stylesErr
	} else if len(stylesXML) > 0 {
		if err := parseStyles(stylesXML, doc); err != nil {
			return nil, fmt.Errorf("ooxml: parse styles: %w", err)
		}
		styleNumbering, err = parseStyleNumbering(stylesXML)
		if err != nil {
			return nil, fmt.Errorf("ooxml: parse style numbering: %w", err)
		}
	}
	doc.Sections = doc.Sections[:0]
	notes := map[string]map[string]ir.Footnote{}
	for _, name := range []string{"footnote", "endnote"} {
		part := "word/" + name + "s.xml"
		content, err := readOptionalEntry(r, part)
		if err != nil {
			return nil, err
		}
		if len(content) == 0 {
			continue
		}
		images, links, err := readPartResources(r, part)
		if err != nil {
			return nil, err
		}
		notes[name], err = parseNotes(content, doc, name, &parseCtx{images: images, hyperlinks: links, idPrefix: name + "-"})
		if err != nil {
			return nil, fmt.Errorf("ooxml: parse %ss: %w", name, err)
		}
	}
	images, hyperlinks, headers, footers, err := readRelationships(r)
	if err != nil {
		return nil, err
	}
	if err := parseDocument(docXML, doc, images, hyperlinks, headers, footers, styleNumbering, notes); err != nil {
		return nil, err
	}
	var printerTargets map[string]string
	for i := range doc.Sections {
		props := &doc.Sections[i].Properties
		if props.Printer == "" {
			continue
		}
		if printerTargets == nil {
			data, e := readEntry(r, "word/_rels/document.xml.rels")
			if e != nil {
				return nil, e
			}
			var rels xmlRelationships
			if e = xml.Unmarshal(data, &rels); e != nil {
				return nil, e
			}
			printerTargets = map[string]string{}
			for _, rel := range rels.Relationships {
				if strings.HasSuffix(rel.Type, "/printerSettings") {
					printerTargets[rel.ID] = rel.Target
				}
			}
			doc.PrinterSettings = map[string][]byte{}
		}
		props.Printer = printerTargets[props.Printer]
		if props.Printer != "" && doc.PrinterSettings[props.Printer] == nil {
			doc.PrinterSettings[props.Printer], err = readEntry(r, "word/"+props.Printer)
			if err != nil {
				return nil, err
			}
		}
	}
	if len(doc.Sections) == 0 {
		doc.Sections = append(doc.Sections, ir.Section{})
	}
	settingsXML, settingsErr := readOptionalEntry(r, "word/settings.xml")
	if settingsErr != nil {
		return nil, settingsErr
	}
	var settings struct {
		Even *xmlValAttr `xml:"evenAndOddHeaders"`
	}
	if len(settingsXML) > 0 {
		if err := xml.Unmarshal(settingsXML, &settings); err != nil {
			return nil, err
		}
	}
	even := settings.Even != nil && settings.Even.Val != "0" && settings.Even.Val != "false" && settings.Even.Val != "off"
	doc.EvenAndOddHeaders = &even
	return doc, nil
}

type xmlNotes struct {
	Notes []xmlNote `xml:",any"`
}

type xmlNote struct {
	ID      string `xml:"id,attr"`
	Type    string `xml:"type,attr"`
	Content string `xml:",innerxml"`
}

func parseNotes(content []byte, doc *ir.Document, element string, context *parseCtx) (map[string]ir.Footnote, error) {
	var source xmlNotes
	if err := xml.Unmarshal(content, &source); err != nil {
		return nil, err
	}
	result := make(map[string]ir.Footnote)
	for _, note := range source.Notes {
		if note.ID == "" {
			continue
		}
		footnote := ir.Footnote{ID: note.ID}
		decoder := xml.NewDecoder(strings.NewReader(`<w:` + element + ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + note.Content + `</w:` + element + `>`))
		if err := advanceToNS(decoder, wNS, element); err != nil {
			return nil, err
		}
		if err := parseBlocks(decoder, element, &footnote.Blocks, context); err != nil {
			return nil, err
		}
		if note.Type == "separator" || note.Type == "continuationSeparator" {
			doc.NoteSeparators = append(doc.NoteSeparators, ir.NoteSeparator{Type: note.Type, Endnote: element == "endnote", Note: footnote})
		} else if note.Type == "" || note.Type == "normal" {
			result[note.ID] = footnote
		} else {
			doc.UnsupportedDOCX = append(doc.UnsupportedDOCX, element+"s")
		}
	}
	return result, nil
}

type xmlRelationships struct {
	Relationships []xmlRelationship `xml:"Relationship"`
}

type xmlRelationship struct {
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

func readRelationships(reader *zip.Reader) (map[string]imageResource, map[string]string, map[string]*ir.HeaderFooter, map[string]*ir.HeaderFooter, error) {
	content, err := readOptionalEntry(reader, "word/_rels/document.xml.rels")
	if err != nil || len(content) == 0 {
		return nil, nil, nil, nil, err
	}
	var relationships xmlRelationships
	if err := xml.Unmarshal(content, &relationships); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("ooxml: parse document relationships: %w", err)
	}
	images := make(map[string]imageResource)
	hyperlinks := make(map[string]string)
	headers := make(map[string]*ir.HeaderFooter)
	footers := make(map[string]*ir.HeaderFooter)
	for _, relationship := range relationships.Relationships {
		if strings.HasSuffix(relationship.Type, "/hyperlink") && relationship.TargetMode == "External" {
			hyperlinks[relationship.ID] = relationship.Target
			continue
		}
		if strings.HasSuffix(relationship.Type, "/header") || strings.HasSuffix(relationship.Type, "/footer") {
			target := relationshipTarget("word/document.xml", relationship.Target)
			data, readErr := readOptionalEntry(reader, target)
			if readErr != nil {
				return nil, nil, nil, nil, readErr
			}
			root := "hdr"
			destination := headers
			if strings.HasSuffix(relationship.Type, "/footer") {
				root = "ftr"
				destination = footers
			}
			partImages, partLinks, resourceErr := readPartResources(reader, target)
			if resourceErr != nil {
				return nil, nil, nil, nil, resourceErr
			}
			value, parseErr := parseHeaderFooter(data, root, ir.HeaderFooterDefault, &parseCtx{images: partImages, hyperlinks: partLinks})
			if parseErr != nil {
				return nil, nil, nil, nil, parseErr
			}
			destination[relationship.ID] = value
			continue
		}
		if !strings.HasSuffix(relationship.Type, "/image") || relationship.TargetMode == "External" {
			continue
		}
		target := relationshipTarget("word/document.xml", relationship.Target)
		data, readErr := readOptionalEntry(reader, target)
		if readErr != nil {
			return nil, nil, nil, nil, readErr
		}
		if len(data) == 0 {
			continue
		}
		images[relationship.ID] = imageResource{Data: data, Format: imageFormat(target)}
	}
	return images, hyperlinks, headers, footers, nil
}

func relationshipTarget(source, target string) string {
	if strings.HasPrefix(target, "/") {
		return path.Clean(target[1:])
	}
	return path.Clean(path.Join(path.Dir(source), target))
}

func imageFormat(name string) ir.ImageFormat {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return ir.ImageJPEG
	case ".gif":
		return ir.ImageGIF
	case ".svg":
		return ir.ImageSVG
	default:
		return ir.ImagePNG
	}
}

func readOptionalEntry(r *zip.Reader, name string) ([]byte, error) {
	for _, file := range r.File {
		if file.Name != name {
			continue
		}
		stream, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("ooxml: open %s: %w", name, err)
		}
		content, err := io.ReadAll(stream)
		_ = stream.Close()
		return content, err
	}
	return nil, nil
}

func parseCoreProperties(content []byte, document *ir.Document) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	for {
		token, err := decoder.Token()
		if err != nil {
			return
		}
		element, ok := token.(xml.StartElement)
		if !ok || (element.Name.Local != "title" && element.Name.Local != "creator") {
			continue
		}
		var value string
		if decoder.DecodeElement(&value, &element) != nil {
			return
		}
		if element.Name.Local == "title" {
			document.Meta.Title = value
		} else {
			document.Meta.Author = value
		}
	}
}

func readEntry(r *zip.Reader, name string) ([]byte, error) {
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("ooxml: open %s: %w", name, err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		return data, err
	}
	if name == "word/document.xml" {
		return nil, ErrMissingDocumentXML
	}
	return nil, fmt.Errorf("ooxml: %s missing", name)
}

func readPartResources(reader *zip.Reader, part string) (map[string]imageResource, map[string]string, error) {
	images := make(map[string]imageResource)
	links := make(map[string]string)
	content, err := readOptionalEntry(reader, path.Join(path.Dir(part), "_rels", path.Base(part)+".rels"))
	if err != nil {
		return nil, nil, err
	}
	if len(content) == 0 {
		return images, links, nil
	}
	var source xmlRelationships
	if err := xml.Unmarshal(content, &source); err != nil {
		return nil, nil, err
	}
	for _, relationship := range source.Relationships {
		if strings.HasSuffix(relationship.Type, "/hyperlink") && relationship.TargetMode == "External" {
			links[relationship.ID] = relationship.Target
			continue
		}
		if !strings.HasSuffix(relationship.Type, "/image") || relationship.TargetMode == "External" {
			continue
		}
		target := relationshipTarget(part, relationship.Target)
		data, err := readOptionalEntry(reader, target)
		if err != nil {
			return nil, nil, err
		}
		if len(data) > 0 {
			images[relationship.ID] = imageResource{Data: data, Format: imageFormat(target)}
		}
	}
	return images, links, nil
}
