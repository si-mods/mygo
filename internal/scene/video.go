package scene

import "image"

// Video is the state of an image that frames of video draw into, a
// region at a time (ui's Bitmap.UpdateVideo), as a remote desktop's
// H.264 updates do: its pixels are what the updates drew, and where
// none drew yet, transparent. GPU renderers keep them in a texture of
// their own, which they draw the updates into on the GPU as frames show
// the image, and the CPU renderer reads them from the image's Restore.
type Video struct {
	// Updates are the updates not yet drawn, oldest first, in increasing
	// Seq. The owner appends them and drops those a renderer drew.
	Updates []*VideoUpdate
	// Drawn is the Seq of the last update a GPU renderer drew into its
	// texture, which the renderer sets.
	Drawn uint64
}

// VideoMode is how a VideoUpdate makes pixels of its pictures.
type VideoMode uint8

const (
	// VideoYUV420 converts the main picture, its chroma at half the size
	// both ways, each pixel's the sample of its 2×2 block.
	VideoYUV420 VideoMode = iota
	// VideoAVC444v1 and VideoAVC444v2 combine the main picture with the
	// auxiliary one into full chroma, as [MS-RDPEGFX] 3.3.8.3.2 and
	// 3.3.8.3.3 pack it.
	VideoAVC444v1
	VideoAVC444v2
	// VideoAYUV444 converts a packed 4:4:4 AYUV main picture (V, U, Y, A
	// byte order, 4 bytes per pixel, as Windows DXVA outputs for HEVC 4:4:4).
	VideoAYUV444
)

// A VideoPicture is a decoded picture in NV12: in memory (Surface.Planes)
// or on the GPU (Surface.Native, a CVPixelBuffer), W×H pixels, which may
// be more than the image it draws into, as decoders pad pictures to whole
// macroblocks.
type VideoPicture struct {
	Surface Surface
	W, H    int
}

// A VideoUpdate draws pictures of video into the pixels of an image over
// Rects, and leaves the others as they were.
type VideoUpdate struct {
	Seq       uint64
	Mode      VideoMode
	Matrix    YUVMatrix
	Main, Aux VideoPicture
	// Rects are in the image's pixels, within it and the pictures, none
	// empty.
	Rects []image.Rectangle
}

// VideoCoeffs returns the integer coefficients that convert Y′CbCr of m
// to RGB, as [MS-RDPEGFX] 3.3.8.3.1 converts full-range BT.709: each 256
// times the matrix's, rounded, and the samples' offset of luma:
//
//	R = (k[0]·(Y−k[5]) + k[1]·(Cr−128)) >> 8
//	G = (k[0]·(Y−k[5]) − k[2]·(Cb−128) − k[3]·(Cr−128)) >> 8
//	B = (k[0]·(Y−k[5]) + k[4]·(Cb−128)) >> 8
//
// each clamped to 0 to 255. Full-range BT.709 gives MS-RDPEGFX's 256,
// 403, 48, 120, 475 and 0; limited BT.601 the usual 298, 409, 100, 208,
// 516 and 16.
func VideoCoeffs(m YUVMatrix) [6]int32 {
	std, full := m%FullRange, m >= FullRange
	if std > BT2020 {
		std = BT709
	}
	kr, kb := float64(yuvCoeffs[std][0]), float64(yuvCoeffs[std][1])
	// The float32 table's values, rounded back to their decimals.
	kr, kb = float64(int64(kr*1e4+0.5))/1e4, float64(int64(kb*1e4+0.5))/1e4
	kg := 1 - kr - kb
	ky, kc, off := 1.0, 1.0, int32(0)
	if !full {
		ky, kc, off = 255.0/219, 255.0/224, 16
	}
	round := func(v float64) int32 { return int32(v*256 + 0.5) }
	return [6]int32{
		round(ky),
		round(kc * 2 * (1 - kr)),
		round(kc * 2 * (1 - kb) * kb / kg),
		round(kc * 2 * (1 - kr) * kr / kg),
		round(kc * 2 * (1 - kb)),
		off,
	}
}
