package terminal

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type countingSurface struct {
	reqs atomic.Int32
}

func (s *countingSurface) Native() platform.SurfaceNative           { return platform.SurfaceNative{} }
func (s *countingSurface) Size() (float64, float64, float64)        { return 400, 200, 1 }
func (s *countingSurface) RequestFrame()                            { s.reqs.Add(1) }
func (s *countingSurface) RefreshRate() float64                     { return 60 }
func (s *countingSurface) PresentPixels([]byte, int, int, int)      {}
func (s *countingSurface) SetCursor(platform.Cursor)                {}
func (s *countingSurface) SetTextInput(platform.TextInputState)     {}
func (s *countingSurface) UpdateAccessibility(*platform.AccessTree) {}
func (s *countingSurface) StartDataDrag(r platform.DragRequest) {
	r.Done(transfer.Result{Err: platform.ErrUnsupported})
}
func (s *countingSurface) CancelDataDrag()                  {}
func (s *countingSurface) SetDropFormats([]transfer.Format) {}
func (s *countingSurface) NewWebView(*platform.WindowOptions, platform.WindowHandler) (platform.WebView, error) {
	return nil, platform.ErrUnsupported
}
func (s *countingSurface) PlaceWebViews([]platform.WebViewPlacement) {}

// TestTypingSkipsWastedFrames checks that keyboard input into a terminal that
// changes nothing visible immediately (hidden cursor, at bottom, no selection,
// no preedit) does not request a wasted UI frame before the program echoes,
// while input that does change visible state (preedit, selection, scrollback,
// blinked-off cursor) still requests a frame.
func TestTypingSkipsWastedFrames(t *testing.T) {
	loadLib(t)
	t.Setenv("MYGO_GPU", "0")
	conn := newPipe()
	term, err := New(Options{Conn: conn})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	// Hide cursor like TUI agents (agy/claude/codex) do.
	term.Feed([]byte("\x1b[?25l> "))

	surf := &countingSurface{}
	sc := &surface.Conn{
		Surface:    surf,
		Invalidate: surf.RequestFrame,
	}
	content := ui.View(func(c *ui.Context) {
		View(c, term).Fill().AutoFocus()
	})
	content.AttachContent(sc)
	defer sc.Detach()

	frame := func() {
		sc.Event(platform.SurfaceEvent{Kind: platform.SurfaceFrame})
	}
	sc.Event(platform.SurfaceEvent{Kind: platform.SurfaceFocus})
	frame()
	frame()
	surf.reqs.Store(0)

	// Normal ASCII keydown + text + keyup + CJK text + empty compose: 0 frame requests.
	sc.Event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyA})
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "a"})
	sc.Event(platform.SurfaceEvent{Kind: platform.KeyReleased, Key: platform.KeyA})
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "你"})
	sc.Event(platform.SurfaceEvent{Kind: platform.TextComposition, Text: "", Caret: 0})
	if n := surf.reqs.Load(); n != 0 {
		t.Fatalf("requested %d wasted frames on typing with no immediate visual change", n)
	}
	if got := conn.take(term); got != "a你" {
		t.Fatalf("conn received %q, want %q", got, "a你")
	}

	// Non-empty IME preedit DOES change visible state -> must request a frame.
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextComposition, Text: "ni", Caret: 2})
	if surf.reqs.Load() == 0 {
		t.Fatal("expected a frame request for non-empty IME composition")
	}
	frame()

	// Committing clears preedit -> must request a frame.
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "你"})
	if surf.reqs.Load() == 0 {
		t.Fatal("expected a frame request when committing clears preedit")
	}
	if got := conn.take(term); got != "你" {
		t.Fatalf("conn received %q after IME commit, want %q", got, "你")
	}
	frame()

	// Trailing empty WM_IME_ENDCOMPOSITION after preedit was already cleared -> 0 frames.
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextComposition, Text: "", Caret: 0})
	if n := surf.reqs.Load(); n != 0 {
		t.Fatalf("trailing empty compose requested %d wasted frames", n)
	}

	// Typing while scrolled up must scroll to bottom and request a frame.
	for range 40 {
		term.Feed([]byte("line\r\n"))
	}
	frame()
	term.mu.Lock()
	term.term.ScrollToTop()
	term.mu.Unlock()
	frame()
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "x"})
	if surf.reqs.Load() == 0 {
		t.Fatal("expected a frame request when typing scrolls back to bottom")
	}
	_ = conn.take(term)
	frame()

	// Typing with an active selection must clear it and request a frame.
	term.mu.Lock()
	if all, ok := term.term.SelectAll(); ok {
		term.term.SetSelection(&all)
	}
	term.mu.Unlock()
	frame()
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "y"})
	if surf.reqs.Load() == 0 {
		t.Fatal("expected a frame request when typing clears selection")
	}
	_ = conn.take(term)
	frame()

	// Typing when a blinking visible cursor is in its off phase must wake it.
	term.Feed([]byte("\x1b[?25h"))
	frame()
	term.v.blinkStart = time.Now().Add(-blinkPeriod - 50*time.Millisecond)
	surf.reqs.Store(0)
	sc.Event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "z"})
	if surf.reqs.Load() == 0 {
		t.Fatal("expected a frame request when typing wakes a blinked-off cursor")
	}
	_ = conn.take(term)
}

// TestSynchronizedUpdateSkipsHeldRedraws checks that multi-chunk synchronized
// output (mode 2026) does not trigger wasted redraws while the render state is
// held and clean, while still redrawing immediately on mode 2026 end or when
// visible text preceded mode 2026 start in the same chunk.
func TestSynchronizedUpdateSkipsHeldRedraws(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe(), NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	// Seed and clean render state so the terminal starts clean.
	term.Feed([]byte("init"))
	term.mu.Lock()
	term.rmu.Lock()
	term.rs.Update(term.term)
	term.rs.Clean()
	term.rmu.Unlock()
	term.mu.Unlock()

	var redraws atomic.Int32
	fn := func() { redraws.Add(1) }
	term.draw.Store(&fn)

	// Chunk 1 starts sync update with nothing dirty before it -> 0 redraws.
	term.Feed([]byte("\x1b[?2026hhello "))
	if n := redraws.Load(); n != 0 {
		t.Fatalf("redraws = %d during clean sync-update start, want 0", n)
	}
	// Chunk 2 continues sync update while held -> 0 redraws.
	term.Feed([]byte("world"))
	if n := redraws.Load(); n != 0 {
		t.Fatalf("redraws = %d during held sync-update continuation, want 0", n)
	}
	// Chunk 3 ends sync update -> 1 redraw immediately.
	term.Feed([]byte("!\x1b[?2026l"))
	if n := redraws.Load(); n != 1 {
		t.Fatalf("redraws = %d after sync-update end, want 1", n)
	}

	// Clean again, then feed visible text BEFORE sync-update start in one chunk:
	// must redraw so "before" is shown while "after" stays held.
	term.mu.Lock()
	term.rmu.Lock()
	term.rs.Update(term.term)
	term.rs.Clean()
	term.rmu.Unlock()
	term.mu.Unlock()
	redraws.Store(0)

	term.Feed([]byte("before\x1b[?2026hafter"))
	if n := redraws.Load(); n != 1 {
		t.Fatalf("redraws = %d when text preceded sync-update start, want 1", n)
	}
}
