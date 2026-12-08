//go:build windows && (amd64 || arm64)

package text

import "testing"

func TestDWriteGrayscalePromotesNaturalToSymmetric(t *testing.T) {
	e, err := newDWrite()
	if err != nil {
		t.Fatalf("newDWrite: %v", err)
	}
	e.settings()
	if e.aliased {
		t.Skip("system font smoothing is disabled")
	}

	// Segoe UI and Microsoft YaHei UI recommend DWRITE_RENDERING_MODE_NATURAL
	// for ClearType; under grayscale antialiasing (e.g. over translucent glass),
	// Natural must be promoted to NaturalSymmetric so vertical strokes keep
	// antialiasing and positions() matches the rasterizer's 4 subpixel buckets.
	for _, fam := range []string{"Segoe UI", "Microsoft YaHei UI"} {
		if !e.hasSystem(fam) {
			continue
		}
		f := e.font(Style{Family: fam, Size: 13})
		if f == nil {
			t.Fatalf("font(%q) returned nil", fam)
		}
		mode, _ := e.mode(f, 1.25, false)
		if mode == renderingModeNatural {
			t.Errorf("%s grayscale mode = Natural, want NaturalSymmetric", fam)
		}
		if mode != renderingModeNaturalSymmetric {
			t.Errorf("%s grayscale mode = %d, want NaturalSymmetric (%d)", fam, mode, renderingModeNaturalSymmetric)
		}
		n, round := e.positions(f, 1.25, false)
		if n != 4 || !round {
			t.Errorf("%s grayscale positions = (%d, %v), want (4, true)", fam, n, round)
		}
		if e.clearType {
			subN, subRound := e.positions(f, 1.25, true)
			if subN != 6 || !subRound {
				t.Errorf("%s ClearType positions = (%d, %v), want (6, true)", fam, subN, subRound)
			}
		}
	}
}

func TestDWriteSystemUIPrefersSegoeUIVariable(t *testing.T) {
	e, err := newDWrite()
	if err != nil {
		t.Fatalf("newDWrite: %v", err)
	}
	got, custom := e.family("system-ui")
	if custom {
		t.Fatalf("system-ui unexpectedly resolved to custom font %q", got)
	}
	if e.hasSystem("Segoe UI Variable Text") {
		if got != "Segoe UI Variable Text" {
			t.Errorf("system-ui = %q on Windows 11+, want Segoe UI Variable Text", got)
		}
	} else if got != "Segoe UI" && got != "Tahoma" && got != "Arial" {
		t.Errorf("system-ui = %q, want Segoe UI fallback", got)
	}
}
