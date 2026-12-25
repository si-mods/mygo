//go:build darwin && !ios

package darwin

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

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

func (c *accessContent) count(kind platform.SurfaceEventKind) (n int) {
	for _, k := range c.events {
		if k == kind {
			n++
		}
	}
	return n
}

// idleFixture returns a surface with its content and a clock to advance,
// with a client of the accessibility API as *client tells, and nothing
// asked yet.
func idleFixture(t *testing.T) (s *surface, c *accessContent, advance func(time.Duration), client *bool) {
	t.Helper()
	s = accessFixture(t)
	c = &accessContent{s: s, tree: accessPair(2)}
	s.w.h = c
	now := time.Unix(1_700_000_000, 0)
	there := false
	prevActive, prevReleased, prevLast, prevNow, prevClients := accessActive.Swap(false), accessReleased.Swap(false), accessLast.Swap(0), accessNow, accessClients
	accessNow = func() time.Time { return now }
	accessClients = func() bool { return there }
	t.Cleanup(func() {
		accessActive.Store(prevActive)
		accessReleased.Store(prevReleased)
		accessLast.Store(prevLast)
		accessNow, accessClients = prevNow, prevClients
	})
	return s, c, func(d time.Duration) { now = now.Add(d) }, &there
}

// A window asked about once, as by a script that quit, stops describing
// its frames once nothing asked for the idle timeout and no client is
// left, and starts again with the next query.
func TestAccessIdleRelease(t *testing.T) {
	s, c, advance, _ := idleFixture(t)
	s.accessRequested() // AppKit asks the view for its children
	if !c.access || s.elements[2] == nil {
		t.Fatal("the first query did not have the content tell its tree")
	}

	// Within the timeout the frames keep describing themselves.
	advance(accessIdleTimeout - time.Second)
	c.frame()
	if !c.access {
		t.Fatal("released before the idle timeout")
	}

	advance(2 * time.Second)
	c.frame()
	if c.access || s.accessOn {
		t.Fatalf("still describing frames %v after the last query with no client left: events %v", accessIdleTimeout+time.Second, c.events)
	}
	// No window starts on its first frame because another was asked
	// about long ago.
	other := &recordHandler{}
	(&surface{w: &window{h: other}}).frameNow(false)
	if slices.Contains(other.events, platform.AccessibilityOn) {
		t.Fatal("another window started describing its frames after the release")
	}
	c.frame()
	c.frame()
	if n := c.count(platform.AccessibilityOff); n != 1 {
		t.Fatalf("AccessibilityOff sent %d times, want once", n)
	}

	// The next query starts it again, with the tree as it is now.
	c.tree = accessPair(7)
	s.accessRequested()
	if !c.access || s.elements[7] == nil || s.elements[2] != nil {
		t.Fatal("a query after the release did not have the content tell its tree anew")
	}
	c.frame()
	if !c.access {
		t.Fatal("released by the frame after the query that started it again")
	}
}

// A client that asked once and then only waits for notifications, as an
// AXObserver's does, keeps getting them however long it asks nothing, and
// for the timeout after it was last found there.
func TestAccessWaitingClientKeepsNotifications(t *testing.T) {
	s, c, advance, client := idleFixture(t)
	*client = true
	s.accessRequested()
	button := s.elements[2].obj
	told := 0
	observeAccessNotes(t, func(obj id) {
		if obj == button {
			told++
		}
	})
	for i := range 10 {
		advance(accessIdleTimeout + time.Second)
		c.tree = accessPair(2)
		c.tree.Nodes[1].Label = strconv.Itoa(i)
		c.frame()
		if told != i+1 {
			t.Fatalf("the client was told of %d changes of %d", told, i+1)
		}
	}

	*client = false
	c.frame()
	if !c.access {
		t.Fatal("released as soon as the client was gone")
	}
	advance(accessIdleTimeout + time.Second)
	c.frame()
	if c.access {
		t.Fatal("still describing frames long after the client was gone")
	}
}

// A client that comes after the release may observe the app alone, and ask
// nothing of the surface: the next frame tells it what changed.
func TestAccessClientAfterReleaseGetsNotifications(t *testing.T) {
	s, c, advance, client := idleFixture(t)
	s.accessRequested()
	button := s.elements[2].obj
	advance(accessIdleTimeout + time.Second)
	c.frame()
	if c.access {
		t.Fatal("the idle latch was not released")
	}
	told := false
	observeAccessNotes(t, func(obj id) { told = told || obj == button })

	*client = true
	c.tree = accessPair(2)
	c.tree.Nodes[1].Label = "Changed"
	s.frameNow(false)
	if !c.access || !told {
		t.Fatalf("describing frames %v, the change told %v", c.access, told)
	}
	c.frame()
	if !c.access {
		t.Fatal("released by the frame after the one that started it again")
	}
}

// Before macOS 27 nothing tells whether a client is left: the frames
// describe themselves for good.
func TestAccessClientsUnknown(t *testing.T) {
	load()
	prev := applicationAccessibilityEnabled
	applicationAccessibilityEnabled = func() uintptr { return 0 }
	t.Cleanup(func() { applicationAccessibilityEnabled = prev })
	if !accessClients() {
		t.Fatal("no client, though nothing tells")
	}
}

// A window describing its frames only because another of the process was
// asked about (frameNow) is not thereby asked about: it stops with it.
func TestAccessIdleReleaseOfWindowNeverAsked(t *testing.T) {
	s, c, advance, _ := idleFixture(t)
	s.accessRequested()
	second := accessFixture(t)
	c2 := &accessContent{s: second, tree: accessPair(3)}
	second.w.h = c2
	second.accessStart() // as its first frame does
	if !c2.access {
		t.Fatal("the second window did not start")
	}
	advance(accessIdleTimeout + time.Second)
	c2.frame()
	c.frame()
	if c2.access || c.access {
		t.Fatalf("still describing frames: first %v, second %v", c.access, c2.access)
	}
}

// A client that kept an element asks it, not the view: that keeps the
// frames describing themselves, and once they stopped starts them again,
// the element answering from the tree as it is now.
func TestAccessElementQuery(t *testing.T) {
	s, c, advance, _ := idleFixture(t)
	s.accessRequested()
	button := s.elements[2].obj

	advance(accessIdleTimeout + time.Second)
	if sendBool(button, "isAccessibilityFocused") {
		t.Fatal("the button has the focus before the content gave it")
	}
	c.frame()
	if !c.access {
		t.Fatalf("released though an element had just been asked: events %v", c.events)
	}

	advance(accessIdleTimeout + time.Second)
	c.frame()
	if c.access {
		t.Fatal("the idle latch was not released")
	}
	// The focus moves to the button meanwhile, which no frame tells.
	focused := accessPair(2)
	focused.Focus = 2
	c.tree = focused
	c.frame()
	if !sendBool(button, "isAccessibilityFocused") {
		t.Fatal("the element answered from the tree as it was before the release")
	}
	if !c.access || !s.accessOn {
		t.Fatal("an element's query did not start the frames describing themselves again")
	}
}

// Clients are asked about once the timeout has passed, not by every frame
// described before it.
func TestAccessIdleAsksForClientsOnlyWhenIdle(t *testing.T) {
	s, c, advance, _ := idleFixture(t)
	asked := 0
	accessClients = func() bool { asked++; return true }
	s.accessRequested()
	for range 3 {
		advance(time.Second)
		c.frame()
	}
	if asked != 0 {
		t.Fatalf("clients were asked about %d times by frames within the idle timeout", asked)
	}
	advance(accessIdleTimeout)
	c.frame()
	if asked == 0 || !c.access {
		t.Fatalf("past the timeout clients were asked about %d times, still describing %v", asked, c.access)
	}
}
