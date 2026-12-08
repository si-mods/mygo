package terminal

import (
	"math"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestSharpnessWholePixelSnap(t *testing.T) {
	if err := ui.RegisterFont(goregular.TTF, "MyGo Sharpness Sans"); err != nil {
		t.Fatal(err)
	}
	if err := ui.RegisterFont(gomono.TTF, "MyGo Sharpness Mono"); err != nil {
		t.Fatal(err)
	}

	assertWholePixel := func(t *testing.T, x, scale float32, label string) {
		t.Helper()
		px := float64(x * scale)
		frac := math.Abs(px - math.Round(px))
		if frac > 1e-4 {
			t.Errorf("%s: gl.X*scale = %.6f (gl.X=%.6f, scale=%g), want whole pixel", label, px, x, scale)
		}
	}

	// Drive shapeRun directly across scales and cell widths that create
	// exact 0.5px and 0.6px centering remainders before snapping.
	for _, scale := range []float32{1.0, 1.25, 1.5} {
		f := ui.Font{Family: "MyGo Sharpness Sans", Size: 14}
		shaped := ui.Shape("i", f)
		if len(shaped) != 1 {
			t.Fatalf("expected 1 glyph for 'i', got %d", len(shaped))
		}
		advPx := shaped[0].Advance * scale
		for _, targetRem := range []float32{0.5, 0.6} {
			// Want (room - adv) / 2 * scale == targetRem => cellW_px = advPx + 2*targetRem.
			// Adjust font Size slightly if needed so cellW is an integer and remainder is exact.
			cellW := int(math.Round(float64(advPx + 2*targetRem)))
			// Solve sizeFactor so shaped advance at f.Size*sizeFactor equals (cellW - 2*targetRem)/scale.
			wantAdvPx := float32(cellW) - 2*targetRem
			if wantAdvPx <= 1 {
				cellW += 2
				wantAdvPx = float32(cellW) - 2*targetRem
			}
			fScaled := f
			fScaled.Size = f.Size * (wantAdvPx / advPx)
			reShaped := ui.Shape("i", fScaled)
			gotRem := (float32(cellW)/scale - reShaped[0].Advance) / 2 * scale
			if math.Abs(float64(gotRem-targetRem)) > 0.05 {
				t.Fatalf("scale %g: constructed remainder %.4f, want near %.2f", scale, gotRem, targetRem)
			}

			var v view
			v.scale = scale
			v.cellW = cellW
			v.fitW = cellW * 2
			v.cellH = int(math.Ceil(float64(20 * scale)))
			v.baseline = int(math.Round(float64(15 * scale)))
			v.fonts[0] = fScaled
			v.shaped.init(64)

			var line rowCache
			v.shapeRun(&line, []rune{'i', 'i'}, []int16{0, 1}, []int8{1, 1}, ui.RGB(255, 255, 255), 0)
			if len(line.runs) == 0 || len(line.runs[0].glyphs) != 2 {
				t.Fatalf("scale %g rem %g: expected 2 shaped glyphs", scale, targetRem)
			}
			for idx, gl := range line.runs[0].glyphs {
				assertWholePixel(t, gl.X, scale, "narrow")
				_ = idx
			}

			// Wide character (span = 2) with fractional centering offset.
			var wideLine rowCache
			v.shapeRun(&wideLine, []rune{'W'}, []int16{0}, []int8{2}, ui.RGB(255, 255, 255), 0)
			if len(wideLine.runs) == 0 || len(wideLine.runs[0].glyphs) != 1 {
				t.Fatalf("scale %g rem %g: expected 1 wide glyph", scale, targetRem)
			}
			assertWholePixel(t, wideLine.runs[0].glyphs[0].X, scale, "wide")
		}

		// Multi-glyph group (base + combining mark): group origin lands on a
		// whole device pixel while relative spacing inside the group stays intact.
		var v view
		v.scale = scale
		v.cellW = int(math.Ceil(float64(14 * scale)))
		v.fitW = v.cellW * 2
		v.cellH = int(math.Ceil(float64(20 * scale)))
		v.baseline = int(math.Round(float64(15 * scale)))
		v.fonts[0] = ui.Font{Family: "MyGo Sharpness Sans", Size: 13}
		v.shaped.init(64)

		combining := []rune{'e', '\u0301'}
		raw := ui.Shape(string(combining), v.fonts[0])
		if len(raw) >= 2 {
			rawX0 := min(raw[0].X, raw[1].X)
			wantDelta := raw[1].X - raw[0].X
			var line rowCache
			v.shapeRun(&line, combining, []int16{0, 0}, []int8{1, 0}, ui.RGB(255, 255, 255), 0)
			gs := line.runs[0].glyphs
			if len(gs) != len(raw) {
				t.Fatalf("combining group len %d, raw %d", len(gs), len(raw))
			}
			groupOrigin := gs[0].X - (raw[0].X - rawX0)
			assertWholePixel(t, groupOrigin, scale, "combining group origin")
			gotDelta := gs[1].X - gs[0].X
			if math.Abs(float64(gotDelta-wantDelta)) > 1e-5 {
				t.Errorf("scale %g: combining relative offset = %.6f, want %.6f", scale, gotDelta, wantDelta)
			}
		}
	}

	// End-to-end Terminal check across scales and wide characters.
	loadLib(t)
	term, err := New(Options{Conn: newPipe(), Font: Font{Family: "MyGo Sharpness Mono", Size: 13, CellWidth: 1.07}, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte("A中文B"))
	tt := ui.NewTester(func(c *ui.Context) { View(c, term).Fill() }, 400, 120)
	for _, scale := range []float32{1.0, 1.25, 1.5} {
		tt.SetScale(scale)
		tt.Frame()
		term.mu.Lock()
		for _, r := range term.v.lines[0].runs {
			for i, gl := range r.glyphs {
				// First glyph of each cell group (or single-glyph cell) lands on whole device pixel.
				if i == 0 || r.cols[i] != r.cols[i-1] {
					assertWholePixel(t, gl.X, scale, "terminal cell")
				}
			}
		}
		term.mu.Unlock()
	}
}

func TestAntialiasingFontMapping(t *testing.T) {
	def := (&Font{}).key(1)
	gray := (&Font{Antialiasing: AntialiasingGrayscale}).key(1)
	ct := (&Font{Antialiasing: AntialiasingClearType}).key(1)

	if gray == ct {
		t.Fatal("fontKey did not distinguish AntialiasingGrayscale from AntialiasingClearType")
	}

	for _, variant := range []int{0, 1, 2, 3} {
		if got, want := def.variant(variant).Grayscale, runtime.GOOS == "windows"; got != want {
			t.Errorf("AntialiasingDefault variant(%d).Grayscale = %v, want %v", variant, got, want)
		}
		if got := gray.variant(variant).Grayscale; !got {
			t.Errorf("AntialiasingGrayscale variant(%d).Grayscale = false, want true", variant)
		}
		if got := ct.variant(variant).Grayscale; got {
			t.Errorf("AntialiasingClearType variant(%d).Grayscale = true, want false", variant)
		}
	}
}

func TestAntialiasingRendering(t *testing.T) {
	loadLib(t)
	if err := ui.RegisterFont(gomono.TTF, "MyGo AA Mono"); err != nil {
		t.Fatal(err)
	}

	renderAndCheck := func(aa Antialiasing) (grayscale bool, coloredFringes bool) {
		t.Helper()
		// Pure black text on pure white opaque background so any
		// subpixel (ClearType) antialiasing shows up as R!=G || G!=B pixels.
		theme := LightTheme()
		theme.Foreground = ui.RGB(0, 0, 0)
		theme.Background = ui.RGB(255, 255, 255)
		theme.Cursor = ui.RGB(0, 0, 0)
		theme.CursorText = ui.RGB(255, 255, 255)
		term, err := New(Options{
			Conn:    newPipe(),
			Theme:   theme,
			Font:    Font{Family: "MyGo AA Mono", Size: 16, Antialiasing: aa},
			NoBlink: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		term.Feed([]byte("MMMMM"))
		tt := ui.NewTester(func(c *ui.Context) { View(c, term).Fill().Background(ui.RGB(255, 255, 255)) }, 320, 100)
		tt.Frame()

		term.mu.Lock()
		grayscale = term.v.fonts[0].Grayscale
		term.mu.Unlock()

		img := tt.Image()
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if c.R != c.G || c.G != c.B {
					coloredFringes = true
					return grayscale, coloredFringes
				}
			}
		}
		return grayscale, coloredFringes
	}

	grayFlag, grayFringes := renderAndCheck(AntialiasingGrayscale)
	if !grayFlag {
		t.Error("AntialiasingGrayscale did not set ui.Font.Grayscale=true")
	}
	if grayFringes {
		t.Error("AntialiasingGrayscale produced colored subpixel fringes on black-on-white text")
	}

	defFlag, defFringes := renderAndCheck(AntialiasingDefault)
	if defFlag != (runtime.GOOS == "windows") {
		t.Errorf("AntialiasingDefault ui.Font.Grayscale = %v, want %v", defFlag, runtime.GOOS == "windows")
	}
	if runtime.GOOS == "windows" && defFringes {
		t.Error("AntialiasingDefault on Windows produced colored subpixel fringes")
	}

	ctFlag, ctFringes := renderAndCheck(AntialiasingClearType)
	if ctFlag {
		t.Error("AntialiasingClearType forced ui.Font.Grayscale=true")
	}
	if runtime.GOOS == "windows" && !ctFringes {
		t.Log("ClearType produced no colored fringes (system ClearType may be off)")
	}
}

func TestCellWidthRounding(t *testing.T) {
	loadLib(t)
	if err := ui.RegisterFont(gomono.TTF, "MyGo Round Mono"); err != nil {
		t.Fatal(err)
	}

	base := Font{Family: "MyGo Round Mono", Size: 14}
	var adv float32
	for _, g := range ui.Shape(asciiPrintable, base.key(1).variant(0)) {
		adv = max(adv, g.Advance)
	}
	if adv <= 0 {
		t.Fatal("failed to measure font advance")
	}

	measureCellW := func(targetPx float32) int {
		f := base
		f.CellWidth = targetPx / adv
		term, err := New(Options{Conn: newPipe(), Font: f, NoBlink: true})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		ui.NewTester(func(c *ui.Context) { View(c, term).Fill() }, 320, 100)
		term.mu.Lock()
		defer term.mu.Unlock()
		return term.v.cellW
	}

	if got := measureCellW(10.4); got != 10 {
		t.Errorf("cellW for 10.4px = %d, want 10 (rounded, not ceiled)", got)
	}
	if got := measureCellW(10.6); got != 11 {
		t.Errorf("cellW for 10.6px = %d, want 11", got)
	}
}

func TestThickenRenderingWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ThinBoost")
	}
	loadLib(t)
	if err := ui.RegisterFont(gomono.TTF, "MyGo Thicken Mono"); err != nil {
		t.Fatal(err)
	}

	renderLuma := func(thicken bool) int64 {
		theme := DarkTheme()
		theme.Foreground = ui.Hex("#ebdbb2")
		theme.Background = ui.Hex("#282828")
		theme.Cursor = ui.Hex("#ebdbb2")
		theme.CursorText = ui.Hex("#282828")
		term, err := New(Options{
			Conn:    newPipe(),
			Theme:   theme,
			Font:    Font{Family: "MyGo Thicken Mono", Size: 14, Thicken: thicken},
			NoBlink: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		term.Feed([]byte("MMMMMMMMMM"))
		tt := ui.NewTester(func(c *ui.Context) { View(c, term).Fill() }, 320, 100)
		tt.Frame()
		term.mu.Lock()
		v := term.v
		term.mu.Unlock()
		img := tt.Image()
		var luma int64
		for y := v.oy; y < v.oy+v.cellH; y++ {
			for x := v.ox; x < v.ox+10*v.cellW; x++ {
				c := img.RGBAAt(x, y)
				luma += int64(c.R) + int64(c.G) + int64(c.B)
			}
		}
		return luma
	}

	normal := renderLuma(false)
	thick := renderLuma(true)
	if thick <= normal {
		t.Errorf("Font{Thicken: true} luminance %d <= Font{Thicken: false} %d on light-on-dark terminal text", thick, normal)
	}
}
