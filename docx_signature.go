package lean

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	ooxml "github.com/lean-docs/lean/pkg/export/ooxml"
	"github.com/lean-docs/lean/pkg/ir"
)

type structureEvent struct{ name, value string }
type structure map[string][]structureEvent

func compareDOCX(input []byte, d *ir.Document, r *FidelityReport) {
	out, err := ooxml.ExportParts(d)
	if err != nil {
		r.addUnsupported("roundtrip:export")
		return
	}
	a, err := signature(input)
	if err != nil {
		r.addUnsupported("roundtrip:source:" + err.Error())
		return
	}
	files := partReaders{}
	for name, data := range out {
		files[name] = func() ([]byte, error) { return data, nil }
	}
	b, err := files.signature()
	if err != nil {
		r.addUnsupported("roundtrip:output:" + err.Error())
		return
	}
	for part, events := range a {
		other := b[part]
		delete(b, part)
		for i := 0; i < max(len(events), len(other)); i++ {
			var x, y structureEvent
			if i < len(events) {
				x = events[i]
			}
			if i < len(other) {
				y = other[i]
			}
			if x != y {
				if strings.HasPrefix(part, "target:") {
					part = "relationships"
				}
				r.addUnsupported("roundtrip:" + part + ":" + x.name + "/" + y.name)
				break
			}
		}
	}
	for part := range b {
		if strings.HasPrefix(part, "target:") {
			part = "relationships"
		}
		r.addUnsupported("roundtrip:added:" + part)
	}
}

type partReaders map[string]func() ([]byte, error)

func partBytes(f *zip.File) ([]byte, error) {
	stream, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer stream.Close()
	return io.ReadAll(stream)
}

func signature(input []byte) (structure, error) {
	z, e := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if e != nil {
		return nil, e
	}
	files := partReaders{}
	for _, f := range z.File {
		if files[f.Name] != nil {
			return nil, fmt.Errorf("duplicate-part")
		}
		if !f.FileInfo().IsDir() {
			files[f.Name] = func() ([]byte, error) { return partBytes(f) }
		}
	}
	return files.signature()
}

func (files partReaders) signature() (structure, error) {
	result := structure{}
	rels := map[string]map[string]string{}
	media := map[string]string{}
	headers := map[string]string{}
	targets := map[string]map[string]string{}
	for name, f := range files {
		if !strings.HasPrefix(name, "word/") || !strings.Contains(name, "/_rels/") || !strings.HasSuffix(name, ".rels") {
			continue
		}
		part := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
		raw, e := f()
		if e != nil {
			return nil, e
		}
		var list relationshipList
		if e = xml.Unmarshal(raw, &list); e != nil {
			return nil, e
		}
		rels[part] = map[string]string{}
		for _, item := range list.Items {
			t := path.Base(item.Type)
			target := item.Target
			if item.Mode != "External" {
				if strings.HasPrefix(target, "/") {
					target = target[1:]
				} else {
					target = path.Join(path.Dir(part), target)
				}
				switch t {
				case "image":
					if files[target] == nil {
						return nil, fmt.Errorf("missing-image")
					}
					if media[target] == "" {
						data, e := files[target]()
						if e != nil {
							return nil, e
						}
						media[target] = fmt.Sprintf("%x", sha256.Sum256(data))
					}
					target = media[target]
				case "header", "footer":
					if part == "word/document.xml" {
						headers[item.ID] = target
					}
					target = t
				}
			}
			key := item.Type + "|" + item.Mode + "|" + target
			if _, ok := rels[part][item.ID]; ok {
				return nil, fmt.Errorf("duplicate-relationship")
			}
			rels[part][item.ID] = key
			if t == "image" || t == "hyperlink" {
				if targets[part] == nil {
					targets[part] = map[string]string{}
				}
				targets[part][item.ID] = key
			} else {
				result["relationships"] = append(result["relationships"], structureEvent{t, key})
			}
		}
	}
	slices.SortFunc(result["relationships"], func(a, b structureEvent) int { return strings.Compare(a.value, b.value) })
	var main []byte
	for name, f := range files {
		if name == "word/document.xml" {
			var err error
			main, err = f()
			if err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(name, "customXml/") || strings.HasPrefix(name, "word/printerSettings/") {
			data, e := f()
			if e != nil {
				return nil, e
			}
			result[name] = []structureEvent{{"part", fmt.Sprintf("%x", sha256.Sum256(data))}}
		}
		if !strings.HasPrefix(name, "word/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		part := strings.TrimSuffix(strings.TrimPrefix(name, "word/"), ".xml")
		raw, e := f()
		if e != nil {
			return nil, e
		}
		events, e := storyEvents(raw, rels[name])
		if e != nil {
			return nil, fmt.Errorf("%s:%w", part, e)
		}
		addTargets(result, raw, targets[name])
		if strings.HasPrefix(part, "header") || strings.HasPrefix(part, "footer") {
			part = strings.TrimRight(part, "0123456789")
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q", events))))
			for id, target := range headers {
				if target == name {
					rels["word/document.xml"][id] += "|" + digest
				}
			}
			result[part] = append(result[part], structureEvent{part, digest})
		} else {
			result[part] = events
		}
	}
	events, err := storyEvents(main, rels["word/document.xml"])
	if err != nil {
		return nil, fmt.Errorf("document:%w", err)
	}
	addTargets(result, main, targets["word/document.xml"])
	result["document"] = events
	for _, part := range []string{"header", "footer"} {
		slices.SortFunc(result[part], func(a, b structureEvent) int { return strings.Compare(a.value, b.value) })
	}
	return result, nil
}

// addTargets records the image and hyperlink relationships a part references.
// A relationship no element references draws nothing, so dropping it on save
// is not a difference.
func addTargets(result structure, raw []byte, targets map[string]string) {
	if len(targets) == 0 {
		return
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, e := d.Token()
		if e != nil {
			return
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range el.Attr {
			if key, ok := targets[a.Value]; ok && a.Name.Space == relNS {
				result["target:"+key] = []structureEvent{{path.Base(strings.SplitN(key, "|", 2)[0]), key}}
			}
		}
	}
}

const compatibilityNS = "http://schemas.openxmlformats.org/markup-compatibility/2006"
const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
const word14NS = "http://schemas.microsoft.com/office/word/2010/wordml"

type storyNode struct {
	structureEvent
	children []*storyNode
}

func expanded(n xml.Name) string {
	if n.Space == wordNS {
		return n.Local
	}
	return "{" + n.Space + "}" + n.Local
}

type namespaceScope map[string][]string

func (scope namespaceScope) push(attrs []xml.Attr) []string {
	var prefixes []string
	for _, a := range attrs {
		if a.Name.Space == "xmlns" {
			prefix := a.Name.Local
			scope[prefix] = append(scope[prefix], a.Value)
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

func (scope namespaceScope) resolve(value string) ([]string, error) {
	names := strings.Fields(value)
	for i, prefix := range names {
		stack := scope[prefix]
		if len(stack) == 0 {
			return nil, fmt.Errorf("undeclared-prefix")
		}
		names[i] = stack[len(stack)-1]
	}
	slices.Sort(names)
	return names, nil
}

func ignorableNamespaces(data []byte) []string {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, e := d.Token()
		if e != nil {
			return nil
		}
		root, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range root.Attr {
			if a.Name == (xml.Name{Space: compatibilityNS, Local: "Ignorable"}) {
				scope := namespaceScope{}
				scope.push(root.Attr)
				uris, _ := scope.resolve(a.Value)
				return uris
			}
		}
		return nil
	}
}

func storyEvents(raw []byte, rels map[string]string) ([]structureEvent, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	root := new(storyNode)
	stack := []*storyNode{root}
	ids := map[uint64]bool{}
	scope := namespaceScope{}
	var declarations [][]string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		parent := stack[len(stack)-1]
		switch el := tok.(type) {
		case xml.StartElement:
			name := expanded(el.Name)
			if name == "p" || name == "tr" {
				for _, a := range el.Attr {
					if a.Name == (xml.Name{Space: word14NS, Local: "paraId"}) {
						n, e := strconv.ParseUint(a.Value, 16, 31)
						if e != nil || len(a.Value) != 8 || n == 0 || ids[n] {
							return nil, fmt.Errorf("paragraph-id")
						}
						ids[n] = true
					}
				}
			}
			declarations = append(declarations, scope.push(el.Attr))
			attrs, e := storyAttributes(name, el.Attr, rels, scope)
			if e != nil {
				return nil, e
			}
			stack = append(stack, &storyNode{structureEvent: structureEvent{name, attrs}})
		case xml.CharData:
			if len(el) > 0 && (textElement(parent.name) || len(bytes.TrimSpace(el)) != 0) {
				parent.children = append(parent.children, &storyNode{structureEvent: structureEvent{"#text", string(el)}})
			}
		case xml.EndElement:
			for _, prefix := range declarations[len(declarations)-1] {
				scope[prefix] = scope[prefix][:len(scope[prefix])-1]
			}
			declarations = declarations[:len(declarations)-1]
			stack = stack[:len(stack)-1]
			if parent.empty() {
				continue
			}
			parent.orderProperties()
			outer := stack[len(stack)-1]
			if parent.name == "hyperlink" && len(outer.children) > 0 {
				prev := outer.children[len(outer.children)-1]
				if prev.structureEvent == parent.structureEvent {
					prev.children = append(prev.children, parent.children...)
					continue
				}
			}
			outer.children = append(outer.children, parent)
		}
	}
	var events []structureEvent
	for _, child := range root.children {
		child.emit(&events)
	}
	return events, nil
}

var propertyChildren = map[string][]string{
	"tcMar":       {"top", "start", "left", "bottom", "end", "right"},
	"tblCellMar":  {"top", "start", "left", "bottom", "end", "right"},
	"tblBorders":  {"top", "start", "left", "bottom", "end", "right", "insideH", "insideV"},
	"tcBorders":   {"top", "start", "left", "bottom", "end", "right", "insideH", "insideV", "tl2br", "tr2bl"},
	"pBdr":        {"top", "left", "bottom", "right", "between", "bar"},
	"pgBorders":   {"top", "left", "bottom", "right"},
	"numPr":       {"ilvl", "numId"},
	"pPr":         {"pStyle", "keepNext", "keepLines", "pageBreakBefore", "framePr", "widowControl", "numPr", "pBdr", "shd", "tabs", "bidi", "spacing", "ind", "jc", "outlineLvl", "rPr", "sectPr"},
	"rPr":         {"rStyle", "rFonts", "b", "bCs", "i", "iCs", "noProof", "vanish", "webHidden", "u", "strike", "smallCaps", "caps", "sz", "szCs", "color", "vertAlign", "highlight", "shd", "spacing", "rtl", "lang", "rPrChange"},
	"tblPr":       {"tblStyle", "tblStyleRowBandSize", "tblStyleColBandSize", "tblW", "jc", "tblInd", "tblBorders", "shd", "tblCellMar", "tblLook"},
	"trPr":        {"ins", "del", "cantSplit", "tblHeader", "trHeight"},
	"tcPr":        {"tcW", "gridSpan", "vMerge", "tcBorders", "shd", "tcMar", "vAlign"},
	"sectPr":      {"endnotePr", "type", "pgSz", "pgMar", "pgBorders", "pgNumType", "cols", "formProt", "titlePg", "textDirection", "bidi", "docGrid", "printerSettings"},
	"style":       {"name", "basedOn", "pPr", "rPr", "tblPr", "tcPr", "tblStylePr"},
	"tblStylePr":  {"pPr", "rPr", "tcPr"},
	"lvl":         {"start", "numFmt", "pStyle", "lvlText", "lvlJc", "pPr", "rPr"},
	"lvlOverride": {"startOverride", "lvl"},
}

func (n *storyNode) orderProperties() {
	if len(n.children) < 2 {
		return
	}
	names := propertyChildren[n.name]
	if names == nil {
		return
	}
	children := n.children
	if n.name == "sectPr" {
		count := 0
		for _, c := range n.children {
			if c.name != "headerReference" && c.name != "footerReference" {
				break
			}
			count++
		}
		slices.SortFunc(n.children[:count], func(a, b *storyNode) int {
			if a.name != b.name {
				return strings.Compare(a.name, b.name)
			}
			return strings.Compare(a.value, b.value)
		})
		children = children[count:]
	}
	for _, child := range children {
		if !slices.Contains(names, child.name) {
			return
		}
	}
	slices.SortStableFunc(children, func(a, b *storyNode) int {
		if a.name == "tblStylePr" && b.name == a.name {
			return strings.Compare(a.value, b.value)
		}
		return strings.Compare(a.name, b.name)
	})
}

func (n *storyNode) empty() bool {
	if len(n.children) != 0 {
		return false
	}
	switch n.name {
	case "proofErr", "lastRenderedPageBreak":
		return true
	case "trPr", "rPr", "pPr", "t", "r":
		return n.value == ""
	}
	return false
}

func storyAttributes(name string, attrs []xml.Attr, rels map[string]string, scope namespaceScope) (string, error) {
	var pairs []string
	for _, a := range attrs {
		if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" || a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" {
			continue
		}
		if (name == "p" || name == "tr") && a.Name.Space == word14NS && a.Name.Local == "textId" {
			continue
		}
		k, v := expanded(a.Name), a.Value
		if a.Name == (xml.Name{Space: compatibilityNS, Local: "Ignorable"}) || name == "{"+compatibilityNS+"}Choice" && k == "{}Requires" {
			uris, e := scope.resolve(v)
			if e != nil {
				return "", e
			}
			v = strings.Join(uris, " ")
		}
		if (name == "fldSimple" || name == "fldChar") && (k == "dirty" || k == "fldLock") {
			switch v {
			case "true", "on":
				v = "1"
			case "0", "false", "off":
				continue
			}
		}
		if name == "{urn:schemas-microsoft-com:vml}shape" && k == "{}style" {
			v = vmlStyle(v)
		}
		if name == "{urn:schemas-microsoft-com:vml}fill" && k == "{}opacity" {
			v = vmlNumber(v)
		}
		if name == "{http://schemas.openxmlformats.org/drawingml/2006/main}xfrm" && (k == "{}rot" || k == "{}flipH" || k == "{}flipV") && v == "0" {
			continue
		}
		if a.Name.Space == wordNS {
			switch k {
			case "rsidR", "rsidP", "rsidRPr", "rsidRDefault", "rsidDel", "rsidSect", "rsidTr":
				continue
			}
			switch {
			case name == "tab" && k == "leader" && v == "none",
				name == "br" && k == "clear" && v == "none",
				name == "br" && k == "type" && v == "textWrapping",
				name == "vMerge" && k == "val" && v == "continue":
				continue
			}
			if k == "val" {
				switch name {
				case "cantSplit", "b", "i", "bCs", "iCs", "rtl", "bidi", "noProof", "webHidden", "vanish", "keepLines", "keepNext", "pageBreakBefore", "widowControl", "titlePg", "strike", "caps", "smallCaps":
					switch v {
					case "1", "on", "true":
						continue
					case "false", "off":
						v = "0"
					}
				}
			}
		}
		if a.Name.Space == relNS {
			target, ok := rels[v]
			if !ok {
				return "", fmt.Errorf("missing-relationship:%s", name)
			}
			v = target
		}
		pairs = append(pairs, strconv.Quote(k)+strconv.Quote(v))
	}
	slices.Sort(pairs)
	return strings.Join(pairs, ""), nil
}

func sameNode(a, b *storyNode) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && a.structureEvent == b.structureEvent && slices.EqualFunc(a.children, b.children, sameNode)
}

func (n *storyNode) properties() *storyNode {
	if len(n.children) > 0 && n.children[0].name == "rPr" {
		return n.children[0]
	}
	return nil
}

func (n *storyNode) emit(events *[]structureEvent) {
	*events = append(*events, n.structureEvent)
	if n.name == "#text" {
		return
	}
	var last *storyNode
	merged := n.children[:0]
	for _, c := range n.children {
		if c.name == "r" && last != nil && c.structureEvent == last.structureEvent && sameNode(c.properties(), last.properties()) {
			content := c.children
			if c.properties() != nil {
				content = content[1:]
			}
			last.children = append(last.children, content...)
			continue
		}
		last = c
		merged = append(merged, c)
	}
	for i := 0; i < len(merged); {
		c := merged[i]
		i++
		if c.name == "t" && len(c.children) == 1 && c.children[0].name == "#text" {
			var text strings.Builder
			text.WriteString(c.children[0].value)
			for i < len(merged) && merged[i].structureEvent == c.structureEvent && len(merged[i].children) == 1 && merged[i].children[0].name == "#text" {
				text.WriteString(merged[i].children[0].value)
				i++
			}
			c.children[0].value = text.String()
		}
		c.emit(events)
	}
	*events = append(*events, structureEvent{"/" + n.name, ""})
}

func vmlNumber(s string) string {
	if !strings.Contains(s, ".") || strings.Trim(s, "0123456789.") != "" || strings.Count(s, ".") != 1 || s == "." {
		return s
	}
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	}
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

type relationshipList struct {
	Items []struct {
		ID     string `xml:"Id,attr"`
		Type   string `xml:"Type,attr"`
		Target string `xml:"Target,attr"`
		Mode   string `xml:"TargetMode,attr"`
	} `xml:"Relationship"`
}

func textElement(name string) bool {
	switch name {
	case "t", "instrText", "delText", "delInstrText", "{http://schemas.openxmlformats.org/drawingml/2006/main}t", "{http://schemas.openxmlformats.org/officeDocument/2006/math}t":
		return true
	}
	return false
}

func vmlStyle(v string) string {
	fields := strings.Split(v, ";")
	for i, field := range fields {
		key, val, ok := strings.Cut(field, ":")
		if !ok {
			continue
		}
		switch key {
		case "width", "height", "margin-left", "margin-top":
			if strings.HasSuffix(val, "pt") {
				fields[i] = key + ":" + vmlNumber(strings.TrimSuffix(val, "pt")) + "pt"
			} else if val == "0" {
				fields[i] = key + ":0pt"
			}
		}
	}
	return strings.Join(fields, ";")
}
