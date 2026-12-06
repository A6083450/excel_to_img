package render

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func makeReport(t *testing.T) string {
	t.Helper()
	file := excelize.NewFile()
	defer file.Close()
	sheet := "合并报表"
	must(t, file.SetSheetName("Sheet1", sheet))
	_, err := file.NewSheet("隐藏表")
	must(t, err)
	must(t, file.SetSheetVisible("隐藏表", false))
	must(t, file.SetCellValue(sheet, "A1", "月度报表 Monthly report"))
	must(t, file.MergeCell(sheet, "A1", "C1"))
	must(t, file.SetColWidth(sheet, "A", "D", 14))
	must(t, file.SetColVisible(sheet, "B", false))
	must(t, file.SetRowHeight(sheet, 1, 26))
	must(t, file.SetRowVisible(sheet, 3, false))
	must(t, file.SetCellValue(sheet, "A2", 0))
	must(t, file.SetCellValue(sheet, "D2", 0.25))
	must(t, file.SetCellValue(sheet, "A3", "隐藏行"))
	must(t, file.SetCellValue(sheet, "A4", 4))
	must(t, file.SetCellFormula(sheet, "A4", "2+2"))
	must(t, file.SetCellFormula(sheet, "D4", "SUM(A2:A3)"))
	style, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF", Size: 14},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"14604B"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    []excelize.Border{{Type: "bottom", Color: "B0C0BA", Style: 1}},
	})
	must(t, err)
	must(t, file.SetCellStyle(sheet, "A1", "C1", style))
	percent, err := file.NewStyle(&excelize.Style{NumFmt: 9})
	must(t, err)
	must(t, file.SetCellStyle(sheet, "D2", "D2", percent))
	name := filepath.Join(t.TempDir(), "示例.xlsx")
	must(t, file.SaveAs(name))
	return name
}

func TestRenderReport(t *testing.T) {
	ctx := context.Background()
	report := makeReport(t)
	before, err := os.ReadFile(report)
	must(t, err)
	book, err := Open(ctx, report)
	must(t, err)
	defer book.Close()
	if len(book.Sheets) != 1 || book.Sheets[0] != "合并报表" {
		t.Fatalf("visible sheets = %v", book.Sheets)
	}
	layout, err := book.layout(ctx, book.Sheets[0], "")
	must(t, err)
	if layout.area.String() != "A1:D4" || len(layout.rows) != 3 || len(layout.cols) != 3 {
		t.Fatalf("effective layout: %s, %d rows, %d columns", layout.area, len(layout.rows), len(layout.cols))
	}
	want := map[string]string{"A1": "月度报表 Monthly report", "A2": "0", "D2": "25%", "A4": "4", "D4": "〈未计算〉"}
	for _, cell := range layout.cells {
		if expected, exists := want[cell.name]; exists {
			if cell.text != expected {
				t.Errorf("%s displayed %q, want %q", cell.name, cell.text, expected)
			}
			delete(want, cell.name)
		}
		if cell.name == "A3" {
			t.Fatal("hidden row was rendered")
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing cells: %v", want)
	}
	result, err := book.Render(ctx, book.Sheets[0], "", filepath.Join(t.TempDir(), "missing-pngquant"))
	must(t, err)
	if result.OriginalBytes != len(result.PNG) || len(result.Warnings) == 0 {
		t.Fatal("expected formula warning and original PNG fallback")
	}
	img, err := png.Decode(bytes.NewReader(result.PNG))
	must(t, err)
	if img.Bounds().Dx() != layout.width*2 || img.Bounds().Dy() != layout.height*2 {
		t.Fatalf("unexpected 2x size %v", img.Bounds())
	}
	r, g, b, _ := img.At(2, 2).RGBA()
	if r>>8 != 0x14 || g>>8 != 0x60 || b>>8 != 0x4b {
		t.Fatalf("header fill = %02x%02x%02x", r>>8, g>>8, b>>8)
	}
	crop, err := book.layout(ctx, book.Sheets[0], "C1:C2")
	must(t, err)
	if crop.area.String() != "C1:C2" || len(crop.cols) != 1 || crop.cells[0].name != "A1" {
		t.Fatalf("selection across a merge: %s, %d columns, %+v", crop.area, len(crop.cols), crop.cells)
	}
	after, err := os.ReadFile(report)
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("source workbook changed")
	}
}

func TestRejectInvalidFilesAndHugeSelection(t *testing.T) {
	ctx := context.Background()
	bad := filepath.Join(t.TempDir(), "bad.xlsx")
	must(t, os.WriteFile(bad, []byte("broken"), 0600))
	if _, err := Open(ctx, bad); err == nil {
		t.Fatal("invalid workbook accepted")
	}
	book, err := Open(ctx, makeReport(t))
	must(t, err)
	defer book.Close()
	for _, area := range []string{"D4:A1", "A0", "A1:XFD1048576"} {
		if _, err := book.Render(ctx, book.Sheets[0], area, ""); err == nil {
			t.Errorf("accepted %q", area)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := book.Render(canceled, book.Sheets[0], "", ""); err != context.Canceled {
		t.Fatalf("canceled render: %v", err)
	}
}

func TestSaveDoesNotClobber(t *testing.T) {
	dir := t.TempDir()
	first, err := Save(dir, "报表.xlsx", "明细", "A1:C3", []byte("first"))
	must(t, err)
	second, err := Save(dir, "报表.xlsx", "明细", "A1:C3", []byte("second"))
	must(t, err)
	body, err := os.ReadFile(first)
	must(t, err)
	if first == second || string(body) != "first" || !strings.HasSuffix(second, "-2.png") {
		t.Fatalf("first %q, second %q, first contents %q", first, second, body)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestLongSheetIsOnePNGThroughLastRow(t *testing.T) {
	const lastRow = 276
	ctx := context.Background()
	workbook := excelize.NewFile()
	defer workbook.Close()
	must(t, workbook.SetColWidth("Sheet1", "A", "B", 16))
	for row := 1; row <= lastRow; row++ {
		cell, err := excelize.CoordinatesToCellName(1, row)
		must(t, err)
		must(t, workbook.SetCellValue("Sheet1", cell, cell))
		must(t, workbook.SetRowHeight("Sheet1", row, 24))
	}
	must(t, workbook.SetCellValue("Sheet1", "B276", "最后一格"))
	red, err := workbook.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"A81830"}},
	})
	must(t, err)
	must(t, workbook.SetCellStyle("Sheet1", "B276", "B276", red))
	must(t, workbook.SetCellStyle("Sheet1", "B10", "B65", red))
	must(t, workbook.MergeCell("Sheet1", "B10", "B65"))
	input := filepath.Join(t.TempDir(), "长表.xlsx")
	must(t, workbook.SaveAs(input))

	book, err := Open(ctx, input)
	must(t, err)
	defer book.Close()
	got, err := book.Render(ctx, "Sheet1", "", "")
	must(t, err)
	img, err := png.Decode(bytes.NewReader(got.PNG))
	must(t, err)
	if got.Area != "A1:B276" || got.Height != lastRow*64 || img.Bounds().Dy() != got.Height {
		t.Fatalf("output did not cover the whole selection: %s %v", got.Area, img.Bounds())
	}
	for _, y := range []int{1023, 1024, 2047, 2048, img.Bounds().Dy() - 4} {
		r, g, b, _ := img.At(img.Bounds().Dx()-2, y).RGBA()
		if r>>8 != 0xA8 || g>>8 != 0x18 || b>>8 != 0x30 {
			t.Fatalf("missing fill at y=%d: %02x%02x%02x", y, r>>8, g>>8, b>>8)
		}
	}
}

func TestOversizeLongSheetStaysUnderTwoMBWithoutQuantizer(t *testing.T) {
	const lastRow = 200
	ctx := context.Background()
	workbook := excelize.NewFile()
	defer workbook.Close()
	must(t, workbook.SetColWidth("Sheet1", "A", "H", 33))
	random := rand.New(rand.NewPCG(1, 2))
	for row := 1; row <= lastRow; row++ {
		must(t, workbook.SetRowHeight("Sheet1", row, 26))
		for col := 1; col <= 8; col++ {
			cell, err := excelize.CoordinatesToCellName(col, row)
			must(t, err)
			value := fmt.Sprintf("%016X %016X", random.Uint64(), random.Uint64())
			must(t, workbook.SetCellValue("Sheet1", cell, value))
		}
	}
	style, err := workbook.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFFF00"}},
	})
	must(t, err)
	must(t, workbook.SetCellStyle("Sheet1", "H200", "H200", style))
	input := filepath.Join(t.TempDir(), "oversize.xlsx")
	must(t, workbook.SaveAs(input))
	book, err := Open(ctx, input)
	must(t, err)
	defer book.Close()
	result, err := book.Render(ctx, "Sheet1", "", "")
	must(t, err)
	if result.OriginalBytes < 2_000_000 {
		t.Fatalf("fixture did not require compression: %d bytes", result.OriginalBytes)
	}
	if len(result.PNG) >= 2_000_000 {
		t.Fatalf("output is %d bytes, want less than 2 MB", len(result.PNG))
	}
	image, err := png.Decode(bytes.NewReader(result.PNG))
	must(t, err)
	if result.Area != "A1:H200" || image.Bounds().Dx() != result.Width || image.Bounds().Dy() != result.Height {
		t.Fatalf("unexpected export area or dimensions: %s %v", result.Area, image.Bounds())
	}
	yellowPixels := 0
	for y := result.Height - 12; y < result.Height-3; y++ {
		for x := result.Width - 30; x < result.Width-5; x++ {
			r, g, b, _ := image.At(x, y).RGBA()
			if r>>8 > 240 && g>>8 > 240 && b>>8 < 15 {
				yellowPixels++
			}
		}
	}
	if yellowPixels == 0 {
		t.Fatal("last cell was not rendered")
	}
}
