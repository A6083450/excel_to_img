package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"

	"github.com/vivaui/viva/app"
)

func copyImageToClipboard(data []byte, writePNG func([]byte) error) error {
	err := app.SetClipboardImage(data)
	if !errors.Is(err, app.ErrTooLarge) {
		return err
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("无法读取 PNG 图片：%w", err)
	}
	// The encoded PNG avoids allocating a full-size TIFF or DIB to copy a long image.
	return writePNG(data)
}
