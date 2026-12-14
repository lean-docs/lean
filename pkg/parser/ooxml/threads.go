package ooxml

import (
	"archive/zip"
	"encoding/xml"

	"github.com/lean-docs/lean/pkg/ir"
)

func parseThreads(r *zip.Reader, doc *ir.Document) error {
	var source struct {
		Extended []struct {
			Para   string `xml:"paraId,attr"`
			Parent string `xml:"paraIdParent,attr"`
			Done   string `xml:"done,attr"`
		} `xml:"commentEx"`
		IDs []struct {
			Para string `xml:"paraId,attr"`
			ID   string `xml:"durableId,attr"`
		} `xml:"commentId"`
		Dates []struct {
			ID   string `xml:"durableId,attr"`
			Date string `xml:"dateUtc,attr"`
		} `xml:"commentExtensible"`
		People []struct {
			Author   string `xml:"author,attr"`
			Presence struct {
				Provider string `xml:"providerId,attr"`
				User     string `xml:"userId,attr"`
			} `xml:"presenceInfo"`
		} `xml:"person"`
	}
	for _, name := range []string{"commentsExtended", "commentsIds", "commentsExtensible", "people"} {
		raw, e := readOptionalEntry(r, "word/"+name+".xml")
		if e != nil {
			return e
		}
		if len(raw) > 0 {
			if e = xml.Unmarshal(raw, &source); e != nil {
				return e
			}
		}
	}
	byPara := map[string]*ir.Comment{}
	for i := range doc.Comments {
		c := &doc.Comments[i]
		if n := len(c.Paragraphs); n > 0 {
			byPara[c.Paragraphs[n-1].ParaID] = c
		}
	}
	for _, x := range source.Extended {
		if c := byPara[x.Para]; c != nil {
			c.Extended = true
			c.Done = x.Done == "1" || x.Done == "true" || x.Done == "on"
			if x.Parent != "" && byPara[x.Parent] != nil {
				c.ParentID = byPara[x.Parent].ID
			}
		}
	}
	byID := map[string]*ir.Comment{}
	for _, x := range source.IDs {
		if c := byPara[x.Para]; c != nil {
			c.DurableID = x.ID
			byID[x.ID] = c
		}
	}
	for _, x := range source.Dates {
		if c := byID[x.ID]; c != nil {
			c.DateUTC = x.Date
		}
	}
	for _, p := range source.People {
		doc.People = append(doc.People, ir.Person{Author: p.Author, ProviderID: p.Presence.Provider, UserID: p.Presence.User})
	}
	return nil
}
