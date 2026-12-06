package render

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	maxWorkbookBytes = 64 << 20
	maxUnzippedBytes = 256 << 20
	maxSheetCells    = 1_000_000
)

type Workbook struct {
	Sheets []string
	source *os.File
	file   *excelize.File
	parts  map[string]*zip.File
	sheets map[string]string
	active string
	data   *sheetData
	fonts  fontCatalog
}

func Open(ctx context.Context, filename string) (*Workbook, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".xlsx" && ext != ".xlsm" {
		return nil, errors.New("请选择 .xlsx 或 .xlsm 文件")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	book := &Workbook{source: src}
	ok := false
	defer func() {
		if !ok {
			book.Close()
		}
	}()
	info, err := src.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxWorkbookBytes {
		return nil, errors.New("请选择小于 64 MiB 的本地 Excel 文件")
	}
	z, err := zip.NewReader(src, info.Size())
	if err != nil {
		return nil, errors.New("无法读取工作簿，请检查文件是否损坏或加密")
	}
	book.parts = make(map[string]*zip.File, len(z.File))
	remaining := uint64(maxUnzippedBytes)
	for _, part := range z.File {
		if part.UncompressedSize64 > remaining {
			return nil, errors.New("工作簿解压后超过 256 MiB")
		}
		remaining -= part.UncompressedSize64
		book.parts[part.Name] = part
	}
	book.file, err = excelize.OpenReader(contextReader{
		ctx: ctx, reader: io.NewSectionReader(src, 0, info.Size()),
	}, excelize.Options{UnzipSizeLimit: maxUnzippedBytes, UnzipXMLSizeLimit: 8 << 20})
	if err != nil {
		return nil, fmt.Errorf("打开工作簿失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	root, err := book.relations("_rels/.rels")
	if err != nil {
		return nil, err
	}
	var workbookPart string
	for _, rel := range root {
		if strings.HasSuffix(rel.Type, "/officeDocument") && rel.Mode != "External" {
			workbookPart = targetPart("", rel.Target)
			break
		}
	}
	if workbookPart == "" || book.file.WorkBook == nil {
		return nil, errors.New("文件缺少工作簿内容")
	}
	rels, err := book.relations(path.Join(path.Dir(workbookPart), "_rels", path.Base(workbookPart)+".rels"))
	if err != nil {
		return nil, err
	}
	sheetParts := make(map[string]string)
	for _, rel := range rels {
		if strings.HasSuffix(rel.Type, "/worksheet") && rel.Mode != "External" {
			sheetParts[rel.ID] = targetPart(workbookPart, rel.Target)
		}
	}
	book.sheets = make(map[string]string)
	for _, sheet := range book.file.WorkBook.Sheets.Sheet {
		if part := sheetParts[sheet.ID]; part != "" && (sheet.State == "" || sheet.State == "visible") {
			if book.parts[part] != nil {
				book.Sheets = append(book.Sheets, sheet.Name)
				book.sheets[sheet.Name] = part
			}
		}
	}
	if len(book.Sheets) == 0 {
		return nil, errors.New("工作簿里没有可见的工作表")
	}
	ok = true
	return book, nil
}

func (b *Workbook) Close() {
	b.fonts.close()
	if b.file != nil {
		_ = b.file.Close()
	}
	_ = b.source.Close()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buf)
}

type relationship struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
	Mode   string `xml:"TargetMode,attr"`
}

func (b *Workbook) relations(name string) ([]relationship, error) {
	part := b.parts[name]
	if part == nil || part.UncompressedSize64 > 4<<20 {
		return nil, errors.New("工作簿关系文件无效")
	}
	r, err := part.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var doc struct {
		Items []relationship `xml:"Relationship"`
	}
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	return doc.Items, nil
}

func targetPart(parent, target string) string {
	if strings.HasPrefix(target, "/") {
		return path.Clean(strings.TrimPrefix(target, "/"))
	}
	return path.Join(path.Dir(parent), target)
}

type coord struct{ col, row int }
type area struct{ first, last coord }

func (p coord) name() string {
	value, _ := excelize.CoordinatesToCellName(p.col, p.row)
	return value
}

func parseArea(text string) (area, error) {
	left, right, hasEnd := strings.Cut(strings.TrimSpace(text), ":")
	if !hasEnd {
		right = left
	}
	parse := func(s string) (coord, error) {
		c, r, err := excelize.CellNameToCoordinates(strings.TrimSpace(s))
		if err != nil || c < 1 || r < 1 || c > 16384 || r > 1048576 {
			return coord{}, errors.New("请输入类似 A1:H20 的有效范围")
		}
		return coord{c, r}, nil
	}
	first, err := parse(left)
	if err != nil {
		return area{}, err
	}
	last, err := parse(right)
	if err != nil {
		return area{}, err
	}
	if first.col > last.col || first.row > last.row {
		return area{}, errors.New("范围的起点须在终点的左上方")
	}
	return area{first, last}, nil
}

func (a area) String() string {
	if a.first == a.last {
		return a.first.name()
	}
	return a.first.name() + ":" + a.last.name()
}

func (a area) intersect(other area) area {
	return area{
		coord{max(a.first.col, other.first.col), max(a.first.row, other.first.row)},
		coord{min(a.last.col, other.last.col), min(a.last.row, other.last.row)},
	}
}

func (a area) empty() bool {
	return a.first == (coord{}) || a.first.col > a.last.col || a.first.row > a.last.row
}

type axisFormat struct {
	size   float64
	hidden bool
	style  int
}

type cellRecord struct {
	style        int
	missingCache bool
	hasValue     bool
	isNumber     bool
}

type sheetData struct {
	rows, cols                  map[int]axisFormat
	defaultWidth, defaultHeight float64
	defaultRowHidden            bool
	cells                       map[coord]cellRecord
	merges                      []area
	objects, conditional        bool
}

func (b *Workbook) readSheet(ctx context.Context, name string) (*sheetData, error) {
	if b.active == name && b.data != nil {
		return b.data, nil
	}
	part := b.parts[b.sheets[name]]
	if part == nil {
		return nil, errors.New("找不到此工作表")
	}
	reader, err := part.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	sheet := &sheetData{
		rows: make(map[int]axisFormat), cols: make(map[int]axisFormat),
		defaultHeight: 15,
		cells:         make(map[coord]cellRecord),
	}
	decoder := xml.NewDecoder(contextReader{ctx, reader})
	decoder.CharsetReader = b.file.CharsetReader
	row, col := 0, 0
	inRows := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch el := token.(type) {
		case xml.EndElement:
			if el.Name.Local == "sheetData" {
				inRows = false
			}
		case xml.StartElement:
			switch el.Name.Local {
			case "sheetData":
				inRows = true
			case "sheetFormatPr":
				sheet.defaultRowHidden = boolAttr(el, "zeroHeight")
				if width := numberAttr(el, "defaultColWidth"); width > 0 {
					sheet.defaultWidth = width
				}
				if height := numberAttr(el, "defaultRowHeight"); height > 0 {
					sheet.defaultHeight = height
				}
			case "col":
				lo, hi := int(numberAttr(el, "min")), int(numberAttr(el, "max"))
				format := axisFormat{numberAttr(el, "width"), boolAttr(el, "hidden"), int(numberAttr(el, "style"))}
				for i := max(1, lo); i <= min(16384, hi); i++ {
					sheet.cols[i] = format
				}
			case "row":
				if !inRows {
					continue
				}
				row++
				if n := int(numberAttr(el, "r")); n > 0 {
					row = n
				}
				col = 0
				format := axisFormat{numberAttr(el, "ht"), boolAttr(el, "hidden"), int(numberAttr(el, "s"))}
				if (format != (axisFormat{}) || sheet.defaultRowHidden) && row <= 1048576 {
					sheet.rows[row] = format
				}
			case "c":
				if !inRows {
					continue
				}
				col++
				var cell struct {
					Address string    `xml:"r,attr"`
					Type    string    `xml:"t,attr"`
					Style   int       `xml:"s,attr"`
					Formula *struct{} `xml:"f"`
					Inline  *struct{} `xml:"is"`
					Value   *string   `xml:"v"`
				}
				if err := decoder.DecodeElement(&cell, &el); err != nil {
					return nil, err
				}
				p := coord{col, row}
				if cell.Address != "" {
					var err error
					p.col, p.row, err = excelize.CellNameToCoordinates(cell.Address)
					if err != nil {
						return nil, err
					}
					col = p.col
				}
				if p.col < 1 || p.col > 16384 || p.row < 1 || p.row > 1048576 {
					return nil, errors.New("工作表包含超出 Excel 上限的坐标")
				}
				hasValue := cell.Formula != nil || cell.Inline != nil || (cell.Value != nil && *cell.Value != "")
				if hasValue || cell.Style > 0 {
					sheet.cells[p] = cellRecord{
						style: cell.Style, hasValue: hasValue,
						isNumber:     cell.Type == "" || cell.Type == "n" || cell.Type == "d",
						missingCache: cell.Formula != nil && (cell.Value == nil || (*cell.Value == "" && cell.Type != "str")),
					}
					if len(sheet.cells) > maxSheetCells {
						return nil, errors.New("工作表超过一百万个已记录单元格")
					}
				}
			case "mergeCell":
				merged, err := parseArea(attr(el, "ref"))
				if err != nil {
					return nil, err
				}
				sheet.merges = append(sheet.merges, merged)
			case "drawing", "legacyDrawing", "picture", "oleObjects":
				sheet.objects = true
			case "conditionalFormatting":
				sheet.conditional = true
			}
		}
	}
	b.active, b.data = name, sheet
	return sheet, nil
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func numberAttr(el xml.StartElement, name string) float64 {
	n, _ := strconv.ParseFloat(attr(el, name), 64)
	return n
}

func boolAttr(el xml.StartElement, name string) bool {
	flag, _ := strconv.ParseBool(attr(el, name))
	return flag
}

func (s *sheetData) usedArea() area {
	include := func(a, b area) area {
		if a.empty() {
			return b
		}
		return area{
			coord{min(a.first.col, b.first.col), min(a.first.row, b.first.row)},
			coord{max(a.last.col, b.last.col), max(a.last.row, b.last.row)},
		}
	}
	var used area
	for p, c := range s.cells {
		if c.hasValue && !isHidden(s.rows, p.row, s.defaultRowHidden) && !s.cols[p.col].hidden {
			used = include(used, area{p, p})
		}
	}
	for _, m := range s.merges {
		if s.cells[m.first].hasValue &&
			visibleBetween(s.cols, m.first.col, m.last.col, false) &&
			visibleBetween(s.rows, m.first.row, m.last.row, s.defaultRowHidden) {
			used = include(used, m)
		}
	}
	return used
}

func isHidden(formats map[int]axisFormat, index int, defaultHidden bool) bool {
	if format, ok := formats[index]; ok {
		return format.hidden
	}
	return defaultHidden
}

func visibleBetween(formats map[int]axisFormat, first, last int, defaultHidden bool) bool {
	for i := first; i <= last; i++ {
		if !isHidden(formats, i, defaultHidden) {
			return true
		}
	}
	return false
}
