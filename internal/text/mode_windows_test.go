//go:build windows && (amd64 || arm64)

package text

import "testing"

func TestDWriteGrayscalePromotesNaturalToSymmetric(t *testing.T) {
	s := New()
	e, ok := s.engine().(*dwrite)
	if !ok {
		t.Skip("not running on DirectWrite")
	}
	e.settings()
	if e.aliased {
		t.Skip("system font smoothing is disabled")
	}

	// Segoe UI and Microsoft YaHei UI recommend DWRITE_RENDERING_MODE_NATURAL
	// for ClearType; under grayscale antialiasing (e.g. over translucent glass),
	// Natural must be promoted to NaturalSymmetric so vertical strokes keep
	// antialiasing and positions() matches the rasterizer's 4 subpixel buckets.
	for _, tc := range []struct {
		fam    string
		sample string
	}{
		{"Segoe UI", "Ag"},
		{"Microsoft YaHei UI", "清"},
	} {
		if !e.hasSystem(tc.fam) {
			continue
		}
		f := e.font(Style{Family: tc.fam, Size: 13})
		if f == nil {
			t.Fatalf("font(%q) returned nil", tc.fam)
		}
		mode, _ := e.mode(f, 1.25, false)
		if mode != renderingModeNaturalSymmetric {
			t.Errorf("%s grayscale mode = %d, want NaturalSymmetric (%d)", tc.fam, mode, renderingModeNaturalSymmetric)
		}
		n, round := e.positions(f, 1.25, false)
		if n != 4 || !round {
			t.Errorf("%s grayscale positions = (%d, %v), want (4, true)", tc.fam, n, round)
		}
		if e.clearType {
			subMode, _ := e.mode(f, 1.25, true)
			if subMode != renderingModeNatural {
				t.Errorf("%s ClearType mode = %d, want Natural (%d)", tc.fam, subMode, renderingModeNatural)
			}
			subN, subRound := e.positions(f, 1.25, true)
			if subN != 6 || !subRound {
				t.Errorf("%s ClearType positions = (%d, %v), want (6, true)", tc.fam, subN, subRound)
			}
		}
		// Smoke-test rasterizing a glyph under the promoted grayscale mode.
		l := s.Layout(Params{Text: tc.sample, Style: Style{Family: tc.fam, Size: 13}})
		if len(l.Lines) == 0 || len(l.Lines[0].Glyphs) == 0 {
			t.Fatalf("%s failed to shape %q", tc.fam, tc.sample)
		}
		g := l.Lines[0].Glyphs[0]
		b := e.glyph(g.Font, g.ID, 1.25, 0, Shade(0), false)
		if b.w == 0 || b.h == 0 || b.subpixel {
			t.Errorf("%s grayscale glyph = (%dx%d, subpixel=%v), want non-empty grayscale", tc.fam, b.w, b.h, b.subpixel)
		}
	}
}

func TestDWriteSystemUIPrefersSegoeUIVariable(t *testing.T) {
	s := New()
	e, ok := s.engine().(*dwrite)
	if !ok {
		t.Skip("not running on DirectWrite")
	}
	for _, query := range []string{"system-ui", ""} {
		got, custom := e.family(query)
		if custom {
			t.Fatalf("%q unexpectedly resolved to custom font %q", query, got)
		}
		if e.hasSystem("Segoe UI Variable Text") {
			if got != "Segoe UI Variable Text" {
				t.Errorf("%q = %q on Windows 11+, want Segoe UI Variable Text", query, got)
			}
		} else if got != "Segoe UI" && got != "Tahoma" && got != "Arial" {
			t.Errorf("%q = %q, want Segoe UI fallback", query, got)
		}
	}
}
