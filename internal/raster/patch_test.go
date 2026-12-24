package raster_test

import (
	"bytes"
	"image"
	"math/rand/v2"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

type stubGPUSource struct{}

func (stubGPUSource) GPUTexture(scene.GPUAPI, uintptr) uintptr { return 0 }

// A patch holds the pixels the whole frame has there, wherever it lies.
func TestPatchDrawsWhatTheFrameHolds(t *testing.T) {
	scenes := map[string]*scene.Scene{
		"scene":       gputest.Scene(),
		"canvas":      gputest.CanvasScene(),
		"continuous":  gputest.ContinuousScene(),
		"opaque":      gputest.OpaqueScene(900, 700),
		"transformed": gputest.TransformedScene(),
		"perspective": gputest.PerspectiveScene(),
		"axis clip":   gputest.AxisClipScene(),
		"cards":       gputest.CardsScene(800, 600),
	}
	rng := rand.New(rand.NewPCG(4, 26))
	for name, s := range scenes {
		var d scene.Differ
		d.Reach = 2
		d.Diff(s)
		bounds := d.Bounds()
		whole := raster.NewImage(s.Width, s.Height)
		raster.Render(whole, s)
		var p raster.Patch
		drawn, asked := 0, 60
		for i := range asked {
			w, h := 1+rng.IntN(min(s.Width, 300)), 1+rng.IntN(min(s.Height, 200))
			at := image.Pt(rng.IntN(s.Width-w+1), rng.IntN(s.Height-h+1))
			if i == 0 {
				at = image.Pt(s.Width-w, s.Height-h) // up to the last pixel
			}
			area := image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
			if !raster.CanPatch(s, area, bounds) {
				continue
			}
			drawn++
			pix, stride := p.Draw(s, area, []image.Rectangle{area}, bounds)
			if len(pix) != stride*h {
				t.Fatalf("%s: a patch of %v has %d bytes of %d a row", name, area, len(pix), stride)
			}
			for y := range h {
				got := pix[y*stride:][:4*w]
				want := whole.Pix[(area.Min.Y+y)*whole.Stride+4*area.Min.X:][:4*w]
				if !bytes.Equal(got, want) {
					t.Fatalf("%s: row %d of the patch %v is not the frame's", name, y, area)
				}
			}
		}
		t.Logf("%s: %d of %d areas can be patches", name, drawn, asked)
		if drawn == 0 {
			t.Errorf("%s: no area can be a patch", name)
		}
		p.Release()
	}
}

func TestPatchIncrementalRedraw(t *testing.T) {
	s := &scene.Scene{
		Width: 120, Height: 120, Scale: 1,
		Clear: scene.Color{R: 20, G: 20, B: 20, A: 255},
		Ops: []scene.Op{
			{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 10, W: 40, H: 40}, Color: scene.Color{R: 200, A: 255}},
			{Kind: scene.OpFill, Rect: scene.Rect{X: 60, Y: 60, W: 20, H: 20}, Color: scene.Color{G: 200, A: 255}},
		},
	}
	area := image.Rect(0, 0, 100, 100)
	var d scene.Differ
	d.Reach = 1
	d.Diff(s)
	var p raster.Patch
	defer p.Release()
	p.Draw(s, area, []image.Rectangle{area}, d.Bounds())

	s.Ops[1].Color = scene.Color{B: 255, A: 255}
	d.Diff(s)
	pix, stride := p.Draw(s, area, []image.Rectangle{image.Rect(59, 59, 81, 81)}, d.Bounds())
	whole := raster.NewImage(s.Width, s.Height)
	raster.Render(whole, s)
	for y := range area.Dy() {
		got := pix[y*stride:][:4*area.Dx()]
		want := whole.Pix[y*whole.Stride:][:4*area.Dx()]
		if !bytes.Equal(got, want) {
			t.Fatalf("incremental patch row %d differs from full render", y)
		}
	}
}

func TestCanPatchRefuses(t *testing.T) {
	area := image.Rect(10, 10, 60, 60)
	at := scene.Rect{X: 20, Y: 20, W: 20, H: 20}
	away := scene.Rect{X: 200, Y: 200, W: 20, H: 20}
	img := func(w, h int) *scene.Image { return scene.NewImage(image.NewRGBA(image.Rect(0, 0, w, h))) }
	gone := img(20, 20)
	gone.Pix, gone.Restore = nil, func() []byte { t.Error("CanPatch called Restore"); return nil }
	gpuImg := img(20, 20)
	gpuImg.GPU = stubGPUSource{}
	surfaceImg := img(20, 20)
	surfaceImg.Surface = &scene.Surface{}
	videoImg := img(20, 20)
	videoImg.Video = &scene.Video{}
	of := func(op scene.Op) *scene.Scene {
		return &scene.Scene{Width: 400, Height: 400, Clear: scene.Color{A: 255}, Ops: []scene.Op{op}}
	}
	for _, c := range []struct {
		name string
		op   scene.Op
		want bool
	}{
		{"a fill", scene.Op{Kind: scene.OpFill, Rect: at, Color: scene.Color{R: 255, A: 255}}, true},
		{"an image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: img(20, 20)}, true},
		{"a hole", scene.Op{Kind: scene.OpHole, Rect: at}, false},
		{"a hole elsewhere", scene.Op{Kind: scene.OpHole, Rect: away}, true},
		{"a blurred image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: img(20, 20), Blur: 4}, false},
		{"an image without its pixels", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: gone}, false},
		{"a GPU-backed image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: gpuImg}, false},
		{"a surface-backed image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: surfaceImg}, false},
		{"a video-backed image", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: videoImg}, false},
		{"a mask clip with released image", scene.Op{Kind: scene.OpPushClip, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: gone}, false},
		{"one elsewhere", scene.Op{Kind: scene.OpImage, Rect: away, Src: scene.Rect{W: 20, H: 20}, Image: gone}, true},
		{"a small canvas", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: scene.NewCanvas(20, 20)}, true},
		{"a large canvas", scene.Op{Kind: scene.OpImage, Rect: at, Src: scene.Rect{W: 20, H: 20}, Image: scene.NewCanvas(1000, 1000)}, false},
	} {
		s := of(c.op)
		var d scene.Differ
		d.Diff(s)
		if got := raster.CanPatch(s, area, d.Bounds()); got != c.want {
			t.Errorf("%s: CanPatch is %v, want %v", c.name, got, c.want)
		}
	}
	s := of(scene.Op{Kind: scene.OpFill, Rect: at})
	s.Width, s.Height = 2000, 2000
	var d scene.Differ
	d.Diff(s)
	if raster.CanPatch(s, image.Rect(0, 0, 1000, 1000), d.Bounds()) {
		t.Error("a patch can be larger than MaxPatch")
	}
}

// BenchmarkPatch draws a spinner's box of a window full of rows.
func BenchmarkPatch(b *testing.B) {
	s := gputest.RowsScene(2400, 1600, 50)
	var d scene.Differ
	d.Diff(s)
	var p raster.Patch
	defer p.Release()
	for _, c := range []struct {
		name string
		area image.Rectangle
	}{
		{"spinner", image.Rect(400, 900, 440, 940)},
		{"row", image.Rect(20, 900, 560, 964)},
		{"largest", image.Rect(400, 900, 400+512, 900+256)},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if !raster.CanPatch(s, c.area, d.Bounds()) {
					b.Fatal("not a patch")
				}
				p.Draw(s, c.area, []image.Rectangle{c.area}, d.Bounds())
			}
		})
	}
}
