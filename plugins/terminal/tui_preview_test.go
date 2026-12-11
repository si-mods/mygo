package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLooksLikeFixedLayoutDetectsTUIBoxesAndStatusBars(t *testing.T) {
	loadLib(t)
	newView := func(makeFeed func(cols, rows int) string) (*Terminal, *view) {
		conn := newRecordingPipe()
		term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
		if err != nil {
			t.Fatal(err)
		}
		tt := newTester(func() {
			View(term).Style(style.Of(style.Width(420), style.Height(260)))
		}, 600, 300)
		tt.Frame()
		tt.Frame()
		term.Resize(term.v.cols, term.v.rows)
		term.Feed([]byte(makeFeed(term.v.cols, term.v.rows)))
		tt.Frame()
		tt.Frame()
		return term, term.v
	}

	// 1. Plain shell output must not trigger fixed-layout detection.
	t1, v1 := newView(func(cols, rows int) string {
		return "user@host:~/proj$ git status\r\nOn branch main\r\nnothing to commit\r\n"
	})
	defer t1.Close()
	if looksLikeFixedLayout(v1.lines, v1.gridCols) {
		t.Fatal("plain shell output falsely detected as fixed-layout TUI")
	}

	// 2. Box-drawn normal-screen TUI (Claude Code / Ink style).
	t2, v2 := newView(func(cols, rows int) string {
		inner := cols - 2
		return "╭" + strings.Repeat("─", inner) + "╮\r\n" +
			"│ Agent prompt" + strings.Repeat(" ", max(0, inner-13)) + "│\r\n" +
			"╰" + strings.Repeat("─", inner) + "╯\r\n"
	})
	defer t2.Close()
	if !looksLikeFixedLayout(v2.lines, v2.gridCols) {
		t.Fatal("box-drawn normal-screen TUI not detected as fixed-layout")
	}

	// 3. Full-width horizontal divider rule.
	t3, v3 := newView(func(cols, rows int) string {
		return "prompt>\r\n" + strings.Repeat("─", cols) + "\r\n"
	})
	defer t3.Close()
	if !looksLikeFixedLayout(v3.lines, v3.gridCols) {
		t.Fatal("full-width horizontal divider not detected as fixed-layout")
	}

	// 4. Full-width painted status bar on bottom row.
	t4, v4 := newView(func(cols, rows int) string {
		return fmt.Sprintf("\x1b[%d;1H\x1b[44m%s\x1b[0m", rows, strings.Repeat(" ", cols))
	})
	defer t4.Close()
	if !looksLikeFixedLayout(v4.lines, v4.gridCols) {
		t.Fatal("full-width bottom status bar not detected as fixed-layout")
	}
}

func TestTUIPreviewStretchesAndPinsBorders(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	wSig := ui.NewSignal(float32(340))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(220))
		}))
	}, 700, 300)
	tt.Frame()
	tt.Frame()

	v := term.v
	gridCols, gridRows := v.cols, v.rows
	if gridCols < 24 || gridRows < 6 {
		t.Fatalf("unexpected initial grid %dx%d", gridCols, gridRows)
	}
	term.Resize(gridCols, gridRows)
	// Draw a full-width TUI frame on normal screen: top box border, interior,
	// horizontal divider rule, bottom border, and a full-width painted status bar.
	inner := gridCols - 2
	feed := "\x1b[1;1H╭" + strings.Repeat("─", inner) + "╮" +
		"\x1b[2;1H│ hello 中文" + strings.Repeat(" ", inner-11) + "│" +
		"\x1b[3;1H" + strings.Repeat("─", gridCols) +
		"\x1b[4;1H╰" + strings.Repeat("─", inner) + "╯" +
		fmt.Sprintf("\x1b[%d;1H\x1b[44m%s\x1b[0m", gridRows, strings.Repeat(" ", gridCols))
	term.Feed([]byte(feed))
	tt.Frame()
	tt.Frame()

	if v.preview.active {
		t.Fatalf("preview should be inactive when grid matches view (%d)", gridCols)
	}
	builtBefore := v.built

	// 1. Widen view by +12 cols without resizing the VT grid.
	wideCols := gridCols + 12
	wideW := float32(wideCols*v.cellW+2*v.ox) / v.scale
	wSig.Set(wideW)
	tt.Frame()
	tt.Frame()

	if !v.preview.active || v.preview.kind != previewTUI {
		t.Fatalf("expected previewTUI on widen, got active=%v kind=%v", v.preview.active, v.preview.kind)
	}
	if v.built != builtBefore {
		t.Fatalf("TUI preview widen rebuilt rows: %d -> %d", builtBefore, v.built)
	}
	if p := v.preview.tuiRows[0]; p.kind != tuiRowBoxHoriz || int(p.pinCol) != v.cols-1 || p.rightRune != '╮' || p.fillRune != '─' {
		t.Fatalf("row 0 widen plan = %+v, want BoxHoriz pinCol=%d", p, v.cols-1)
	}
	if p := v.preview.tuiRows[1]; p.kind != tuiRowBoxVert || int(p.pinCol) != v.cols-1 || p.rightRune != '│' {
		t.Fatalf("row 1 widen plan = %+v, want BoxVert pinCol=%d", p, v.cols-1)
	}
	if p := v.preview.tuiRows[2]; p.kind != tuiRowRule || int(p.pinCol) != v.cols-1 || p.fillRune != '─' {
		t.Fatalf("row 2 widen plan = %+v, want Rule pinCol=%d", p, v.cols-1)
	}
	if p := v.preview.tuiRows[3]; p.kind != tuiRowBoxHoriz || int(p.pinCol) != v.cols-1 || p.rightRune != '╯' {
		t.Fatalf("row 3 widen plan = %+v, want BoxHoriz pinCol=%d", p, v.cols-1)
	}
	statusLine := &v.lines[gridRows-1]
	if len(statusLine.bgs) == 0 {
		t.Fatal("expected painted background span on status row")
	}
	_, bx1 := adjustTUIBg(statusLine.bgs[len(statusLine.bgs)-1], v.preview.tuiRows[gridRows-1], gridCols, v.cols)
	if bx1 != v.cols {
		t.Fatalf("status bar bg end = %d, want stretched %d", bx1, v.cols)
	}

	// 2. Narrow view to 18 cols without resizing the VT grid: right borders must stay pinned closed.
	narrowCols := 18
	narrowW := float32(narrowCols*v.cellW+2*v.ox) / v.scale
	wSig.Set(narrowW)
	tt.Frame()
	tt.Frame()

	if !v.preview.active || v.preview.kind != previewTUI {
		t.Fatalf("expected previewTUI on narrow, got active=%v kind=%v", v.preview.active, v.preview.kind)
	}
	if v.built != builtBefore {
		t.Fatalf("TUI preview narrow rebuilt rows: %d -> %d", builtBefore, v.built)
	}
	for _, r := range []int{0, 1, 2, 3} {
		if got := int(v.preview.tuiRows[r].pinCol); got != v.cols-1 {
			t.Fatalf("row %d narrow pinCol = %d, want %d", r, got, v.cols-1)
		}
	}
	statusLine = &v.lines[gridRows-1]
	_, bx1 = adjustTUIBg(statusLine.bgs[len(statusLine.bgs)-1], v.preview.tuiRows[gridRows-1], gridCols, v.cols)
	if bx1 != v.cols {
		t.Fatalf("status bar bg end = %d, want trimmed %d", bx1, v.cols)
	}
}

func TestTUIPreviewSkipsTextSoftReflowOnMouseTracking(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	term.Resize(40, 12)
	// Normal screen with plain text, but mouse tracking (mode 1000) enabled:
	// must select previewTUI rather than text soft-reflow.
	term.Feed([]byte("\x1b[?1000h" + strings.Repeat("x", 35) + "\r\n"))

	wSig := ui.NewSignal(float32(420))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(260))
		}))
	}, 600, 300)
	tt.Frame()
	tt.Frame()

	v := term.v
	term.Resize(v.cols, v.rows)
	tt.Frame()
	tt.Frame()

	wSig.Set(200)
	tt.Frame()
	tt.Frame()

	if !v.preview.active || v.preview.kind != previewTUI {
		t.Fatalf("expected previewTUI when mouse tracking is active, got active=%v kind=%v", v.preview.active, v.preview.kind)
	}
}

func TestSetDeferResizeThrottlesAltScreen(t *testing.T) {
	loadLib(t)
	oldThrottle := altResizeThrottle
	altResizeThrottle = 25 * time.Millisecond
	defer func() { altResizeThrottle = oldThrottle }()

	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	term.Resize(40, 12)
	term.Feed([]byte("\x1b[?1049h\x1b[1;1Halt-screen TUI"))

	wSig := ui.NewSignal(float32(420))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(260))
		}))
	}, 600, 300)
	tt.Frame()
	tt.Frame()
	_, _ = conn.waitResize(t)

	// Wait past one throttle interval so the first drag step goes through immediately.
	time.Sleep(altResizeThrottle + 10*time.Millisecond)
	term.SetDeferResize(true)

	// First step during defer must send immediately on alt-screen.
	wSig.Set(340)
	tt.Frame()
	tt.Frame()
	c1, _ := conn.waitResize(t)
	if c1 != term.v.cols {
		t.Fatalf("first alt-screen drag resize = %d cols, want %d", c1, term.v.cols)
	}

	// Rapid burst inside the throttle window must coalesce and fire via timer
	// while SetDeferResize(true) is still active.
	wSig.Set(300)
	tt.Frame()
	tt.Frame()
	wSig.Set(250)
	tt.Frame()
	tt.Frame()
	wantMid := term.v.cols

	c2, _ := conn.waitResize(t)
	if c2 != wantMid {
		t.Fatalf("throttled alt-screen drag resize = %d cols, want latest %d", c2, wantMid)
	}

	// Final change + release must flush immediately.
	wSig.Set(210)
	tt.Frame()
	tt.Frame()
	wantEnd := term.v.cols
	term.SetDeferResize(false)
	c3, _ := conn.waitResize(t)
	if c3 != wantEnd {
		t.Fatalf("release flush resize = %d cols, want %d", c3, wantEnd)
	}
}

func BenchmarkLayoutTUIPreview(b *testing.B) {
	v := &view{
		gridCols: 100,
		cols:     100,
		rows:     40,
		lines:    make([]rowCache, 40),
	}
	v.lines[0].boxes = make([]boxCell, 100)
	v.lines[0].boxes[0] = boxCell{x: 0, r: '╭'}
	for x := 1; x < 99; x++ {
		v.lines[0].boxes[x] = boxCell{x: x, r: '─'}
	}
	v.lines[0].boxes[99] = boxCell{x: 99, r: '╮'}
	for y := 1; y < 39; y++ {
		v.lines[y].boxes = []boxCell{{x: 0, r: '│'}, {x: 99, r: '│'}}
	}
	v.lines[39].bgs = []bgSpan{{x0: 0, x1: 100}}
	v.lines[39].filled = true

	// Warm reusable slices.
	v.layoutTUIPreview(120)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		v.layoutTUIPreview(70 + (i % 60))
	}
}
