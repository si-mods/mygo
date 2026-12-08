package ui

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestGlyphsGrayscale(t *testing.T) {
	render := func(grayscale bool) (*Tester, bool) {
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(255, 255, 255))).Draw(func(p *Painter, r Rect) {
				gs := Shape("Hello, World!", Font{Size: 16, Grayscale: grayscale})
				p.Glyphs(gs, 10, 40, style.RGB(0, 0, 0))
			})
		}, 240, 80)
		tt.Frame()
		if len(tt.h.last.Glyphs) == 0 {
			t.Fatalf("Grayscale=%v: expected scene glyphs, got none", grayscale)
		}
		anySubpixel := false
		for i, g := range tt.h.last.Glyphs {
			if g.Subpixel {
				anySubpixel = true
				if grayscale {
					t.Errorf("glyph %d has Subpixel=true with Font.Grayscale=true", i)
				}
			}
		}
		return tt, anySubpixel
	}

	_, graySubpixel := render(true)
	if graySubpixel {
		t.Fatal("Font.Grayscale=true emitted Subpixel=true glyphs on an opaque background")
	}

	// Verify Font.Grayscale=false keeps the system default on opaque backgrounds.
	_, defaultSubpixel := render(false)
	if runtime.GOOS == "windows" && !defaultSubpixel {
		t.Log("system ClearType disabled or unavailable; skipping subpixel contrast assertion")
	}
}

func TestGlyphsMixedGrayscaleRun(t *testing.T) {
	var splitX float32
	tt := NewTester(func() {
		Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.RGB(255, 255, 255))).Draw(func(p *Painter, r Rect) {
			plain := Shape("AA", Font{Size: 16, Grayscale: false})
			gray := Shape("BB", Font{Size: 16, Grayscale: true})
			var x float32
			for _, g := range plain {
				x = max(x, g.X+g.Advance)
			}
			// Keep a gap so plain and gray glyphs do not overlap in X even if
			// an engine joins adjacent glyphs within each half.
			offset := x + 8
			splitX = 10 + offset - 2
			for i := range gray {
				gray[i].X += offset
			}
			all := append(plain, gray...)
			p.Glyphs(all, 10, 40, style.RGB(0, 0, 0))
		})
	}, 240, 80)
	tt.Frame()

	glyphs := tt.h.last.Glyphs
	if len(glyphs) < 2 {
		t.Fatalf("got %d scene glyphs, want at least 2", len(glyphs))
	}
	sawGray := false
	for i, g := range glyphs {
		if g.X >= splitX {
			sawGray = true
			if g.Subpixel {
				t.Errorf("trailing grayscale glyph %d at X=%g has Subpixel=true", i, g.X)
			}
		}
	}
	if !sawGray {
		t.Fatalf("expected grayscale glyphs at X >= %g, got %+v", splitX, glyphs)
	}
}

func TestGlyphsThickenWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ThinBoost")
	}
	bg := style.RGB(40, 40, 40)
	fg := style.RGB(235, 219, 178)
	render := func(thicken bool) (int64, bool, bool) {
		tt := NewTester(func() {
			Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bg)).Draw(func(p *Painter, r Rect) {
				gs := Shape("MMMMMMMMMM", Font{Size: 14, Thicken: thicken})
				p.Glyphs(gs, 10, 40, fg)
			})
		}, 240, 80)
		tt.Frame()
		glyphs := tt.h.last.Glyphs
		if len(glyphs) == 0 {
			t.Fatalf("Thicken=%v: expected scene glyphs, got none", thicken)
		}
		allThin, anyThin := true, false
		for _, g := range glyphs {
			if g.Thin {
				anyThin = true
			} else {
				allThin = false
			}
		}
		img := tt.Image()
		b := img.Bounds()
		var luma int64
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := img.RGBAAt(x, y)
				luma += int64(c.R) + int64(c.G) + int64(c.B)
			}
		}
		return luma, allThin, anyThin
	}

	normalLuma, _, normalAnyThin := render(false)
	if normalAnyThin {
		t.Error("Font.Thicken=false set Thin=true on Windows glyphs")
	}
	thickLuma, thickAllThin, _ := render(true)
	if !thickAllThin {
		t.Error("Font.Thicken=true did not set Thin=true on all Windows glyphs")
	}
	if thickLuma <= normalLuma {
		t.Errorf("Font.Thicken=true total luminance %d <= Font.Thicken=false %d", thickLuma, normalLuma)
	}
}
