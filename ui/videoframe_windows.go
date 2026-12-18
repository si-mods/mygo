//go:build windows

package ui

import (
	"fmt"
	"syscall"

	"github.com/egoist/mygo/internal/yuvvideo"
)

// Shared handles are Windows DXGI NT handles (ID3D11Texture2D).
// CoreVideo pixel buffer stubs and shared handle hooks remain variables for tests.
var (
	checkPixelBuffer = func(*VideoPicture) {
		panic("ui: a VideoPicture's PixelBuffer is macOS's")
	}
	checkSharedHandle = func(p *VideoPicture) {
		if p.Width <= 0 || p.Height <= 0 {
			panic(fmt.Sprintf("ui: a VideoPicture of %d×%d with a SharedHandle", p.Width, p.Height))
		}
	}
	enableVideo         = func() {}
	retainPixelBuffer   = func(uintptr) {}
	releasePixelBuffer  = func(uintptr) {}
	retainSharedHandle  = duplicateHandle
	releaseSharedHandle = closeSharedHandle
	lockPixelBuffer     = func(uintptr, int, int) (yuvvideo.Picture, func()) {
		return yuvvideo.Picture{}, func() {}
	}
)

func duplicateHandle(h uintptr) uintptr {
	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var dup syscall.Handle
	if err := syscall.DuplicateHandle(proc, syscall.Handle(h), proc, &dup, 0, false, syscall.DUPLICATE_SAME_ACCESS); err != nil {
		return 0
	}
	return uintptr(dup)
}

func closeSharedHandle(h uintptr) {
	_ = syscall.CloseHandle(syscall.Handle(h))
}
