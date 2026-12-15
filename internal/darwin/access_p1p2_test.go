//go:build darwin && !ios

package darwin

import (
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/internal/platform"
)

var (
	accessNoteNamedOnce sync.Once
	accessNoteNamedCall uintptr
	accessNoteNamedHook func(obj id, name string)
)

type accessNoteRecord struct {
	obj  id
	name string
}

func observeAccessNoteNames(t *testing.T, hook func(obj id, name string)) {
	t.Helper()
	loadAccess()
	accessNoteNamedOnce.Do(func() {
		accessNoteNamedCall = purego.NewCallback(func(obj, name uintptr) {
			if accessNoteNamedHook != nil {
				accessNoteNamedHook(id(obj), stringOf(id(name)))
			}
		})
	})
	prev := postAccessNote
	postAccessNote, accessNoteNamedHook = accessNoteNamedCall, hook
	t.Cleanup(func() { postAccessNote, accessNoteNamedHook = prev, nil })
}

func attrNamesOf(obj id) []string {
	var out []string
	for _, item := range arrayItems(send(obj, "accessibilityAttributeNames")) {
		out = append(out, goString(item))
	}
	return out
}

func TestTabListAXTabsAndAXValueAndValueChanged(t *testing.T) {
	s := accessFixture(t)
	var notes []accessNoteRecord
	observeAccessNoteNames(t, func(obj id, name string) {
		notes = append(notes, accessNoteRecord{obj: obj, name: name})
	})

	makeTree := func(active int, label, value string) *platform.AccessTree {
		checked := func(i int) platform.AccessStates {
			if active == i {
				return platform.AccessFocusable | platform.AccessChecked
			}
			return platform.AccessFocusable
		}
		return &platform.AccessTree{
			Nodes: []platform.AccessNode{
				{ID: 1, Parent: -1, Role: platform.RoleTabList, Label: label, Value: value},
				{ID: 2, Parent: 0, Role: platform.RoleTab, Label: "Code", States: checked(1)},
				{ID: 3, Parent: 0, Role: platform.RoleGroup, Label: "Layout"},
				{ID: 4, Parent: 2, Role: platform.RoleTab, Label: "Issues", States: checked(2)},
				// Nested inner tab list must stop collection for outer tab list.
				{ID: 5, Parent: 0, Role: platform.RoleTabList, Label: "Inner"},
				{ID: 6, Parent: 4, Role: platform.RoleTab, Label: "SubTab", States: platform.AccessFocusable | platform.AccessChecked},
				{ID: 7, Parent: 0, Role: platform.RoleTab, Label: "Settings", States: checked(3)},
			},
		}
	}

	s.UpdateAccessibility(makeTree(1, "MainTabs", "ignored"))

	withPool(func() {
		outer := s.elements[1].obj
		tab1 := s.elements[2].obj
		tab2 := s.elements[4].obj
		tab3 := s.elements[7].obj
		inner := s.elements[5].obj
		innerTab := s.elements[6].obj

		names := attrNamesOf(outer)
		if !slices.Contains(names, "AXTabs") || !slices.Contains(names, "AXValue") {
			t.Errorf("RoleTabList missing AXTabs or AXValue in accessibilityAttributeNames: %v", names)
		}

		wantTabs := []id{tab1, tab2, tab3}
		legacyTabs := arrayItems(send(outer, "accessibilityAttributeValue:", uintptr(nsString("AXTabs"))))
		if !slices.Equal(legacyTabs, wantTabs) {
			t.Errorf("legacy AXTabs = %v, want %v", legacyTabs, wantTabs)
		}
		modernTabs := arrayItems(send(outer, "accessibilityTabs"))
		if !slices.Equal(modernTabs, wantTabs) {
			t.Errorf("modern accessibilityTabs = %v, want %v", modernTabs, wantTabs)
		}
		if got := arrayItems(send(inner, "accessibilityAttributeValue:", uintptr(nsString("AXTabs")))); !slices.Equal(got, []id{innerTab}) {
			t.Errorf("inner tablist AXTabs = %v, want [%v]", got, innerTab)
		}

		if got := send(outer, "accessibilityAttributeValue:", uintptr(nsString("AXValue"))); got != tab1 {
			t.Errorf("initial legacy AXValue = %v, want tab1 (%v)", got, tab1)
		}
		if got := send(outer, "accessibilityValue"); got != tab1 {
			t.Errorf("initial modern accessibilityValue = %v, want tab1 (%v)", got, tab1)
		}
		for _, note := range notes {
			if note.obj == outer && note.name == "AXValueChanged" {
				t.Fatalf("fresh RoleTabList unexpectedly posted AXValueChanged")
			}
		}

		// Switch active tab to tab2: must update AXValue and post AXValueChanged.
		notes = nil
		s.UpdateAccessibility(makeTree(2, "MainTabs", "ignored"))
		if got := send(outer, "accessibilityAttributeValue:", uintptr(nsString("AXValue"))); got != tab2 {
			t.Errorf("updated legacy AXValue = %v, want tab2 (%v)", got, tab2)
		}
		if got := send(outer, "accessibilityValue"); got != tab2 {
			t.Errorf("updated modern accessibilityValue = %v, want tab2 (%v)", got, tab2)
		}
		if !slices.Contains(notes, accessNoteRecord{obj: outer, name: "AXValueChanged"}) {
			t.Errorf("expected AXValueChanged on outer tablist, got %+v", notes)
		}

		// Unrelated update (Value/Label change on RoleTabList) must NOT overwrite AXValue back to empty/nil
		// and must NOT post AXValueChanged when activeTab did not change.
		notes = nil
		s.UpdateAccessibility(makeTree(2, "RenamedTabs", "different-value"))
		if got := send(outer, "accessibilityAttributeValue:", uintptr(nsString("AXValue"))); got != tab2 {
			t.Errorf("after unrelated update legacy AXValue = %v, want tab2 (%v)", got, tab2)
		}
		if got := send(outer, "accessibilityValue"); got != tab2 {
			t.Errorf("after unrelated update modern accessibilityValue = %v, want tab2 (%v)", got, tab2)
		}
		if slices.Contains(notes, accessNoteRecord{obj: outer, name: "AXValueChanged"}) {
			t.Errorf("unexpected AXValueChanged on unrelated update: %+v", notes)
		}
		if !slices.Contains(notes, accessNoteRecord{obj: outer, name: "AXTitleChanged"}) {
			t.Errorf("expected AXTitleChanged when tablist label changed: %+v", notes)
		}

		// Clear selection (no checked tab): AXValue becomes 0 and posts AXValueChanged.
		notes = nil
		s.UpdateAccessibility(makeTree(0, "RenamedTabs", "different-value"))
		if got := send(outer, "accessibilityAttributeValue:", uintptr(nsString("AXValue"))); got != 0 {
			t.Errorf("cleared legacy AXValue = %v, want 0", got)
		}
		if got := send(outer, "accessibilityValue"); got != 0 {
			t.Errorf("cleared modern accessibilityValue = %v, want 0", got)
		}
		if !slices.Contains(notes, accessNoteRecord{obj: outer, name: "AXValueChanged"}) {
			t.Errorf("expected AXValueChanged when tab selection cleared, got %+v", notes)
		}
	})
}

func TestSplitterOrientationRangeAndSettable(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			// 1: vertical bar (H >= W), no range (Min==Max==0).
			{ID: 1, Parent: -1, Role: platform.RoleSplitter, Label: "VBarNoRange", Bounds: platform.RectF{X: 100, Y: 0, W: 4, H: 200}, States: platform.AccessFocusable, Actions: platform.ActionFocus},
			// 2: horizontal bar (W > H), explicit range.
			{ID: 2, Parent: -1, Role: platform.RoleSplitter, Label: "HBarRanged", Bounds: platform.RectF{X: 0, Y: 100, W: 200, H: 4}, Min: 40, Max: 360, Now: 150, States: platform.AccessFocusable, Actions: platform.ActionFocus},
			// 3: explicit Vertical overrides horizontal geometry.
			{ID: 3, Parent: -1, Role: platform.RoleSplitter, Label: "OverrideV", Bounds: platform.RectF{X: 0, Y: 0, W: 200, H: 4}, States: platform.AccessVertical},
			// 4: explicit Horizontal overrides vertical geometry.
			{ID: 4, Parent: -1, Role: platform.RoleSplitter, Label: "OverrideH", Bounds: platform.RectF{X: 0, Y: 0, W: 4, H: 200}, States: platform.AccessHorizontal},
			// 5: splitter with ActionSetValue explicitly allowed.
			{ID: 5, Parent: -1, Role: platform.RoleSplitter, Label: "SettableSplitter", Bounds: platform.RectF{X: 0, Y: 0, W: 4, H: 200}, Min: 10, Max: 100, Now: 50, Actions: platform.ActionSetValue},
		},
	})

	withPool(func() {
		orient := func(nid uint64) int {
			return sendInt(s.elements[nid].obj, "accessibilityOrientation")
		}
		if orient(1) != 1 {
			t.Errorf("VBarNoRange orientation = %d, want 1 (Vertical)", orient(1))
		}
		if orient(2) != 2 {
			t.Errorf("HBarRanged orientation = %d, want 2 (Horizontal)", orient(2))
		}
		if orient(3) != 1 {
			t.Errorf("OverrideV orientation = %d, want 1", orient(3))
		}
		if orient(4) != 2 {
			t.Errorf("OverrideH orientation = %d, want 2", orient(4))
		}

		// Rangeless splitter must NOT set MinValue / MaxValue / Value.
		noRange := s.elements[1].obj
		noRangeNames := attrNamesOf(noRange)
		if !slices.Contains(noRangeNames, "AXOrientation") {
			t.Errorf("splitter missing AXOrientation in %v", noRangeNames)
		}
		if got := stringOf(send(noRange, "accessibilityAttributeValue:", uintptr(nsString("AXOrientation")))); got != "AXVerticalOrientation" {
			t.Errorf("rangeless vertical splitter legacy AXOrientation = %q, want AXVerticalOrientation", got)
		}
		if v := send(noRange, "accessibilityMinValue"); v != 0 {
			t.Errorf("rangeless splitter accessibilityMinValue = %v, want 0", v)
		}
		if v := send(noRange, "accessibilityMaxValue"); v != 0 {
			t.Errorf("rangeless splitter accessibilityMaxValue = %v, want 0", v)
		}
		if v := send(noRange, "accessibilityValue"); v != 0 {
			t.Errorf("rangeless splitter accessibilityValue = %v, want 0", v)
		}
		for _, bad := range []string{"AXMinValue", "AXMaxValue", "AXValue"} {
			if slices.Contains(noRangeNames, bad) {
				t.Errorf("rangeless splitter leaked %s in %v", bad, noRangeNames)
			}
		}

		// Ranged splitter reports Min / Max / Now across modern and legacy APIs.
		ranged := s.elements[2].obj
		rangedNames := attrNamesOf(ranged)
		if got := stringOf(send(ranged, "accessibilityAttributeValue:", uintptr(nsString("AXOrientation")))); got != "AXHorizontalOrientation" {
			t.Errorf("ranged horizontal splitter legacy AXOrientation = %q, want AXHorizontalOrientation", got)
		}
		for _, wantAttr := range []string{"AXOrientation", "AXMinValue", "AXMaxValue", "AXValue"} {
			if !slices.Contains(rangedNames, wantAttr) {
				t.Errorf("ranged splitter missing %s in %v", wantAttr, rangedNames)
			}
		}
		if got := stringOf(send(ranged, "accessibilityAttributeValue:", uintptr(nsString("AXMinValue")))); got != "40" {
			t.Errorf("ranged splitter legacy AXMinValue = %q, want 40", got)
		}
		if got := stringOf(send(ranged, "accessibilityAttributeValue:", uintptr(nsString("AXMaxValue")))); got != "360" {
			t.Errorf("ranged splitter legacy AXMaxValue = %q, want 360", got)
		}
		if got := stringOf(send(ranged, "accessibilityAttributeValue:", uintptr(nsString("AXValue")))); got != "150" {
			t.Errorf("ranged splitter legacy AXValue = %q, want 150", got)
		}
		for _, wantAttr := range []string{"AXOrientation", "AXMinValue", "AXMaxValue", "AXValue"} {
			if !slices.Contains(rangedNames, wantAttr) {
				t.Errorf("ranged splitter missing %s in %v", wantAttr, rangedNames)
			}
		}
		if got := goString(send(send(ranged, "accessibilityMinValue"), "description")); got != "40" {
			t.Errorf("ranged splitter min = %q, want 40", got)
		}
		if got := goString(send(send(ranged, "accessibilityMaxValue"), "description")); got != "360" {
			t.Errorf("ranged splitter max = %q, want 360", got)
		}
		if got := goString(send(send(ranged, "accessibilityValue"), "description")); got != "150" {
			t.Errorf("ranged splitter value = %q, want 150", got)
		}

		// AXValue is NOT settable on RoleSplitter unless ActionSetValue is set.
		if sendBool(noRange, "accessibilityIsAttributeSettable:", uintptr(nsString("AXValue"))) {
			t.Error("rangeless splitter unexpectedly reports AXValue settable")
		}
		if sendBool(ranged, "accessibilityIsAttributeSettable:", uintptr(nsString("AXValue"))) {
			t.Error("ranged splitter without ActionSetValue unexpectedly reports AXValue settable")
		}
		if !sendBool(s.elements[5].obj, "accessibilityIsAttributeSettable:", uintptr(nsString("AXValue"))) {
			t.Error("splitter with ActionSetValue should report AXValue settable")
		}

		// No AXPress on splitters without ActionPress.
		actions := arrayItems(send(ranged, "accessibilityActionNames"))
		for _, a := range actions {
			if goString(a) == "AXPress" {
				t.Errorf("splitter unexpectedly exposes AXPress in %v", actions)
			}
		}
	})
}

func TestChangeNotificationsTitleExpandedTreeAndBlurFocus(t *testing.T) {
	s := accessFixture(t)
	var notes []accessNoteRecord
	observeAccessNoteNames(t, func(obj id, name string) {
		notes = append(notes, accessNoteRecord{obj: obj, name: name})
	})

	tree := func(focus uint64, btnLabel string, discExpanded, treeExpanded bool) *platform.AccessTree {
		discStates := platform.AccessFocusable
		if discExpanded {
			discStates |= platform.AccessExpanded
		}
		expBtnStates := platform.AccessFocusable | platform.AccessExpandable
		if discExpanded {
			expBtnStates |= platform.AccessExpanded
		}
		treeStates := platform.AccessFocusable | platform.AccessExpandable
		if treeExpanded {
			treeStates |= platform.AccessExpanded
		}
		return &platform.AccessTree{
			Focus: focus,
			Nodes: []platform.AccessNode{
				{ID: 1, Parent: -1, Role: platform.RoleButton, Label: btnLabel, States: platform.AccessFocusable, Actions: platform.ActionFocus | platform.ActionPress},
				{ID: 2, Parent: -1, Role: platform.RoleDisclosure, Label: "Details", States: discStates, Actions: platform.ActionFocus | platform.ActionPress},
				{ID: 3, Parent: -1, Role: platform.RoleButton, Label: "Menu", States: expBtnStates, Actions: platform.ActionFocus | platform.ActionPress},
				{ID: 4, Parent: -1, Role: platform.RoleTree, Label: "Files"},
				{ID: 5, Parent: 3, Role: platform.RoleTreeItem, Label: "src", States: treeStates, Actions: platform.ActionFocus | platform.ActionExpand},
			},
		}
	}

	s.UpdateAccessibility(tree(1, "Save", false, false))
	btn := s.elements[1].obj
	disc := s.elements[2].obj
	expBtn := s.elements[3].obj
	row := s.elements[5].obj

	if !slices.Contains(notes, accessNoteRecord{obj: btn, name: "AXFocusedUIElementChanged"}) {
		t.Fatalf("initial focus did not post AXFocusedUIElementChanged on btn: %+v", notes)
	}
	for _, unexpected := range []string{"AXTitleChanged", "AXExpandedChanged", "AXRowExpanded", "AXRowCollapsed"} {
		for _, n := range notes {
			if n.name == unexpected {
				t.Fatalf("fresh update unexpectedly posted %s: %+v", unexpected, notes)
			}
		}
	}

	// Title change + expand disclosure, expandable button, and tree row + blur focus to 0.
	notes = nil
	s.UpdateAccessibility(tree(0, "Save As", true, true))
	want := []accessNoteRecord{
		{obj: btn, name: "AXTitleChanged"},
		{obj: disc, name: "AXExpandedChanged"},
		{obj: expBtn, name: "AXExpandedChanged"},
		{obj: row, name: "AXRowExpanded"},
		{obj: s.view, name: "AXFocusedUIElementChanged"},
	}
	for _, w := range want {
		if !slices.Contains(notes, w) {
			t.Errorf("missing notification %+v in %+v", w, notes)
		}
	}
	for _, n := range notes {
		if n.obj == row && n.name == "AXExpandedChanged" {
			t.Errorf("RoleTreeItem should post AXRowExpanded, not AXExpandedChanged: %+v", notes)
		}
	}

	if s.access.Focus != 0 {
		t.Errorf("after blur s.access.Focus = %d, want 0", s.access.Focus)
	}

	// Collapse tree row and disclosures while focus remains 0 (must not re-post blur focus).
	notes = nil
	s.UpdateAccessibility(tree(0, "Save As", false, false))
	for _, w := range []accessNoteRecord{
		{obj: disc, name: "AXExpandedChanged"},
		{obj: expBtn, name: "AXExpandedChanged"},
		{obj: row, name: "AXRowCollapsed"},
	} {
		if !slices.Contains(notes, w) {
			t.Errorf("missing collapse notification %+v in %+v", w, notes)
		}
	}
	if slices.Contains(notes, accessNoteRecord{obj: s.view, name: "AXFocusedUIElementChanged"}) {
		t.Errorf("unchanged focus=0 unexpectedly re-posted blur AXFocusedUIElementChanged: %+v", notes)
	}
}

func TestBlurFocusPostsOnRealSurfaceView(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	load()
	accessClassTestOnce.Do(registerAccessClass)
	if objc.GetClass("MyGoSurfaceView") == 0 {
		registerSurfaceClass()
	}
	prev := theBackend
	b := &Backend{
		byAccess:  map[id]*accessElement{},
		bySurface: map[id]*surface{},
	}
	theBackend = b
	var s *surface
	withPool(func() {
		view := msgInitRect(send(class("MyGoSurfaceView"), "alloc"), sel("initWithFrame:"), NSRect{Size: NSSize{Width: 300, Height: 200}})
		win := msgInitWindow(send(class("NSWindow"), "alloc"), sel("initWithContentRect:styleMask:backing:defer:"), NSRect{Size: NSSize{Width: 300, Height: 200}}, 0, nsBackingStoreBuffered, false)
		send(win, "setReleasedWhenClosed:", 0)
		send(win, "setContentView:", uintptr(view))
		s = &surface{view: view, w: &window{b: b, h: &recordHandler{}, win: win}}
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

	var notes []accessNoteRecord
	observeAccessNoteNames(t, func(obj id, name string) {
		notes = append(notes, accessNoteRecord{obj: obj, name: name})
	})

	s.UpdateAccessibility(&platform.AccessTree{
		Focus: 1,
		Nodes: []platform.AccessNode{
			{ID: 1, Parent: -1, Role: platform.RoleButton, Label: "Btn", States: platform.AccessFocusable, Actions: platform.ActionFocus},
		},
	})
	notes = nil
	s.UpdateAccessibility(&platform.AccessTree{
		Focus: 0,
		Nodes: []platform.AccessNode{
			{ID: 1, Parent: -1, Role: platform.RoleButton, Label: "Btn", States: platform.AccessFocusable, Actions: platform.ActionFocus},
		},
	})
	if !slices.Contains(notes, accessNoteRecord{obj: s.view, name: "AXFocusedUIElementChanged"}) {
		t.Errorf("blur on real surface view did not post AXFocusedUIElementChanged on s.view: %+v", notes)
	}
	withPool(func() {
		if got := send(s.view, "accessibilityFocusedUIElement"); got != s.view {
			t.Errorf("accessibilityFocusedUIElement after blur = %v, want s.view (%v)", got, s.view)
		}
	})
}

func TestScrollAreaAXVisibleChildrenAndAXVisibleRows(t *testing.T) {
	s := accessFixture(t)
	s.UpdateAccessibility(&platform.AccessTree{
		Nodes: []platform.AccessNode{
			// Scroll area covering y=[50, 150).
			{ID: 1, Parent: -1, Role: platform.RoleScroll, Label: "Scroll", Bounds: platform.RectF{X: 0, Y: 50, W: 300, H: 100}},
			{ID: 2, Parent: 0, Role: platform.RoleButton, Label: "VisibleChild", Bounds: platform.RectF{X: 10, Y: 60, W: 100, H: 30}},
			{ID: 3, Parent: 0, Role: platform.RoleButton, Label: "AboveViewport", Bounds: platform.RectF{X: 10, Y: 10, W: 100, H: 30}},
			{ID: 4, Parent: 0, Role: platform.RoleButton, Label: "OffscreenFlagged", Bounds: platform.RectF{X: 10, Y: 80, W: 100, H: 30}, States: platform.AccessOffscreen},
			// Command palette style list inside the scroll area.
			{ID: 5, Parent: 0, Role: platform.RoleList, Label: "Commands", Bounds: platform.RectF{X: 0, Y: 50, W: 300, H: 300}},
			{ID: 6, Parent: 4, Role: platform.RoleListItem, Label: "RowAbove", Bounds: platform.RectF{X: 0, Y: 0, W: 300, H: 30}},
			{ID: 7, Parent: 4, Role: platform.RoleListItem, Label: "RowVisible1", Bounds: platform.RectF{X: 0, Y: 50, W: 300, H: 30}},
			{ID: 8, Parent: 4, Role: platform.RoleListItem, Label: "RowOffscreenFlagged", Bounds: platform.RectF{X: 0, Y: 90, W: 300, H: 30}, States: platform.AccessOffscreen},
			{ID: 9, Parent: 4, Role: platform.RoleListItem, Label: "RowVisible2", Bounds: platform.RectF{X: 0, Y: 120, W: 300, H: 30}},
			{ID: 10, Parent: 4, Role: platform.RoleListItem, Label: "RowBelowEdge", Bounds: platform.RectF{X: 0, Y: 150, W: 300, H: 30}},
			// Standalone table and tree to ensure AXVisibleRows is exposed on tabular/tree roles too.
			{ID: 11, Parent: -1, Role: platform.RoleTable, Label: "Tbl", Bounds: platform.RectF{X: 0, Y: 200, W: 300, H: 100}},
			{ID: 12, Parent: 10, Role: platform.RoleRow, Label: "TblRowVis", Bounds: platform.RectF{X: 0, Y: 200, W: 300, H: 30}},
			{ID: 13, Parent: 10, Role: platform.RoleRow, Label: "TblRowOff", Bounds: platform.RectF{X: 0, Y: 400, W: 300, H: 30}, States: platform.AccessOffscreen},
			{ID: 14, Parent: -1, Role: platform.RoleTree, Label: "Outline", Bounds: platform.RectF{X: 0, Y: 300, W: 300, H: 100}},
			{ID: 15, Parent: 13, Role: platform.RoleTreeItem, Label: "TreeRowVis", Bounds: platform.RectF{X: 0, Y: 300, W: 300, H: 30}},
			{ID: 16, Parent: 13, Role: platform.RoleTreeItem, Label: "TreeRowOff", Bounds: platform.RectF{X: 0, Y: 500, W: 300, H: 30}, States: platform.AccessOffscreen},
		},
	})

	withPool(func() {
		scroll := s.elements[1].obj
		scrollNames := attrNamesOf(scroll)
		if !slices.Contains(scrollNames, "AXVisibleChildren") {
			t.Errorf("RoleScroll missing AXVisibleChildren in %v", scrollNames)
		}
		gotVisibleChildren := arrayItems(send(scroll, "accessibilityAttributeValue:", uintptr(nsString("AXVisibleChildren"))))
		wantVisibleChildren := []id{s.elements[2].obj, s.elements[5].obj}
		if !slices.Equal(gotVisibleChildren, wantVisibleChildren) {
			t.Errorf("AXVisibleChildren = %v, want %v", gotVisibleChildren, wantVisibleChildren)
		}
		if respondsTo(scroll, "accessibilityVisibleChildren") {
			if got := arrayItems(send(scroll, "accessibilityVisibleChildren")); !slices.Equal(got, wantVisibleChildren) {
				t.Errorf("modern accessibilityVisibleChildren = %v, want %v", got, wantVisibleChildren)
			}
		}

		list := s.elements[5].obj
		listNames := attrNamesOf(list)
		if !slices.Contains(listNames, "AXVisibleRows") {
			t.Errorf("RoleList missing AXVisibleRows in %v", listNames)
		}
		gotListRows := arrayItems(send(list, "accessibilityAttributeValue:", uintptr(nsString("AXVisibleRows"))))
		wantListRows := []id{s.elements[7].obj, s.elements[9].obj}
		if !slices.Equal(gotListRows, wantListRows) {
			t.Errorf("list legacy AXVisibleRows = %v, want %v", gotListRows, wantListRows)
		}
		modernListRows := arrayItems(send(list, "accessibilityVisibleRows"))
		if !slices.Equal(modernListRows, wantListRows) {
			t.Errorf("list modern accessibilityVisibleRows = %v, want %v", modernListRows, wantListRows)
		}

		tbl := s.elements[11].obj
		if !slices.Contains(attrNamesOf(tbl), "AXVisibleRows") {
			t.Errorf("RoleTable missing AXVisibleRows")
		}
		if got := arrayItems(send(tbl, "accessibilityAttributeValue:", uintptr(nsString("AXVisibleRows")))); !slices.Equal(got, []id{s.elements[12].obj}) {
			t.Errorf("table AXVisibleRows = %v, want [%v]", got, s.elements[12].obj)
		}

		tree := s.elements[14].obj
		if !slices.Contains(attrNamesOf(tree), "AXVisibleRows") {
			t.Errorf("RoleTree missing AXVisibleRows")
		}
		if got := arrayItems(send(tree, "accessibilityAttributeValue:", uintptr(nsString("AXVisibleRows")))); !slices.Equal(got, []id{s.elements[15].obj}) {
			t.Errorf("tree AXVisibleRows = %v, want [%v]", got, s.elements[15].obj)
		}
	})
}
