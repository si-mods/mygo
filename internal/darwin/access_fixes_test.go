//go:build darwin && !ios

package darwin

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

type recordHandler struct {
	platform.WindowHandler
	events []platform.SurfaceEventKind
}

func (h *recordHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	h.events = append(h.events, ev.Kind)
	return false
}

func TestSecondarySurfaceEnablesAccessibilityOnFirstFrame(t *testing.T) {
	prev := accessActive.Swap(false)
	t.Cleanup(func() { accessActive.Store(prev) })

	h1, h2 := &recordHandler{}, &recordHandler{}
	s1 := &surface{w: &window{h: h1}}
	s2 := &surface{w: &window{h: h2}}

	// Before any surface is queried, framing does not enable accessibility.
	s1.frameNow(false)
	if slices.Contains(h1.events, platform.AccessibilityOn) {
		t.Fatalf("unexpected AccessibilityOn before query: %v", h1.events)
	}

	// Once assistive technology queries window 1, accessActive becomes true.
	s1.accessRequested()
	if !accessActive.Load() {
		t.Fatal("accessActive not set after accessRequested")
	}

	// Window 2 enables accessibility right before its very first frame.
	s2.frameNow(false)
	want := []platform.SurfaceEventKind{platform.AccessibilityOn, platform.SurfaceFrame}
	if !slices.Equal(h2.events, want) {
		t.Fatalf("window 2 events = %v, want %v", h2.events, want)
	}

	// Subsequent frames do not re-send AccessibilityOn.
	s2.frameNow(false)
	want = append(want, platform.SurfaceFrame)
	if !slices.Equal(h2.events, want) {
		t.Fatalf("window 2 events after second frame = %v, want %v", h2.events, want)
	}
}

func TestAccessAtFrontToBackSkipsOffscreenAndPassThrough(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			// Background button at (10..110, 10..50).
			{ID: 1, Parent: -1, Role: platform.RoleButton, Label: "Behind", Bounds: platform.RectF{X: 10, Y: 10, W: 100, H: 40}},
			// Scroll viewport at (0..300, 60..200) containing a row whose unclipped bounds overlap y=30.
			{ID: 2, Parent: -1, Role: platform.RoleScroll, Bounds: platform.RectF{X: 0, Y: 60, W: 300, H: 140}},
			{ID: 3, Parent: 1, Role: platform.RoleButton, Label: "ScrolledPartial", Bounds: platform.RectF{X: 10, Y: 20, W: 100, H: 60}},
			{ID: 4, Parent: 1, Role: platform.RoleButton, Label: "Offscreen", Bounds: platform.RectF{X: 10, Y: 10, W: 100, H: 40}, States: platform.AccessOffscreen},
			// Pass-through overlay covering the whole window, with a clickable toast button inside.
			{ID: 5, Parent: -1, Role: platform.RoleGroup, Label: "Overlay", Bounds: platform.RectF{X: 0, Y: 0, W: 400, H: 300}, States: platform.AccessPassThrough},
			{ID: 6, Parent: 4, Role: platform.RoleButton, Label: "ToastUndo", Bounds: platform.RectF{X: 200, Y: 200, W: 80, H: 30}},
		},
	})

	// Point (50, 30) is inside Behind, ScrolledPartial (clipped above scroll viewport),
	// Offscreen, and PassThrough Overlay: must hit Behind.
	if got := s.accessAt(50, 30); got != s.elements[1].obj {
		t.Fatalf("accessAt(50, 30) = %v, want Behind (%v)", got, s.elements[1].obj)
	}
	// Point (50, 70) is inside the scroll viewport and ScrolledPartial: must hit ScrolledPartial.
	if got := s.accessAt(50, 70); got != s.elements[3].obj {
		t.Fatalf("accessAt(50, 70) = %v, want ScrolledPartial (%v)", got, s.elements[3].obj)
	}
	// Point (240, 215) is inside ToastUndo inside the PassThrough overlay: must hit ToastUndo.
	if got := s.accessAt(240, 215); got != s.elements[6].obj {
		t.Fatalf("accessAt(240, 215) = %v, want ToastUndo (%v)", got, s.elements[6].obj)
	}
	// Point (350, 250) is only inside PassThrough Overlay: must return 0.
	if got := s.accessAt(350, 250); got != 0 {
		t.Fatalf("accessAt(350, 250) = %v, want 0", got)
	}
}

func TestCollapsedExpandableButtonExposesAXExpandedFalse(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			{ID: 1, Parent: -1, Role: platform.RoleButton, Label: "Plain"},
			{ID: 2, Parent: -1, Role: platform.RoleButton, Label: "Details", States: platform.AccessExpandable},
		},
	})

	withPool(func() {
		plain := s.elements[1].obj
		details := s.elements[2].obj

		plainNames := send(plain, "accessibilityAttributeNames")
		if sendBool(plainNames, "containsObject:", uintptr(nsString("AXExpanded"))) {
			t.Errorf("plain button unexpectedly exposes AXExpanded")
		}

		detailsNames := send(details, "accessibilityAttributeNames")
		if !sendBool(detailsNames, "containsObject:", uintptr(nsString("AXExpanded"))) {
			t.Errorf("collapsed expandable button missing AXExpanded in accessibilityAttributeNames")
		}
		val := send(details, "accessibilityAttributeValue:", uintptr(nsString("AXExpanded")))
		if val == 0 {
			t.Fatalf("collapsed expandable button returned nil for AXExpanded")
		}
		if sendBool(val, "boolValue") {
			t.Errorf("collapsed expandable button AXExpanded = true, want false")
		}

		// Expand it and verify AXExpanded flips to true.
		s.UpdateAccessibility(&platform.AccessTree{
			Nodes: []platform.AccessNode{
				{ID: 1, Parent: -1, Role: platform.RoleButton, Label: "Plain"},
				{ID: 2, Parent: -1, Role: platform.RoleButton, Label: "Details", States: platform.AccessExpandable | platform.AccessExpanded},
			},
		})
		val = send(details, "accessibilityAttributeValue:", uintptr(nsString("AXExpanded")))
		if val == 0 || !sendBool(val, "boolValue") {
			t.Errorf("expanded button AXExpanded = %v (bool=%v), want true", val, val != 0 && sendBool(val, "boolValue"))
		}
	})
}

func TestDarwinPreferencesIncludesAccessibilityDisplayOptions(t *testing.T) {
	load()
	withPool(func() {
		b := &Backend{app: send(class("NSApplication"), "sharedApplication")}
		// Should read DifferentiateWithoutColor and ShowButtonShapes without throwing.
		_ = (theme{b: b}).Preferences()
	})
}
