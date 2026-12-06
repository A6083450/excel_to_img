package render

import (
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xuri/excelize/v2"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type faceKey struct {
	family       string
	size         float64
	bold, italic bool
}

type fontCatalog struct {
	faces   map[faceKey]*combinedFace
	files   map[string]*opentype.Collection
	missing bool
}

func (c *fontCatalog) digitWidth(spec *excelize.Font) float64 {
	face := c.face(spec)
	return float64(font.MeasureString(face, "0").Round()) / scale
}

func (c *fontCatalog) face(spec *excelize.Font) font.Face {
	key := faceKey{size: 11}
	if spec != nil {
		key.family, key.bold, key.italic = spec.Family, spec.Bold, spec.Italic
		if spec.Size > 0 {
			key.size = min(409, spec.Size)
		}
	}
	if c.faces == nil {
		c.faces = make(map[faceKey]*combinedFace)
		c.files = make(map[string]*opentype.Collection)
	}
	if found := c.faces[key]; found != nil {
		return found
	}
	const dpi = 96 * scale
	out := &combinedFace{missing: &c.missing, pixelSize: key.size * dpi / 72}
	opts := &opentype.FaceOptions{Size: key.size, DPI: dpi, Hinting: font.HintingFull}
	latinFiles, cjkFiles := fontNames(key)
	for _, names := range [][]string{latinFiles, cjkFiles} {
		if source := c.findFont(names, key); source != nil {
			if face, err := opentype.NewFace(source, opts); err == nil {
				out.faces = append(out.faces, face)
			}
		}
	}
	if fallback, err := opentype.Parse(goregular.TTF); err == nil {
		if face, err := opentype.NewFace(fallback, opts); err == nil {
			out.faces = append(out.faces, face)
		}
	}
	c.faces[key] = out
	return out
}

func fontNames(key faceKey) ([]string, []string) {
	var latin []string
	if key.family != "" && !strings.ContainsAny(key.family, "/\\:\x00") {
		suffix := ""
		if key.bold {
			suffix += " Bold"
		}
		if key.italic {
			suffix += " Italic"
		}
		if suffix != "" {
			latin = append(latin, key.family+suffix+".ttf", key.family+suffix+".otf")
		}
		if runtime.GOOS == "windows" {
			switch strings.ToLower(key.family) {
			case "calibri":
				variant := ""
				switch {
				case key.bold && key.italic:
					variant = "z"
				case key.bold:
					variant = "b"
				case key.italic:
					variant = "i"
				}
				latin = append(latin, "calibri"+variant+".ttf")
			case "arial":
				switch {
				case key.bold && key.italic:
					latin = append(latin, "arialbi.ttf")
				case key.bold:
					latin = append(latin, "arialbd.ttf")
				case key.italic:
					latin = append(latin, "ariali.ttf")
				}
			case "微软雅黑", "microsoft yahei", "microsoft yahei ui":
				if key.bold {
					latin = append(latin, "msyhbd.ttc")
				}
				latin = append(latin, "msyh.ttc")
			case "宋体", "simsun":
				latin = append(latin, "simsun.ttc")
			case "黑体", "simhei":
				latin = append(latin, "simhei.ttf")
			}
		}
		latin = append(latin, key.family+".ttf", key.family+".otf", key.family+".ttc")
	}
	arial, macArial, dejavu := "arial.ttf", "Arial.ttf", "DejaVuSans.ttf"
	switch {
	case key.bold && key.italic:
		arial, macArial, dejavu = "arialbi.ttf", "Arial Bold Italic.ttf", "DejaVuSans-BoldOblique.ttf"
	case key.bold:
		arial, macArial, dejavu = "arialbd.ttf", "Arial Bold.ttf", "DejaVuSans-Bold.ttf"
	case key.italic:
		arial, macArial, dejavu = "ariali.ttf", "Arial Italic.ttf", "DejaVuSans-Oblique.ttf"
	}
	latin = append(latin, macArial, arial, dejavu, "Arial.ttf", "arial.ttf")
	cjk := []string{"Hiragino Sans GB.ttc", "PingFang.ttc", "STHeiti Light.ttc", "msyh.ttc", "simsun.ttc", "NotoSansCJK-Regular.ttc"}
	if key.bold {
		cjk = append([]string{"msyhbd.ttc", "STHeiti Medium.ttc", "NotoSansCJK-Bold.ttc"}, cjk...)
	}
	return latin, cjk
}

func (c *fontCatalog) findFont(names []string, key faceKey) *opentype.Font {
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		dirs = []string{filepath.Join(home, "Library", "Fonts"), "/Library/Fonts",
			"/System/Library/Fonts/Supplemental", "/System/Library/Fonts"}
	case "windows":
		win := os.Getenv("WINDIR")
		if win == "" {
			win = "C:\\Windows"
		}
		dirs = []string{filepath.Join(win, "Fonts")}
	default:
		dirs = []string{"/usr/share/fonts/truetype/dejavu", "/usr/share/fonts/opentype/noto"}
	}
	for _, name := range names {
		for _, dir := range dirs {
			path := filepath.Join(dir, name)
			collection, known := c.files[path]
			if !known {
				if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() < 128<<20 {
					if data, err := os.ReadFile(path); err == nil {
						collection, _ = opentype.ParseCollection(data)
					}
				}
				c.files[path] = collection
			}
			if collection == nil {
				continue
			}
			var best *opentype.Font
			bestScore := -1
			for i := 0; i < collection.NumFonts(); i++ {
				candidate, err := collection.Font(i)
				if err != nil {
					continue
				}
				var buf sfnt.Buffer
				family, _ := candidate.Name(&buf, sfnt.NameIDFamily)
				subfamily, _ := candidate.Name(&buf, sfnt.NameIDSubfamily)
				style := strings.ToLower(subfamily)
				score := 0
				if strings.EqualFold(family, key.family) {
					score += 4
				}
				bold := strings.Contains(style, "bold") || strings.Contains(style, "semibold") || strings.Contains(style, "w6")
				if bold == key.bold {
					score += 2
				}
				if strings.Contains(style, "italic") == key.italic {
					score++
				}
				if score > bestScore {
					best, bestScore = candidate, score
				}
			}
			if best != nil {
				return best
			}
		}
	}
	return nil
}

func (c *fontCatalog) close() {
	for _, face := range c.faces {
		_ = face.Close()
	}
}

type combinedFace struct {
	faces     []font.Face
	missing   *bool
	pixelSize float64
	system    map[rune]*systemGlyph
}

type systemGlyph struct {
	*image.RGBA
	offset  image.Point
	advance fixed.Int26_6
	colored bool
}

func (f *combinedFace) Close() error {
	for _, face := range f.faces {
		_ = face.Close()
	}
	return nil
}

func (f *combinedFace) Metrics() font.Metrics { return f.faces[0].Metrics() }

func (f *combinedFace) forRune(r rune) (font.Face, rune) {
	for _, face := range f.faces {
		if _, ok := face.GlyphAdvance(r); ok {
			return face, r
		}
	}
	if f.system == nil {
		f.system = make(map[rune]*systemGlyph)
	}
	if _, known := f.system[r]; !known {
		f.system[r] = loadSystemGlyph(r, f.pixelSize)
	}
	if f.system[r] != nil {
		return nil, r
	}
	*f.missing = true
	return f.faces[0], '□'
}

func (f *combinedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	face, r := f.forRune(r)
	if face == nil {
		glyph := f.system[r]
		origin := image.Pt(dot.X.Round(), dot.Y.Round()).Add(glyph.offset)
		return glyph.Bounds().Add(origin), glyph, image.Point{}, glyph.advance, true
	}
	return face.Glyph(dot, r)
}

func (f *combinedFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	face, r := f.forRune(r)
	if face == nil {
		glyph := f.system[r]
		bounds := glyph.Bounds().Add(glyph.offset)
		return fixed.R(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Max.Y), glyph.advance, true
	}
	return face.GlyphBounds(r)
}

func (f *combinedFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	face, r := f.forRune(r)
	if face == nil {
		return f.system[r].advance, true
	}
	return face.GlyphAdvance(r)
}

func (f *combinedFace) Kern(left, right rune) fixed.Int26_6 {
	leftFace, left := f.forRune(left)
	rightFace, right := f.forRune(right)
	if leftFace != nil && leftFace == rightFace {
		return leftFace.Kern(left, right)
	}
	return 0
}

func drawCellString(drawer *font.Drawer, text string) {
	previous := rune(-1)
	for _, current := range text {
		if previous >= 0 {
			drawer.Dot.X += drawer.Face.Kern(previous, current)
		}
		rect, mask, origin, advance, _ := drawer.Face.Glyph(drawer.Dot, current)
		if !rect.Empty() {
			if glyph, ok := mask.(*systemGlyph); ok && glyph.colored {
				draw.Draw(drawer.Dst, rect, glyph, origin, draw.Over)
			} else {
				draw.DrawMask(drawer.Dst, rect, drawer.Src, image.Point{}, mask, origin, draw.Over)
			}
		}
		drawer.Dot.X += advance
		previous = current
	}
}
