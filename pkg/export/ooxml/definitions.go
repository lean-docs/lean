package ooxml

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

func RetainDefinition(doc *ir.Document, name string, data []byte) {
	var generated string
	switch name {
	case "word/styles.xml":
		if len(doc.Styles.Named) > 0 || doc.Styles.Defaults != (ir.RunAttrs{}) {
			generated = stylesXML(doc.Styles)
		}
	case "word/numbering.xml":
		if len(doc.Styles.Numbering) > 0 || len(doc.Styles.AbstractNumbering) > 0 {
			generated = numberingXML(doc.Styles.Numbering, doc.Styles)
		}
	case "word/settings.xml":
		if doc.EvenAndOddHeaders != nil && *doc.EvenAndOddHeaders {
			generated = evenSettings
		}
	case "word/webSettings.xml", "word/stylesWithEffects.xml", "word/theme/theme1.xml", "word/fontTable.xml":
	default:
		return
	}
	if string(data) == generated {
		return
	}
	if doc.DOCXDefinitions == nil {
		doc.DOCXDefinitions = map[string]ir.DOCXDefinition{}
	}
	doc.DOCXDefinitions[name] = ir.DOCXDefinition{Source: data, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(generated)))}
}

const evenSettings = xmlDeclaration + `<w:settings xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:evenAndOddHeaders/></w:settings>`

func (s *packageState) restoreDefinitions(parts map[string]string) error {
	for name, part := range s.doc.DOCXDefinitions {
		switch name {
		case "word/styles.xml", "word/numbering.xml", "word/settings.xml", "word/webSettings.xml", "word/stylesWithEffects.xml", "word/theme/theme1.xml", "word/fontTable.xml":
		default:
			return fmt.Errorf("unexpected definition part %s", name)
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(parts[name]))) != part.Digest {
			if name == "word/styles.xml" || name == "word/numbering.xml" {
				updated, err := appendDefinitions(part, parts[name])
				if err != nil {
					return fmt.Errorf("cannot replace imported %s without losing properties: %w", name, err)
				}
				parts[name] = updated
				continue
			}
			if name != "word/settings.xml" {
				return fmt.Errorf("cannot replace imported %s without losing properties", name)
			}
			updated, err := setEvenHeaders(part.Source, s.hasEvenVariant())
			if err != nil {
				return err
			}
			parts[name] = updated
			continue
		}
		parts[name] = string(part.Source)
	}
	return nil
}

func setEvenHeaders(data []byte, enabled bool) (string, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var tag string
	if enabled {
		tag = `<w:evenAndOddHeaders xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"/>`
	}
	for {
		start := d.InputOffset()
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "evenAndOddHeaders" {
			if err := d.Skip(); err != nil {
				return "", err
			}
			return string(data[:start]) + tag + string(data[d.InputOffset():]), nil
		}
		if el, ok := tok.(xml.EndElement); ok && el.Name.Local == "settings" {
			prefix := string(data[:start])
			if d.InputOffset() == start && strings.HasSuffix(prefix, "/>") {
				return strings.TrimSuffix(prefix, "/>") + ">" + tag + "</w:settings>", nil
			}
			return prefix + tag + string(data[start:]), nil
		}
	}
	return "", fmt.Errorf("missing settings")
}

func withIgnorableNamespaces(content string, uris []string) string {
	start := len(xmlDeclaration)
	if !strings.HasPrefix(content, xmlDeclaration) {
		return content
	}
	i := strings.IndexByte(content[start:], '>')
	if i < 0 {
		return content
	}
	var attrs strings.Builder
	attrs.WriteString(` xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"`)
	names := make([]string, len(uris))
	for i, uri := range uris {
		names[i] = fmt.Sprintf("ign%d", i)
		attrs.WriteString(` xmlns:` + names[i] + `="` + escape(uri) + `"`)
	}
	attrs.WriteString(` mc:Ignorable="` + strings.Join(names, " ") + `"`)
	return content[:start+i] + attrs.String() + content[start+i:]
}

type definitionEntry struct {
	element, id string
	start, end  int
}

func definitionEntries(data string) ([]definitionEntry, int, error) {
	d := xml.NewDecoder(strings.NewReader(data))
	var entries []definitionEntry
	root := false
	for {
		start := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			return nil, 0, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if !root {
				root = true
				continue
			}
			if err := d.Skip(); err != nil {
				return nil, 0, err
			}
			name := el.Name.Local
			switch name {
			case "style", "abstractNum", "num":
				for _, a := range el.Attr {
					if a.Name.Local == name+"Id" {
						entries = append(entries, definitionEntry{name, a.Value, start, int(d.InputOffset())})
					}
				}
			case "numIdMacAtCleanup":
				return entries, start, nil
			}
		case xml.EndElement:
			if start == int(d.InputOffset()) {
				return nil, 0, fmt.Errorf("empty definition root")
			}
			return entries, start, nil
		}
	}
}

// Only splice in new definitions if removing them reproduces the original digest.
func appendDefinitions(part ir.DOCXDefinition, generated string) (string, error) {
	source := string(part.Source)
	existing, end, err := definitionEntries(source)
	if err != nil {
		return "", err
	}
	ids := map[[2]string]bool{}
	beforeNums := end
	for _, e := range existing {
		ids[[2]string{e.element, e.id}] = true
		if e.element == "num" {
			beforeNums = min(beforeNums, e.start)
		}
	}
	entries, _, err := definitionEntries(generated)
	if err != nil {
		return "", err
	}
	var base, abstract, tail strings.Builder
	offset := 0
	for _, e := range entries {
		if ids[[2]string{e.element, e.id}] {
			continue
		}
		base.WriteString(generated[offset:e.start])
		offset = e.end
		fragment := strings.Replace(generated[e.start:e.end], " ", ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" `, 1)
		if e.element == "abstractNum" {
			abstract.WriteString(fragment)
		} else {
			tail.WriteString(fragment)
		}
	}
	base.WriteString(generated[offset:])
	if fmt.Sprintf("%x", sha256.Sum256([]byte(base.String()))) != part.Digest {
		return "", fmt.Errorf("existing definitions changed")
	}
	return source[:beforeNums] + abstract.String() + source[beforeNums:end] + tail.String() + source[end:], nil
}
