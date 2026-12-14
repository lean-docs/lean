package ooxml

import (
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

type threadPart struct{ name, year, content string }

func threadParts(doc *ir.Document) []threadPart {
	var ex, ids, dates, people strings.Builder
	para := map[string]string{}
	for _, c := range doc.Comments {
		if n := len(c.Paragraphs); n > 0 {
			para[c.ID] = escape(c.Paragraphs[n-1].ParaID)
		}
	}
	for _, c := range doc.Comments {
		if c.Extended {
			ex.WriteString(`<w15:commentEx w15:paraId="` + para[c.ID] + `"`)
			if c.ParentID != "" {
				ex.WriteString(` w15:paraIdParent="` + para[c.ParentID] + `"`)
			}
			ex.WriteString(` w15:done="` + drawingFlag(c.Done) + `"/>`)
		}
		if c.DurableID != "" {
			ids.WriteString(`<w16cid:commentId w16cid:paraId="` + para[c.ID] + `" w16cid:durableId="` + escape(c.DurableID) + `"/>`)
			if c.DateUTC != "" {
				dates.WriteString(`<w16cex:commentExtensible w16cex:durableId="` + escape(c.DurableID) + `" w16cex:dateUtc="` + escape(c.DateUTC) + `"/>`)
			}
		}
	}
	for _, p := range doc.People {
		people.WriteString(`<w15:person w15:author="` + escape(p.Author) + `">`)
		if p.ProviderID != "" || p.UserID != "" {
			people.WriteString(`<w15:presenceInfo w15:providerId="` + escape(p.ProviderID) + `" w15:userId="` + escape(p.UserID) + `"/>`)
		}
		people.WriteString("</w15:person>")
	}
	var parts []threadPart
	add := func(name, year, prefix, root, ns string, b *strings.Builder) {
		if b.Len() == 0 {
			return
		}
		tag := prefix + ":" + root
		parts = append(parts, threadPart{name, year, xmlDeclaration + "<" + tag + " xmlns:" + prefix + `="http://schemas.microsoft.com/office/word/` + ns + `">` + b.String() + "</" + tag + ">"})
	}
	add("commentsExtended", "2011", "w15", "commentsEx", "2012/wordml", &ex)
	add("commentsIds", "2016/09", "w16cid", "commentsIds", "2016/wordml/cid", &ids)
	add("commentsExtensible", "2018/08", "w16cex", "commentsExtensible", "2018/wordml/cex", &dates)
	add("people", "2011", "w15", "people", "2012/wordml", &people)
	return parts
}
