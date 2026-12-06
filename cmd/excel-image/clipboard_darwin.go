package main

/*
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include <stdbool.h>
#include <stddef.h>

bool excel_image_copy_png(const void *bytes, size_t length);
*/
import "C"

import (
	"errors"
	"unsafe"
)

func writeNativeClipboardPNG(data []byte) error {
	if !C.excel_image_copy_png(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data))) {
		return errors.New("系统剪贴板未接受 PNG")
	}
	return nil
}
