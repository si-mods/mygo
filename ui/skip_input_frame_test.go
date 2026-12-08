package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestSkipInputFrame(t *testing.T) {
	skip := true
	seen := 0
	var svcs Services
	tt := NewTester(func(c *Context) {
		svcs = c.Services()
		Box(c).Size(100, 100).Focusable().AutoFocus().TextCaret(Rect{W: 1, H: 10}).HandleInput(func(ev InputEvent) bool {
			if ev.Kind == InputText || ev.Kind == InputKeyDown {
				seen++
				if skip {
					svcs.SkipInputFrame()
				}
				return true
			}
			return false
		})
	}, 200, 200)
	tt.Frame()

	// When the handler calls SkipInputFrame, deliver takes the event without
	// requesting a frame.
	tt.h.requested.Store(false)
	if !tt.rt.event(platform.SurfaceEvent{Kind: platform.KeyPressed, Key: platform.KeyA}) {
		t.Fatal("KeyPressed was not taken")
	}
	if seen != 1 {
		t.Fatalf("seen = %d, want 1 after KeyPressed", seen)
	}
	if tt.h.requested.Load() {
		t.Fatal("KeyPressed requested a frame despite SkipInputFrame")
	}
	tt.h.requested.Store(false)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "a"})
	if seen != 2 {
		t.Fatalf("seen = %d, want 2 after TextInput", seen)
	}
	if tt.h.requested.Load() {
		t.Fatal("TextInput requested a frame despite SkipInputFrame")
	}

	// Calling SkipInputFrame outside HandleInput has no effect; the next event
	// that does not opt out still requests a frame.
	svcs.SkipInputFrame()
	skip = false
	tt.h.requested.Store(false)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.TextInput, Text: "b"})
	if seen != 3 {
		t.Fatalf("seen = %d, want 3 after TextInput(b)", seen)
	}
	if !tt.h.requested.Load() {
		t.Fatal("expected a frame request when SkipInputFrame is not called")
	}
}
