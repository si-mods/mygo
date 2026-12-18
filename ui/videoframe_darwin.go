//go:build darwin

package ui

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/gpu/metal"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
)

// CoreVideo's pixel buffers, for VideoPicture.PixelBuffer: loaded with
// the first, so that apps showing no video do not map CoreVideo.
var (
	pbOnce sync.Once
	pbErr  error

	cfRetainPB              func(obj uintptr) uintptr
	cfReleasePB             func(obj uintptr)
	cvPixelFormat           func(buf uintptr) uint32
	cvPlaneCount            func(buf uintptr) uint
	cvWidth, cvHeight       func(buf uintptr) uint
	cvPlaneHeight           func(buf uintptr, plane uint) uint
	cvPlaneRowBytes         func(buf uintptr, plane uint) uint
	cvPlaneBase             func(buf uintptr, plane uint) *byte
	cvLock, cvUnlock        func(buf uintptr, flags uint64) int32
	cvPixelBufferTypeID     func() uint
	cfGetTypeID             func(obj uintptr) uint
	pixelBufferFormats      = [2]uint32{0x34323066, 0x34323076} // '420f', '420v'
	pixelBufferLockReadOnly = uint64(1)
)

func loadPixelBuffers() error {
	pbOnce.Do(func() {
		defer func() {
			if v := recover(); v != nil {
				pbErr = fmt.Errorf("ui: CoreVideo: %v", v)
			}
		}()
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			pbErr = err
			return
		}
		cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			pbErr = err
			return
		}
		purego.RegisterLibFunc(&cfRetainPB, cf, "CFRetain")
		purego.RegisterLibFunc(&cfReleasePB, cf, "CFRelease")
		purego.RegisterLibFunc(&cfGetTypeID, cf, "CFGetTypeID")
		purego.RegisterLibFunc(&cvPixelBufferTypeID, cv, "CVPixelBufferGetTypeID")
		purego.RegisterLibFunc(&cvPixelFormat, cv, "CVPixelBufferGetPixelFormatType")
		purego.RegisterLibFunc(&cvPlaneCount, cv, "CVPixelBufferGetPlaneCount")
		purego.RegisterLibFunc(&cvWidth, cv, "CVPixelBufferGetWidth")
		purego.RegisterLibFunc(&cvHeight, cv, "CVPixelBufferGetHeight")
		purego.RegisterLibFunc(&cvPlaneHeight, cv, "CVPixelBufferGetHeightOfPlane")
		purego.RegisterLibFunc(&cvPlaneRowBytes, cv, "CVPixelBufferGetBytesPerRowOfPlane")
		purego.RegisterLibFunc(&cvPlaneBase, cv, "CVPixelBufferGetBaseAddressOfPlane")
		purego.RegisterLibFunc(&cvLock, cv, "CVPixelBufferLockBaseAddress")
		purego.RegisterLibFunc(&cvUnlock, cv, "CVPixelBufferUnlockBaseAddress")
	})
	return pbErr
}

// checkPixelBuffer panics unless p's PixelBuffer is a pixel buffer in NV12
// of at least p's size.
func checkPixelBuffer(p *VideoPicture) {
	if err := loadPixelBuffers(); err != nil {
		panic(err)
	}
	buf := p.PixelBuffer
	if cfGetTypeID(buf) != cvPixelBufferTypeID() {
		panic("ui: a VideoPicture's PixelBuffer is no CVPixelBuffer")
	}
	if f := cvPixelFormat(buf); (f != pixelBufferFormats[0] && f != pixelBufferFormats[1]) || cvPlaneCount(buf) != 2 {
		panic(fmt.Sprintf("ui: a VideoPicture's PixelBuffer of pixel format %#x, not NV12 ('420f' or '420v')", f))
	}
	if w, h := int(cvWidth(buf)), int(cvHeight(buf)); p.Width <= 0 || p.Height <= 0 || p.Width > w || p.Height > h {
		panic(fmt.Sprintf("ui: a VideoPicture of %d×%d in a PixelBuffer of %d×%d", p.Width, p.Height, w, h))
	}
}

// enableVideo has Metal draw the updates of video (UpdateVideo), which
// apps that draw none do not link.
func enableVideo() { metal.EnableVideo() }

var (
	checkSharedHandle = func(*VideoPicture) {
		panic("ui: a VideoPicture's SharedHandle is Windows's")
	}
	retainSharedHandle  = func(uintptr) uintptr { return 0 }
	releaseSharedHandle = func(uintptr) {}
)

func retainPixelBuffer(buf uintptr) { cfRetainPB(buf) }

func releasePixelBuffer(buf uintptr) { cfReleasePB(buf) }

// lockPixelBuffer returns the w×h picture of a pixel buffer's planes,
// locked for reading until unlock.
func lockPixelBuffer(buf uintptr, w, h int) (yuvvideo.Picture, func()) {
	if loadPixelBuffers() != nil || cvLock(buf, pixelBufferLockReadOnly) != 0 {
		return yuvvideo.Picture{}, func() {}
	}
	unlock := func() { cvUnlock(buf, pixelBufferLockReadOnly) }
	var planes [2]scene.Plane
	for i := range planes {
		base, stride, rows := cvPlaneBase(buf, uint(i)), int(cvPlaneRowBytes(buf, uint(i))), int(cvPlaneHeight(buf, uint(i)))
		if base == nil {
			unlock()
			return yuvvideo.Picture{}, func() {}
		}
		planes[i] = scene.Plane{Pix: unsafe.Slice(base, stride*rows), Stride: stride}
	}
	return yuvvideo.NV12(w, h, planes[0], planes[1]), unlock
}
