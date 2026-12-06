package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clipboardUser32   = windows.NewLazySystemDLL("user32.dll")
	clipboardKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	clipboardNTDLL    = windows.NewLazySystemDLL("ntdll.dll")

	getClipboardWindow = clipboardUser32.NewProc("GetActiveWindow")
	registerPNGFormat  = clipboardUser32.NewProc("RegisterClipboardFormatW")
	openPNGClipboard   = clipboardUser32.NewProc("OpenClipboard")
	closePNGClipboard  = clipboardUser32.NewProc("CloseClipboard")
	emptyPNGClipboard  = clipboardUser32.NewProc("EmptyClipboard")
	setPNGClipboard    = clipboardUser32.NewProc("SetClipboardData")

	allocPNGClipboard  = clipboardKernel32.NewProc("GlobalAlloc")
	lockPNGClipboard   = clipboardKernel32.NewProc("GlobalLock")
	unlockPNGClipboard = clipboardKernel32.NewProc("GlobalUnlock")
	freePNGClipboard   = clipboardKernel32.NewProc("GlobalFree")
	copyPNGClipboard   = clipboardNTDLL.NewProc("RtlMoveMemory")
)

func writeNativeClipboardPNG(data []byte) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, _, err := getClipboardWindow.Call()
	if window == 0 {
		return clipboardCallError("无法取得当前窗口", err)
	}
	name, _ := windows.UTF16PtrFromString("PNG")
	format, _, err := registerPNGFormat.Call(uintptr(unsafe.Pointer(name)))
	if format == 0 {
		return clipboardCallError("无法注册 PNG 剪贴板格式", err)
	}

	const moveableMemory = 0x0002
	block, _, err := allocPNGClipboard.Call(moveableMemory, uintptr(len(data)))
	if block == 0 {
		return clipboardCallError("无法分配剪贴板内存", err)
	}
	defer func() {
		if block != 0 {
			freePNGClipboard.Call(block)
		}
	}()
	memory, _, err := lockPNGClipboard.Call(block)
	if memory == 0 {
		return clipboardCallError("无法访问剪贴板内存", err)
	}
	copyPNGClipboard.Call(memory, uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(len(data)))
	unlockPNGClipboard.Call(block)

	var opened uintptr
	for attempt := 0; attempt < 5; attempt++ {
		if opened, _, err = openPNGClipboard.Call(window); opened != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if opened == 0 {
		return clipboardCallError("无法打开剪贴板", err)
	}
	defer closePNGClipboard.Call()
	if ok, _, err := emptyPNGClipboard.Call(); ok == 0 {
		return clipboardCallError("无法清空剪贴板", err)
	}
	if ok, _, err := setPNGClipboard.Call(format, block); ok == 0 {
		return clipboardCallError("系统剪贴板未接受 PNG", err)
	}
	block = 0 // Windows owns the block after SetClipboardData succeeds.
	return nil
}

func clipboardCallError(action string, err error) error {
	if err == nil || errors.Is(err, syscall.Errno(0)) {
		return errors.New(action)
	}
	return fmt.Errorf("%s：%w", action, err)
}
