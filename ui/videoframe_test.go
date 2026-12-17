package ui

import (
	"bytes"
	"image"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
	"github.com/egoist/mygo/style"
)

// randomYUV returns a w×h picture of random samples in format f, its
// rows padded.
func randomYUV(rng *rand.Rand, f YUVFormat, w, h int) *YUVImage {
	cw, ch := (w+1)/2, (h+1)/2
	img := &YUVImage{Format: f, Width: w, Height: h}
	fill := func(i, rowLen, rows int) {
		img.Strides[i] = rowLen + 5
		img.Planes[i] = make([]byte, img.Strides[i]*rows)
		for k := range img.Planes[i] {
			img.Planes[i][k] = byte(rng.IntN(256))
		}
	}
	fill(0, w, h)
	if f == NV12 {
		fill(1, 2*cw, ch)
	} else {
		fill(1, cw, ch)
		fill(2, cw, ch)
	}
	return img
}

// drawCPU draws f as yuvvideo does into dst, the reference.
func drawCPU(dst *image.RGBA, f *VideoUpdate) {
	m := scene.YUVMatrix(f.Matrix)
	if f.FullRange {
		m += scene.FullRange
	}
	main, aux := f.Main.cpu(), f.Aux.cpu()
	rects := f.Rects
	if rects == nil {
		rects = []image.Rectangle{dst.Rect}
	}
	for _, r := range rects {
		yuvvideo.Draw(dst, scene.VideoMode(f.Mode), scene.VideoCoeffs(m), &main, &aux, r)
	}
}

// onGPU runs the test as where GPU renderers draw video, or not: the
// CPU renderer then draws the updates the bitmap holds (Restore).
func onGPU(t testing.TB, on bool) {
	saved := videoOnGPU
	videoOnGPU = on
	t.Cleanup(func() { videoOnGPU = saved })
}

// TestBitmapUpdateVideo draws frames of each mode into rects of a bitmap,
// two of them before a frame of the window, and checks the window shows
// what the CPU reference draws, the bitmap's pixels elsewhere kept: where
// the CPU draws video at once, and where the GPU would, the CPU renderer
// then drawing the updates the bitmap holds.
func TestBitmapUpdateVideo(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		name := "cpu"
		if gpu {
			name = "gpu"
		}
		t.Run(name, func(t *testing.T) {
			onGPU(t, gpu)
			rng := rand.New(rand.NewPCG(1, 2))
			const w, h = 40, 26
			bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
			tt := NewTester(func() {
				Image(bm).Style(style.Width(w), style.Height(h))
			}, w, h)
			want := image.NewRGBA(image.Rect(0, 0, w, h))
			frames := [][]*VideoUpdate{
				// The whole bitmap, from pictures padded past it.
				{{Mode: VideoYUV420, Width: w, Height: h, Matrix: BT709, FullRange: true,
					Main: VideoPicture{Planes: randomYUV(rng, NV12, w+8, h+6)}}},
				// AVC444 in rects, v1 and v2, before one frame.
				{{Mode: VideoAVC444v1, Width: w, Height: h, Matrix: BT709, FullRange: true,
					Main: VideoPicture{Planes: randomYUV(rng, I420, w, h)}, Aux: VideoPicture{Planes: randomYUV(rng, NV12, w, 32)},
					Rects: []image.Rectangle{image.Rect(1, 3, 21, 17), image.Rect(30, 20, 60, 40)}},
					{Mode: VideoAVC444v2, Width: w, Height: h, Matrix: BT601,
						Main: VideoPicture{Planes: randomYUV(rng, NV12, w, h)}, Aux: VideoPicture{Planes: randomYUV(rng, I420, w, h)},
						Rects: []image.Rectangle{image.Rect(15, 9, 33, 25)}}},
			}
			for i, frame := range frames {
				for _, f := range frame {
					bm.UpdateVideo(f)
					drawCPU(want, f)
				}
				tt.Frame()
				if got := tt.Image(); !bytes.Equal(got.Pix, want.Pix) {
					t.Errorf("frame %d draws other pixels than the CPU reference", i)
				}
			}
			if bw, bh := bm.Size(); bw != w || bh != h {
				t.Errorf("the bitmap is %d×%d", bw, bh)
			}
			if gpu {
				// The updates the CPU renderer drew go with the next.
				img := bm.img
				bm.UpdateVideo(&VideoUpdate{Mode: VideoYUV420, Width: w, Height: h, Main: VideoPicture{Planes: randomYUV(rng, NV12, w, h)}})
				if bm.img != img || len(img.Video.Updates) != 1 {
					t.Errorf("a frame of the same size kept %d updates, or made another image", len(img.Video.Updates))
				}
			}
			// Another picture leaves video.
			bm.Update(image.NewRGBA(image.Rect(0, 0, w, h)))
			if bm.img.Video != nil || bm.video != nil {
				t.Error("Update left the bitmap drawing video")
			}
		})
	}
}

// TestBitmapUpdateVideoPlanes checks that the GPU's updates copy the
// app's planes, which it may reuse, into NV12, and keep their size.
func TestBitmapUpdateVideoPlanes(t *testing.T) {
	onGPU(t, true)
	rng := rand.New(rand.NewPCG(3, 4))
	src := randomYUV(rng, I420, 9, 7)
	bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	bm.UpdateVideo(&VideoUpdate{Mode: VideoYUV420, Width: 8, Height: 6, Main: VideoPicture{Planes: src}})
	u := bm.img.Video.Updates[0]
	p := u.Main
	if p.W != 9 || p.H != 7 || p.Surface.Planes[0].Stride != 9 || p.Surface.Planes[1].Stride != 10 {
		t.Fatalf("the picture is %d×%d in rows of %d and %d", p.W, p.H, p.Surface.Planes[0].Stride, p.Surface.Planes[1].Stride)
	}
	if &p.Surface.Planes[0].Pix[0] == &src.Planes[0][0] {
		t.Error("the luma was not copied")
	}
	c := p.Surface.Planes[1].Pix
	for y := range 4 {
		for x := range 5 {
			if c[10*y+2*x] != src.Planes[1][y*src.Strides[1]+x] || c[10*y+2*x+1] != src.Planes[2][y*src.Strides[2]+x] {
				t.Fatalf("the chroma at (%d, %d) is not I420's interleaved", x, y)
			}
		}
	}
	if got := u.Rects; len(got) != 1 || got[0] != image.Rect(0, 0, 8, 6) {
		t.Errorf("the rects are %v", got)
	}
}

// TestBitmapUpdateVideoHeld counts the references to pixel buffers: an
// update holds its pictures' until a renderer drew it, or later updates
// draw over all of it, and the bitmap lets go of all as it shows
// something else.
func TestBitmapUpdateVideoHeld(t *testing.T) {
	onGPU(t, true)
	held := map[uintptr]int{}
	stubPixelBuffers(t, held)
	const w, h = 64, 32
	bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	buf := uintptr(100)
	update := func(r image.Rectangle) {
		buf++
		bm.UpdateVideo(&VideoUpdate{Mode: VideoAVC444v2, Width: w, Height: h,
			Main: VideoPicture{PixelBuffer: buf, Width: w, Height: h}, Aux: VideoPicture{PixelBuffer: buf + 1000, Width: w, Height: h},
			Rects: []image.Rectangle{r}})
	}
	count := func() (n int) {
		for _, c := range held {
			n += c
		}
		return n
	}
	// The left half once, then the right half over and over: the later
	// updates draw over one another, never over the first.
	update(image.Rect(0, 0, 32, 32))
	for range 20 {
		update(image.Rect(32, 0, 64, 32))
	}
	ups := bm.img.Video.Updates
	if len(ups) > maxVideoUpdates || ups[0].Seq != 1 || ups[len(ups)-1].Seq != 21 {
		t.Errorf("the bitmap holds %d updates, from %d to %d", len(ups), ups[0].Seq, ups[len(ups)-1].Seq)
	}
	if n := count(); n != 2*len(ups) {
		t.Errorf("%d references held for %d updates", n, len(ups))
	}
	// A renderer drew them.
	bm.img.Video.Drawn = 21
	update(image.Rect(0, 0, 8, 8))
	if n := count(); n != 2 || len(bm.img.Video.Updates) != 1 {
		t.Errorf("%d references held once a renderer drew all but the last of %d updates", n, len(bm.img.Video.Updates))
	}
	bm.Update(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if n := count(); n != 0 {
		t.Errorf("%d references held after Update", n)
	}
}

// TestBitmapUpdateVideoChecks panics on frames it cannot draw.
func TestBitmapUpdateVideoChecks(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	ok := func() *VideoUpdate {
		return &VideoUpdate{Mode: VideoAVC444v1, Width: 8, Height: 8,
			Main: VideoPicture{Planes: randomYUV(rng, NV12, 8, 8)}, Aux: VideoPicture{Planes: randomYUV(rng, NV12, 8, 16)}}
	}
	for name, f := range map[string]func(*VideoUpdate){
		"mode":      func(u *VideoUpdate) { u.Mode = 9 },
		"matrix":    func(u *VideoUpdate) { u.Matrix = 9 },
		"size":      func(u *VideoUpdate) { u.Width = 0 },
		"no aux":    func(u *VideoUpdate) { u.Aux = VideoPicture{} },
		"short":     func(u *VideoUpdate) { u.Main.Planes.Planes[0] = u.Main.Planes.Planes[0][:20] },
		"no format": func(u *VideoUpdate) { u.Main.Planes.Format = 7 },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			u := ok()
			f(u)
			NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))).UpdateVideo(u)
		}()
	}
	// 4:2:0 needs no aux.
	u := ok()
	u.Mode, u.Aux = VideoYUV420, VideoPicture{}
	NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))).UpdateVideo(u)
}

// BenchmarkUpdateVideo measures the CPU's work in UpdateVideo for a whole
// 1920×1080 frame: none on the pixels where the GPU draws pixel buffers,
// a copy of planes in memory for the GPU to upload, and the conversion
// where the CPU draws video.
func BenchmarkUpdateVideo(b *testing.B) {
	const w, h = 1920, 1080
	rng := rand.New(rand.NewPCG(7, 8))
	main, aux := randomYUV(rng, NV12, w, 1088), randomYUV(rng, NV12, w, 1088)
	run := func(name string, gpu bool, f *VideoUpdate) {
		b.Run(name, func(b *testing.B) {
			onGPU(b, gpu)
			bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
			for b.Loop() {
				bm.UpdateVideo(f)
				if gpu {
					bm.img.Video.Drawn = bm.video.seq // as a renderer draws each
				}
			}
		})
	}
	b.Run("gpu/pixelbuffer/444", func(b *testing.B) {
		stubPixelBuffers(b, map[uintptr]int{})
		onGPU(b, true)
		bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
		f := &VideoUpdate{Mode: VideoAVC444v1, Width: w, Height: h,
			Main: VideoPicture{PixelBuffer: 1, Width: w, Height: 1088}, Aux: VideoPicture{PixelBuffer: 2, Width: w, Height: 1088}}
		for b.Loop() {
			bm.UpdateVideo(f)
			bm.img.Video.Drawn = bm.video.seq
		}
	})
	run("gpu/planes/444", true, &VideoUpdate{Mode: VideoAVC444v1, Width: w, Height: h, Main: VideoPicture{Planes: main}, Aux: VideoPicture{Planes: aux}})
	run("cpu/420", false, &VideoUpdate{Mode: VideoYUV420, Width: w, Height: h, Main: VideoPicture{Planes: main}})
	run("cpu/444", false, &VideoUpdate{Mode: VideoAVC444v1, Width: w, Height: h, Main: VideoPicture{Planes: main}, Aux: VideoPicture{Planes: aux}})
}
