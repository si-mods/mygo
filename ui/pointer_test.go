package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

func TestPointerWatch(t *testing.T) {
	var gotX, gotY float32
	var gotOver, gotPrimary bool
	var paints int
	watch := true

	tt := NewTester(func() {
		Box().Style(style.Width(200), style.Height(100)).Draw(func(p *Painter, r Rect) {
			paints++
			gotX, gotY, gotOver, gotPrimary = p.Pointer()
			if watch {
				p.WatchPointer(60)
			}
		})
	}, 200, 100)
	tt.Frame()
	if paints != 1 {
		t.Fatalf("initial paints = %d, want 1", paints)
	}

	tt.MoveTo(Point{X: 42, Y: 24})
	tt.Frame()
	if paints != 2 || gotX != 42 || gotY != 24 || !gotOver || gotPrimary {
		t.Fatalf("after move: paints=%d pos=(%v,%v) over=%v primary=%v", paints, gotX, gotY, gotOver, gotPrimary)
	}

	// Press and release update primary button state.
	tt.Advance(20 * time.Millisecond)
	tt.Press(Point{X: 42, Y: 24}, 0)
	tt.Frame()
	if !gotPrimary {
		t.Fatalf("expected primary=true during press")
	}
	tt.Advance(20 * time.Millisecond)
	tt.Release(Point{X: 42, Y: 24})
	tt.Frame()
	if gotPrimary {
		t.Fatalf("expected primary=false after release")
	}

	// Stopping WatchPointer unsubscribes after the next paint.
	watch = false
	tt.Advance(20 * time.Millisecond)
	tt.MoveTo(Point{X: 80, Y: 50})
	tt.Frame()
	before := paints
	tt.Advance(20 * time.Millisecond)
	tt.MoveTo(Point{X: 90, Y: 60})
	tt.Frame()
	if paints != before {
		t.Fatalf("paints increased after WatchPointer stopped: %d -> %d", before, paints)
	}
}
