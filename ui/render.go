package ui

import (
	"image"
	"math"
	"time"

	"github.com/egoist/mygo/internal/raster"
	"github.com/egoist/mygo/internal/scene"
)

// Render draws a frame of view in a window of width×height DIPs at scale
// device pixels per DIP, without a window, on the CPU: for snapshots, and
// for what an app rasterizes once, as letters it blurs. Call it outside
// a window's frame, as before the window opens: it draws a frame of its
// own with the text system the windows share.
func Render(view func(), width, height int, scale float32) *image.RGBA {
	h := &testHost{native: true, clock: time.Now()}
	e := newEngine(h)
	defer e.close()
	e.width, e.height, e.scale = float32(width), float32(height), scale
	e.mount(view)
	e.frame(h.clock)
	for range 4 {
		p := h.takePosted()
		if len(p) == 0 {
			break
		}
		for _, fn := range p {
			e.handle(fn)
		}
		e.frame(h.clock)
	}
	s := h.last
	if s == nil {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	var img raster.Image
	img.Resize(s.Width, s.Height)
	raster.Render(&img, s)
	return &image.RGBA{Pix: img.RGBA(), Stride: 4 * img.W, Rect: image.Rect(0, 0, img.W, img.H)}
}

// RenderDraw runs a standalone Painter callback into an offscreen RGBA image
// without mounting a UI view or touching the package-level view-context stack.
// Unlike Render, it is safe to call from background goroutines concurrently
// with live windows.
func RenderDraw(draw func(p *Painter, r Rect), width, height int, scale float32) *image.RGBA {
	if width <= 0 || height <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	if scale <= 0 {
		scale = 1
	}
	h := &testHost{native: true, clock: time.Now()}
	theme := LightTheme()
	s := &scene.Scene{}
	s.Reset(int(math.Round(float64(float32(width)*scale))), int(math.Round(float64(float32(height)*scale))), scene.Color{})
	e := &engine{
		host:   h,
		theme:  theme,
		lit:    theme,
		cur:    s,
		width:  float32(width),
		height: float32(height),
		scale:  scale,
		prefs:  Preferences{TextScale: 1},
	}
	p := Painter{
		e:       e,
		s:       s,
		scale:   scale,
		opacity: 1,
		clip:    Rect{W: e.width, H: e.height},
	}
	draw(&p, Rect{W: e.width, H: e.height})
	var img raster.Image
	img.Resize(s.Width, s.Height)
	raster.Render(&img, s)
	return &image.RGBA{Pix: img.RGBA(), Stride: 4 * img.W, Rect: image.Rect(0, 0, img.W, img.H)}
}
