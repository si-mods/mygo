//go:build !darwin && !windows

package ui

import "github.com/egoist/mygo/internal/yuvvideo"

// Pixel buffers are macOS's (CoreVideo) and shared handles are Windows's.
// Variables, which tests replace.
var (
	checkPixelBuffer = func(*VideoPicture) {
		panic("ui: a VideoPicture's PixelBuffer is macOS's")
	}
	checkSharedHandle = func(*VideoPicture) {
		panic("ui: a VideoPicture's SharedHandle is Windows's")
	}
	enableVideo         = func() {}
	retainPixelBuffer   = func(uintptr) {}
	releasePixelBuffer  = func(uintptr) {}
	retainSharedHandle  = func(uintptr) uintptr { return 0 }
	releaseSharedHandle = func(uintptr) {}
	lockPixelBuffer     = func(uintptr, int, int) (yuvvideo.Picture, func()) {
		return yuvvideo.Picture{}, func() {}
	}
)
