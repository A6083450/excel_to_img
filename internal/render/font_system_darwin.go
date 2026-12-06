//go:build cgo

package render

/*
#cgo LDFLAGS: -framework CoreText -framework CoreGraphics -framework CoreFoundation
#include <CoreText/CoreText.h>
#include <CoreGraphics/CoreGraphics.h>
#include <math.h>
#include <stdlib.h>

typedef struct {
	void *pixels;
	int width, height, left, top, colored;
	double advance;
} ExcelGlyph;

static ExcelGlyph drawSystemGlyph(const char *utf8, double size) {
	ExcelGlyph result = {0};
	CFStringRef text = CFStringCreateWithCString(NULL, utf8, kCFStringEncodingUTF8);
	if (!text) return result;
	CTFontRef base = CTFontCreateWithName(CFSTR("Helvetica"), size, NULL);
	const void *keys[] = {kCTFontAttributeName};
	const void *values[] = {base};
	CFDictionaryRef attributes = CFDictionaryCreate(NULL, keys, values, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFAttributedStringRef styled = CFAttributedStringCreate(NULL, text, attributes);
	CTLineRef line = CTLineCreateWithAttributedString(styled);
	CFRelease(styled);
	CFRelease(attributes);
	CFRelease(base);
	CFRelease(text);

	CFArrayRef runs = CTLineGetGlyphRuns(line);
	for (CFIndex index = 0; index < CFArrayGetCount(runs); index++) {
		CTRunRef run = (CTRunRef)CFArrayGetValueAtIndex(runs, index);
		if (!CTRunGetGlyphCount(run)) goto done;
		CGGlyph glyph;
		CTRunGetGlyphs(run, CFRangeMake(0, 1), &glyph);
		CTFontRef face = CFDictionaryGetValue(CTRunGetAttributes(run), kCTFontAttributeName);
		CFStringRef name = CTFontCopyPostScriptName(face);
		Boolean missing = !glyph || CFStringFind(name, CFSTR("LastResort"), kCFCompareCaseInsensitive).location != kCFNotFound;
		CFRelease(name);
		if (missing) goto done;
		result.colored |= (CTFontGetSymbolicTraits(face) & kCTFontTraitColorGlyphs) != 0;
	}
	CGRect bounds = CTLineGetImageBounds(line, NULL);
	if (CGRectIsEmpty(bounds) || CGRectIsInfinite(bounds)) goto done;
	int left = (int)floor(CGRectGetMinX(bounds));
	int bottom = (int)floor(CGRectGetMinY(bounds));
	int top = (int)ceil(CGRectGetMaxY(bounds));
	int width = (int)ceil(CGRectGetMaxX(bounds)) - left;
	int height = top - bottom;
	if (width < 1 || height < 1 || width > 4096 || height > 4096) goto done;
	void *pixels = calloc((size_t)width * height, 4);
	if (!pixels) goto done;
	CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
	CGContextRef context = CGBitmapContextCreate(pixels, width, height, 8,
		width * 4, space, kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
	CGColorSpaceRelease(space);
	if (!context) {
		free(pixels);
		goto done;
	}
	CGContextSetTextPosition(context, -left, -bottom);
	CTLineDraw(line, context);
	CGContextRelease(context);
	result.pixels = pixels;
	result.width = width;
	result.height = height;
	result.left = left;
	result.top = -top;
	result.advance = CTLineGetTypographicBounds(line, NULL, NULL, NULL);
done:
	CFRelease(line);
	return result;
}
*/
import "C"

import (
	"image"
	"math"
	"unsafe"

	"golang.org/x/image/math/fixed"
)

func loadSystemGlyph(character rune, size float64) *systemGlyph {
	if character == 0 {
		return nil
	}
	text := C.CString(string(character))
	defer C.free(unsafe.Pointer(text))
	rendered := C.drawSystemGlyph(text, C.double(size))
	if rendered.pixels == nil {
		return nil
	}
	defer C.free(rendered.pixels)
	width, height := int(rendered.width), int(rendered.height)
	raster := image.NewRGBA(image.Rect(0, 0, width, height))
	copy(raster.Pix, unsafe.Slice((*byte)(rendered.pixels), len(raster.Pix)))
	return &systemGlyph{
		RGBA: raster, offset: image.Pt(int(rendered.left), int(rendered.top)),
		advance: fixed.Int26_6(math.Round(float64(rendered.advance) * 64)),
		colored: rendered.colored != 0,
	}
}
