package render

import (
	"context"
	"errors"
	"image"
	"math"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	scale          = 2
	maxImageSide   = 16000
	maxImagePixels = 24_000_000
	maxAreaCells   = 250_000
)

var errAreaTooLarge = errors.New("图片太大，请在范围栏缩小选区后重试")

type axisCell struct {
	index, start, end int
}

type layoutCell struct {
	name, text      string
	box             image.Rectangle
	textRight       int
	style           *excelize.Style
	number, missing bool
}

type edgeBorder struct {
	box    image.Rectangle
	border excelize.Border
}

type sheetLayout struct {
	edges         []edgeBorder
	area          area
	width, height int
	cols, rows    []axisCell
	cells         []layoutCell
	warnings      []string
}

func (b *Workbook) sheetSelection(ctx context.Context, name, selected string) (*sheetData, area, error) {
	if err := ctx.Err(); err != nil {
		return nil, area{}, err
	}
	var selection area
	var err error
	if strings.TrimSpace(selected) != "" {
		selection, err = parseArea(selected)
		if err != nil {
			return nil, area{}, err
		}
	}
	sheet, err := b.readSheet(ctx, name)
	if err != nil {
		return nil, area{}, err
	}
	if selection.empty() {
		selection = sheet.usedArea()
	}
	if selection.empty() {
		return nil, area{}, errors.New("此工作表没有可见数据，可以输入范围导出指定区域")
	}
	return sheet, selection, nil
}

func (b *Workbook) columns(sheet *sheetData, selection area) ([]axisCell, int) {
	fontStyle, _ := b.file.GetStyle(0)
	if fontStyle == nil {
		fontStyle = &excelize.Style{}
	}
	digit := max(1, b.fonts.digitWidth(fontStyle.Font))
	defaultWidth := sheet.defaultWidth
	if defaultWidth <= 0 {
		defaultWidth = 8.43 + 5/digit
	}
	return makeAxis(selection.first.col, selection.last.col, sheet.cols, defaultWidth, false,
		func(size float64) float64 { return size * digit }, maxImageSide/scale)
}

func (sheet *sheetData) rowAxis(selection area, heightLimit int) ([]axisCell, int) {
	return makeAxis(selection.first.row, selection.last.row, sheet.rows, sheet.defaultHeight, sheet.defaultRowHidden,
		func(size float64) float64 { return size * (96.0 / 72) }, heightLimit)
}

func (b *Workbook) layout(ctx context.Context, name, selected string) (*sheetLayout, error) {
	sheet, selection, err := b.sheetSelection(ctx, name, selected)
	if err != nil {
		return nil, err
	}
	if (selection.last.row-selection.first.row+1)*(selection.last.col-selection.first.col+1) > maxAreaCells {
		return nil, errAreaTooLarge
	}
	styles := make(map[int]*excelize.Style)
	getStyle := func(id int) (*excelize.Style, error) {
		if style := styles[id]; style != nil {
			return style, nil
		}
		style, err := b.file.GetStyle(id)
		if err != nil {
			if id != 0 {
				return nil, err
			}
			style = &excelize.Style{}
		}
		if style.Font != nil {
			f := style.Font
			f.Color = b.file.GetBaseColor(f.Color, f.ColorIndexed, f.ColorTheme)
			if f.ColorTint != 0 && f.Color != "" {
				f.Color = excelize.ThemeColor(f.Color, f.ColorTint)
			}
		}
		styles[id] = style
		return style, nil
	}
	result := &sheetLayout{area: selection}
	result.cols, result.width = b.columns(sheet, selection)
	result.rows, result.height = sheet.rowAxis(selection, 0)
	if result.width == 0 || result.height == 0 {
		return nil, errors.New("所选范围没有可见行列")
	}
	if result.width*scale > maxImageSide || int64(result.height)*scale > 1<<31-1 {
		return nil, errAreaTooLarge
	}

	merged := make(map[int]area)
	covered := make([]area, len(result.rows)*len(result.cols))
	for _, merge := range sheet.merges {
		if merge.intersect(selection).empty() {
			continue
		}
		x0, x1 := axisSpan(result.cols, merge.first.col, merge.last.col)
		y0, y1 := axisSpan(result.rows, merge.first.row, merge.last.row)
		if x0 == x1 || y0 == y1 {
			continue
		}
		merged[y0*len(result.cols)+x0] = merge
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				index := y*len(result.cols) + x
				if !covered[index].empty() {
					return nil, errors.New("工作表包含重叠的合并单元格")
				}
				covered[index] = merge
			}
		}
	}

	type valueRef struct{ cell, column int }
	pending := make(map[int][]valueRef)
	textEnds := make([]int, len(result.cols))
	missing := 0
	for yi, row := range result.rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := result.width
		for xi := len(result.cols) - 1; xi >= 0; xi-- {
			col := result.cols[xi]
			textEnds[xi] = end
			if sheet.cells[coord{col.index, row.index}].hasValue || !covered[yi*len(result.cols)+xi].empty() {
				end = col.start
			}
		}
		for xi, col := range result.cols {
			pos := coord{col.index, row.index}
			box := image.Rect(col.start, row.start, col.end, row.end)
			index := yi*len(result.cols) + xi
			merge, mergeStart := merged[index]
			if mergeStart {
				pos = merge.first
				_, xEnd := axisSpan(result.cols, merge.first.col, merge.last.col)
				_, yEnd := axisSpan(result.rows, merge.first.row, merge.last.row)
				box.Max = image.Pt(result.cols[xEnd-1].end, result.rows[yEnd-1].end)
			} else if outer := covered[index]; !outer.empty() {
				if id := sheet.cells[pos].style; id > 0 {
					style, err := getStyle(id)
					if err != nil {
						return nil, err
					}
					for _, border := range style.Border {
						if (border.Type == "left" && pos.col == outer.first.col) ||
							(border.Type == "right" && pos.col == outer.last.col) ||
							(border.Type == "top" && pos.row == outer.first.row) ||
							(border.Type == "bottom" && pos.row == outer.last.row) {
							result.edges = append(result.edges, edgeBorder{box, border})
						}
					}
				}
				continue
			}
			record := sheet.cells[pos]
			id := record.style
			if id == 0 {
				id = sheet.rows[pos.row].style
				if id == 0 {
					id = sheet.cols[pos.col].style
				}
			}
			if id == 0 && !record.hasValue {
				continue
			}
			style, err := getStyle(id)
			if err != nil {
				return nil, err
			}
			cell := layoutCell{name: pos.name(), box: box, style: style, number: record.isNumber, missing: record.missingCache}
			if !mergeStart {
				cell.textRight = textEnds[xi]
			}
			if record.missingCache {
				cell.text = "〈未计算〉"
				missing++
			} else if record.hasValue {
				pending[pos.row] = append(pending[pos.row], valueRef{len(result.cells), pos.col})
			}
			result.cells = append(result.cells, cell)
		}
	}
	if len(pending) > 0 {
		rows, err := b.file.Rows(name)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for row := 1; len(pending) != 0 && rows.Next(); row++ {
			if row%256 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if refs := pending[row]; len(refs) > 0 {
				values, err := rows.Columns()
				if err != nil {
					return nil, err
				}
				for _, ref := range refs {
					if ref.column <= len(values) {
						result.cells[ref.cell].text = values[ref.column-1]
					}
				}
				delete(pending, row)
			}
		}
		if err := rows.Error(); err != nil {
			return nil, err
		}
	}
	if missing > 0 {
		result.warnings = append(result.warnings, "部分公式没有已保存的结果，图中标为〈未计算〉")
	}
	if sheet.objects {
		result.warnings = append(result.warnings, "表内图表和浮动对象未绘制")
	}
	if sheet.conditional {
		result.warnings = append(result.warnings, "条件格式未绘制")
	}
	return result, nil
}

func makeAxis(first, last int, formats map[int]axisFormat, defaultSize float64, defaultHidden bool,
	toPixels func(float64) float64, limit int) ([]axisCell, int) {
	var cells []axisCell
	offset := 0
	for i := first; i <= last; i++ {
		format := formats[i]
		if isHidden(formats, i, defaultHidden) {
			continue
		}
		size := format.size
		if size <= 0 || math.IsNaN(size) {
			size = defaultSize
		}
		pixels := int(math.Round(min(maxImageSide, max(1, toPixels(size)))))
		cells = append(cells, axisCell{i, offset, offset + pixels})
		offset += pixels
		if limit > 0 && offset > limit {
			break
		}
	}
	return cells, offset
}

func axisSpan(cells []axisCell, lo, hi int) (int, int) {
	left := sort.Search(len(cells), func(i int) bool { return cells[i].index >= lo })
	right := sort.Search(len(cells), func(i int) bool { return cells[i].index > hi })
	return left, right
}
