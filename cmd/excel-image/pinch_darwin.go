//go:build cgo

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include <stdint.h>

void *excel_image_monitor_pinch(uintptr_t handle);
void excel_image_stop_pinch(void *monitor);
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"

	"github.com/vivaui/viva/gfx"
)

func monitorPreviewPinch(m *model) func() {
	handle := cgo.NewHandle(m)
	monitor := C.excel_image_monitor_pinch(C.uintptr_t(handle))
	return func() {
		C.excel_image_stop_pinch(unsafe.Pointer(monitor))
		handle.Delete()
	}
}

//export excelImagePreviewPinch
func excelImagePreviewPinch(handle C.uintptr_t, x, y, magnification C.double) C.int {
	m := cgo.Handle(handle).Value().(*model)
	anchor := gfx.Point{X: float32(x), Y: float32(y)}
	if m.closed || m.picker.open || m.bitmap.Width == 0 || !m.preview.pinch(anchor, float32(magnification)) {
		return 0
	}
	m.wake.Invalidate()
	return 1
}
