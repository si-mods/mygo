package ui

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestElementShift(t *testing.T) {
	glyphs := Shape("Hello 0123!", Font{Family: "monospace", Size: 13})
	if len(glyphs) == 0 {
		t.Fatal("Shape returned no glyphs")
	}
	rowW, rowH := float32(200), float32(20)
	bg := style.RGB(24, 24, 28)
	fg := style.RGB(230, 230, 230)

	for _, tc := range []struct {
		name  string
		scale float32
		// Non-exact DIP subtraction simulating (a*cellH/scale)-(b*cellH/scale)
		// that leaves ~1e-5 float32 error when multiplied back by scale.
		dx, dy float32
	}{
		{name: "1.0", scale: 1.0, dx: 7, dy: 20},
		{name: "1.5", scale: 1.5, dx: float32(9) / 1.5, dy: float32(3*22)/1.5 - float32(1*22)/1.5},
		{name: "2.0", scale: 2.0, dx: 3.5, dy: 18.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var row Element
			draws := 0
			tt := NewTester(func() {
				Box().Style(style.Width(300), style.Height(200), style.Background(style.RGB(10, 10, 12))).Children(func() {
					row = Box().Style(style.Width(rowW), style.Height(rowH)).Draw(func(p *Painter, r Rect) {
						draws++
						p.Fill(r, bg, 0)
						p.Glyphs(glyphs, r.X+4, r.Y+15, fg)
					})
				})
			}, 300, 200)
			if tc.scale != 1.0 {
				tt.SetScale(tc.scale)
			}
			drawsBefore := draws

			// Calling Shift(0, 0) before any shift is a no-op.
			before := tt.Stats()
			row.Shift(0, 0)
			if tt.FrameRequested() {
				t.Fatal("Shift(0, 0) on unshifted element requested a frame")
			}
			tt.Frame()
			if s := tt.Stats(); s != before {
				t.Fatalf("Shift(0, 0) changed stats: got %+v, want %+v", s, before)
			}
			if draws != drawsBefore {
				t.Fatalf("Shift(0, 0) invoked Draw")
			}

			// Shift by whole device pixels.
			before = tt.Stats()
			row.Shift(tc.dx, tc.dy)
			if !tt.FrameRequested() {
				t.Fatal("Shift did not request a frame")
			}
			tt.Frame()
			after := tt.Stats()
			if got := after.Moved - before.Moved; got == 0 {
				t.Fatalf("Moved = %d, want > 0", got)
			}
			if got := after.Measured - before.Measured; got != 0 {
				t.Fatalf("Measured = %d, want 0", got)
			}
			if got := after.Arranged - before.Arranged; got != 0 {
				t.Fatalf("Arranged = %d, want 0", got)
			}
			if draws != drawsBefore {
				t.Fatalf("Draw was re-invoked on Shift: draws %d -> %d", drawsBefore, draws)
			}

			gotOps := slices.Clone(tt.scene().Ops)
			gotGlyphs := slices.Clone(tt.scene().Glyphs)
			gotPix := bytes.Clone(tt.Image().Pix)

			// Calling Shift with the same offset is a no-op.
			before = tt.Stats()
			row.Shift(tc.dx, tc.dy)
			if tt.FrameRequested() {
				t.Fatal("Shift with same offset requested a frame")
			}
			tt.Frame()
			if s := tt.Stats(); s != before || s.Painted != before.Painted {
				t.Fatalf("Shift with same offset changed stats: got %+v, want %+v", s, before)
			}
			if draws != drawsBefore {
				t.Fatalf("Shift with same offset invoked Draw")
			}

			// Fresh paint at the shifted position must match scene ops, glyphs, and pixels identically.
			tt.e.markAll(dirtyPaint)
			tt.Frame()
			if draws != drawsBefore+1 {
				t.Fatalf("fresh repaint did not invoke Draw once: got %d", draws-drawsBefore)
			}
			wantOps := slices.Clone(tt.scene().Ops)
			wantGlyphs := slices.Clone(tt.scene().Glyphs)
			wantPix := bytes.Clone(tt.Image().Pix)
			if !slices.Equal(gotOps, wantOps) {
				t.Fatalf("shifted ops differ from fresh paint:\ngot:  %+v\nwant: %+v", gotOps, wantOps)
			}
			if !slices.Equal(gotGlyphs, wantGlyphs) {
				t.Fatalf("shifted glyphs differ from fresh paint:\ngot:  %+v\nwant: %+v", gotGlyphs, wantGlyphs)
			}
			if !bytes.Equal(gotPix, wantPix) {
				t.Fatal("shifted image differs from fresh paint")
			}

			// Shift back to (0, 0): clears shifted flag and still moves via copyMoved.
			before = tt.Stats()
			drawsBefore = draws
			row.Shift(0, 0)
			if tt.e.n(row.id).shifted {
				t.Fatal("Shift(0, 0) did not clear node.shifted")
			}
			tt.Frame()
			after = tt.Stats()
			if got := after.Moved - before.Moved; got == 0 {
				t.Fatalf("Shift back to (0, 0): Moved = %d, want > 0", got)
			}
			if got := after.Measured - before.Measured; got != 0 {
				t.Fatalf("Shift back to (0, 0): Measured = %d, want 0", got)
			}
			if draws != drawsBefore {
				t.Fatalf("Shift back to (0, 0) re-invoked Draw")
			}
			backOps := slices.Clone(tt.scene().Ops)
			backGlyphs := slices.Clone(tt.scene().Glyphs)
			backPix := bytes.Clone(tt.Image().Pix)

			tt.e.markAll(dirtyPaint)
			tt.Frame()
			if !slices.Equal(backOps, tt.scene().Ops) {
				t.Fatalf("shifted-back ops differ from fresh paint")
			}
			if !slices.Equal(backGlyphs, tt.scene().Glyphs) {
				t.Fatalf("shifted-back glyphs differ from fresh paint")
			}
			if !bytes.Equal(backPix, tt.Image().Pix) {
				t.Fatal("shifted-back image differs from fresh paint")
			}
		})
	}
}

func TestElementShiftNoExtWhenUnshiftedAndZero(t *testing.T) {
	var box Element
	tt := NewTester(func() {
		box = Box().Style(style.Width(50), style.Height(20))
	}, 100, 100)
	if tt.e.ext[box.id] != nil {
		t.Fatalf("expected nil nodeExt initially")
	}
	box.Shift(0, 0)
	if tt.e.ext[box.id] != nil {
		t.Fatalf("Shift(0, 0) on unshifted node allocated nodeExt")
	}
}

func TestElementShiftDuringPaintAndClipped(t *testing.T) {
	var row, driver Element
	rowDraws := 0
	shiftNext := float32(0)
	tt := NewTester(func() {
		Box().Style(style.Width(100), style.Height(40), style.Overflow(style.Clip)).Children(func() {
			row = Box().Style(style.Width(80), style.Height(20)).Draw(func(p *Painter, r Rect) {
				rowDraws++
				p.Fill(r, style.RGB(200, 40, 40), 0)
			})
			driver = Box().Style(style.Width(10), style.Height(10)).Draw(func(p *Painter, r Rect) {
				if shiftNext != 0 {
					s := shiftNext
					shiftNext = 0
					row.Shift(0, s)
				}
			})
		})
	}, 100, 100)
	// Initially row is at y=0..20 (inside clip y=0..40).
	// Shift row during driver's Draw (after row already painted in this frame).
	drawsBefore := rowDraws
	before := tt.Stats()
	shiftNext = 15
	driver.Repaint()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("Shift during paint did not request next frame")
	}
	tt.Frame()
	if tt.Stats().Moved == before.Moved {
		t.Fatalf("Shift during paint did not move row on next frame")
	}
	if rowDraws != drawsBefore {
		t.Fatalf("Shift during paint re-invoked row Draw: %d -> %d", drawsBefore, rowDraws)
	}
	// Verify the row moved to y=15..35 (visible red pixel at y=25).
	r, g, _, _ := tt.Image().At(10, 25).RGBA()
	if r>>8 < 180 || g>>8 > 80 {
		t.Fatalf("shifted row not drawn at y=25: R=%d G=%d", r>>8, g>>8)
	}

	// Shift completely out of clip (y=50..70) and back into clip (y=10..30).
	row.Shift(0, 50)
	tt.Frame()
	r, g, _, _ = tt.Image().At(10, 25).RGBA()
	if g>>8 < 200 {
		t.Fatalf("row shifted out of clip still visible at y=25: R=%d G=%d", r>>8, g>>8)
	}
	row.Shift(0, 10)
	tt.Frame()
	r, g, _, _ = tt.Image().At(10, 15).RGBA()
	if r>>8 < 180 || g>>8 > 80 {
		t.Fatalf("row shifted back into clip not visible at y=15: R=%d G=%d", r>>8, g>>8)
	}
}

func TestElementShiftNoDrift(t *testing.T) {
	glyphs := Shape("Hello 0123!", Font{Family: "monospace", Size: 13})
	if len(glyphs) == 0 {
		t.Fatal("Shape returned no glyphs")
	}
	fg := style.RGB(230, 230, 230)
	bg := style.RGB(24, 24, 28)

	for _, startY := range []float32{0, 1500} {
		t.Run(fmt.Sprintf("subpixel-start=%g", startY), func(t *testing.T) {
			var row Element
			tt := NewTester(func() {
				Box().Style(style.Width(100), style.Height(4000), style.Background(style.RGB(10, 10, 12))).Children(func() {
					row = Box().Style(style.Width(80), style.Height(20)).Draw(func(p *Painter, r Rect) {
						p.Fill(r, bg, 0)
						p.Glyphs(glyphs, r.X+4, r.Y+15, fg)
					})
				})
			}, 100, 4000)
			rowFillY := func() float32 {
				for _, op := range tt.scene().Ops {
					if op.Rect.W == 80 && op.Rect.H == 20 {
						return op.Rect.Y
					}
				}
				t.Fatal("row OpFill not found in scene")
				return 0
			}
			if startY != 0 {
				row.Shift(0, startY)
				tt.Frame()
			}
			for i := 1; i <= 2000; i++ {
				wantY := float32(float64(startY) + float64(i)*1.0005)
				row.Shift(0, wantY)
				tt.Frame()
				if drift := math.Abs(float64(tt.e.n(row.id).py - wantY)); drift >= 1e-2 {
					t.Fatalf("frame %d (startY=%g): node.py drift=%g (got=%v want=%v)", i, startY, drift, tt.e.n(row.id).py, wantY)
				}
				opY := rowFillY()
				if drift := math.Abs(float64(opY - wantY)); drift > 0.5+1e-2 {
					t.Fatalf("frame %d (startY=%g): drawn opY=%v drifted from wantY=%v", i, startY, opY, wantY)
				}
			}
			gotOps := slices.Clone(tt.scene().Ops)
			gotGlyphs := slices.Clone(tt.scene().Glyphs)
			tt.e.markAll(dirtyPaint)
			tt.Frame()
			if !slices.Equal(gotOps, tt.scene().Ops) {
				t.Fatalf("after 2000 subpixel steps ops differ from fresh paint")
			}
			if !slices.Equal(gotGlyphs, tt.scene().Glyphs) {
				t.Fatalf("after 2000 subpixel steps glyphs differ from fresh paint")
			}
		})
	}

	t.Run("whole-cell-1.5x", func(t *testing.T) {
		var row Element
		tt := NewTester(func() {
			Box().Style(style.Width(200), style.Height(3500), style.Background(style.RGB(10, 10, 12))).Children(func() {
				row = Box().Style(style.Width(120), style.Height(20)).Draw(func(p *Painter, r Rect) {
					p.Fill(r, bg, 0)
					p.Glyphs(glyphs, r.X+4, r.Y+15, fg)
				})
			})
		}, 200, 3500)
		tt.SetScale(1.5)
		movedBefore := tt.Stats().Moved
		const steps = 200
		for i := 1; i <= steps; i++ {
			row.Shift(0, float32(i*22)/1.5)
			tt.Frame()
		}
		if got := tt.Stats().Moved - movedBefore; got < steps-15 {
			t.Fatalf("1.5x whole-cell moves hit copyMoved %d/%d times, want >= %d", got, steps, steps-15)
		}
		gotOps := slices.Clone(tt.scene().Ops)
		gotGlyphs := slices.Clone(tt.scene().Glyphs)
		tt.e.markAll(dirtyPaint)
		tt.Frame()
		if !slices.Equal(gotOps, tt.scene().Ops) {
			t.Fatalf("1.5x whole-cell shifted ops differ from fresh paint")
		}
		if !slices.Equal(gotGlyphs, tt.scene().Glyphs) {
			t.Fatalf("1.5x whole-cell shifted glyphs differ from fresh paint")
		}
	})
}
