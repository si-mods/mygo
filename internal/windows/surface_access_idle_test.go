//go:build windows && (amd64 || arm64)

package windows

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

func TestShouldReleaseAccess(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	stale := now.Add(-(accessIdleTimeout + time.Millisecond))
	atLimit := now.Add(-accessIdleTimeout)
	fresh := now.Add(-time.Second)

	cases := []struct {
		name       string
		active     bool
		lastQuery  time.Time
		hasClients bool
		want       bool
	}{
		{"inactive never releases", false, stale, false, false},
		{"zero timestamp never releases", true, time.Time{}, false, false},
		{"fresh query keeps latch", true, fresh, false, false},
		{"exact timeout boundary keeps latch", true, atLimit, false, false},
		{"active client keeps latch even when stale", true, stale, true, false},
		{"stale with no clients releases", true, stale, false, true},
	}
	for _, tc := range cases {
		if got := shouldReleaseAccess(tc.active, tc.lastQuery, now, tc.hasClients); got != tc.want {
			t.Errorf("%s: shouldReleaseAccess = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestUIAAccessIdleRelease(t *testing.T) {
	savedListening := listening
	t.Cleanup(func() { listening = savedListening })

	var events []platform.SurfaceEventKind
	w := &window{
		h: stubWinHandler{onSurface: func(ev platform.SurfaceEvent) {
			events = append(events, ev.Kind)
		}},
	}
	s := &surface{w: w}
	tr := &uiaTree{
		s:         s,
		nodes:     map[uint64]*uiaElement{},
		active:    true,
		lastQuery: time.Now().Add(-(accessIdleTimeout + time.Second)),
	}
	tr.root = newUIAElement(tr)
	tr.root.root = true
	s.access = tr

	// Active UIA client listening keeps the latch on even if lastQuery is old.
	listening = func() bool { return true }
	s.UpdateAccessibility(&platform.AccessTree{})
	if !tr.active {
		t.Fatal("UIA latch released while a client was listening")
	}
	if len(events) != 0 {
		t.Fatalf("unexpected events while listening: %v", events)
	}

	// Once no client is listening and idle timeout elapsed, AccessibilityOff fires.
	listening = func() bool { return false }
	s.UpdateAccessibility(&platform.AccessTree{})
	if tr.active {
		t.Fatal("UIA latch stayed active past idle timeout with no listeners")
	}
	if len(events) != 1 || events[0] != platform.AccessibilityOff {
		t.Fatalf("events = %v, want [AccessibilityOff]", events)
	}

	// Subsequent updates while inactive do not emit duplicate AccessibilityOff events.
	s.UpdateAccessibility(&platform.AccessTree{})
	if len(events) != 1 {
		t.Fatalf("duplicate events while inactive: %v", events)
	}
}

type stubWinHandler struct {
	platform.WindowHandler
	onSurface func(platform.SurfaceEvent)
}

func (h stubWinHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	if h.onSurface != nil {
		h.onSurface(ev)
	}
	return false
}
