package terminal

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// The view's work follows what changed: output changing a row makes and
// paints that row alone, lays nothing out and runs no binding; the
// cursor's blink paints its row; a line scrolling in makes one row, the
// others moving up.
func TestBudget(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	tt := newTester(func() { show(term) }, 400, 300)
	var b strings.Builder
	for i := range 10 {
		b.WriteString("line " + itoa(i) + "\r\n")
	}
	term.Feed([]byte(b.String()))
	tt.Frame()
	v := term.v
	if len(v.lines) < 12 {
		t.Fatalf("%d rows", len(v.lines))
	}
	type counts struct{ built, painted, measured, bindings, made, moved int }
	step := func(what string, fn func()) counts {
		t.Helper()
		s0, b0, p0 := tt.Stats(), v.built, v.painted
		fn()
		s := tt.Stats()
		return counts{v.built - b0, v.painted - p0, s.Measured - s0.Measured, s.Bindings - s0.Bindings, s.Made - s0.Made, s.Moved - s0.Moved}
	}
	// The cursor hidden, a row written over.
	term.Feed([]byte("\x1b[?25l"))
	tt.Frame()
	got := step("a row written", func() {
		term.Feed([]byte("\x1b[4;1Hchanged"))
		tt.Frame()
	})
	if got != (counts{built: 1, painted: 1}) {
		t.Errorf("writing a row: %+v, want 1 row made and painted, nothing else", got)
	}
	// The cursor shown and blinking, its phase changing.
	term.Feed([]byte("\x1b[?25h\x1b[1 q"))
	tt.Frame()
	got = step("a blink", func() { tt.Advance(blinkPeriod) })
	if got.built != 0 || got.painted != 1 || got.measured != 0 || got.bindings != 0 {
		t.Errorf("the cursor blinking: %+v, want its row painted alone", got)
	}
	// A line scrolling in: one row made and painted, the others shifted via Moved.
	term.Feed([]byte("\x1b[?25l\x1b[" + itoa(len(v.lines)) + ";1H"))
	tt.Frame()
	got = step("a line", func() {
		term.Feed([]byte("\r\nnew line"))
		tt.Frame()
	})
	if got.built != 1 || got.painted != 1 || got.measured != 0 || got.bindings != 0 || got.made != 0 || got.moved == 0 {
		t.Errorf("a line scrolling in: %+v, want built=1 painted=1 moved>0, nothing laid out", got)
	}
	// Idle: nothing.
	got = step("idle", func() { tt.Advance(time.Second) })
	if got != (counts{}) {
		t.Errorf("idle: %+v", got)
	}
}

// A terminal whose view left the window, as a tab switched away from,
// asks for no frames as its program writes: its screen takes the output,
// and its view shows it once it is back (#2800).
func TestHiddenViewAsksNoFrames(t *testing.T) {
	loadLib(t)
	a, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tab := ui.NewSignal(0)
	tt := newTester(func() {
		ui.Show(func() bool { return tab.Get() == 0 }, func() { show(a) }, func() { show(b) })
	}, 400, 300)
	a.Feed([]byte("first\r\n"))
	tt.Frame()
	hidden := a.v
	tab.Set(1)
	tt.Frame()
	for i := range 50 {
		a.Feed([]byte("line " + itoa(i) + "\r\n"))
	}
	// Its view posts a refresh to the window as it is invalidated, which
	// wakes the window for a frame.
	if hidden.queued.Load() {
		t.Error("the view that left the window asked for a frame as its terminal took output")
	}
	tt.Frame()
	last := "line " + itoa(49)
	if !strings.Contains(a.Text(), last) {
		t.Errorf("the terminal not shown did not take its output: %q", a.Text())
	}
	built := a.v.built
	tab.Set(0)
	tt.Frame()
	if a.v.built == built {
		t.Error("the terminal shown again made no rows from its screen")
	}
}

// OnHoverLink follows the link Command is held over, and its end.
func TestOnHoverLink(t *testing.T) {
	loadLib(t)
	var links []string
	term, err := New(Options{Conn: newPipe(), OnHoverLink: func(link string, path bool, at ui.Rect) {
		links = append(links, link)
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte("see https://example.com/page here"))
	tt := newTester(func() { show(term) }, 600, 200)
	x, y := cellCenter(term, 8, 0)
	tt.Move(x, y)
	tt.HoldModifiers(ui.Cmd)
	tt.HoldModifiers(0)
	if want := []string{"https://example.com/page", ""}; !slices.Equal(links, want) {
		t.Errorf("OnHoverLink saw %q, want %q", links, want)
	}
}

// TestScrollShiftMatchesFullRepaint verifies that incremental scrolling with
// persistent row slots and Element.Shift produces pixel-identical output to
// a fresh full repaint across scales, cursor modes, styled text, selection
// (including SelectionText), search matches, hovered links, and non-zero view Y.
func TestScrollShiftMatchesFullRepaint(t *testing.T) {
	loadLib(t)
	theme := DarkTheme()
	theme.Selection = style.RGB(190, 215, 255)
	theme.SelectionText = style.RGB(15, 20, 30)
	theme.Search = style.RGB(255, 224, 130)
	theme.SearchText = style.RGB(10, 10, 10)
	theme.SearchSelected = style.RGB(242, 165, 126)
	theme.SearchSelectedText = style.RGB(10, 10, 10)

	runCase := func(t *testing.T, scale float32, topHeader float32) {
		t.Helper()
		term, err := New(Options{
			Conn:    newPipe(),
			Theme:   theme,
			NoBlink: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()

		tt := newTester(func() {
			if topHeader > 0 {
				ui.Column().Style(fill).Children(func() {
					ui.Box().Style(style.Height(topHeader), style.Background(style.RGB(20, 22, 26)))
					show(term).Style(style.Width(style.Fill), style.Grow(1))
				})
				return
			}
			show(term)
		}, 520, 260+topHeader)
		tt.SetScale(scale)
		v := term.v

		cellAt := func(col, row int) (float32, float32) {
			x, y := cellCenter(term, col, row)
			return x + v.box.X, y + v.box.Y
		}

		assertScrollMatchesFull := func(step string, feed func()) int {
			t.Helper()
			s0, p0 := tt.Stats(), v.painted
			feed()
			tt.Frame()
			s1, p1 := tt.Stats(), v.painted
			if s1.Moved == s0.Moved {
				t.Fatalf("%s (scale=%g): Moved did not advance (%d -> %d)", step, scale, s0.Moved, s1.Moved)
			}
			paintedRows := p1 - p0
			if paintedRows >= len(v.lines) {
				t.Fatalf("%s (scale=%g): painted %d of %d rows, expected incremental Shift", step, scale, paintedRows, len(v.lines))
			}
			got := slices.Clone(tt.Image().Pix)
			w := tt.Image().Bounds().Dx()

			term.mu.Lock()
			term.v.lines = nil
			term.mu.Unlock()
			term.redraw()
			bBefore, pBefore := v.built, v.painted
			tt.Frame()
			if v.built-bBefore != len(v.lines) || v.painted-pBefore != len(v.lines) {
				t.Fatalf("%s (scale=%g): reference full repaint built=%d painted=%d, want %d", step, scale, v.built-bBefore, v.painted-pBefore, len(v.lines))
			}
			want := tt.Image().Pix
			if !bytes.Equal(got, want) {
				for i := 0; i < len(got) && i < len(want); i += 4 {
					if !bytes.Equal(got[i:i+4], want[i:i+4]) {
						px := i / 4
						t.Fatalf("%s (scale=%g): pixel mismatch at (%d,%d): got %v, want %v", step, scale, px%w, px/w, got[i:i+4], want[i:i+4])
					}
				}
				t.Fatalf("%s (scale=%g): image lengths differ (%d vs %d)", step, scale, len(got), len(want))
			}
			return paintedRows
		}

		// Fill the screen with styled text (colors, bold, italic, underline, bg spans, wide chars).
		term.Feed([]byte("\x1b[?25l"))
		for i := range 24 {
			term.Feed(fmt.Appendf(nil,
				"\x1b[3%d;4%dm%02d\x1b[0m \x1b[1mbold\x1b[0m \x1b[3mital\x1b[0m \x1b[4munder\x1b[0m \x1b[38;2;220;130;40mrgb\x1b[0m \x1b[48;2;25;70;120mbgspan\x1b[0m 中文 %d\r\n",
				i%7+1, (i+2)%7+1, i, i))
		}
		term.Feed([]byte("\x1b[" + itoa(len(v.lines)) + ";1Hbottom"))
		tt.Frame()

		// 1. Hidden cursor: 1-line and multi-line scroll.
		if painted := assertScrollMatchesFull("hidden-cursor-1-line", func() {
			term.Feed([]byte("\r\n\x1b[32mscroll line 1\x1b[0m \x1b[1;4mstyled\x1b[0m"))
		}); painted != 1 {
			t.Fatalf("hidden-cursor-1-line (scale=%g): painted=%d, want 1", scale, painted)
		}
		assertScrollMatchesFull("hidden-cursor-3-lines", func() {
			term.Feed([]byte("\r\n\x1b[33mmulti 1\x1b[0m\r\n\x1b[3;9mmulti 2\x1b[0m\r\n\x1b[44mmulti 3\x1b[0m"))
		})

		// 2. Visible block cursor staying on the bottom row (both changing X and identical (X,Y)).
		term.Feed([]byte("\x1b[?25h\x1b[2 q\r\ncmd> "))
		tt.Frame()
		assertScrollMatchesFull("visible-cursor-1-line", func() {
			term.Feed([]byte("\r\n\x1b[36moutput line\x1b[0m"))
		})
		term.Feed([]byte("\r\ncmd> "))
		tt.Frame()
		assertScrollMatchesFull("visible-cursor-same-xy-1-line", func() {
			term.Feed([]byte("\r\ncmd> "))
		})
		assertScrollMatchesFull("visible-cursor-3-lines", func() {
			term.Feed([]byte("\r\nstep a\r\nstep b\r\nprompt> "))
		})

		// 3. Selection highlighting including SelectionText.
		x0, y0 := cellAt(2, 2)
		x1, y1 := cellAt(18, 5)
		tt.Press(x0, y0)
		tt.Move(x1, y1)
		tt.Release(x1, y1)
		assertScrollMatchesFull("selection-text-1-line", func() {
			term.Feed([]byte("\r\n\x1b[32mafter selection 1\x1b[0m"))
		})
		assertScrollMatchesFull("selection-text-3-lines", func() {
			term.Feed([]byte("\r\nafter sel 2\r\nafter sel 3\r\nafter sel 4"))
		})
		tt.ClickAt(x0, y0)

		// 4. Search matches scrolling up.
		for i := range 6 {
			term.Feed(fmt.Appendf(nil, "\r\nrow %d has target token", i))
		}
		term.Search("target")
		tt.Frame()
		assertScrollMatchesFull("search-1-line", func() {
			term.Feed([]byte("\r\nplain trailing line"))
		})
		assertScrollMatchesFull("search-3-lines", func() {
			term.Feed([]byte("\r\none more target here\r\nplain a\r\nplain b"))
		})
		term.EndSearch()
		tt.Frame()

		// 5. Hovered link under pointer while rows scroll past it.
		for i := range len(v.lines) {
			switch i {
			case 3:
				term.Feed([]byte("\x1b[4;1Hsee https://example.com/first here\x1b[K"))
			case 4:
				term.Feed([]byte("\x1b[5;1Hsee https://example.com/second here\x1b[K"))
			case 5:
				term.Feed([]byte("\x1b[6;1Hno link on this line at all\x1b[K"))
			}
		}
		term.Feed([]byte("\x1b[" + itoa(len(v.lines)) + ";1H"))
		tt.Frame()
		hx, hy := cellAt(10, 3)
		tt.Move(hx, hy)
		tt.HoldModifiers(ui.Cmd)
		if link, _, _ := term.HoveredLink(); link == "" {
			t.Fatalf("scale=%g: expected hovered link before scroll", scale)
		}
		assertScrollMatchesFull("hover-link-1-line", func() {
			term.Feed([]byte("\r\nhover scroll 1"))
		})
		assertScrollMatchesFull("hover-link-off-multi", func() {
			term.Feed([]byte("\r\nhover scroll 2\r\nhover scroll 3"))
		})
		tt.HoldModifiers(0)
	}

	for _, scale := range []float32{1.0, 1.5, 2.0} {
		t.Run(fmt.Sprintf("scale=%g", scale), func(t *testing.T) {
			runCase(t, scale, 0)
		})
	}
	t.Run("offset-y-scale=1.5", func(t *testing.T) {
		runCase(t, 1.5, 23)
	})
}

// TestASCIIFastPath verifies that the pre-shaped ASCII fast path matches
// ui.Shape identically across variants and scales, and falls back to ui.Shape
// for coding ligatures / non-ASCII / kerning pairs when required.
func TestASCIIFastPath(t *testing.T) {
	loadLib(t)
	if err := ui.RegisterFont(gomono.TTF, "MyGo ASCII Fast Mono"); err != nil {
		t.Fatal(err)
	}
	if err := ui.RegisterFont(goregular.TTF, "MyGo ASCII Fast Sans"); err != nil {
		t.Fatal(err)
	}

	makeViews := func(family string, scale float32) (fast, ref *view) {
		fk := (&Font{Family: family, Size: 13}).key(scale)
		initView := func() *view {
			v := &view{}
			v.shaped.init(256)
			v.font, v.scale = fk, scale
			for i := range v.fonts {
				v.fonts[i] = fk.variant(i)
			}
			m := v.fonts[0].Metrics()
			var adv float32
			for _, g := range ui.Shape(asciiPrintable, v.fonts[0]) {
				adv = max(adv, g.Advance)
			}
			v.fitW = max(int(math.Round(float64(adv*scale))), 1)
			v.cellW = max(int(math.Round(float64(adv*fk.cellWidth*scale))), 1)
			v.cellH = max(int(math.Round(float64((m.Ascent+m.Descent+m.LineGap)*fk.lineHeight*scale))), 1)
			v.baseline = int(math.Round(float64((float32(v.cellH)-(m.Ascent+m.Descent)*scale)/2 + m.Ascent*scale)))
			return v
		}
		fast = initView()
		ref = initView()
		for i := range ref.ascii {
			ref.ascii[i].ready = true
			ref.ascii[i].plainOK = false
			ref.ascii[i].alphaOK = false
		}
		return fast, ref
	}

	runShape := func(v *view, s string, variant int) rowCache {
		var line rowCache
		runes := []rune(s)
		cols := make([]int16, len(runes))
		widths := make([]int8, len(runes))
		for i := range runes {
			cols[i] = int16(i)
			widths[i] = 1
		}
		v.shapeRun(&line, runes, cols, widths, style.RGB(230, 230, 230), variant)
		return line
	}

	assertSameRuns := func(t *testing.T, got, want rowCache, label string) {
		t.Helper()
		if len(got.runs) != len(want.runs) {
			t.Fatalf("%s: got %d runs, want %d", label, len(got.runs), len(want.runs))
		}
		for i := range got.runs {
			gr, wr := got.runs[i], want.runs[i]
			if gr.c != wr.c || gr.dy != wr.dy || !slices.Equal(gr.cols, wr.cols) || !slices.Equal(gr.glyphs, wr.glyphs) {
				t.Fatalf("%s run %d mismatch:\n got=%+v\nwant=%+v", label, i, gr, wr)
			}
		}
	}

	samples := []string{
		asciiPrintable,
		"Hello, World! 0123456789",
		"func main() { return x + y; }",
		"  leading and middle   spaces",
	}

	for _, family := range []string{"MyGo ASCII Fast Mono", "monospace"} {
		for _, scale := range []float32{1.0, 1.5, 2.0} {
			for variant := range 4 {
				fast, ref := makeViews(family, scale)
				tab := fast.asciiTable(variant)
				if !tab.ready || (!tab.plainOK && !tab.alphaOK) {
					t.Fatalf("%s scale=%g variant=%d: expected ASCII table ready & enabled (plainOK=%v alphaOK=%v)", family, scale, variant, tab.plainOK, tab.alphaOK)
				}
				for _, s := range samples {
					beforeCache := len(fast.shaped.m)
					got := runShape(fast, s, variant)
					want := runShape(ref, s, variant)
					assertSameRuns(t, got, want, fmt.Sprintf("%s scale=%g var=%d %q", family, scale, variant, s))
					if tab.plainOK && len(fast.shaped.m) != beforeCache {
						t.Fatalf("%s scale=%g var=%d %q: plainOK fast path unexpectedly called ui.Shape", family, scale, variant, s)
					}
				}
			}
		}
	}

	// Simulate a coding font with symbol/ligature shaping (!plainOK, alphaOK=true):
	// safe alpha strings use the fast path, while ligatures/punctuation go through ui.Shape.
	fast, ref := makeViews("MyGo ASCII Fast Mono", 2.0)
	tab := fast.asciiTable(0)
	tab.plainOK = false
	tab.alphaOK = true
	for _, safeAlpha := range []string{"hello world 1234567890", "hello, 123"} {
		before := len(fast.shaped.m)
		gotSafe := runShape(fast, safeAlpha, 0)
		wantSafe := runShape(ref, safeAlpha, 0)
		assertSameRuns(t, gotSafe, wantSafe, "alpha-only fast path "+safeAlpha)
		if len(fast.shaped.m) != before {
			t.Fatalf("alpha-only fast path unexpectedly fell back to ui.Shape for %q", safeAlpha)
		}
	}
	for _, lig := range []string{"a -> b", "x != y", "a === b", "office", "file", "floor", "www", "0xff", "[]", "()", "{}", ";;", "''", "\"\"", "0X", "2x3"} {
		before := len(fast.shaped.m)
		gotLig := runShape(fast, lig, 0)
		wantLig := runShape(ref, lig, 0)
		assertSameRuns(t, gotLig, wantLig, "alpha fallback "+lig)
		if len(fast.shaped.m) == before {
			t.Fatalf("%q took alpha fast path instead of falling back to ui.Shape", lig)
		}
	}

	// Verify coding/proportional fonts that actually alter ligature/kerning glyphs
	// mark plainOK=false and produce identical glyphs to ui.Shape.
	for _, family := range []string{"MyGo ASCII Fast Sans", "JetBrains Mono", "Fira Code", "Cascadia Code"} {
		fast, ref := makeViews(family, 1.0)
		tab := fast.asciiTable(0)
		for _, seq := range []string{"->", "!=", "===", "fi", "fl", "[]", "()", "{}", "0X", "2x3"} {
			got := runShape(fast, seq, 0)
			want := runShape(ref, seq, 0)
			assertSameRuns(t, got, want, fmt.Sprintf("%s %q", family, seq))
		}
		// If the font shaped any ligature in asciiFullProbe differently from isolated chars, plainOK must be false.
		gs := ui.Shape(asciiFullProbe, fast.fonts[0])
		if len(gs) != len(asciiFullProbe) && tab.plainOK {
			t.Fatalf("%s: ligature font unexpectedly set plainOK=true", family)
		}
	}
}

// TestBudgetKittyImageAndPreview verifies that cursor blinks repaint only the
// cursor row even when a Kitty image is visible or resize preview is active.
func TestBudgetKittyImageAndPreview(t *testing.T) {
	loadLib(t)
	t.Run("kitty-image", func(t *testing.T) {
		term, err := New(Options{Conn: newPipe()})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		tt := newTester(func() { show(term) }, 400, 300)
		var b strings.Builder
		for i := range 10 {
			b.WriteString("line " + itoa(i) + "\r\n")
		}
		term.Feed([]byte(b.String()))
		tt.Frame()
		v := term.v
		if len(v.lines) < 10 {
			t.Fatalf("expected >= 10 rows, got %d", len(v.lines))
		}
		term.Feed([]byte("\x1b[2;3H" + kittyImage(7, 2*v.cellW, 2*v.cellH, style.RGB(255, 0, 0), ",C=1") + "\x1b[11;1H\x1b[?25h\x1b[1 q"))
		tt.Frame()
		if len(v.images) == 0 {
			t.Fatal("expected Kitty image on screen")
		}

		s0, b0, p0 := tt.Stats(), v.built, v.painted
		tt.Advance(blinkPeriod)
		s1 := tt.Stats()
		if gotBuilt, gotPainted := v.built-b0, v.painted-p0; gotBuilt != 0 || gotPainted != 1 || s1.Measured != s0.Measured || s1.Bindings != s0.Bindings {
			t.Fatalf("cursor blink with Kitty image: built=%d painted=%d measured=%d bindings=%d, want built=0 painted=1 measured=0 bindings=0",
				gotBuilt, gotPainted, s1.Measured-s0.Measured, s1.Bindings-s0.Bindings)
		}
	})

	t.Run("resize-preview", func(t *testing.T) {
		term, err := New(Options{Conn: newRecordingPipe(), ResizeByConn: true, ReflowPreview: true})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		term.Resize(40, 12)
		term.Feed([]byte("0123456789abcdefghij0123456789\r\nline 1\r\nline 2\r\nline 3\r\nprompt> \x1b[?25h\x1b[1 q"))

		wSig := ui.NewSignal(float32(420))
		tt := newTester(func() {
			el := View(term).Style(style.Dynamic(func() style.Attr {
				return style.Of(style.Width(wSig.Get()), style.Height(260))
			}))
			el.Focus()
		}, 600, 300)
		tt.Frame()
		v := term.v
		term.Resize(v.cols, v.rows)
		tt.Frame()

		narrowW := float32(15*v.cellW+2*v.ox) / v.scale
		wSig.Set(narrowW)
		tt.Frame()
		if !v.preview.active {
			t.Fatalf("expected resize preview active: v.cols=%d gridCols=%d", v.cols, v.gridCols)
		}
		if len(v.preview.rows) < 5 {
			t.Fatalf("expected multiple preview rows, got %d", len(v.preview.rows))
		}

		s0, b0, p0 := tt.Stats(), v.built, v.painted
		tt.Advance(blinkPeriod)
		s1 := tt.Stats()
		if gotBuilt, gotPainted := v.built-b0, v.painted-p0; gotBuilt != 0 || gotPainted != 1 || s1.Measured != s0.Measured || s1.Bindings != s0.Bindings {
			t.Fatalf("cursor blink during resize preview: built=%d painted=%d measured=%d bindings=%d, want built=0 painted=1 measured=0 bindings=0",
				gotBuilt, gotPainted, s1.Measured-s0.Measured, s1.Bindings-s0.Bindings)
		}
	})
}

// The same cells can open a different link after the program redraws them.
func TestHoverLinkReplacedInPlace(t *testing.T) {
	loadLib(t)
	var links []string
	var term *Terminal
	onHover := func(link string, path bool, at ui.Rect) {
		if l, p, r := term.HoveredLink(); l != link || p != path || r != at {
			t.Errorf("HoveredLink = %q, %v, %+v in callback for %q, %v, %+v", l, p, r, link, path, at)
		}
		links = append(links, link)
	}
	term, err := New(Options{Conn: newPipe(), OnHoverLink: onHover})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	write := func(url string) {
		term.Feed([]byte("\r\x1b]8;;" + url + "\x1b\\edit\x1b]8;;\x1b\\"))
	}
	const a, b = "https://example.com/a", "https://example.com/b"
	write(a)
	shown := ui.NewSignal(true)
	tt := newTester(func() {
		ui.DynamicOn(shown.Get, func(on bool) {
			if on {
				show(term)
			}
		})
	}, 400, 200)
	defer tt.Close()
	tt.Move(cellCenter(term, 1, 0))
	tt.HoldModifiers(ui.Cmd)
	write(b)
	tt.Frame()
	write(b)
	tt.Frame()
	if link, _, _ := term.HoveredLink(); link != b || !slices.Equal(links, []string{a, b}) {
		t.Errorf("HoveredLink = %q, OnHoverLink saw %q", link, links)
	}
	// The link stays under the pointer, but its preview moves with the font.
	_, _, before := term.HoveredLink()
	term.SetFont(Font{Size: 24})
	tt.Frame()
	if _, _, after := term.HoveredLink(); after == before || !slices.Equal(links, []string{a, b, b}) {
		t.Errorf("after zoom: bounds %+v to %+v, links %q", before, after, links)
	}
	shown.Set(false)
	tt.Frame()
	if link, path, at := term.HoveredLink(); link != "" || path || at != (ui.Rect{}) {
		t.Errorf("after unmount HoveredLink = %q, %v, %+v", link, path, at)
	}
	if !slices.Equal(links, []string{a, b, b, ""}) {
		t.Errorf("after unmount OnHoverLink saw %q", links)
	}
	shown.Set(true)
	tt.Frame()
	tt.Move(cellCenter(term, 1, 0))
	if !slices.Equal(links, []string{a, b, b, "", b}) {
		t.Errorf("after remount OnHoverLink saw %q", links)
	}
}

// A view made again while a link is hovered, as its place in the layout
// changes, tells the app nothing as its body runs: OnHoverLink may write
// a signal, which a component's body must not.
func TestHoverLinkViewMadeAgain(t *testing.T) {
	loadLib(t)
	preview := ui.NewSignal("")
	term, err := New(Options{Conn: newPipe(), OnHoverLink: func(link string, _ bool, _ ui.Rect) { preview.Set(link) }})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	const a = "https://example.com/a"
	term.Feed([]byte("\r\x1b]8;;" + a + "\x1b\\edit\x1b]8;;\x1b\\"))
	boxed := ui.NewSignal(false)
	tt := newTester(func() {
		ui.DynamicOn(boxed.Get, func(on bool) {
			if on {
				ui.Box().Style(fill).Children(func() { show(term) })
			} else {
				show(term)
			}
		})
	}, 400, 200)
	defer tt.Close()
	tt.Move(cellCenter(term, 1, 0))
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	if preview.Peek() != a {
		t.Fatalf("preview %q, want %q", preview.Peek(), a)
	}
	boxed.Set(true)
	tt.Frame()
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("OnHoverLink wrote in a component's body: %q", w)
	}
}
