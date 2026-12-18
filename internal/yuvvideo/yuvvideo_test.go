package yuvvideo

import (
	"image"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/shaderir/interp"
)

// source is a picture in full chroma, 4:4:4.
type source struct {
	w, h    int
	y, u, v []byte
}

// randomSource returns a w×h picture of random samples: smooth, its
// chroma the same over each 2×2 block, or noise.
func randomSource(rng *rand.Rand, w, h int, smooth bool) *source {
	s := &source{w: w, h: h, y: make([]byte, w*h), u: make([]byte, w*h), v: make([]byte, w*h)}
	for i := range s.y {
		s.y[i] = byte(rng.IntN(256))
		s.u[i], s.v[i] = byte(rng.IntN(256)), byte(rng.IntN(256))
	}
	if smooth {
		for y := range h {
			for x := range w {
				s.u[y*w+x], s.v[y*w+x] = s.u[y/2*2*w+x/2*2], s.v[y/2*2*w+x/2*2]
			}
		}
	}
	return s
}

// at returns a sample of plane p of s, the edges repeated past them, as
// encoders pad pictures.
func (s *source) at(p []byte, x, y int) int {
	return int(p[min(y, s.h-1)*s.w+min(x, s.w-1)])
}

// picture returns an I420 picture of w×h samples, its rows padded, made
// by f, which gives the luma, then Cb and Cr.
func picture(w, h int, f func(plane, x, y int) int) *Picture {
	cw, ch := (w+1)/2, (h+1)/2
	p := &Picture{W: w, H: h, YStride: w + 3, CStride: cw + 2, CStep: 1}
	p.Y = make([]byte, p.YStride*h)
	p.Cb, p.Cr = make([]byte, p.CStride*ch), make([]byte, p.CStride*ch)
	for y := range h {
		for x := range w {
			p.Y[y*p.YStride+x] = byte(f(0, x, y))
		}
	}
	for y := range ch {
		for x := range cw {
			p.Cb[y*p.CStride+x], p.Cr[y*p.CStride+x] = byte(f(1, x, y)), byte(f(2, x, y))
		}
	}
	return p
}

// nv12 returns p with its chroma interleaved, as NV12's.
func nv12(p *Picture) *Picture {
	cw, ch := (p.W+1)/2, (p.H+1)/2
	q := *p
	q.CStride, q.CStep = 2*cw+4, 2
	q.Cb = make([]byte, q.CStride*ch)
	for y := range ch {
		for x := range cw {
			q.Cb[y*q.CStride+2*x], q.Cb[y*q.CStride+2*x+1] = p.Cb[y*p.CStride+x], p.Cr[y*p.CStride+x]
		}
	}
	q.Cr = q.Cb[1:]
	return &q
}

// mainView packs the main view of s ([MS-RDPEGFX] 3.3.8.3.2, B1 to B3):
// its luma, and the average of each 2×2 block of its chroma, rounded.
func mainView(s *source) *Picture {
	return picture(s.w, s.h, func(plane, x, y int) int {
		if plane == 0 {
			return s.at(s.y, x, y)
		}
		c := s.u
		if plane == 2 {
			c = s.v
		}
		return (s.at(c, 2*x, 2*y) + s.at(c, 2*x+1, 2*y) + s.at(c, 2*x, 2*y+1) + s.at(c, 2*x+1, 2*y+1) + 2) / 4
	})
}

// auxV1 packs the auxiliary view of AVC444 ([MS-RDPEGFX] 3.3.8.3.2),
// whose luma is as high as whole macroblocks of 16 rows need: B4, the odd
// rows of Cb, in the first 8 rows of each macroblock, B5, those of Cr, in
// the next 8, and B6 and B7, Cb and Cr at the odd columns of the even
// rows, in its chroma.
func auxV1(s *source) *Picture {
	h := (s.h/2 + 7) / 8 * 16
	return picture(s.w, h, func(plane, x, y int) int {
		switch plane {
		case 0:
			mb, k := y/16, y%16
			c := s.u
			if k >= 8 {
				c, k = s.v, k-8
			}
			return s.at(c, x, 2*(mb*8+k)+1)
		case 1:
			return s.at(s.u, 2*x+1, 2*y)
		default:
			return s.at(s.v, 2*x+1, 2*y)
		}
	})
}

// auxV2 packs the auxiliary view of AVC444v2 ([MS-RDPEGFX] 3.3.8.3.3):
// B4 and B5, the odd columns of Cb and of Cr, in the left and right
// halves of its luma; B6 and B7, Cb and Cr at the columns 4k of the odd
// rows, in the halves of its Cb plane; B8 and B9, those at the columns
// 4k+2, in the halves of its Cr plane.
func auxV2(s *source) *Picture {
	hw, qw := s.w/2, s.w/4
	return picture(s.w, s.h, func(plane, x, y int) int {
		switch plane {
		case 0:
			if x < hw {
				return s.at(s.u, 2*x+1, y)
			}
			return s.at(s.v, 2*(x-hw)+1, y)
		default:
			off := 0
			if plane == 2 {
				off = 2
			}
			if x < qw {
				return s.at(s.u, 4*x+off, 2*y+1)
			}
			return s.at(s.v, 4*(x-qw)+off, 2*y+1)
		}
	})
}

// rgb709 converts with [MS-RDPEGFX] 3.3.8.3.1's integers.
func rgb709(y, u, v int) [4]byte {
	c := func(x int) byte { return byte(min(max(x, 0), 255)) }
	u, v = u-128, v-128
	return [4]byte{c((256*y + 403*v) >> 8), c((256*y - 48*u - 120*v) >> 8), c((256*y + 475*u) >> 8), 255}
}

// want444 returns the pixel (x, y) that combining the views of s makes:
// s's own chroma, but at the even positions of its blocks, which the
// views carry only as an average, and which the decoder recovers unless
// the result is within 30 of the average.
func want444(s *source, x, y int) [4]byte {
	c := func(p []byte) int {
		if x%2 == 1 || y%2 == 1 {
			return s.at(p, x, y)
		}
		a, b, d := s.at(p, x+1, y), s.at(p, x, y+1), s.at(p, x+1, y+1)
		avg := (s.at(p, x, y) + a + b + d + 2) / 4
		rec := min(max(4*avg-a-b-d, 0), 255)
		if rec-avg > 30 || avg-rec > 30 {
			return rec
		}
		return avg
	}
	return rgb709(s.at(s.y, x, y), c(s.u), c(s.v))
}

var bt709 = scene.VideoCoeffs(scene.BT709 + scene.FullRange)

func TestVideoCoeffs(t *testing.T) {
	for _, c := range []struct {
		m    scene.YUVMatrix
		want [6]int32
	}{
		{scene.BT709 + scene.FullRange, [6]int32{256, 403, 48, 120, 475, 0}},
		{scene.BT601, [6]int32{298, 409, 100, 208, 516, 16}},
		{scene.BT601 + scene.FullRange, [6]int32{256, 359, 88, 183, 454, 0}},
	} {
		if got := scene.VideoCoeffs(c.m); got != c.want {
			t.Errorf("matrix %d: %v, want %v", c.m, got, c.want)
		}
	}
}

// draw draws rects of mode into a w×h image filled with fill first.
func draw(w, h int, mode scene.VideoMode, main, aux *Picture, rects ...image.Rectangle) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range dst.Pix {
		dst.Pix[i] = 7
	}
	for _, r := range rects {
		Draw(dst, mode, bt709, main, aux, r)
	}
	return dst
}

// check compares dst with want inside rects and with the fill outside.
func check(t *testing.T, what string, dst *image.RGBA, want func(x, y int) [4]byte, rects ...image.Rectangle) {
	t.Helper()
	bad := 0
	for y := range dst.Rect.Dy() {
		for x := range dst.Rect.Dx() {
			w := [4]byte{7, 7, 7, 7}
			for _, r := range rects {
				if (image.Point{x, y}).In(r) {
					w = want(x, y)
				}
			}
			o := dst.PixOffset(x, y)
			if got := [4]byte(dst.Pix[o : o+4]); got != w {
				if bad++; bad <= 5 {
					t.Errorf("%s: (%d, %d) is %v, want %v", what, x, y, got, w)
				}
			}
		}
	}
}

// TestDraw420 converts a 4:2:0 picture as MS-RDPEGFX does, each pixel
// with the chroma of its block, in I420 and in NV12, only in the rects.
func TestDraw420(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	const w, h = 37, 23
	s := randomSource(rng, w+3, h+9, false)
	main := mainView(s) // padded past the image
	rects := []image.Rectangle{image.Rect(3, 1, 20, 9), image.Rect(19, 8, 37, 23)}
	want := func(x, y int) [4]byte {
		return rgb709(int(main.Y[y*main.YStride+x]), int(main.Cb[y/2*main.CStride+x/2]), int(main.Cr[y/2*main.CStride+x/2]))
	}
	check(t, "I420", draw(w, h, scene.VideoYUV420, main, nil, rects...), want, rects...)
	check(t, "NV12", draw(w, h, scene.VideoYUV420, nv12(main), nil, rects...), want, rects...)
}

// TestDraw444 combines random 4:4:4 pictures packed in AVC444's views,
// v1 and v2, whole and in rects of odd corners, which split blocks.
func TestDraw444(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	const w, h = 64, 40 // v1's aux pads 40 rows to 48
	for _, smooth := range []bool{false, true} {
		s := randomSource(rng, w, h, smooth)
		main := mainView(s)
		for _, c := range []struct {
			mode scene.VideoMode
			aux  *Picture
		}{{scene.VideoAVC444v1, auxV1(s)}, {scene.VideoAVC444v2, auxV2(s)}} {
			for _, rects := range [][]image.Rectangle{
				{image.Rect(0, 0, w, h)},
				{image.Rect(1, 3, 30, 18), image.Rect(33, 17, 63, 39)},
			} {
				what := "v1"
				if c.mode == scene.VideoAVC444v2 {
					what = "v2"
				}
				want := func(x, y int) [4]byte { return want444(s, x, y) }
				check(t, what, draw(w, h, c.mode, main, c.aux, rects...), want, rects...)
				check(t, what+" NV12", draw(w, h, c.mode, nv12(main), nv12(c.aux), rects...), want, rects...)
				if smooth {
					// Chroma the same over each block comes back whole.
					check(t, what+" smooth", draw(w, h, c.mode, main, c.aux, rects...), func(x, y int) [4]byte {
						return rgb709(s.at(s.y, x, y), s.at(s.u, x, y), s.at(s.v, x, y))
					}, rects...)
				}
			}
		}
	}
}

// TestDraw444Short draws where the auxiliary view holds no samples, past
// the macroblocks of v1's, which keep the main view's chroma.
func TestDraw444Short(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	const w, h = 32, 32
	s := randomSource(rng, w, h, false)
	main := mainView(s)
	aux := auxV1(s)
	aux.H = 24 // the macroblock of rows 16 to 31 is gone, but its first 8 rows
	r := image.Rect(0, 0, w, 24)
	dst := draw(w, h, scene.VideoAVC444v1, main, aux, r)
	check(t, "short v1", dst, func(x, y int) [4]byte {
		if y/2 >= 8 { // Cr's rows of the block would be at 24 and past
			return rgb709(s.at(s.y, x, y), int(main.Cb[y/2*main.CStride+x/2]), int(main.Cr[y/2*main.CStride+x/2]))
		}
		return want444(s, x, y)
	}, r)
}

// TestDrawAYUV444 converts a packed 4:4:4 AYUV picture (V, U, Y, A byte
// order), only in the rects.
func TestDrawAYUV444(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	const w, h = 37, 23
	s := randomSource(rng, w+3, h+9, false)
	stride := 4*(w+3) + 12
	pix := make([]byte, stride*(h+9))
	for y := range h + 9 {
		for x := range w + 3 {
			o := y*stride + 4*x
			pix[o] = byte(s.at(s.v, x, y))
			pix[o+1] = byte(s.at(s.u, x, y))
			pix[o+2] = byte(s.at(s.y, x, y))
			pix[o+3] = byte(rng.IntN(256))
		}
	}
	main := AYUV(w+3, h+9, scene.Plane{Pix: pix, Stride: stride})
	rects := []image.Rectangle{image.Rect(3, 1, 20, 9), image.Rect(19, 8, 37, 23)}
	want := func(x, y int) [4]byte {
		return rgb709(s.at(s.y, x, y), s.at(s.u, x, y), s.at(s.v, x, y))
	}
	check(t, "AYUV", draw(w, h, scene.VideoAYUV444, &main, nil, rects...), want, rects...)
}

// planeImage is a texture the interpreter reads: R8 luma, or RG8 chroma.
type planeImage struct {
	w, h int
	at   func(x, y int) [2]byte
}

func (p planeImage) Size() (int, int) { return p.w, p.h }
func (p planeImage) At(x, y int) [4]float32 {
	c := p.at(x, y)
	return [4]float32{float32(c[0]) / 255, float32(c[1]) / 255, 0, 1}
}

// textures returns the luma and chroma textures of p, as renderers make
// them of NV12's planes.
func textures(p *Picture) (luma, chroma interp.Image) {
	luma = planeImage{p.W, p.H, func(x, y int) [2]byte { return [2]byte{p.Y[y*p.YStride+x]} }}
	chroma = planeImage{(p.W + 1) / 2, (p.H + 1) / 2, func(x, y int) [2]byte {
		return [2]byte{byte(p.cb(x, y)), byte(p.cr(x, y))}
	}}
	return luma, chroma
}

// ayuvImage is a texture the interpreter reads: RGBA8 holding V, U, Y, A.
type ayuvImage struct {
	w, h, stride int
	pix          []byte
}

func (p ayuvImage) Size() (int, int) { return p.w, p.h }
func (p ayuvImage) At(x, y int) [4]float32 {
	o := y*p.stride + 4*x
	return [4]float32{
		float32(p.pix[o]) / 255,
		float32(p.pix[o+1]) / 255,
		float32(p.pix[o+2]) / 255,
		float32(p.pix[o+3]) / 255,
	}
}

// TestShader runs Shader with the interpreter over random pictures of
// each mode, in rects, and checks it draws what Draw draws.
func TestShader(t *testing.T) {
	p := compileShader(t)
	prog, err := interp.New(p)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(7, 8))
	const w, h = 48, 34
	s := randomSource(rng, w, h, false)
	main := mainView(s)
	ayuvStride := 4*w + 8
	ayuvPix := make([]byte, ayuvStride*h)
	for y := range h {
		for x := range w {
			o := y*ayuvStride + 4*x
			ayuvPix[o] = byte(s.at(s.v, x, y))
			ayuvPix[o+1] = byte(s.at(s.u, x, y))
			ayuvPix[o+2] = byte(s.at(s.y, x, y))
			ayuvPix[o+3] = 0xff
		}
	}
	ayuvPic := AYUV(w, h, scene.Plane{Pix: ayuvPix, Stride: ayuvStride})
	for _, c := range []struct {
		name string
		mode scene.VideoMode
		main *Picture
		aux  *Picture
		m    scene.YUVMatrix
	}{
		{"420", scene.VideoYUV420, main, nil, scene.BT709 + scene.FullRange},
		{"420 BT.601", scene.VideoYUV420, main, nil, scene.BT601},
		{"v1", scene.VideoAVC444v1, main, auxV1(s), scene.BT709 + scene.FullRange},
		{"v2", scene.VideoAVC444v2, main, auxV2(s), scene.BT709 + scene.FullRange},
		{"v2 BT.2020", scene.VideoAVC444v2, main, auxV2(s), scene.BT2020},
		{"ayuv", scene.VideoAYUV444, &ayuvPic, nil, scene.BT709 + scene.FullRange},
		{"ayuv BT.601", scene.VideoAYUV444, &ayuvPic, nil, scene.BT601},
	} {
		k := scene.VideoCoeffs(c.m)
		rects := []image.Rectangle{image.Rect(1, 1, 22, 19), image.Rect(23, 14, 48, 34)}
		want := image.NewRGBA(image.Rect(0, 0, w, h))
		for _, r := range rects {
			Draw(want, c.mode, k, c.main, c.aux, r)
		}
		in := &interp.Inputs{Uniforms: Uniforms(c.mode, k, c.main.W, c.main.H, c.aux), Images: make([]interp.Image, 4)}
		if c.mode == scene.VideoAYUV444 {
			in.Images[0] = ayuvImage{w, h, ayuvStride, ayuvPix}
		} else {
			in.Images[0], in.Images[1] = textures(c.main)
			if c.aux != nil {
				in.Images[2], in.Images[3] = textures(c.aux)
			}
		}
		worst := 0
		for _, r := range rects {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					got, ok := prog.Color(in, [4]float32{float32(x) + 0.5, float32(y) + 0.5, 0, 1})
					if !ok {
						t.Fatalf("%s: the shader discarded (%d, %d)", c.name, x, y)
					}
					o := want.PixOffset(x, y)
					for i := range 4 {
						d := int(got[i]*255+0.5) - int(want.Pix[o+i])
						worst = max(worst, d, -d)
					}
				}
			}
		}
		if worst > 1 {
			t.Errorf("%s: the shader is up to %d off Draw", c.name, worst)
		} else if worst > 0 {
			t.Logf("%s: the shader is up to %d off Draw", c.name, worst)
		}
	}
}

// BenchmarkDraw measures the CPU's conversion of a whole 1920×1080 frame,
// the fallback where no GPU draws video.
func BenchmarkDraw(b *testing.B) {
	rng := rand.New(rand.NewPCG(9, 10))
	const w, h = 1920, 1080
	s := randomSource(rng, w, h, false)
	main := mainView(s)
	for _, c := range []struct {
		name string
		mode scene.VideoMode
		aux  *Picture
	}{{"420", scene.VideoYUV420, nil}, {"444v1", scene.VideoAVC444v1, auxV1(s)}, {"444v2", scene.VideoAVC444v2, auxV2(s)}} {
		b.Run(c.name, func(b *testing.B) {
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			for b.Loop() {
				Draw(dst, c.mode, bt709, main, c.aux, dst.Rect)
			}
		})
	}
}
