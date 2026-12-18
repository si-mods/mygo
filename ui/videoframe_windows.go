//go:build windows

package ui

import (
	"fmt"

	"github.com/egoist/mygo/internal/yuvvideo"
)

// Shared handles are Windows DXGI NT handles (ID3D11Texture2D).
// CoreVideo pixel buffer stubs remain variables for tests.
var (
	checkPixelBuffer = func(*VideoPicture) {
		panic("ui: a VideoPicture's PixelBuffer is macOS's")
	}
	checkSharedHandle = func(p *VideoPicture) {
		if p.Width <= 0 || p.Height <= 0 {
			panic(fmt.Sprintf("ui: a VideoPicture of %d×%d with a SharedHandle", p.Width, p.Height))
		}
	}
	enableVideo        = func() {}
	retainPixelBuffer  = func(uintptr) {}
	releasePixelBuffer = func(uintptr) {}
	lockPixelBuffer    = func(uintptr, int, int) (yuvvideo.Picture, func()) {
		return yuvvideo.Picture{}, func() {}
	}
)
