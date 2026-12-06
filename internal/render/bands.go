package render

import (
	"context"
	"image"
	"image/color"
	"io"
	"math"
	"slices"

	xdraw "golang.org/x/image/draw"
)

const (
	bandHeight       = 1024
	strokeMargin     = 4
	maxPreviewSide   = 8192
	maxPreviewPixels = 8_000_000
)

type cancelWriter struct {
	ctx context.Context
	io.Writer
}

func (w cancelWriter) Write(data []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(data)
}

// imageBands supplies one raster band at a time to the PNG encoder's sequential row scan.
type imageBands struct {
	ctx                context.Context
	book               *Workbook
	layout             *sheetLayout
	size               image.Rectangle
	top, bottom        int
	nextCell, nextEdge int
	cells              []layoutCell
	edges              []edgeBorder
	band, preview      *image.RGBA
	err                error
}

func newImageBands(ctx context.Context, book *Workbook, layout *sheetLayout, width, height, maxSide, maxPixels int) *imageBands {
	ratio := min(1, float64(maxSide)/float64(max(width, height)),
		math.Sqrt(float64(maxPixels)/(float64(width)*float64(height))))
	preview := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(width)*ratio)), max(1, int(float64(height)*ratio))))
	return &imageBands{ctx: ctx, book: book, layout: layout, size: image.Rect(0, 0, width, height), preview: preview}
}

func (b *imageBands) Bounds() image.Rectangle { return b.size }
func (b *imageBands) ColorModel() color.Model { return color.RGBAModel }
func (b *imageBands) Opaque() bool            { return true }

func (b *imageBands) At(x, y int) color.Color {
	if b.band == nil || y >= b.bottom {
		if b.err == nil {
			b.advance(y)
		}
		if b.err != nil {
			return color.White
		}
	}
	return b.band.RGBAAt(x, y-b.top)
}

func (b *imageBands) advance(y int) {
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	b.top = y
	b.bottom = min(y+bandHeight, b.size.Dy())
	start, end := b.top-strokeMargin, b.bottom+strokeMargin
	b.cells = slices.DeleteFunc(b.cells, func(c layoutCell) bool { return c.box.Max.Y*scale <= start })
	for ; b.nextCell < len(b.layout.cells); b.nextCell++ {
		cell := b.layout.cells[b.nextCell]
		if cell.box.Min.Y*scale >= end {
			break
		}
		b.cells = append(b.cells, cell)
	}
	b.edges = slices.DeleteFunc(b.edges, func(e edgeBorder) bool { return e.box.Max.Y*scale <= start })
	for ; b.nextEdge < len(b.layout.edges); b.nextEdge++ {
		edge := b.layout.edges[b.nextEdge]
		if edge.box.Min.Y*scale >= end {
			break
		}
		b.edges = append(b.edges, edge)
	}
	b.band, b.err = b.book.drawBand(b.ctx, b.size.Dx(), b.top, b.bottom, b.cells, b.edges)
	if b.err != nil {
		return
	}
	// The preview samples each band while its full-resolution pixels are available.
	pw, ph := b.preview.Bounds().Dx(), b.preview.Bounds().Dy()
	target := image.Rect(0, b.top*ph/b.size.Dy(), pw, b.bottom*ph/b.size.Dy())
	if !target.Empty() {
		xdraw.ApproxBiLinear.Scale(b.preview, target, b.band, b.band.Bounds(), xdraw.Src, nil)
	}
}
