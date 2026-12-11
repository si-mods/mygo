package ui

import (
	"sync"
	"testing"

	"github.com/egoist/mygo/style"
)

// TestRenderDrawConcurrentWithMount verifies that RenderDraw can rasterize
// offscreen drawings from background goroutines concurrently with live UI
// view mounts without racing on or corrupting the package-level context stack.
func TestRenderDrawConcurrentWithMount(t *testing.T) {
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					img := RenderDraw(func(p *Painter, r Rect) {
						p.Transform(Scaling(0.5, 0.5).Around(0, 0), func() {
							p.FillRadii(Rect{W: 128, H: 128}, [4]float32{}, style.RGB(40, 120, 220))
						})
					}, 64, 64, 1)
					px := img.RGBAAt(16, 16)
					if px.R != 40 || px.G != 120 || px.B != 220 || px.A != 255 {
						t.Errorf("RenderDraw pixel = %v, want RGBA(40,120,220,255)", px)
						return
					}
				}
			}
		}()
	}

	for range 40 {
		tt := NewTester(func() {
			Shortcut(Cmd, KeyS, func() {})
			Row().Children(func() {
				Text("title")
				Spacer()
				Box().Focusable().AutoFocus()
			})
		}, 320, 120)
		tt.Frame()
		tt.Close()
	}

	close(stop)
	wg.Wait()
}

// TestPopBoundsSafe verifies that pop never panics with slice-bounds-out-of-range
// when called with a depth beyond len(current).
func TestPopBoundsSafe(t *testing.T) {
	pop(5)
	if top != &outside || len(current) != 0 {
		t.Fatalf("after pop(5): top=%v len(current)=%d", top, len(current))
	}
	pop(-1)
	if top != &outside || len(current) != 0 {
		t.Fatalf("after pop(-1): top=%v len(current)=%d", top, len(current))
	}
}
