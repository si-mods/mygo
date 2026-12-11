package terminal

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type recordingPipe struct {
	*pipe
	mu      sync.Mutex
	resizes [][2]int
	ch      chan [2]int
}

func newRecordingPipe() *recordingPipe {
	return &recordingPipe{pipe: newPipe(), ch: make(chan [2]int, 32)}
}

func (p *recordingPipe) Resize(cols, rows int) error {
	p.mu.Lock()
	p.resizes = append(p.resizes, [2]int{cols, rows})
	p.mu.Unlock()
	select {
	case p.ch <- [2]int{cols, rows}:
	default:
	}
	return nil
}

func (p *recordingPipe) waitResize(t *testing.T) (int, int) {
	t.Helper()
	select {
	case r := <-p.ch:
		return r[0], r[1]
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Conn.Resize")
		return 0, 0
	}
}

func (p *recordingPipe) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.resizes)
}

func (p *recordingPipe) last() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.resizes) == 0 {
		return 0, 0
	}
	r := p.resizes[len(p.resizes)-1]
	return r[0], r[1]
}

func TestResizeByConnReusesRowCache(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(60, 20)
	for i := range 20 {
		term.Feed(fmt.Appendf(nil, "row %02d hello world from gorex panel resize\r\n", i))
	}

	wSig := ui.NewSignal(float32(520))
	hSig := ui.NewSignal(float32(360))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(hSig.Get()))
		}))
	}, 700, 500)
	tt.Frame()
	tt.Frame()

	v := term.v
	if v == nil || v.built == 0 {
		t.Fatalf("expected initial row builds, got v=%v", v)
	}
	builtBefore := v.built

	// Resize the view box across many widths and heights while the VT grid
	// remains fixed at 60x20: cached rowCache entries must be reused with zero
	// additional row builds.
	for i := range 15 {
		wSig.Set(float32(320 + i*14))
		hSig.Set(float32(220 + (i%5)*25))
		tt.Frame()
		tt.Frame()
	}
	if v.built != builtBefore {
		t.Fatalf("view box resize rebuilt rows while VT grid was unchanged: built %d -> %d", builtBefore, v.built)
	}
}

func TestReflowPreviewNormalScreenAndWideChars(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 12)
	// Line 0: 30 ASCII chars (wraps at width ~15 into 2 visual rows).
	// Line 1: 11 CJK wide chars = 22 cols (tests odd target width so wide char
	// must wrap whole without splitting across the edge).
	term.Feed([]byte("0123456789abcdefghij0123456789\r\n"))
	term.Feed([]byte("中文排版宽字符测试换行边界\r\n"))
	term.Feed([]byte("prompt> "))

	wSig := ui.NewSignal(float32(420))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(260))
		}))
	}, 600, 300)
	tt.Frame()
	tt.Frame()

	v := term.v
	if v == nil {
		t.Fatal("missing view")
	}
	// Align VT grid to initial view width so preview starts inactive.
	term.Resize(v.cols, v.rows)
	tt.Frame()
	tt.Frame()
	if v.preview.active {
		t.Fatalf("preview should be inactive when view cols (%d) == grid cols (%d)", v.cols, v.gridCols)
	}
	builtBefore := v.built

	// Shrink the view to an odd column width (~15 cols) while VT grid stays at old cols.
	narrowW := float32(15*v.cellW+2*v.ox) / v.scale
	wSig.Set(narrowW)
	tt.Frame()
	tt.Frame()

	if !v.preview.active {
		t.Fatalf("expected preview active at narrow width: v.cols=%d gridCols=%d", v.cols, v.gridCols)
	}
	if v.built != builtBefore {
		t.Fatalf("reflow preview rebuilt rowCache: built %d -> %d", builtBefore, v.built)
	}
	if len(v.preview.rows) <= len(v.lines) {
		t.Fatalf("expected wrapped preview rows > %d, got %d", len(v.lines), len(v.preview.rows))
	}
	// Verify no segment splits a wide character across the right edge of a preview row.
	for rowIdx, pr := range v.preview.rows {
		for _, seg := range v.preview.segs[pr.segStart:pr.segEnd] {
			src := &v.lines[seg.srcRow]
			for _, wc := range src.wide {
				if int(wc) == int(seg.srcX1)-1 {
					t.Fatalf("preview row %d split wide char at col %d (seg %+v)", rowIdx, wc, seg)
				}
			}
			if int(seg.dstX)+int(seg.srcX1-seg.srcX0) > v.preview.cols {
				t.Fatalf("preview row %d overflows targetCols %d: seg %+v", rowIdx, v.preview.cols, seg)
			}
		}
	}

	// Once the authoritative VT grid resizes to match v.cols, preview hands off cleanly.
	term.Resize(v.cols, v.rows)
	tt.Frame()
	tt.Frame()
	if v.preview.active {
		t.Fatalf("preview stayed active after authoritative VT resize: v.cols=%d gridCols=%d", v.cols, v.gridCols)
	}
}

func TestReflowPreviewSkipsAltScreen(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 12)
	term.Feed([]byte("\x1b[?1049h\x1b[1;1H" + strings.Repeat("A", 40)))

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
	builtBefore := v.built

	wSig.Set(180)
	tt.Frame()
	tt.Frame()

	if v.preview.kind != previewTUI {
		t.Fatalf("expected alternate screen to use previewTUI instead of text soft-reflow, got kind=%v active=%v", v.preview.kind, v.preview.active)
	}
	if len(v.preview.rows) != 0 {
		t.Fatalf("alt-screen preview must not build soft-reflow rows, got %d", len(v.preview.rows))
	}
	if v.built != builtBefore {
		t.Fatalf("alt-screen view box resize rebuilt rows: built %d -> %d", builtBefore, v.built)
	}
}

func TestSetDeferResizeCoalescesAndSkipsUnchanged(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 12)

	wSig := ui.NewSignal(float32(420))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(260))
		}))
	}, 600, 300)
	tt.Frame()
	tt.Frame()

	startCols, startRows := conn.waitResize(t)
	initialCount := conn.count()

	// Defer resizes, drag across multiple widths, then release at a new width:
	// must send zero resizes while deferred and exactly one on release.
	term.SetDeferResize(true)
	for _, w := range []float32{360, 300, 240, 260} {
		wSig.Set(w)
		tt.Frame()
		tt.Frame()
	}
	term.mu.Lock()
	askedWhileDeferred := term.asked
	hasDeferred := term.hasDeferred
	term.mu.Unlock()
	if !hasDeferred {
		t.Fatal("expected hasDeferred=true during deferred drag")
	}
	if askedWhileDeferred.cols != startCols || askedWhileDeferred.rows != startRows {
		t.Fatalf("term.asked changed while deferred: %dx%d -> %dx%d", startCols, startRows, askedWhileDeferred.cols, askedWhileDeferred.rows)
	}
	if got := conn.count(); got != initialCount {
		t.Fatalf("Conn.Resize called while deferred: %d -> %d", initialCount, got)
	}

	term.SetDeferResize(false)
	finalCols, finalRows := conn.waitResize(t)
	if got := conn.count(); got != initialCount+1 {
		t.Fatalf("expected exactly 1 flushed resize on release, got %d (was %d)", got, initialCount)
	}
	if finalCols == startCols {
		t.Fatalf("expected flushed cols != startCols (%d)", startCols)
	}

	// Drag away and return to the exact same width before release: zero resizes.
	beforeNoop := conn.count()
	term.SetDeferResize(true)
	wSig.Set(380)
	tt.Frame()
	tt.Frame()
	wSig.Set(260)
	tt.Frame()
	tt.Frame()
	term.SetDeferResize(false)
	// Trigger a subsequent fence resize to drain tellConn deterministically and
	// prove the no-op drag emitted no intermediate resize.
	wSig.Set(340)
	tt.Frame()
	tt.Frame()
	fenceCols, _ := conn.waitResize(t)
	if got := conn.count(); got != beforeNoop+1 {
		t.Fatalf("drag ending at same size sent spurious resize: count %d, want %d (final=%dx%d fenceCols=%d)", got, beforeNoop+1, finalCols, finalRows, fenceCols)
	}
}

func TestReflowPreviewCursorWrapsAtExactWidth(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 10)
	// Write exactly 10 characters so the cursor sits at col 10 (right after them).
	// When preview width is 10, the cursor must wrap onto (0, row 1) rather than
	// clamping back onto col 9 of row 0.
	term.Feed([]byte("0123456789"))

	tt := newTester(func() {
		View(term).Style(style.Of(style.Width(420), style.Height(260)))
	}, 500, 300)
	tt.Frame()
	tt.Frame()

	v := term.v
	v.layoutPreview(10)
	if v.preview.cursorX != 0 || v.preview.cursorY != 1 {
		t.Fatalf("cursor at exact wrap width = (%d,%d), want (0,1)", v.preview.cursorX, v.preview.cursorY)
	}
}

func TestReflowPreviewSkipsRowsAboveTop(t *testing.T) {
	loadLib(t)
	conn := newRecordingPipe()
	term, err := New(Options{Conn: conn, ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Resize(40, 8)
	for i := range 8 {
		term.Feed(fmt.Appendf(nil, "row %d abcdefghijklmnopqrstuvwxyz012345\r\n", i))
	}

	wSig := ui.NewSignal(float32(420))
	tt := newTester(func() {
		View(term).Style(style.Dynamic(func() style.Attr {
			return style.Of(style.Width(wSig.Get()), style.Height(160))
		}))
	}, 500, 200)
	tt.Frame()
	tt.Frame()

	v := term.v
	term.Resize(v.cols, v.rows)
	tt.Frame()
	tt.Frame()

	// Narrow the view so wrapped preview rows exceed v.rows and v.preview.top > 0.
	narrowW := float32(14*v.cellW+2*v.ox) / v.scale
	wSig.Set(narrowW)
	tt.Frame()
	tt.Frame()

	if !v.preview.active || v.preview.top <= 0 {
		t.Fatalf("expected active preview with top > 0, got active=%v top=%d rows=%d v.rows=%d", v.preview.active, v.preview.top, len(v.preview.rows), v.rows)
	}
	paintedBefore := v.painted
	v.drawPreviewRow(nil, v.preview.top-1, ui.Rect{})
	if v.painted != paintedBefore {
		t.Fatalf("row above preview.top (%d) was painted instead of skipped", v.preview.top-1)
	}
}

func BenchmarkLayoutPreview(b *testing.B) {
	if err := Load(); err != nil {
		b.Skip(err)
	}
	term, err := New(Options{Conn: newRecordingPipe(), ResizeByConn: true, ReflowPreview: true})
	if err != nil {
		b.Fatal(err)
	}
	defer term.Close()
	term.Resize(120, 40)
	for i := range 40 {
		term.Feed(fmt.Appendf(nil, "\x1b[36m%02d\x1b[0m OK GET /api/v1/workspaces/%d 中文混合测试内容 200 1.4ms\r\n", i, i))
	}
	tt := newTester(func() { View(term).Style(style.Of(style.Width(style.Fill), style.Height(style.Fill))) }, 960, 720)
	tt.Frame()
	tt.Frame()
	v := term.v
	v.layoutPreview(72)

	b.ReportAllocs()
	b.ResetTimer()
	widths := [...]int{55, 63, 71, 79, 88, 96, 105, 113}
	for i := 0; b.Loop(); i++ {
		v.layoutPreview(widths[i%len(widths)])
	}
}
