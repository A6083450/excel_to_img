package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

type largeUniform struct{ *image.Uniform }

func (largeUniform) Bounds() image.Rectangle { return image.Rect(0, 0, 3802, 16444) }

func TestCopyLargeImageKeepsOriginalPNG(t *testing.T) {
	img := largeUniform{image.NewUniform(color.White)}
	var output bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&output, img); err != nil {
		t.Fatal(err)
	}
	called := false
	err := copyImageToClipboard(output.Bytes(), func(data []byte) error {
		called = true
		if !bytes.Equal(output.Bytes(), data) {
			t.Fatal("clipboard bytes differ from the exported PNG")
		}
		return nil
	})
	if err != nil || !called {
		t.Fatalf("native PNG write called %v, error %v", called, err)
	}
}

func TestCopyInvalidImageLeavesClipboardAlone(t *testing.T) {
	err := copyImageToClipboard([]byte("invalid image"), func(_ []byte) error {
		t.Fatal("invalid image reached the pasteboard")
		return nil
	})
	if err == nil {
		t.Fatal("invalid image was accepted")
	}
}
