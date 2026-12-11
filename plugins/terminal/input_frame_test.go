package terminal

import (
	"sync/atomic"
	"testing"
)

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
