package lean_test

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	lean "github.com/lean-docs/lean"
	"github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

func referenceXML(t *testing.T, data []byte, part, tags string) []string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(editingPart(t, data, "word/"+part+".xml")))
	var out, stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out
		}
		require.NoError(t, err)
		switch el := tok.(type) {
		case xml.StartElement:
			name := el.Name.Local
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, name)
			if !slices.Contains(strings.Fields(tags), name) {
				continue
			}
			attrs := map[string]string{}
			for _, a := range el.Attr {
				attrs[a.Name.Local] = a.Value
			}
			entry := parent + "/" + name
			switch name {
			case "rtl", "bidi":
				if slices.Contains([]string{"false", "0", "off"}, attrs["val"]) {
					entry += ":off"
				}
			case "bookmarkStart", "bookmarkEnd", "comment", "commentReference", "commentRangeStart", "commentRangeEnd", "footnoteReference", "endnoteReference", "endnote":
				entry += ":" + attrs["id"] + ":" + attrs["name"] + ":" + attrs["type"] + ":" + attrs["author"] + ":" + attrs["date"] + ":" + attrs["initials"]
			case "symEx", "sym":
				entry += ":" + attrs["font"] + ":" + attrs["char"]
			case "blip":
				require.NotEmpty(t, attrs["embed"])
			case "extent":
				entry += ":" + attrs["cx"] + ":" + attrs["cy"]
			case "num":
				entry += ":" + attrs["numId"]
			case "abstractNum":
				entry += ":" + attrs["abstractNumId"]
			case "lvl", "lvlOverride":
				entry += ":" + attrs["ilvl"]
			case "Choice":
				entry += ":" + attrs["Requires"]
			case "framePr":
				entry += ":" + attrs["wrap"] + ":" + attrs["vAnchor"] + ":" + attrs["hAnchor"] + ":" + attrs["xAlign"] + ":" + attrs["y"]
			case "fldChar":
				entry += ":" + attrs["fldCharType"]
			case "t", "instrText":
				var value string
				require.NoError(t, dec.DecodeElement(&value, &el))
				stack = stack[:len(stack)-1]
				entry += ":" + value
			default:
				entry += ":" + attrs["val"]
			}
			out = append(out, entry)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
}

func referenceDOCX(t *testing.T, name string) []byte {
	t.Helper()
	src, err := os.ReadFile("testdata/fixtures/ooxml/reference/" + name + ".docx")
	require.NoError(t, err)
	return src
}

func TestReferenceRoundTrip(t *testing.T) {
	for _, name := range []string{
		"core/tdf121670_columnsInSectionsOnly", "docx-rs/image_in_textbox", "docx-rs/image_inline_and_anchor", "docx-rs/override", "docx-rs/page_num_in_header", "docx-rs/toc1",
		"mammoth.js/comments", "mammoth.js/endnotes", "mammoth.js/footnote-hyperlink", "poi/bookmarks", "poi/Bug60337", "poi/rtl", "poi/table_footnotes",
	} {
		t.Run(name, func(t *testing.T) {
			src := referenceDOCX(t, name)
			d, report, err := lean.OpenDOCX(src)
			require.NoError(t, err)
			require.True(t, report.Editable, report.Unsupported)
			encoded, err := json.Marshal(d)
			require.NoError(t, err)
			var clone ir.Document
			require.NoError(t, json.Unmarshal(encoded, &clone))
			out, saved, err := lean.SaveDOCX(&clone)
			require.NoError(t, err, saved.Unsupported)
			after, reopened, err := lean.OpenDOCX(out)
			require.NoError(t, err)
			require.True(t, reopened.Editable, reopened.Unsupported)
			compare := func(part, tags string) {
				t.Helper()
				before := referenceXML(t, src, part, tags)
				require.NotEmpty(t, before)
				require.Equal(t, before, referenceXML(t, out, part, tags))
			}
			compare("document", "p t AlternateContent Choice Fallback sectPr bookmarkStart bookmarkEnd rtl bidi hyperlink symEx sym anchor inline txbxContent extent blip commentRangeStart commentRangeEnd commentReference footnoteReference endnoteReference numFmt sdt id docPartGallery fldChar instrText")
			require.Equal(t, d.NoteSeparators, after.NoteSeparators)
			require.Len(t, after.Sections, len(d.Sections))
			for i, s := range d.Sections {
				require.Equal(t, s.Properties.BiDi, after.Sections[i].Properties.BiDi)
				require.Equal(t, s.Properties.EndnoteFormat, after.Sections[i].Properties.EndnoteFormat)
				require.Equal(t, s.Blocks, after.Sections[i].Blocks)
			}
			if name == "mammoth.js/comments" || name == "mammoth.js/endnotes" {
				part := strings.TrimPrefix(name, "mammoth.js/")
				for _, data := range [][]byte{src, out} {
					require.Contains(t, editingPart(t, data, "word/_rels/document.xml.rels"), `Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/`+part+`" Target="`+part+`.xml"`)
					require.Contains(t, editingPart(t, data, "[Content_Types].xml"), `PartName="/word/`+part+`.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.`+part+`+xml"`)
				}
			}
			switch name {
			case "docx-rs/override", "docx-rs/page_num_in_header", "docx-rs/toc1":
				compare("numbering", "abstractNum lvl numFmt lvlText start num abstractNumId lvlOverride startOverride")
				require.Equal(t, d.Styles.Numbering, after.Styles.Numbering)
				require.Equal(t, d.Styles.AbstractNumbering, after.Styles.AbstractNumbering)
				require.Equal(t, d.Styles.NumberingSources, after.Styles.NumberingSources)
				if name == "docx-rs/override" {
					l := d.Styles.Numbering[2].Levels[0]
					require.Equal(t, 10, l.Start)
					require.Equal(t, "override %1.", l.Text)
				}
				if name == "docx-rs/page_num_in_header" {
					tags := "sdt id docPartGallery framePr fldChar instrText t"
					for _, part := range []string{"header1", "header2"} {
						original := referenceXML(t, src, part, tags)
						require.Contains(t, [][]string{referenceXML(t, out, "header1", tags), referenceXML(t, out, "header2", tags)}, original)
					}
					require.Equal(t, d.Sections[0].Header, after.Sections[0].Header)
					require.Equal(t, d.Sections[0].Headers, after.Sections[0].Headers)
				}
			case "mammoth.js/endnotes":
				compare("endnotes", "endnote endnoteRef p t separator continuationSeparator")
				require.Len(t, d.Sections[0].Blocks[0].(*ir.Paragraph).Endnotes, 2)
			case "mammoth.js/comments":
				compare("comments", "comment p rStyle annotationRef t")
				require.Len(t, d.Comments, 2)
				require.Equal(t, d.Comments, after.Comments)
			case "poi/table_footnotes":
				compare("document", "rStyle footnoteReference")
				require.Contains(t, editingPart(t, out, "word/document.xml"), `<w:rStyle w:val="a6"/></w:rPr><w:footnoteReference`)
			case "mammoth.js/footnote-hyperlink":
				compare("footnotes", "footnoteRef t hyperlink bookmarkStart bookmarkEnd")
				require.Contains(t, editingPart(t, out, "word/_rels/footnotes.xml.rels"), "http://www.example.com")
			case "docx-rs/image_in_textbox":
				compare("document", "Choice Fallback txbxContent blip")
				shape := d.Sections[0].Blocks[0].(*ir.Shape)
				require.True(t, shape.TextBox && shape.Anchor.Floating)
				require.NotEmpty(t, shape.Blocks[2].(*ir.Image).Data)
			}
		})
	}
}

func TestReadOnlyReferences(t *testing.T) {
	for name, feature := range map[string]string{"poi/60316": "content-controls", "poi/delins": "tracked-change-structure"} {
		t.Run(name, func(t *testing.T) {
			d, report, err := lean.OpenDOCX(referenceDOCX(t, name))
			require.NoError(t, err)
			require.False(t, report.Editable)
			require.Contains(t, report.Unsupported, feature)
			if name == "poi/60316" {
				require.Contains(t, report.Unsupported, "drawing-content")
			}
			_, _, err = lean.SaveDOCX(d)
			require.ErrorIs(t, err, lean.ErrUnsupportedDocument)
		})
	}
}

func TestModifiedControlRoundTrip(t *testing.T) {
	d, _, err := lean.OpenDOCX(referenceDOCX(t, "docx-rs/toc1"))
	require.NoError(t, err)
	p := d.Sections[0].Blocks[0].(*ir.Paragraph)
	require.NotNil(t, p.Control)
	p.Runs = append(p.Runs, ir.Run{Text: "edit"})
	out, report, err := lean.SaveDOCX(d)
	require.NoError(t, err, report.Unsupported)
	after, _, err := lean.OpenDOCX(out)
	require.NoError(t, err)
	require.Equal(t, p, after.Sections[0].Blocks[0])
}

func TestExplicitStartOverrides(t *testing.T) {
	src, err := os.ReadFile("testdata/fixtures/ooxml/libreoffice/mixednumberings.docx")
	require.NoError(t, err)
	doc, _, err := lean.OpenDOCX(src)
	require.NoError(t, err)
	out, err := ooxml.Export(doc)
	require.NoError(t, err)
	before := referenceXML(t, src, "numbering", "num lvlOverride startOverride")
	require.Contains(t, before, "lvlOverride/startOverride:1")
	require.Equal(t, before, referenceXML(t, out, "numbering", "num lvlOverride startOverride"))
	reopened, _, err := lean.OpenDOCX(out)
	require.NoError(t, err)
	require.Equal(t, doc.Styles.Numbering, reopened.Styles.Numbering)
}

func TestEndnoteAnchorsFollowEdits(t *testing.T) {
	d, _, err := lean.OpenDOCX(referenceDOCX(t, "mammoth.js/endnotes"))
	require.NoError(t, err)
	id := d.Sections[0].Blocks[0].BlockID()
	split, err := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{
		{ID: "text.replace", Block: id, Start: 0, End: 0, Text: "Hi "},
		{ID: "paragraph.split", Block: id, At: 8},
	})
	require.NoError(t, err)
	require.Equal(t, 7, *split.Sections[0].Blocks[0].(*ir.Paragraph).Endnotes[0].Offset)
	require.Equal(t, 0, *split.Sections[0].Blocks[1].(*ir.Paragraph).Endnotes[0].Offset)
	joined, err := lean.ApplyDOCXCommands(split, []lean.DocumentCommand{{ID: "paragraph.join", Block: id}})
	require.NoError(t, err)
	out, _, err := lean.SaveDOCX(joined)
	require.NoError(t, err)
	reopened, _, err := lean.OpenDOCX(out)
	require.NoError(t, err)
	notes := reopened.Sections[0].Blocks[0].(*ir.Paragraph).Endnotes
	require.Len(t, notes, 2)
	require.Equal(t, 7, *notes[0].Offset)
	require.Equal(t, 8, *notes[1].Offset)
}

func TestEditOutsideControl(t *testing.T) {
	src := referenceDOCX(t, "docx-rs/page_num_in_header")
	d, _, err := lean.OpenDOCX(src)
	require.NoError(t, err)
	edited, err := lean.ApplyDOCXCommands(d, []lean.DocumentCommand{{ID: "text.replace", Block: d.Sections[0].Blocks[0].BlockID(), Text: "New "}})
	require.NoError(t, err)
	out, _, err := lean.SaveDOCX(edited)
	require.NoError(t, err)
	reopened, _, err := lean.OpenDOCX(out)
	require.NoError(t, err)
	require.Contains(t, editingPart(t, out, "word/document.xml"), "New ")
	require.Equal(t, d.Sections[0].Header, reopened.Sections[0].Header)
	require.Equal(t, d.Sections[0].Headers, reopened.Sections[0].Headers)
}
