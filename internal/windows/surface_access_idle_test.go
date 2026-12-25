//go:build windows && (amd64 || arm64)

package windows

import (
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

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

// queryEnabled asks e for a property over its provider's COM interface,
// as a client of UI Automation that kept the provider does, with no
// WM_GETOBJECT: IRawElementProviderSimple::GetPropertyValue.
func queryEnabled(e *uiaElement) (variant, uintptr) {
	var v variant
	const getPropertyValue = 3 + 2 // after IUnknown's, the third method
	hr, _, _ := syscall.SyscallN(uiaVtbls[ifaceSimple][getPropertyValue], e.ptr(ifaceSimple), uintptr(uiaIsEnabledProperty), uintptr(unsafe.Pointer(&v)))
	return v, hr
}

// accessContent answers a surface's events as the content does: it tells
// its tree at once when asked to describe its frames, and stops when told
// that nobody asks.
type accessContent struct {
	platform.WindowHandler
	s      *surface
	tree   *platform.AccessTree
	access bool
	events []platform.SurfaceEventKind
}

func (c *accessContent) SurfaceEvent(ev platform.SurfaceEvent) bool {
	c.events = append(c.events, ev.Kind)
	switch ev.Kind {
	case platform.AccessibilityOn:
		c.access = true
		c.s.UpdateAccessibility(c.tree)
	case platform.AccessibilityOff:
		c.access = false
	}
	return false
}

// frame is a frame of the content, which describes it while asked to.
func (c *accessContent) frame() {
	if c.access {
		c.s.UpdateAccessibility(c.tree)
	}
}

func buttonTree(disabled bool) *platform.AccessTree {
	var states platform.AccessStates
	if disabled {
		states = platform.AccessDisabled
	}
	return &platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{ID: 2, Parent: 0, Role: platform.RoleButton, Label: "Send", States: states},
	}}
}

// A client that keeps an element's provider and asks it again over COM,
// sending no new WM_GETOBJECT and listening for no event, is a client
// still: its queries keep the latch past the idle timeout.
func TestUIAElementQueryKeepsLatch(t *testing.T) {
	uiaOnce.Do(initUIA)
	savedListening := listening
	listening = func() bool { return false }
	t.Cleanup(func() { listening = savedListening })

	c := &accessContent{tree: buttonTree(false)}
	s := &surface{w: &window{h: c}}
	c.s = s
	s.accessRoot() // the client's WM_GETOBJECT
	t.Cleanup(s.destroyAccess)
	tr := s.access
	button := tr.nodes[2]
	if button == nil {
		t.Fatal("the content did not tell its tree when first asked")
	}

	// Long after the WM_GETOBJECT, the client polls the button.
	tr.lastQuery = time.Now().Add(-(accessIdleTimeout + time.Second))
	if _, hr := queryEnabled(button); hr != sOK {
		t.Fatalf("GetPropertyValue: %#x", hr)
	}
	c.frame()
	if !tr.active || slices.Contains(c.events, platform.AccessibilityOff) {
		t.Fatalf("the latch was released though a client had just asked an element: events %v", c.events)
	}
}

// The first query of an element after the latch was released has the
// content describe its frames again, and answers from the tree as it is
// now rather than as it was when the latch went.
func TestUIAElementQueryReopensLatch(t *testing.T) {
	uiaOnce.Do(initUIA)
	savedListening := listening
	listening = func() bool { return false }
	t.Cleanup(func() { listening = savedListening })

	c := &accessContent{tree: buttonTree(false)}
	s := &surface{w: &window{h: c}}
	c.s = s
	s.accessRoot()
	t.Cleanup(s.destroyAccess)
	tr := s.access
	button := tr.nodes[2]

	// Nobody asks for longer than the timeout: the next frame releases.
	tr.lastQuery = time.Now().Add(-(accessIdleTimeout + time.Second))
	c.frame()
	if tr.active || c.access {
		t.Fatal("the idle latch was not released")
	}
	// The button is disabled meanwhile, which no frame tells any more.
	c.tree = buttonTree(true)
	c.frame()

	enabled, hr := queryEnabled(button)
	if hr != sOK {
		t.Fatalf("GetPropertyValue: %#x", hr)
	}
	if !tr.active || !c.access {
		t.Fatalf("an element's query did not reopen the latch: events %v", c.events)
	}
	if enabled != boolVariant(false) {
		t.Fatal("the query answered from the tree as it was before the latch was released")
	}
	// It counts as a query: the frames after keep describing themselves.
	c.frame()
	if !tr.active {
		t.Fatal("the latch reopened was released by the next frame")
	}
}

// The events update raises can call back into the provider: those calls
// are the provider's own, not a client's, and do not keep the latch.
func TestUIAOwnNotificationsAreNoQuery(t *testing.T) {
	tr := newTestTree(t, false)
	c := &accessContent{}
	tr.s = &surface{w: &window{h: c}}
	tr.update(buttonTree(false))
	stale := time.Now().Add(-(accessIdleTimeout + time.Second))
	tr.active, tr.lastQuery, tr.updating = true, stale, true
	if _, hr := queryEnabled(tr.nodes[2]); hr != sOK {
		t.Fatalf("GetPropertyValue: %#x", hr)
	}
	if !tr.lastQuery.Equal(stale) {
		t.Fatal("a call made while the tree was telling its changes counted as a client's query")
	}
}
