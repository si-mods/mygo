//go:build darwin && !ios

package darwin

import (
	"runtime"
	"slices"
	"testing"

	"github.com/ebitengine/purego/objc"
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

type coldStartAXHandler struct {
	platform.WindowHandler
	s    *surface
	tree *platform.AccessTree
}

func (h *coldStartAXHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	if ev.Kind == platform.AccessibilityOn {
		h.s.UpdateAccessibility(h.tree)
	}
	return false
}

// TestColdStartFirstAXQueryReturnsPopulatedElements verifies P0-1 on the real
// MyGoSurfaceView ObjC methods: the very first accessibilityChildren,
// accessibilityFocusedUIElement, and accessibilityHitTest: queries trigger
// AccessibilityOn and read back the synchronously updated elements/focus.
func TestColdStartFirstAXQueryReturnsPopulatedElements(t *testing.T) {
	load()
	accessClassTestOnce.Do(registerAccessClass)
	if objc.GetClass("MyGoSurfaceView") == 0 {
		registerSurfaceClass()
	}

	makeColdSurface := func(t *testing.T) *surface {
		t.Helper()
		runtime.LockOSThread()
		t.Cleanup(runtime.UnlockOSThread)
		prev := theBackend
		b := &Backend{
			byAccess:  map[id]*accessElement{},
			bySurface: map[id]*surface{},
		}
		theBackend = b
		h := &coldStartAXHandler{
			tree: &platform.AccessTree{
				Focus: 2,
				Nodes: []platform.AccessNode{
					{ID: 1, Parent: -1, Role: platform.RoleGroup, Label: "Root", Bounds: platform.RectF{X: 0, Y: 0, W: 400, H: 300}},
					{ID: 2, Parent: 0, Role: platform.RoleButton, Label: "First", Bounds: platform.RectF{X: 10, Y: 10, W: 100, H: 40}, Actions: platform.ActionFocus | platform.ActionPress},
				},
			},
		}
		var s *surface
		withPool(func() {
			view := msgInitRect(send(class("MyGoSurfaceView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 400, Height: 300}})
			win := msgInitWindow(send(class("NSWindow"), "alloc"), sel("initWithContentRect:styleMask:backing:defer:"), NSRect{Size: NSSize{Width: 400, Height: 300}}, 0, nsBackingStoreBuffered, false)
			send(win, "setReleasedWhenClosed:", 0)
			send(win, "setContentView:", uintptr(view))
			s = &surface{view: view, w: &window{b: b, h: h, win: win}}
			h.s = s
			b.bySurface[view] = s
		})
		t.Cleanup(func() {
			withPool(func() {
				s.w.closed = true
				s.destroyAccess()
				delete(b.bySurface, s.view)
				send(s.w.win, "close")
				release(s.w.win)
				release(s.view)
			})
			theBackend = prev
		})
		return s
	}

	t.Run("accessibilityChildren", func(t *testing.T) {
		s := makeColdSurface(t)
		withPool(func() {
			kids := arrayItems(send(s.view, "accessibilityChildren"))
			if len(kids) != 1 || s.elements[1] == nil || kids[0] != s.elements[1].obj {
				t.Fatalf("first accessibilityChildren = %v (elements=%d), want [%v]", kids, len(s.elements), s.elements[1])
			}
		})
	})

	t.Run("accessibilityFocusedUIElement", func(t *testing.T) {
		s := makeColdSurface(t)
		withPool(func() {
			got := send(s.view, "accessibilityFocusedUIElement")
			if s.elements[2] == nil || got != s.elements[2].obj {
				t.Fatalf("first accessibilityFocusedUIElement = %v, want %v", got, s.elements[2])
			}
		})
	})

	t.Run("accessibilityHitTest", func(t *testing.T) {
		s := makeColdSurface(t)
		withPool(func() {
			// Screen point corresponding to view point (30, 30) on the window.
			inWin := msgConvertRectView(s.view, sel("convertRect:toView:"), NSRect{Origin: NSPoint{X: 30, Y: 30}, Size: NSSize{Width: 1, Height: 1}}, 0)
			onScreen := msgRectToRect(s.w.win, sel("convertRectToScreen:"), inWin)
			got := objc.Send[id](s.view, sel("accessibilityHitTest:"), onScreen.Origin)
			if s.elements[2] == nil || got != s.elements[2].obj {
				t.Fatalf("first accessibilityHitTest = %v, want button %v (elements=%d)", got, s.elements[2], len(s.elements))
			}
		})
	})
}

// TestAccessAttributeSettabilityAndSelectors verifies P0-6 on real AppKit
// MyGoAccessibilityElement instances: AXValue/AXFocused/AXDisclosing
// settability and gating of text-only and placeholder selectors.
func TestAccessAttributeSettabilityAndSelectors(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			{ID: 1, Parent: -1, Role: platform.RoleGroup, Label: "Panel"},
			{ID: 2, Parent: 0, Role: platform.RoleText, Label: "Hello"},
			{ID: 3, Parent: 0, Role: platform.RoleButton, Label: "ClickOnly", Actions: platform.ActionPress},
			{ID: 4, Parent: 0, Role: platform.RoleButton, Label: "FocusableBtn", States: platform.AccessFocusable, Actions: platform.ActionPress | platform.ActionFocus},
			{ID: 5, Parent: 0, Role: platform.RoleButton, Label: "DisabledBtn", States: platform.AccessDisabled | platform.AccessFocusable, Actions: platform.ActionFocus},
			{ID: 6, Parent: 0, Role: platform.RoleTextField, Label: "Edit", Value: "abc", Placeholder: "Enter", States: platform.AccessFocusable, Actions: platform.ActionFocus | platform.ActionSetValue},
			{ID: 7, Parent: 0, Role: platform.RoleTextField, Label: "ReadOnlyEdit", Value: "ro", States: platform.AccessFocusable | platform.AccessReadOnly, Actions: platform.ActionFocus},
			{ID: 8, Parent: 0, Role: platform.RoleTextField, Label: "Terminal", Value: "prompt", States: platform.AccessFocusable | platform.AccessMultiline, Actions: platform.ActionFocus | platform.ActionPress},
			{ID: 9, Parent: 0, Role: platform.RoleSlider, Label: "Vol", Min: 0, Max: 10, Now: 5, States: platform.AccessFocusable, Actions: platform.ActionFocus | platform.ActionIncrement | platform.ActionDecrement},
			{ID: 10, Parent: 0, Role: platform.RoleCheckBox, Label: "Opt", States: platform.AccessFocusable, Actions: platform.ActionFocus | platform.ActionPress},
			{ID: 11, Parent: 0, Role: platform.RoleTreeItem, Label: "Leaf", States: platform.AccessFocusable, Actions: platform.ActionFocus},
			{ID: 12, Parent: 0, Role: platform.RoleTreeItem, Label: "Branch", States: platform.AccessFocusable | platform.AccessExpandable, Actions: platform.ActionFocus | platform.ActionExpand},
		},
	})

	withPool(func() {
		settable := func(nid uint64, attr string) bool {
			return sendBool(s.elements[nid].obj, "accessibilityIsAttributeSettable:", uintptr(nsString(attr)))
		}

		// AXValue settability: ONLY editable textual controls (ID 6), never
		// groups, static text, buttons, sliders, checkboxes, read-only fields, or terminals.
		for _, nid := range []uint64{1, 2, 3, 4, 5, 7, 8, 9, 10, 11, 12} {
			if settable(nid, "AXValue") {
				t.Errorf("node %d (%v) unexpectedly reports AXValue settable", nid, s.elements[nid].node.Role)
			}
		}
		if !settable(6, "AXValue") || !settable(6, "AXSelectedText") {
			t.Errorf("editable text field (node 6) should report AXValue and AXSelectedText settable")
		}
		if settable(7, "AXSelectedText") || settable(8, "AXSelectedText") {
			t.Errorf("non-ActionSetValue text fields should not report AXSelectedText settable")
		}

		// AXFocused settability: strictly matches ActionFocus.
		for _, tc := range []struct {
			id   uint64
			want bool
		}{
			{1, false}, {2, false}, {3, false},
			{4, true}, {5, true}, {6, true}, {7, true}, {8, true}, {9, true}, {10, true},
		} {
			if got := settable(tc.id, "AXFocused"); got != tc.want {
				t.Errorf("node %d AXFocused settable = %v, want %v", tc.id, got, tc.want)
			}
		}

		// AXDisclosing settability: RoleTreeItem with ActionExpand only.
		if settable(11, "AXDisclosing") {
			t.Error("leaf RoleTreeItem unexpectedly reports AXDisclosing settable")
		}
		if !settable(12, "AXDisclosing") {
			t.Error("expandable RoleTreeItem should report AXDisclosing settable")
		}
		if settable(4, "AXDisclosing") {
			t.Error("RoleButton unexpectedly reports AXDisclosing settable")
		}

		// Text-only selectors must be allowed only on textual elements, and
		// accessibilityPlaceholderValue only when Placeholder != "".
		textSelectors := []string{
			"accessibilityInsertionPointLineNumber",
			"accessibilityVisibleCharacterRange",
			"accessibilityNumberOfCharacters",
			"accessibilitySelectedText",
			"accessibilitySelectedTextRange",
			"accessibilityStringForRange:",
			"accessibilityAttributedStringForRange:",
			"accessibilityLineForIndex:",
			"accessibilityRangeForLine:",
			"accessibilityFrameForRange:",
			"setAccessibilitySelectedTextRange:",
		}
		attrNames := func(nid uint64) []string {
			var out []string
			for _, item := range arrayItems(send(s.elements[nid].obj, "accessibilityAttributeNames")) {
				out = append(out, goString(item))
			}
			return out
		}
		for _, nid := range []uint64{1, 2, 3, 4, 5, 9, 10, 11, 12} {
			obj := s.elements[nid].obj
			names := attrNames(nid)
			for _, bad := range []string{"AXInsertionPointLineNumber", "AXVisibleCharacterRange", "AXPlaceholderValue", "AXNumberOfCharacters", "AXSelectedTextRange"} {
				if slices.Contains(names, bad) {
					t.Errorf("node %d (%v) leaked %s in accessibilityAttributeNames %v", nid, s.elements[nid].node.Role, bad, names)
				}
			}
			for _, sname := range textSelectors {
				if sendBool(obj, "isAccessibilitySelectorAllowed:", uintptr(sel(sname))) {
					t.Errorf("node %d (%v) unexpectedly allows %s", nid, s.elements[nid].node.Role, sname)
				}
			}
			if sendBool(obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityPlaceholderValue"))) {
				t.Errorf("node %d (%v) unexpectedly allows accessibilityPlaceholderValue", nid, s.elements[nid].node.Role)
			}
			if sendBool(obj, "isAccessibilitySelectorAllowed:", uintptr(sel("setAccessibilityValue:"))) {
				t.Errorf("node %d (%v) unexpectedly allows setAccessibilityValue:", nid, s.elements[nid].node.Role)
			}
		}

		// Editable text field (6) and terminal text area (8) allow text-only selectors;
		// only node 6 (Placeholder="Enter") allows accessibilityPlaceholderValue;
		// only node 6 (ActionSetValue) allows setAccessibilityValue:/setAccessibilitySelectedText:.
		for _, sname := range textSelectors {
			for _, nid := range []uint64{6, 7, 8} {
				if !sendBool(s.elements[nid].obj, "isAccessibilitySelectorAllowed:", uintptr(sel(sname))) {
					t.Errorf("textual node %d missing allowed selector %s", nid, sname)
				}
			}
		}
		if !sendBool(s.elements[6].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityPlaceholderValue"))) {
			t.Error("text field with placeholder should allow accessibilityPlaceholderValue")
		}
		for _, nid := range []uint64{7, 8} {
			if sendBool(s.elements[nid].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("accessibilityPlaceholderValue"))) {
				t.Errorf("textual node %d without placeholder should not allow accessibilityPlaceholderValue", nid)
			}
		}
		if !sendBool(s.elements[6].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("setAccessibilityValue:"))) ||
			!sendBool(s.elements[6].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("setAccessibilitySelectedText:"))) {
			t.Error("editable text field (6) should allow setAccessibilityValue: and setAccessibilitySelectedText:")
		}
		for _, nid := range []uint64{7, 8} {
			if sendBool(s.elements[nid].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("setAccessibilityValue:"))) ||
				sendBool(s.elements[nid].obj, "isAccessibilitySelectorAllowed:", uintptr(sel("setAccessibilitySelectedText:"))) {
				t.Errorf("non-ActionSetValue node %d should not allow setAccessibilityValue:/setAccessibilitySelectedText:", nid)
			}
		}
	})
}

// TestRadioCheckedSetsAXValueOne verifies P0-7 on darwin: RoleRadio with
// AccessChecked sets AXRole=AXRadioButton and AXValue=1 (0 when unchecked).
func TestRadioCheckedSetsAXValueOne(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			{ID: 1, Parent: -1, Role: platform.RoleRadio, Label: "Chosen", States: platform.AccessFocusable | platform.AccessChecked},
			{ID: 2, Parent: -1, Role: platform.RoleRadio, Label: "Other", States: platform.AccessFocusable},
		},
	})
	withPool(func() {
		role := goString(send(s.elements[1].obj, "accessibilityRole"))
		val1 := goString(send(send(s.elements[1].obj, "accessibilityValue"), "description"))
		val2 := goString(send(send(s.elements[2].obj, "accessibilityValue"), "description"))
		if role != "AXRadioButton" || val1 != "1" || val2 != "0" {
			t.Fatalf("radio role=%q val1=%q val2=%q, want AXRadioButton / 1 / 0", role, val1, val2)
		}
	})
}
