# HTML images

The HTML reader turns each `<img>` into a picture block and keeps its data, size, float and alternative text. The HTML writer emits the same attributes, so a picture written as HTML reads back unchanged.

## Reading

| HTML | Picture |
|------|---------|
| `src` with a `data:` URI | Image bytes and format. PNG, JPEG, GIF and SVG media types are read, base64 or percent encoded. |
| `width` and `height` attributes | Width and height. Decimal values and a `px` suffix are accepted. |
| `width` and `height` in `style` | Width and height in `px`. They take precedence over the attributes, as in a browser. |
| `float: left` or `float: right` in `style` | Left or right float. `float: none` clears it. |
| `align="left"` or `align="right"` | Left or right float, unless `style` sets `float`. |
| `alt` | Alternative text. |

When only one dimension is given and the image bytes are PNG, JPEG or GIF, the other dimension follows the image's own aspect ratio.

## Writing

The writer emits `src` as a base64 `data:` URI, `alt`, `width` and `height` when they are positive, and `style="float:left"` or `style="float:right"` for floating pictures.

## Limitations

- Pixel values map one to one to the picture's width and height in points. No DPI conversion is applied.
- Percentages, `em`, `pt` and other non pixel CSS units are ignored.
- Images referenced by URL keep their size and alternative text but no image bytes. The reader does not fetch them.
- Without either dimension the picture has no size, even when the bytes are known.
- DOCX anchor details such as wrap type, positions, distances and crop are not written to HTML and are not read from it.
