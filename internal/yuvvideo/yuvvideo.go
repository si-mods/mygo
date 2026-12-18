// Package yuvvideo draws decoded pictures of video into RGBA a region at
// a time, as scene.VideoUpdate says: 4:2:0 pictures converted alone, and
// the pairs of pictures of [MS-RDPEGFX]'s AVC444 combined into full
// chroma first. Draw does it on the CPU; Shader is the same, a pixel at a
// time, for GPU renderers (MetalSource), which compute the same bytes.
package yuvvideo

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// Picture is a decoded 4:2:0 picture in memory: W×H samples of luma, in
// rows of YStride bytes, and (W+1)/2×(H+1)/2 of each chroma, Cb at
// Cb[y*CStride+x*CStep] and Cr at the same offset of Cr: CStep is 2 for
// NV12, whose Cb and Cr are its chroma plane and the plane from its
// second byte, and 1 for I420.
type Picture struct {
	W, H             int
	Y, Cb, Cr        []byte
	YStride, CStride int
	CStep            int
}

// NV12 returns the w×h picture of NV12's planes, luma and interleaved
// chroma.
func NV12(w, h int, luma, chroma scene.Plane) Picture {
	p := Picture{W: w, H: h, Y: luma.Pix, YStride: luma.Stride, Cb: chroma.Pix, CStride: chroma.Stride, CStep: 2}
	if len(chroma.Pix) > 0 {
		p.Cr = chroma.Pix[1:]
	}
	return p
}

// AYUV returns the w×h picture of AYUV's single packed 4:4:4 plane
// (V, U, Y, A byte order, 4 bytes per pixel).
func AYUV(w, h int, plane scene.Plane) Picture {
	return Picture{W: w, H: h, Y: plane.Pix, YStride: plane.Stride}
}

func (p *Picture) cb(x, y int) int32 { return int32(p.Cb[y*p.CStride+x*p.CStep]) }
func (p *Picture) cr(x, y int) int32 { return int32(p.Cr[y*p.CStride+x*p.CStep]) }

// Bounds returns the part of rect that mode draws from main and aux:
// what both pictures cover, or main alone for VideoYUV420 and VideoAYUV444.
func Bounds(r image.Rectangle, mode scene.VideoMode, mainW, mainH, auxW, auxH int) image.Rectangle {
	r = r.Intersect(image.Rect(0, 0, mainW, mainH))
	if mode == scene.VideoAVC444v1 || mode == scene.VideoAVC444v2 {
		r = r.Intersect(image.Rect(0, 0, auxW, auxH))
	}
	return r
}

// Draw draws r of mode's pixels into dst, of k's matrix
// (scene.VideoCoeffs), opaque: those of main for VideoYUV420 and
// VideoAYUV444, of main and aux combined for AVC444. It draws only within
// dst and the pictures (Bounds).
func Draw(dst *image.RGBA, mode scene.VideoMode, k [6]int32, main, aux *Picture, r image.Rectangle) {
	r = r.Intersect(dst.Rect)
	if aux == nil {
		aux = &Picture{}
	}
	r = Bounds(r, mode, main.W, main.H, aux.W, aux.H)
	if r.Empty() {
		return
	}
	if mode == scene.VideoAYUV444 {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := main.Y[y*main.YStride:]
			o := dst.Pix[dst.PixOffset(r.Min.X, y):]
			for x := r.Min.X; x < r.Max.X; x++ {
				p := row[4*x:]
				pixel(o[:4:4], k, int32(p[2]), int32(p[1]), int32(p[0]))
				o = o[4:]
			}
		}
		return
	}
	if mode == scene.VideoYUV420 {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			yr := main.Y[y*main.YStride:]
			o := dst.Pix[dst.PixOffset(r.Min.X, y):]
			for x := r.Min.X; x < r.Max.X; x++ {
				pixel(o[:4:4], k, int32(yr[x]), main.cb(x/2, y/2), main.cr(x/2, y/2))
				o = o[4:]
			}
		}
		return
	}
	for by := r.Min.Y / 2; by*2 < r.Max.Y; by++ {
		for bx := r.Min.X / 2; bx*2 < r.Max.X; bx++ {
			u, v := Chroma444(mode, main, aux, bx, by)
			for i := range 4 {
				x, y := 2*bx+i&1, 2*by+i>>1
				if !(image.Point{x, y}).In(r) {
					continue
				}
				pixel(dst.Pix[dst.PixOffset(x, y):][:4:4], k, int32(main.Y[y*main.YStride+x]), u[i], v[i])
			}
		}
	}
}

// Chroma444 returns the four Cb and the four Cr of the 2×2 block (bx,
// by), at (2bx, 2by), (2bx+1, 2by), (2bx, 2by+1) and (2bx+1, 2by+1): the
// main picture's (B2, B3) holds the average of each block's, the
// auxiliary one the other three, as v1 or v2 pack them ([MS-RDPEGFX]
// 3.3.8.3.2, 3.3.8.3.3):
//
//	v1, by 16 rows: rows 0 to 7 of the luma hold Cb's odd rows, rows 8
//	to 15 Cr's (B4, B5); the chroma holds Cb and Cr at (2x+1, 2y) (B6,
//	B7).
//	v2: the left half of the luma holds Cb's odd columns, the right half
//	Cr's (B4, B5); the Cb plane holds, in its left and right halves, Cb
//	and Cr at (4x, 2y+1), the Cr plane those at (4x+2, 2y+1) (B6 to B9).
//
// A block the auxiliary picture does not hold keeps the main picture's
// chroma.
func Chroma444(mode scene.VideoMode, main, aux *Picture, bx, by int) (u, v [4]int32) {
	mu, mv := main.cb(bx, by), main.cr(bx, by)
	ok := false
	if mode == scene.VideoAVC444v1 {
		ur := by/8*16 + by%8 // the luma's row of Cb's row 2by+1
		vr := ur + 8
		if bx < (aux.W+1)/2 && by < (aux.H+1)/2 && vr < aux.H && 2*bx+1 < aux.W {
			ok = true
			u[1], v[1] = aux.cb(bx, by), aux.cr(bx, by)
			u[2], u[3] = int32(aux.Y[ur*aux.YStride+2*bx]), int32(aux.Y[ur*aux.YStride+2*bx+1])
			v[2], v[3] = int32(aux.Y[vr*aux.YStride+2*bx]), int32(aux.Y[vr*aux.YStride+2*bx+1])
		}
	} else {
		hw, qw := aux.W/2, aux.W/4
		if 2*by+1 < aux.H && bx < qw*2 {
			ok = true
			y0, y1 := aux.Y[2*by*aux.YStride:], aux.Y[(2*by+1)*aux.YStride:]
			u[1], v[1] = int32(y0[bx]), int32(y0[hw+bx])
			u[3], v[3] = int32(y1[bx]), int32(y1[hw+bx])
			if bx%2 == 0 { // x = 4k: B6, B7
				u[2], v[2] = aux.cb(bx/2, by), aux.cb(qw+bx/2, by)
			} else { // x = 4k+2: B8, B9
				u[2], v[2] = aux.cr(bx/2, by), aux.cr(qw+bx/2, by)
			}
		}
	}
	if !ok {
		return [4]int32{mu, mu, mu, mu}, [4]int32{mv, mv, mv, mv}
	}
	u[0] = Unfilter(mu, u[1], u[2], u[3])
	v[0] = Unfilter(mv, v[1], v[2], v[3])
	return u, v
}

// Unfilter recovers the chroma sample at a block's even position from
// the block's average, which the main picture holds, and its three other
// samples, keeping the average where they differ by 30 or less, which
// hides the noise of compression ([MS-RDPEGFX] 3.3.8.3.2).
func Unfilter(avg, a, b, c int32) int32 {
	v := clamp8(4*avg - a - b - c)
	if d := avg - v; d > 30 || d < -30 {
		return v
	}
	return avg
}

// pixel writes the RGBA of a sample, opaque.
func pixel(o []byte, k [6]int32, y, cb, cr int32) {
	y = k[0] * (y - k[5])
	cb -= 128
	cr -= 128
	o[0] = byte(clamp8((y + k[1]*cr) >> 8))
	o[1] = byte(clamp8((y - k[2]*cb - k[3]*cr) >> 8))
	o[2] = byte(clamp8((y + k[4]*cb) >> 8))
	o[3] = 0xFF
}

func clamp8(v int32) int32 { return min(max(v, 0), 255) }
