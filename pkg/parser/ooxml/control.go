package ooxml

import (
	"encoding/xml"
	"strings"

	"github.com/lean-docs/lean/pkg/ir"
)

type xmlControl struct {
	Props struct {
		Raw string `xml:",innerxml"`
	} `xml:"sdtPr"`
	End struct {
		Raw string `xml:",innerxml"`
	} `xml:"sdtEndPr"`
	Content struct {
		Raw string `xml:",innerxml"`
	} `xml:"sdtContent"`
}

func (x xmlControl) model() *ir.ContentControl {
	c := ir.ControlProperties(x.Props.Raw)
	c.EndProperties = x.End.Raw
	return &c
}

func (x xmlControl) decoder() (*xml.Decoder, error) {
	d := xml.NewDecoder(strings.NewReader(`<w:sdtContent xmlns:w="` + wNS + `">` + x.Content.Raw + "</w:sdtContent>"))
	return d, advanceToNS(d, wNS, "sdtContent")
}

func parseControl(dec *xml.Decoder, start xml.StartElement, blocks *[]ir.Block, ctx *parseCtx) error {
	var x xmlControl
	if e := dec.DecodeElement(&x, &start); e != nil {
		return e
	}
	d, e := x.decoder()
	if e != nil {
		return e
	}
	first := len(*blocks)
	if e := parseBlocks(d, "sdtContent", blocks, ctx); e != nil {
		return e
	}
	group := (*blocks)[first:]
	if len(group) == 0 {
		return nil
	}
	for _, b := range group {
		if ir.BlockControls(b) == nil {
			return nil
		}
	}
	c := x.model()
	c.Count = len(group)
	for _, b := range group {
		ir.BlockControls(b).ControlID = c.ID
	}
	p := ir.BlockControls(group[0])
	c.Nested = p.Control
	p.Control = c
	ir.BlockControls(group[len(group)-1]).ControlEnds++
	return nil
}
