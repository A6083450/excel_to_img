package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const previewZoomStep = 1.25

type previewViewport struct {
	handlers      ui.Handlers
	bounds        gfx.Rect
	fitZoom, zoom float32
	pan, last     gfx.Point
	dragging      bool
}

func (p *previewViewport) reset() {
	p.zoom, p.pan, p.dragging = 0, gfx.Point{}, false
}

func (p *previewViewport) center() gfx.Point {
	return gfx.Point{X: p.bounds.X + p.bounds.Width/2, Y: p.bounds.Y + p.bounds.Height/2}
}

func (p *previewViewport) zoomBy(factor float32, anchor gfx.Point) {
	fit := p.fitZoom
	if fit <= 0 {
		return
	}
	current := max(fit, p.zoom)
	next := min(max(fit, 4), max(fit, current*factor))
	if next <= fit {
		p.reset()
		return
	}
	center := p.center()
	ratio := next / current
	p.pan.X = anchor.X - center.X - (anchor.X-center.X-p.pan.X)*ratio
	p.pan.Y = anchor.Y - center.Y - (anchor.Y-center.Y-p.pan.Y)*ratio
	p.zoom = next
}

func (p *previewViewport) pinch(anchor gfx.Point, magnification float32) bool {
	bounds := p.bounds
	if p.fitZoom <= 0 || anchor.X < bounds.X || anchor.X >= bounds.X+bounds.Width ||
		anchor.Y < bounds.Y || anchor.Y >= bounds.Y+bounds.Height || magnification == 0 {
		return false
	}
	p.zoomBy(1+magnification, anchor)
	return true
}

func (p *previewViewport) scroll(event gfx.ScrollEvent) gfx.EventResult {
	if event.Precise && (event.DeltaX != 0 || event.DeltaY != 0) {
		p.pan.X -= event.DeltaX
		p.pan.Y -= event.DeltaY
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.DeltaY == 0 {
		return gfx.EventResult{}
	}
	factor := float32(previewZoomStep)
	if event.DeltaY > 0 {
		factor = 1 / factor
	}
	p.zoomBy(factor, gfx.Point{X: event.X, Y: event.Y})
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (p *previewViewport) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonPrimary {
			p.dragging = true
			p.last = gfx.Point{X: event.X, Y: event.Y}
			return gfx.EventResult{Handled: true}
		}
	case gfx.PointerMove:
		if p.dragging && event.Captured {
			p.pan.X += event.X - p.last.X
			p.pan.Y += event.Y - p.last.Y
			p.last = gfx.Point{X: event.X, Y: event.Y}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.PointerUp:
		if p.dragging {
			p.dragging = false
			return gfx.EventResult{Handled: true}
		}
	}
	return gfx.EventResult{}
}

func (p *previewViewport) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers & ^gfx.ModifierShift != 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyLeft:
		p.pan.X += 48
	case gfx.KeyRight:
		p.pan.X -= 48
	case gfx.KeyUp:
		p.pan.Y += 48
	case gfx.KeyDown:
		p.pan.Y -= 48
	default:
		switch event.Text {
		case "+", "=":
			p.zoomBy(previewZoomStep, p.center())
		case "-":
			p.zoomBy(1/previewZoomStep, p.center())
		case "0":
			p.reset()
		default:
			return gfx.EventResult{}
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (p *previewViewport) view(c ui.C, bitmap gfx.Bitmap) {
	if p.handlers.Pointer == nil {
		p.handlers = ui.Handlers{Role: gfx.RoleGroup, Pointer: p.pointer, Scroll: p.scroll, Key: p.key}
	}
	ui.Row(c).FillWidth().Items(ui.Center).Justify(ui.End).Gap(6).Children(func() {
		if ui.Button(c, "缩小").Outline().Clicked() {
			p.zoomBy(1/previewZoomStep, p.center())
		}
		if ui.Button(c, "放大").Outline().Clicked() {
			p.zoomBy(previewZoomStep, p.center())
		}
		if ui.Button(c, "适应窗口").Ghost().Clicked() {
			p.reset()
		}
	})
	ui.Control(c, "工作表图片预览", &p.handlers).Fill().Draw(func(d *ui.DrawContext) {
		p.bounds = d.Rect
		p.fitZoom = min(d.Rect.Width/float32(bitmap.Width), d.Rect.Height/float32(bitmap.Height)) * d.Canvas.PixelScale()
		geometry := components.PaintImageView(d.Canvas, *d.Theme, d.Rect,
			components.ImageViewOptions{Bitmap: bitmap, Zoom: p.zoom, Pan: p.pan})
		center := p.center()
		shown := geometry.Image
		p.pan = gfx.Point{X: shown.X + shown.Width/2 - center.X, Y: shown.Y + shown.Height/2 - center.Y}
	})
}
