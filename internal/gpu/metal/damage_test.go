//go:build darwin && !ios

package metal

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

// TestPartialFramesMatchWhole draws random scenes changing a little at a
// time into three targets in turn, as a CAMetalLayer's drawables are,
// each frame only where it changed since its target was drawn, and
// requires the bytes of each frame drawn whole: in BGRA8 and float16
// targets, over an opaque color and a translucent one.
func TestPartialFramesMatchWhole(t *testing.T) {
	seeds := uint64(60)
	if testing.Short() {
		seeds = 10
	}
	for _, wide := range []bool{false, true} {
		frames, partial := 0, 0
		for seed := range seeds {
			// A renderer of their own, as each has an atlas of its own.
			r, err := newRenderer()
			if err != nil {
				unavailable(t, err)
			}
			m := gputest.NewChanging(seed)
			if seed%3 == 2 {
				m.Clear = scene.Color{R: 20, G: 40, B: 200, A: 77}
			}
			s := m.Scene()
			t.Run(fmt.Sprintf("wide=%v/seed=%d", wide, seed), func(t *testing.T) {
				partial += partialFrames(t, r, s, wide, 30, func(int) string { return m.Change(s) })
				frames += 30
			})
			r.Release()
		}
		// Many frames change a little, though much of so small a scene:
		// those after the first three, one for each target, are drawn in
		// part but where they change half of it.
		if partial < frames/3 {
			t.Errorf("wide %v: %d frames of %d drawn in part", wide, partial, frames)
		}
		// Most ops of a frame are the last one's, which the builder took
		// from it (gpu.Builder.Differ).
		if partialReplayed == 0 {
			t.Errorf("wide %v: no op was replayed", wide)
		}
		t.Logf("wide %v: %d ops replayed", wide, partialReplayed)
		partialReplayed = 0
	}
}

// partialReplayed counts the ops partialFrames's frames replayed.
var partialReplayed int

// partialFrames draws frames of s, changed by change before each but the
// first, into three targets in turn, each only where it changed, and
// requires the bytes of each frame drawn whole; it returns how many were
// drawn in part.
func partialFrames(t *testing.T, r *Renderer, s *scene.Scene, wide bool, frames int, change func(step int) string) (partial int) {
	t.Helper()
	return partialFramesDrawn(t, r, s, wide, frames, change, func(damage []image.Rectangle, known bool, tex id) (id, error) {
		return r.drawFrame(s, damage, known, func() id { return tex })
	})
}

// partialFramesDrawn is partialFrames with draw drawing each frame of s,
// which changed damage, into tex, and returning its command buffer to
// commit.
func partialFramesDrawn(t *testing.T, r *Renderer, s *scene.Scene, wide bool, frames int, change func(step int) string, draw func(damage []image.Rectangle, known bool, tex id) (id, error)) (partial int) {
	t.Helper()
	format, bpp := uint(pixelFormatBGRA8Unorm), 4
	r.cur, r.wide = &r.formats[0], wide
	if wide {
		if !r.SetWide(true) {
			t.Skip("no float16 drawables")
		}
		r.cur, format, bpp = &r.formats[1], pixelFormatRGBA16Float, 8
	}
	cur := r.cur
	r.forgetFrames()
	defer r.forgetFrames()
	// The frames drawn whole, to compare with, by a renderer of their own:
	// r's builder replays the last frame it built (gpu.Builder.Differ).
	ref, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer ref.Release()
	if wide && !ref.SetWide(true) {
		t.Skip("no float16 drawables")
	}
	var targets [3]id
	pool(func() {
		for i := range targets {
			targets[i] = r.newTexture(s.Width, s.Height, format, usageRenderTarget|usageShaderRead, nil, 0)
		}
	})
	defer pool(func() {
		for i := range targets {
			release(&targets[i])
		}
	})
	read := func(tex id) (raw []byte, err error) {
		cb := send(r.queue, "commandBuffer")
		blit := send(cb, "blitCommandEncoder")
		send(blit, "synchronizeResource:", tex)
		send(blit, "endEncoding")
		send(cb, "commit")
		send(cb, "waitUntilCompleted")
		raw = make([]byte, s.Width*s.Height*bpp)
		msgGetBytes(tex, sel("getBytes:bytesPerRow:fromRegion:mipmapLevel:"), unsafe.Pointer(&raw[0]), uint(s.Width*bpp),
			mtlRegion{W: uint(s.Width), H: uint(s.Height), D: 1}, 0)
		return raw, nil
	}
	for step := range frames {
		what := "first"
		if step > 0 {
			what = change(step)
		}
		var got []byte
		var err error
		var part string
		pool(func() {
			r.waitLast()
			r.cur = cur
			tex := targets[step%len(targets)]
			r.diff.Wide = wide
			damage, known := r.diff.Diff(s)
			cb, e := draw(damage, known, tex)
			if e != nil {
				err = e
				return
			}
			partialReplayed += r.b.Replayed
			part = "whole"
			if r.redrew == redrewPart {
				partial++
				part = r.part.String()
			}
			send(cb, "commit")
			send(cb, "waitUntilCompleted")
			if int(send(cb, "status")) == statusError {
				err = errors.New("the frame failed")
				return
			}
			got, err = read(tex)
		})
		if err != nil {
			t.Fatal(err)
		}
		want := renderRaw(t, ref, s, wide)
		if n := differing(got, want); n != 0 {
			var at []string
			for i := range got {
				if got[i] != want[i] && len(at) < 6 {
					px := i / bpp
					at = append(at, fmt.Sprintf("(%d,%d)c%d %d≠%d", px%s.Width, px/s.Width, i%bpp, got[i], want[i]))
				}
			}
			t.Fatalf("step %d (%s), redrew %s: %d bytes differ from the frame drawn whole, at %v", step, what, part, n, at)
		}
	}
	return partial
}

// TestPartialFramesOfOneChange checks that a caret blinking redraws its own
// box alone once each target was drawn whole.
func TestPartialFramesOfOneChange(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer r.Release()
	m := gputest.NewChanging(5)
	s := m.Scene()
	caret := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 100, Y: 100, W: 2, H: 18}, Color: scene.Color{A: 255}}
	s.Ops = append(s.Ops, caret)
	var areas []string
	redrew := func() string {
		if r.redrew != redrewPart {
			return "whole"
		}
		a := r.part.Bounds()
		return fmt.Sprintf("%d×%d", a.Right-a.Left, a.Bottom-a.Top)
	}
	partialFrames(t, r, s, false, 8, func(step int) string {
		areas = append(areas, redrew())
		if step%2 == 1 {
			s.Ops[len(s.Ops)-1].Color.A = 0
		} else {
			s.Ops[len(s.Ops)-1].Color.A = 255
		}
		return fmt.Sprint("caret ", step%2)
	})
	areas = append(areas, redrew())
	// The three targets drawn whole, then each the caret's box, grown by
	// the reach of the GPU's quads.
	want := []string{"whole", "whole", "whole", "6×22", "6×22", "6×22", "6×22", "6×22"}
	if fmt.Sprint(areas) != fmt.Sprint(want) {
		t.Errorf("redrew %v, want %v", areas, want)
	}
}

// TestPartialFramesApart checks that two changes in opposite corners, a
// spinner's and a progress bar's, redraw two rectangles once each target
// was drawn whole, not all between, with the bytes of the frame drawn
// whole.
func TestPartialFramesApart(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer r.Release()
	s := gputest.NewChanging(5).Scene()
	s.Ops = append(s.Ops,
		scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 4, Y: 4, W: 12, H: 12}, Radii: scene.Uniform(6), Color: scene.Color{R: 200, A: 255}},
		scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: float32(s.Width) - 70, Y: float32(s.Height) - 14, W: 60, H: 6}, Radii: scene.Uniform(3), Color: scene.Color{B: 200, A: 255}})
	var rects []int
	partialFrames(t, r, s, false, 7, func(step int) string {
		if r.redrew == redrewPart {
			rects = append(rects, len(r.part.Rects))
		}
		n := len(s.Ops)
		s.Ops[n-2].Color.G += 30
		s.Ops[n-1].Rect.W -= 5
		return fmt.Sprint("spinner and progress ", step)
	})
	if r.redrew == redrewPart {
		rects = append(rects, len(r.part.Rects))
	}
	// The three targets drawn whole, then each two rectangles.
	if fmt.Sprint(rects) != "[2 2 2 2]" {
		t.Errorf("redrew rectangles %v, want [2 2 2 2]", rects)
	}
}

// TestPendingFramesWithBackdropsDrawInPart checks the frames built while
// their drawable was being fetched (stash) and drawn once it came
// (drawPending) of a scene with an effect that reads its backdrop: a
// change apart from the effect redraws its own box alone, one under the
// effect redraws the effect with its backdrop, and each has the bytes of
// the frame drawn whole. They were all drawn whole, as any scene with an
// effect was: a pane printing a line under a frosted bar redrew the
// window for every frame that waited.
func TestPendingFramesWithBackdropsDrawInPart(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer r.Release()
	s := &scene.Scene{}
	s.Reset(256, 256, scene.Color{R: 240, G: 240, B: 235, A: 255})
	fill := func(x, y, w, h float32, c scene.Color) {
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: x, Y: y, W: w, H: h}, Color: c})
	}
	// What the lens shows: stripes, and the box under it that changes.
	for i := range 6 {
		fill(float32(20+i*20), 20, 10, 110, scene.Color{R: uint8(40 * i), G: 90, B: 200, A: 255})
	}
	fill(60, 60, 16, 16, scene.Color{R: 255, A: 255})
	under := len(s.Ops) - 1
	fx := scene.EffectOp{Effect: gputest.LensEffect, Blur: 4}
	fx.Params[0] = [4]float32{2}
	fx.Params[1] = [4]float32{0.5, 0.5, 1, 0.3}
	lens := scene.Rect{X: 30, Y: 30, W: 90, H: 90}
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpEffect, Rect: lens, Radii: scene.Uniform(12), Start: 0})
	s.Effects = append(s.Effects, fx)
	// A spinner in the opposite corner.
	fill(220, 220, 12, 12, scene.Color{G: 200, A: 255})
	apart := len(s.Ops) - 1

	lensBox := image.Rect(int(lens.X), int(lens.Y), int(lens.X+lens.W), int(lens.Y+lens.H))
	// What each step changed, and the rectangles its frame redrew, nil
	// for all of it.
	const steps = 12
	kinds := []string{"first"}
	var redrew [][]image.Rectangle
	note := func() {
		var rects []image.Rectangle
		if r.redrew == redrewPart {
			for _, c := range r.part.Rects {
				rects = append(rects, image.Rect(int(c.Left), int(c.Top), int(c.Right), int(c.Bottom)))
			}
		}
		redrew = append(redrew, rects)
	}
	partialFramesDrawn(t, r, s, false, steps, func(step int) string {
		note()
		// Three steps of each kind in turn, as many as the targets: the
		// third's target was last drawn before the first of its kind.
		kind := "apart"
		if step/3%2 == 1 {
			kind = "under"
			s.Ops[under].Color.G += 40
		} else {
			s.Ops[apart].Color.B += 40
		}
		kinds = append(kinds, kind)
		return kind
	}, pendingDraw(r, s))
	note()
	if len(redrew) != steps {
		t.Fatalf("%d frames drawn, want %d", len(redrew), steps)
	}
	// After the first three, which draw each target whole, a frame draws
	// what changed since its target was drawn: this step and the two
	// before it.
	alone := 0
	for k := 3; k < steps; k++ {
		rects := redrew[k]
		if rects == nil {
			t.Errorf("step %d (%s) was drawn whole", k, kinds[k])
			continue
		}
		lensChanged := slices.Contains(kinds[k-2:k+1], "under")
		holdsLens := slices.ContainsFunc(rects, lensBox.In)
		meetsLens := slices.ContainsFunc(rects, lensBox.Overlaps)
		switch {
		case lensChanged && !holdsLens:
			t.Errorf("step %d: what the lens shows changed, and %v redrawn holds not all of the lens %v", k, rects, lensBox)
		case !lensChanged && meetsLens:
			t.Errorf("step %d: the spinner alone changed, and %v redrawn meets the lens %v", k, rects, lensBox)
		case !lensChanged:
			alone++
		}
	}
	if alone == 0 {
		t.Error("no step had the spinner alone to redraw")
	}
}

// TestPendingPartialFramesMatchWhole is TestPartialFramesMatchWhole for
// frames built while their drawable was being fetched and drawn once it
// came: random scenes, with effects reading their backdrops, changing a
// little at a time, each frame the bytes of the frame drawn whole.
func TestPendingPartialFramesMatchWhole(t *testing.T) {
	seeds := uint64(30)
	if testing.Short() {
		seeds = 6
	}
	frames, partial := 0, 0
	for seed := range seeds {
		r, err := newRenderer()
		if err != nil {
			unavailable(t, err)
		}
		m := gputest.NewChanging(seed)
		s := m.Scene()
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			partial += partialFramesDrawn(t, r, s, false, 30, func(int) string { return m.Change(s) }, pendingDraw(r, s))
			frames += 30
		})
		r.Release()
	}
	if partial < frames/3 {
		t.Errorf("%d frames of %d drawn in part", partial, frames)
	}
}

// pendingDraw returns partialFramesDrawn's draw for frames of s built
// while their drawable was being fetched (stash), and drawn once it came
// (drawPending, as finishPending does with the drawable's texture).
func pendingDraw(r *Renderer, s *scene.Scene) func(damage []image.Rectangle, known bool, tex id) (id, error) {
	return func(damage []image.Rectangle, known bool, tex id) (id, error) {
		if err := r.stash(s, damage, known); err != nil {
			return 0, err
		}
		p := r.pending
		r.pending = pendingFrame{}
		// Let go of with the frame's pool, as finishPending releases it.
		send(p.cb, "autorelease")
		return p.cb, r.drawPending(&p, tex)
	}
}
