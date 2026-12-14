package lean

import (
	"crypto/rand"
	"errors"
	"slices"

	"github.com/lean-docs/lean/pkg/ir"
)

type DrawingLayout struct {
	Data   *[]byte           `json:"data,omitempty"`
	Format *ir.ImageFormat   `json:"format,omitempty"`
	Alt    *string           `json:"alt,omitempty"`
	Width  *float64          `json:"width,omitempty"`
	Height *float64          `json:"height,omitempty"`
	Anchor *ir.DrawingAnchor `json:"anchor,omitempty"`
}

func applyDrawingCommand(blocks *[]ir.Block, command DocumentCommand) error {
	if command.ID == "image.insert" || command.ID == "shape.insert" {
		if command.At < 0 || command.At > len(*blocks) {
			return errors.New("invalid insertion position")
		}
		var drawing ir.Block
		if command.ID == "image.insert" {
			if command.Image == nil {
				return errors.New("an image is required")
			}
			if command.Image.ID == "" {
				command.Image.ID = rand.Text()
			}
			if props := command.Image.Drawing; props != nil {
				props.ParaID = ""
				props.ID = 0
				props.ExplicitZeroID = false
				props.AnchorID = ""
				props.EditID = ""
			}
			drawing = command.Image
		} else {
			if command.Shape == nil {
				return errors.New("a shape is required")
			}
			if command.Shape.ID == "" {
				command.Shape.ID = rand.Text()
			}
			drawing = command.Shape
		}
		*blocks = slices.Insert(*blocks, command.At, drawing)
		return nil
	}
	parent, index, err := findCommandBlock(blocks, command.Block)
	if err != nil {
		return err
	}
	var width, height *float64
	var anchor **ir.DrawingAnchor
	switch drawing := (*parent)[index].(type) {
	case *ir.Image:
		width, height, anchor = &drawing.Width, &drawing.Height, &drawing.Anchor
	case *ir.Shape:
		width, height, anchor = &drawing.Width, &drawing.Height, &drawing.Anchor
	default:
		return errors.New("an image or shape is required")
	}
	switch command.ID {
	case "drawing.delete":
		*parent = slices.Delete(*parent, index, index+1)
	case "drawing.layout":
		if command.Drawing == nil {
			return errors.New("a drawing layout is required")
		}
		if shape, ok := (*parent)[index].(*ir.Shape); ok && shape.Fallback != nil {
			return errors.New("cannot change layout of a legacy text box fallback")
		}
		if image, ok := (*parent)[index].(*ir.Image); ok && image.Drawing != nil {
			if command.Drawing.Width != nil || command.Drawing.Height != nil {
				image.Drawing.TransformWidth = ""
				image.Drawing.TransformHeight = ""
			}
			if command.Drawing.Alt != nil && image.Drawing.PictureDescription == image.Alt {
				image.Drawing.PictureDescription = *command.Drawing.Alt
			}
		}
		if command.Drawing.Data != nil || command.Drawing.Format != nil {
			image, ok := (*parent)[index].(*ir.Image)
			if !ok || command.Drawing.Data == nil || command.Drawing.Format == nil || len(*command.Drawing.Data) == 0 {
				return errors.New("image bytes and format are required together")
			}
			image.Data = append([]byte(nil), (*command.Drawing.Data)...)
			image.Format = *command.Drawing.Format
		}
		if command.Drawing.Alt != nil {
			if image, ok := (*parent)[index].(*ir.Image); ok {
				image.Alt = *command.Drawing.Alt
			}
		}
		if command.Drawing.Width != nil {
			*width = *command.Drawing.Width
		}
		if command.Drawing.Height != nil {
			*height = *command.Drawing.Height
		}
		if command.Drawing.Anchor != nil {
			*anchor = command.Drawing.Anchor
		}
	default:
		return errors.New("unknown drawing command")
	}
	return nil
}
