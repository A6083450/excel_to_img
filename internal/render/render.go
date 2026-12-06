package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fogleman/gg"
	"github.com/xuri/excelize/v2"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

const pngByteLimit = 2_000_000

type Result struct {
	PNG                          []byte
	Preview                      *image.RGBA
	Area                         string
	Width, Height, OriginalBytes int
	Warnings                     []string
}

func (b *Workbook) Render(ctx context.Context, sheet, selection, quantizer string) (Result, error) {
	layout, err := b.layout(ctx, sheet, selection)
	if err != nil {
		return Result{}, err
	}
	b.fonts.missing = false
	width, height := layout.width*scale, layout.height*scale
	var raw bytes.Buffer
	var preview, raster *image.RGBA
	encoder := png.Encoder{CompressionLevel: png.DefaultCompression}
	useBands := height > maxImageSide || int64(width)*int64(height) > maxImagePixels
	if useBands {
		bands := newImageBands(ctx, b, layout, width, height, maxPreviewSide, maxPreviewPixels)
		err := encoder.Encode(cancelWriter{ctx, &raw}, bands)
		if bands.err != nil {
			return Result{}, bands.err
		}
		if err != nil {
			return Result{}, err
		}
		preview = bands.preview
	} else {
		img, err := b.drawBand(ctx, width, 0, height, layout.cells, layout.edges)
		if err != nil {
			return Result{}, err
		}
		raster = img
		if err := encoder.Encode(cancelWriter{ctx, &raw}, img); err != nil {
			return Result{}, err
		}
	}
	if b.fonts.missing {
		layout.warnings = append(layout.warnings, "系统缺少部分字形，图中以方框标示")
	}
	output := raw.Bytes()
	if !useBands && len(output) < pngByteLimit {
		output = compress(ctx, quantizer, output, width, height, "--quality=95-100", "--speed=3")
	}
	if len(output) >= pngByteLimit {
		if useBands {
			bands := newImageBands(ctx, b, layout, width, height, maxImageSide, maxImagePixels)
			for top := 0; top < height; top = bands.bottom {
				bands.advance(top)
				if bands.err != nil {
					return Result{}, bands.err
				}
			}
			raster = bands.preview
		}
		output, width, height, err = fitPNG(ctx, quantizer, raster)
		if err != nil {
			return Result{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{
		PNG: output, Preview: preview, Area: layout.area.String(), Width: width, Height: height,
		OriginalBytes: raw.Len(), Warnings: layout.warnings,
	}, nil
}

func (b *Workbook) drawBand(ctx context.Context, width, top, bottom int, cells []layoutCell, edges []edgeBorder) (*image.RGBA, error) {
	canvas := gg.NewContext(width, bottom-top)
	canvas.SetColor(color.White)
	canvas.Clear()
	offset := image.Pt(0, top)
	for _, cell := range cells {
		fill := cell.style.Fill
		if len(fill.Color) != 0 {
			fillBox(canvas, pixels(cell.box).Sub(offset), rgb(fill.Color[0], color.White))
		}
	}
	for i, cell := range cells {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		box := pixels(cell.box).Sub(offset)
		for _, border := range cell.style.Border {
			drawBorder(canvas, box, border)
		}
	}
	for _, edge := range edges {
		drawBorder(canvas, pixels(edge.box).Sub(offset), edge.border)
	}
	for i, cell := range cells {
		if i%64 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if cell.text != "" {
			b.drawText(canvas, pixels(cell.box).Sub(offset), cell)
		}
	}
	return canvas.Image().(*image.RGBA), nil
}

func pixels(box image.Rectangle) image.Rectangle {
	return image.Rectangle{Min: box.Min.Mul(scale), Max: box.Max.Mul(scale)}
}

func rgb(hex string, defaultColor color.Color) color.Color {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 8 {
		hex = hex[2:]
	}
	if len(hex) != 6 {
		return defaultColor
	}
	n, err := strconv.ParseUint(hex, 16, 24)
	if err != nil {
		return defaultColor
	}
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
}

func fillBox(canvas *gg.Context, box image.Rectangle, tint color.Color) {
	canvas.SetColor(tint)
	canvas.DrawRectangle(float64(box.Min.X), float64(box.Min.Y), float64(box.Dx()), float64(box.Dy()))
	canvas.Fill()
}

func drawBorder(canvas *gg.Context, box image.Rectangle, border excelize.Border) {
	if border.Style <= 0 {
		return
	}
	weight := 1.0
	switch border.Style {
	case 2, 8, 10, 12, 13:
		weight = 2
	case 5:
		weight = 3
	case 7:
		weight = 0.5
	}
	weight *= scale
	half := weight / 2
	x0, y0, x1, y1 := float64(box.Min.X), float64(box.Min.Y), float64(box.Max.X), float64(box.Max.Y)
	var dx, dy float64
	switch border.Type {
	case "top":
		y0, y1, dy = y0+half, y0+half, scale*2
	case "bottom":
		y0, y1, dy = y1-half, y1-half, -scale*2
	case "left":
		x0, x1, dx = x0+half, x0+half, scale*2
	case "right":
		x0, x1, dx = x1-half, x1-half, -scale*2
	case "diagonalUp":
		y0, y1 = y1, y0
	case "diagonalDown":
	default:
		return
	}
	canvas.SetColor(rgb(border.Color, color.Black))
	canvas.SetLineWidth(weight)
	switch border.Style {
	case 3, 8:
		canvas.SetDash(scale*4, scale*2)
	case 4, 7:
		canvas.SetDash(scale, scale*2)
	case 9, 10, 13:
		canvas.SetDash(scale*4, scale*2, scale, scale*2)
	case 11, 12:
		canvas.SetDash(scale*4, scale*2, scale, scale*2, scale, scale*2)
	default:
		canvas.SetDash()
	}
	canvas.DrawLine(x0, y0, x1, y1)
	canvas.Stroke()
	if border.Style == 6 && (dx != 0 || dy != 0) {
		canvas.DrawLine(x0+dx, y0+dy, x1+dx, y1+dy)
		canvas.Stroke()
	}
}

func (b *Workbook) drawText(canvas *gg.Context, box image.Rectangle, cell layoutCell) {
	rect := box.Inset(scale * 2)
	if rect.Empty() {
		return
	}
	tint := rgb("", color.RGBA{0x18, 0x1b, 0x20, 0xff})
	spec := cell.style.Font
	if spec != nil {
		tint = rgb(spec.Color, tint)
	}
	if cell.missing {
		tint = color.RGBA{0x9a, 0x34, 0x12, 0xff}
	}
	face := b.fonts.face(spec)
	alignment := cell.style.Alignment
	if alignment == nil {
		alignment = &excelize.Alignment{}
	}
	metrics := face.Metrics()
	step := max(1, metrics.Height.Ceil())
	padding := min(50, max(0, alignment.Indent)) * font.MeasureString(face, "0").Round() * 3
	if !cell.number && !cell.missing && !alignment.WrapText && !alignment.ShrinkToFit &&
		!strings.ContainsAny(cell.text, "\r\n") &&
		(alignment.Horizontal == "" || alignment.Horizontal == "general" || alignment.Horizontal == "left") &&
		cell.textRight*scale > box.Max.X {
		rect.Max.X = cell.textRight*scale - scale*2
	}
	available := max(1, rect.Dx()-padding)
	var lines []string
	text := strings.ReplaceAll(cell.text, "\r\n", "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.ReplaceAll(line, "\t", "    ")
		if alignment.WrapText {
			lines = append(lines, wrapLine(face, line, available)...)
		} else {
			lines = append(lines, line)
		}
	}
	h := step * len(lines)
	y := rect.Min.Y + metrics.Ascent.Ceil()
	switch alignment.Vertical {
	case "center":
		y += max(0, (rect.Dy()-h)/2)
	case "top", "justify", "distributed":
	default:
		y += max(0, rect.Dy()-h)
	}
	img := canvas.Image().(*image.RGBA).SubImage(rect).(*image.RGBA)
	drawer := font.Drawer{Dst: img, Src: image.NewUniform(tint), Face: face}
	for _, line := range lines {
		if y-metrics.Ascent.Ceil() >= rect.Max.Y {
			break
		}
		width := drawer.MeasureString(line).Round()
		if cell.number && !cell.missing && width > available {
			hashWidth := max(1, drawer.MeasureString("#").Ceil())
			line = strings.Repeat("#", max(1, available/hashWidth))
			width = drawer.MeasureString(line).Round()
		}
		x := rect.Min.X + padding
		switch horizontal := alignment.Horizontal; horizontal {
		case "center", "centerContinuous", "distributed":
			x = rect.Min.X + max(0, (rect.Dx()-width)/2)
		case "right":
			x = rect.Max.X - width - padding
		case "", "general":
			if cell.number && !cell.missing {
				x = rect.Max.X - width
			}
		}
		drawer.Dot = fixed.P(x, y)
		drawCellString(&drawer, line)
		if spec != nil && (spec.Underline != "" && spec.Underline != "none" || spec.Strike) {
			start, end := max(rect.Min.X, x), min(rect.Max.X, x+width)
			if spec.Underline != "" && spec.Underline != "none" {
				fillBox(canvas, image.Rect(start, y+1, end, y+1+scale).Intersect(rect), tint)
			}
			if spec.Strike {
				middle := y - metrics.Ascent.Round()/3
				fillBox(canvas, image.Rect(start, middle, end, middle+scale).Intersect(rect), tint)
			}
		}
		y += step
	}
}

func wrapLine(face font.Face, line string, width int) []string {
	if line == "" {
		return []string{""}
	}
	var lines []string
	for line != "" {
		fits, breakAfter := 0, 0
		advance := fixed.Int26_6(0)
		var last rune
		for index, r := range line {
			next := index + utf8.RuneLen(r)
			if r == utf8.RuneError {
				_, n := utf8.DecodeRuneInString(line[index:])
				next = index + n
			}
			if index != 0 {
				advance += face.Kern(last, r)
			}
			size, _ := face.GlyphAdvance(r)
			advance += size
			if fits > 0 && advance > fixed.I(width) {
				if breakAfter > 0 {
					fits = breakAfter
				}
				break
			}
			fits = next
			if unicode.IsSpace(r) || unicode.Is(unicode.Han, r) {
				breakAfter = fits
			}
			last = r
		}
		lines = append(lines, strings.TrimRightFunc(line[:fits], unicode.IsSpace))
		line = strings.TrimLeftFunc(line[fits:], unicode.IsSpace)
	}
	return lines
}

func fitPNG(ctx context.Context, quantizer string, source *image.RGBA) ([]byte, int, int, error) {
	encoder := png.Encoder{CompressionLevel: png.DefaultCompression}
	raster := source
	for {
		width, height := raster.Bounds().Dx(), raster.Bounds().Dy()
		var raw bytes.Buffer
		if err := encoder.Encode(cancelWriter{ctx, &raw}, raster); err != nil {
			return nil, 0, 0, err
		}
		output := raw.Bytes()
		if len(output) >= pngByteLimit {
			output = compress(ctx, quantizer, output, width, height, "--speed=7", "48")
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		if len(output) < pngByteLimit {
			return output, width, height, nil
		}
		ratio := max(0.5, min(0.9, math.Sqrt(float64(pngByteLimit)/float64(len(output)))*0.95))
		size := image.Pt(max(1, int(float64(width)*ratio)), max(1, int(float64(height)*ratio)))
		raster = image.NewRGBA(image.Rectangle{Max: size})
		xdraw.ApproxBiLinear.Scale(raster, raster.Bounds(), source, source.Bounds(), xdraw.Src, nil)
	}
}

func compress(ctx context.Context, quantizer string, raw []byte, width, height int, options ...string) []byte {
	if quantizer == "" || ctx.Err() != nil {
		return raw
	}
	timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := append([]string{"--nofs", "--output=-"}, options...)
	cmd := exec.CommandContext(timeout, quantizer, append(args, "-")...)
	hideConsole(cmd)
	cmd.Stdin = bytes.NewReader(raw)
	var candidate bytes.Buffer
	cmd.Stdout = &smallerWriter{buffer: &candidate, limit: len(raw) - 1}
	if err := cmd.Run(); err != nil {
		return raw
	}
	header, err := png.DecodeConfig(bytes.NewReader(candidate.Bytes()))
	if err != nil || header.Width != width || header.Height != height {
		return raw
	}
	if _, err := png.Decode(bytes.NewReader(candidate.Bytes())); err != nil {
		return raw
	}
	return candidate.Bytes()
}

type smallerWriter struct {
	buffer *bytes.Buffer
	limit  int
}

func (w *smallerWriter) Write(data []byte) (int, error) {
	if len(data) > w.limit-w.buffer.Len() {
		return 0, errors.New("压缩结果未缩小")
	}
	return w.buffer.Write(data)
}

func QuantizerPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	switch {
	case filepath.Ext(exe) == ".exe":
		return filepath.Join(filepath.Dir(exe), "bin", "pngquant.exe")
	case filepath.Base(filepath.Dir(exe)) == "MacOS":
		return filepath.Join(filepath.Dir(exe), "..", "Helpers", "pngquant")
	default:
		return filepath.Join(filepath.Dir(exe), "bin", "pngquant")
	}
}

func Save(dir, workbook, sheet, area string, data []byte) (string, error) {
	name := strings.TrimSuffix(filepath.Base(workbook), filepath.Ext(workbook)) + "-" + sheet
	if area != "" {
		name += "-" + strings.ReplaceAll(area, ":", "-")
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, ". ")
	if len(name) > 180 {
		cut := 180
		for !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	if name == "" {
		name = "Excel"
	}
	first, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch first {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "_" + name
	}

	for attempt := 1; ; attempt++ {
		stem := name
		if attempt > 1 {
			stem = fmt.Sprintf("%s-%d", name, attempt)
		}
		output := filepath.Join(dir, stem+".png")
		file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(data)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return "", errors.Join(err, os.Remove(output))
		}
		return output, nil
	}
}
