//go:build cgo

package render

import (
	"bytes"
	"context"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestRenderSystemEmojiWithoutMissingGlyph(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()
	must(t, file.SetColWidth("Sheet1", "A", "A", 24))
	must(t, file.SetRowHeight("Sheet1", 1, 32))
	must(t, file.SetCellValue("Sheet1", "A1", "🈶活动"))
	path := filepath.Join(t.TempDir(), "emoji.xlsx")
	must(t, file.SaveAs(path))
	book, err := Open(context.Background(), path)
	must(t, err)
	defer book.Close()
	result, err := book.Render(context.Background(), "Sheet1", "", "")
	must(t, err)
	if strings.Contains(strings.Join(result.Warnings, " "), "缺少部分字形") {
		t.Fatalf("system emoji was replaced with a missing-glyph box: %v", result.Warnings)
	}
	image, err := png.Decode(bytes.NewReader(result.PNG))
	must(t, err)
	for y := 0; y < image.Bounds().Dy(); y++ {
		for x := 0; x < image.Bounds().Dx(); x++ {
			red, green, blue, _ := image.At(x, y).RGBA()
			if red > green && green > blue && red-blue > 0x3000 {
				return
			}
		}
	}
	t.Fatal("no color pixels from the emoji were rendered")
}
