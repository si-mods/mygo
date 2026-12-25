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

// idleClock replaces the clock the idle timeout reads with one that only
// the function returned advances.
func idleClock(t *testing.T) (advance func(time.Duration)) {
	t.Helper()
	now := time.Unix(1_700_000_000, 0)
	saved := accessNow
	accessNow = func() time.Time { return now }
	t.Cleanup(func() { accessNow = saved })
	return func(d time.Duration) { now = now.Add(d) }
}

func TestUIAAccessIdleRelease(t *testing.T) {
	savedListening := listening
	t.Cleanup(func() { listening = savedListening })
	advance := idleClock(t)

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
		lastQuery: accessNow(),
	}
	tr.root = newUIAElement(tr)
	tr.root.root = true
	s.access = tr
	advance(accessIdleTimeout + time.Second)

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

	advance := idleClock(t)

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
	advance(accessIdleTimeout + time.Second)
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

	advance := idleClock(t)

	c := &accessContent{tree: buttonTree(false)}
	s := &surface{w: &window{h: c}}
	c.s = s
	s.accessRoot()
	t.Cleanup(s.destroyAccess)
	tr := s.access
	button := tr.nodes[2]

	// Nobody asks for longer than the timeout: the next frame releases.
	advance(accessIdleTimeout + time.Second)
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
	advance := idleClock(t)
	tr := newTestTree(t, false)
	c := &accessContent{}
	tr.s = &surface{w: &window{h: c}}
	tr.update(buttonTree(false))
	stale := accessNow()
	advance(accessIdleTimeout + time.Second)
	tr.active, tr.lastQuery, tr.updating = true, stale, true
	if _, hr := queryEnabled(tr.nodes[2]); hr != sOK {
		t.Fatalf("GetPropertyValue: %#x", hr)
	}
	if !tr.lastQuery.Equal(stale) {
		t.Fatal("a call made while the tree was telling its changes counted as a client's query")
	}
}

func fieldTree(value string) *platform.AccessTree {
	return &platform.AccessTree{Nodes: []platform.AccessNode{
		{ID: 1, Parent: -1, Role: platform.RoleGroup},
		{ID: 2, Parent: 0, Role: platform.RoleTextField, Label: "Message", Value: value},
	}}
}

// ITextRangeProvider's methods, after IUnknown's three.
const (
	rangeCompare = 3 + 1
	rangeGetText = 3 + 9
)

// rangeText asks a text range for its whole text over its COM interface,
// as a client that kept the range does: ITextRangeProvider::GetText.
func rangeText(t *testing.T, r *textRange) string {
	t.Helper()
	var b uintptr
	if hr, _, _ := syscall.SyscallN(textRangeVtbl[rangeGetText], r.ptr(), ^uintptr(0), uintptr(unsafe.Pointer(&b))); hr != sOK {
		t.Fatalf("GetText: %#x", hr)
	}
	defer procSysFreeString.Call(b)
	return bstrString(b)
}

// rangeSame asks a text range whether it is another: Compare, which
// reads nothing of the element.
func rangeSame(t *testing.T, r, o *textRange) bool {
	t.Helper()
	var same int32
	if hr, _, _ := syscall.SyscallN(textRangeVtbl[rangeCompare], r.ptr(), o.ptr(), uintptr(unsafe.Pointer(&same))); hr != sOK {
		t.Fatalf("Compare: %#x", hr)
	}
	return same != 0
}

// keptRange returns a surface whose content shows a text field holding
// value, asked about once, and a range of the field's whole text that a
// client keeps.
func keptRange(t *testing.T, value string) (c *accessContent, tr *uiaTree, r *textRange, advance func(time.Duration)) {
	t.Helper()
	uiaOnce.Do(initUIA)
	savedListening := listening
	listening = func() bool { return false }
	t.Cleanup(func() { listening = savedListening })
	advance = idleClock(t)

	c = &accessContent{tree: fieldTree(value)}
	s := &surface{w: &window{h: c}}
	c.s = s
	s.accessRoot() // the client's WM_GETOBJECT
	t.Cleanup(s.destroyAccess)
	tr = s.access
	field := tr.nodes[2]
	if field == nil {
		t.Fatal("the content did not tell its tree when first asked")
	}
	r = newTextRange(field, 0, len([]rune(value)))
	t.Cleanup(func() { r.release() })
	return c, tr, r, advance
}

// A client that got a text range once and polls it, asking neither the
// window nor the element again and listening for no event, is a client
// still: the calls of the range keep the latch past the idle timeout,
// those that read nothing of the text as well.
func TestUIATextRangeQueryKeepsLatch(t *testing.T) {
	for _, call := range []struct {
		name string
		ask  func(t *testing.T, r *textRange)
	}{
		{"GetText", func(t *testing.T, r *textRange) { rangeText(t, r) }},
		{"Compare", func(t *testing.T, r *textRange) { rangeSame(t, r, r) }},
	} {
		t.Run(call.name, func(t *testing.T) {
			c, tr, r, advance := keptRange(t, "old")
			advance(accessIdleTimeout + time.Second)
			call.ask(t, r)
			c.frame()
			if !tr.active || slices.Contains(c.events, platform.AccessibilityOff) {
				t.Fatalf("the latch was released though a client had just asked a text range: events %v", c.events)
			}
		})
	}
}

// The first call of a kept text range after the latch was released has
// the content describe its frames again, and reads the text as it is
// now rather than as it was when the latch went.
func TestUIATextRangeQueryReopensLatch(t *testing.T) {
	c, tr, r, advance := keptRange(t, "old")
	if got := rangeText(t, r); got != "old" {
		t.Fatalf("the range read %q before anything changed", got)
	}

	advance(accessIdleTimeout + time.Second)
	c.frame()
	if tr.active || c.access {
		t.Fatal("the idle latch was not released")
	}
	// The user types meanwhile, which no frame tells any more.
	c.tree = fieldTree("new")
	c.frame()

	if got := rangeText(t, r); got != "new" {
		t.Fatalf("the range read %q, the text as it was before the latch was released", got)
	}
	if !tr.active || !c.access {
		t.Fatalf("a text range's query did not reopen the latch: events %v", c.events)
	}
	c.frame()
	if !tr.active {
		t.Fatal("the latch reopened was released by the next frame")
	}
}
