//go:build !darwin

package ui

import "github.com/egoist/mygo/internal/yuvvideo"

// Pixel buffers are macOS's (CoreVideo). Variables, which tests replace.
var (
	checkPixelBuffer = func(*VideoPicture) {
		panic("ui: a VideoPicture's PixelBuffer is macOS's")
	}
	enableVideo        = func() {}
	retainPixelBuffer  = func(uintptr) {}
	releasePixelBuffer = func(uintptr) {}
	lockPixelBuffer    = func(uintptr, int, int) (yuvvideo.Picture, func()) {
		return yuvvideo.Picture{}, func() {}
	}
)
