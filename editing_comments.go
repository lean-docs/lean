package lean

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lean-docs/lean/pkg/ir"
)

func commentParagraphs(d *ir.Document, visit func(*ir.Paragraph)) {
	for _, s := range d.Sections {
		walkStructuralBlocks(s.Blocks, func(b ir.Block) {
			if p, ok := b.(*ir.Paragraph); ok {
				visit(p)
			}
		})
	}
}

func commentMarker(id, t string) ir.Run { return ir.Run{Comment: &ir.CommentMarker{ID: id, Type: t}} }
func commentBody(text string) []*ir.Paragraph {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	paragraphs := make([]*ir.Paragraph, len(lines))
	for i, line := range lines {
		p := &ir.Paragraph{}
		if i == 0 {
			p.Runs = []ir.Run{commentMarker("", "annotationRef")}
		}
		if line != "" {
			p.Runs = append(p.Runs, ir.Run{Text: line})
		}
		paragraphs[i] = p
	}
	return paragraphs
}

func numberCommentParagraphs(d *ir.Document) {
	seq := 0
	for _, c := range d.Comments {
		for _, p := range c.Paragraphs {
			seq++
			p.ID = "comment-p" + strconv.Itoa(seq)
		}
	}
}

func enableThreads(d *ir.Document) {
	used := map[string]bool{}
	for _, c := range d.Comments {
		used[strings.ToUpper(c.DurableID)] = true
		for _, p := range c.Paragraphs {
			used[strings.ToUpper(p.ParaID)] = true
		}
	}
	newID := func() string {
		for {
			var b [4]byte
			rand.Read(b[:])
			b[0] &= 127
			id := fmt.Sprintf("%X", b)
			if id != "00000000" && id != "7FFFFFFF" && !used[id] {
				used[id] = true
				return id
			}
		}
	}
	for i := range d.Comments {
		c := &d.Comments[i]
		c.Extended = true
		if c.DurableID == "" {
			c.DurableID = newID()
		}
		for _, p := range c.Paragraphs {
			if p.ParaID == "" {
				p.ParaID = newID()
			}
		}
		if c.DateUTC == "" {
			if date, e := time.Parse(time.RFC3339, c.Date); e == nil {
				c.DateUTC = date.UTC().Format(time.RFC3339)
			}
		}
		if !slices.ContainsFunc(d.People, func(p ir.Person) bool { return p.Author == c.Author }) {
			d.People = append(d.People, ir.Person{Author: c.Author})
		}
	}
}

func deleteComments(d *ir.Document, remove map[string]bool) {
	for _, c := range d.Comments {
		if n, e := strconv.Atoi(c.ID); e == nil {
			d.NextCommentID = max(d.NextCommentID, n+1)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, c := range d.Comments {
			if !remove[c.ID] && remove[c.ParentID] {
				remove[c.ID] = true
				changed = true
			}
		}
	}
	d.Comments = slices.DeleteFunc(d.Comments, func(c ir.Comment) bool { return remove[c.ID] })
	commentParagraphs(d, func(p *ir.Paragraph) {
		p.Runs = slices.DeleteFunc(p.Runs, func(r ir.Run) bool { return r.Comment != nil && remove[r.Comment.ID] })
	})
	numberCommentParagraphs(d)
	if len(d.Comments) == 0 {
		d.Comments = nil
		d.People = nil
	}
}

func repairDeletedAnchors(d *ir.Document) {
	if len(d.Comments) == 0 {
		return
	}
	type anchors struct{ start, end, ref *ir.Paragraph }
	seen := map[string]*anchors{}
	commentParagraphs(d, func(p *ir.Paragraph) {
		for _, r := range p.Runs {
			if m := r.Comment; m != nil {
				a := seen[m.ID]
				if a == nil {
					a = &anchors{}
					seen[m.ID] = a
				}
				switch m.Type {
				case "commentRangeStart":
					a.start = p
				case "commentRangeEnd":
					a.end = p
				case "commentReference":
					a.ref = p
				}
			}
		}
	})
	remove := map[string]bool{}
	for _, c := range d.Comments {
		a := seen[c.ID]
		if a == nil {
			if c.ParentID == "" {
				remove[c.ID] = true
			}
			continue
		}
		if a.start != nil && a.end == nil {
			a.end = a.start
			a.end.Runs = append(a.end.Runs, commentMarker(c.ID, "commentRangeEnd"))
		}
		if a.end != nil && a.start == nil {
			a.end.Runs = slices.Insert(a.end.Runs, 0, commentMarker(c.ID, "commentRangeStart"))
		}
		if a.ref == nil && a.end != nil {
			a.end.Runs = append(a.end.Runs, commentMarker(c.ID, "commentReference"))
		}
	}
	if len(remove) > 0 {
		deleteComments(d, remove)
	}
}

func applyComment(d *ir.Document, cmd DocumentCommand) error {
	var target *ir.Comment
	next := d.NextCommentID
	for i := range d.Comments {
		c := &d.Comments[i]
		if c.ID == cmd.CommentID {
			target = c
		}
		if n, e := strconv.Atoi(c.ID); e == nil && n >= next {
			next = n + 1
		}
	}
	if cmd.ID != "comment.add" && target == nil {
		return errors.New("comment does not exist")
	}
	switch cmd.ID {
	case "comment.delete":
		deleteComments(d, map[string]bool{target.ID: true})
		return nil
	case "comment.resolve", "comment.reopen":
		enableThreads(d)
		target.Done = cmd.ID == "comment.resolve"
		return nil
	case "comment.edit":
		if cmd.Text == "" {
			return errors.New("comment text is required")
		}
		old := target.Paragraphs
		target.Paragraphs = commentBody(cmd.Text)
		target.Paragraphs[len(target.Paragraphs)-1].ParaID = old[len(old)-1].ParaID
		numberCommentParagraphs(d)
		if target.Extended {
			enableThreads(d)
		}
		return nil
	case "comment.add", "comment.reply":
	default:
		return errors.New("unknown comment command")
	}
	if cmd.Author == "" || cmd.Text == "" {
		return errors.New("comment author and text are required")
	}
	if cmd.Date == "" {
		cmd.Date = time.Now().UTC().Format(time.RFC3339)
	}
	if _, err := time.Parse(time.RFC3339, cmd.Date); err != nil {
		return errors.New("invalid comment date")
	}
	id := strconv.Itoa(next)
	d.NextCommentID = next + 1
	c := ir.Comment{ID: id, Author: cmd.Author, Initials: cmd.Initials, Date: cmd.Date, Paragraphs: commentBody(cmd.Text)}
	if cmd.ID == "comment.reply" {
		c.ParentID = target.ID
		commentParagraphs(d, func(p *ir.Paragraph) {
			for i := len(p.Runs) - 1; i >= 0; i-- {
				r := p.Runs[i]
				if r.Comment != nil && r.Comment.ID == target.ID {
					r.Comment = &ir.CommentMarker{ID: id, Type: r.Comment.Type}
					p.Runs = slices.Insert(p.Runs, i+1, r)
				}
			}
		})
	} else {
		if cmd.Part != "" && cmd.Part != "body" || cmd.Start < 0 || cmd.End < cmd.Start {
			return errors.New("invalid comment range")
		}
		blocks, i, e := findCommandBlock(&d.Sections[cmd.Section].Blocks, cmd.Block)
		if e != nil {
			return e
		}
		p, ok := (*blocks)[i].(*ir.Paragraph)
		if !ok {
			return errors.New("comment requires a paragraph")
		}
		before, rest, e := splitEditingRuns(p.Runs, cmd.Start)
		if e != nil {
			return e
		}
		selected, after, e := splitEditingRuns(rest, cmd.End-cmd.Start)
		if e != nil {
			return e
		}
		if cmd.End > cmd.Start {
			before = append(before, commentMarker(id, "commentRangeStart"))
			before = append(before, selected...)
			before = append(before, commentMarker(id, "commentRangeEnd"))
		}
		p.Runs = append(append(before, commentMarker(id, "commentReference")), after...)
	}
	d.Comments = append(d.Comments, c)
	numberCommentParagraphs(d)
	enableThreads(d)
	return nil
}
