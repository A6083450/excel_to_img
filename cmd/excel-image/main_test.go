package main

import (
	"context"
	"path/filepath"
	"strings"

	"excel_to_img/internal/render"

	"github.com/xuri/excelize/v2"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestWindowOpensWithKeyboardAccessiblePicker(t *testing.T) {
	m := newModel("")
	defer m.close()
	page := m.pageConfig()
	page.FollowSystemTheme = false
	config := ui.Configure(ui.NewPage(page), m.windowConfig())
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	for _, hit := range driver.Snapshot().Hits {
		if strings.Contains(hit.Label, "选择 Excel 文件") && hit.Bounds.Width > 0 {
			handled, err := driver.Drop(gfx.FileDropEvent{
				Phase: gfx.FileDropDrop, X: hit.Bounds.X + 2, Y: hit.Bounds.Y + 2,
				Paths: []string{"one.xlsx", "two.xlsx"},
			})
			if err != nil || !handled || !strings.Contains(m.notice, "一个") {
				t.Fatalf("drop: handled %v, err %v, status %q", handled, err, m.notice)
			}
			return
		}
	}
	t.Fatal("open-file button not found")
}

func TestPreviewMatchesExportColors(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()
	style, err := file.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1760AD"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Sheet1", "A1", "Color"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellStyle("Sheet1", "A1", "A1", style); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "colors.xlsx")
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	book, err := render.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	_, bitmap, err := (&backend{}).preview(ctx, book, "Sheet1", "")
	if err != nil {
		t.Fatal(err)
	}
	if [4]byte(bitmap.Pix[:4]) != [4]byte{0xad, 0x60, 0x17, 0xff} {
		t.Fatalf("Viva BGRA pixel = %x", bitmap.Pix[:4])
	}
}

func TestZoomAndPanInMainPreview(t *testing.T) {
	m := newModel("")
	defer m.close()
	m.path, m.active = "report.xlsx", "Sheet1"
	m.sheets, m.checked = []string{"Sheet1"}, make([]bool, 1)
	m.setPreview(render.Result{}, gfx.Bitmap{Width: 300, Height: 1200, Stride: 1200, Pix: make([]byte, 300*1200*4)}, nil)
	page := m.pageConfig()
	page.FollowSystemTheme = false
	driver, err := app.NewDriver(ui.Configure(ui.NewPage(page), m.windowConfig()), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	hits := make(map[string]gfx.Rect)
	for _, hit := range driver.Snapshot().Hits {
		hits[hit.Label] = hit.Bounds
	}
	if _, exists := hits["放大查看"]; exists {
		t.Fatal("separate zoom window button is still present")
	}
	zoom := hits["放大"]
	viewport := hits["工作表图片预览"]
	if zoom.Width == 0 || viewport.Width == 0 {
		t.Fatal("embedded preview controls are missing")
	}
	if err := driver.Click(zoom.X+zoom.Width/2, zoom.Y+zoom.Height/2); err != nil {
		t.Fatal(err)
	}
	buttonZoom := m.preview.zoom
	if buttonZoom <= 0 {
		t.Fatal("the zoom button did not magnify the preview")
	}
	x, y := viewport.X+viewport.Width/2, viewport.Y+viewport.Height/2
	if err := driver.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: -40}); err != nil {
		t.Fatal(err)
	}
	if m.preview.zoom <= buttonZoom {
		t.Fatal("scrolling over the preview did not magnify it")
	}
	wheelZoom := m.preview.zoom
	panBeforeSwipe := m.preview.pan
	if err := driver.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: 24, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if m.preview.zoom != wheelZoom || m.preview.pan.Y >= panBeforeSwipe.Y {
		t.Fatal("two-finger scrolling should reveal lower rows without changing the zoom")
	}
	panBeforeDrag := m.preview.pan
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x, y-30); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, y-30, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if m.preview.pan.Y >= panBeforeDrag.Y {
		t.Fatal("dragging up did not reveal lower rows")
	}
	fit := hits["适应窗口"]
	if err := driver.Click(fit.X+fit.Width/2, fit.Y+fit.Height/2); err != nil {
		t.Fatal(err)
	}
	if m.preview.zoom != 0 || m.preview.pan != (gfx.Point{}) {
		t.Fatal("fit did not reset the viewport")
	}
	if m.preview.pinch(gfx.Point{X: viewport.X - 1, Y: y}, .25) {
		t.Fatal("a pinch outside the preview was consumed")
	}
	center := gfx.Point{X: x, Y: y}
	if !m.preview.pinch(center, .25) || m.preview.zoom <= 0 {
		t.Fatal("spreading two fingers did not magnify the preview")
	}
	firstPinch := m.preview.zoom
	if !m.preview.pinch(center, .25) || m.preview.zoom <= firstPinch*1.2 {
		t.Fatal("successive magnification events did not accumulate before repaint")
	}
	if !m.preview.pinch(center, -.5) || m.preview.zoom != 0 {
		t.Fatal("pinching inward did not shrink the preview to fit")
	}
}
