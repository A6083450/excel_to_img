//go:build !darwin && !windows

package main

import "github.com/vivaui/viva/app"

func writeNativeClipboardPNG([]byte) error { return app.ErrTooLarge }
