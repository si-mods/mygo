package ui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// TestPresentationalKeepsInteractiveChildren verifies:
// (a) a plain Button("Save") with text + icon has 0 redundant text/icon children;
// (b) a RoleTab containing an inner RoleButton ("Close") exposes both the tab and Close button;
// (c) a RoleButton containing a RoleDisclosure and inner RoleButton exposes those interactive children.
func TestPresentationalKeepsInteractiveChildren(t *testing.T) {
	iconSVG := MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h12v12H2z"/></svg>`))
	closed, toggled, added := 0, 0, 0
	tt := NewTester(func() {
		Column().Children(func() {
			Button("Save")
			ButtonBase().Label("Save with icon").Children(func() {
				Icon(iconSVG)
				Text("Save with icon")
			})
			Row().Role(RoleTabList).Label("Tabs").Children(func() {
				Row().Role(RoleTab).Label("main.go").OnClick(func() {}).Children(func() {
					Text("main.go")
					Button("Close").OnClick(func() { closed++ })
				})
			})
			Row().Role(RoleButton).Label("Project").OnClick(func() {}).Children(func() {
				Row().Children(func() {
					Box().Role(RoleDisclosure).Label("Expand").Focusable().OnClick(func() { toggled++ })
					Text("Project")
					Button("Add").OnClick(func() { added++ })
				})
			})
		})
	}, 500, 300)

	tt.UseScreenReader()
	tree := tt.Access()

	// (a) Plain buttons have 0 children.
	for _, label := range []string{"Save", "Save with icon"} {
		btn := accessNode(t, tree, RoleButton, label)
		for _, n := range tree.Nodes {
			if inside(tree, n, btn.ID) {
				t.Errorf("plain button %q unexpectedly has child %+v", label, n)
			}
		}
	}
	for _, n := range tree.Nodes {
		if n.Role == RoleText {
			t.Errorf("unexpected text node inside presentational controls: %+v", n)
		}
	}

	// (b) RoleTab exposes both itself and its nested Close button.
	tab := accessNode(t, tree, RoleTab, "main.go")
	closeBtn := accessNode(t, tree, RoleButton, "Close")
	if !inside(tree, closeBtn, tab.ID) {
		t.Errorf("Close button is not a child of RoleTab: tab=%+v close=%+v", tab, closeBtn)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: closeBtn.ID, Action: platform.AccessPress})
	if closed != 1 {
		t.Errorf("pressing nested Close button via AX: closed = %d, want 1", closed)
	}

	// (c) RoleButton exposes nested RoleDisclosure and RoleButton children.
	proj := accessNode(t, tree, RoleButton, "Project")
	disc := accessNode(t, tree, RoleDisclosure, "Expand")
	addBtn := accessNode(t, tree, RoleButton, "Add")
	if !inside(tree, disc, proj.ID) {
		t.Errorf("RoleDisclosure is not a child of Project button: proj=%+v disc=%+v", proj, disc)
	}
	if !inside(tree, addBtn, proj.ID) {
		t.Errorf("inner Add button is not a child of Project button: proj=%+v add=%+v", proj, addBtn)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: disc.ID, Action: platform.AccessPress})
	tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: addBtn.ID, Action: platform.AccessPress})
	if toggled != 1 || added != 1 {
		t.Errorf("nested actions: toggled=%d added=%d, want 1, 1", toggled, added)
	}
}

// TestAccessPassThroughFlag verifies PassThrough sets AccessPassThrough on the
// element itself (without affecting its children) and updates dynamically.
func TestAccessPassThroughFlag(t *testing.T) {
	pass := NewSignal(true)
	tt := NewTester(func() {
		Box().Role(RoleGroup).Label("Overlay").PassThrough(pass).Children(func() {
			Button("OK")
		})
	}, 300, 200)

	tree := tt.Access()
	ov := accessNode(t, tree, RoleGroup, "Overlay")
	okBtn := accessNode(t, tree, RoleButton, "OK")
	if ov.States&platform.AccessPassThrough == 0 {
		t.Errorf("PassThrough overlay missing AccessPassThrough: %+v", ov)
	}
	if okBtn.States&platform.AccessPassThrough != 0 {
		t.Errorf("child button unexpectedly has AccessPassThrough: %+v", okBtn)
	}

	pass.Set(false)
	tt.Frame()
	if ov := accessNode(t, tt.Access(), RoleGroup, "Overlay"); ov.States&platform.AccessPassThrough != 0 {
		t.Errorf("PassThrough(false) kept AccessPassThrough: %+v", ov)
	}
}

// TestToastAlertAnnouncesOnce verifies that a RoleAlert toast announces once
// via Alerts (not also politely via Announcements), while a RoleStatus toast
// announces once via Announcements (and not via Alerts).
func TestToastAlertAnnouncesOnce(t *testing.T) {
	t.Run("ToastViewportBase RoleAlert", func(t *testing.T) {
		var c *Context
		tt := NewTester(func() {
			c = Current()
			ToastViewportBase(func(v Element) {}, func(tp ToastParts) {
				if tp.Type == "error" || tp.Title == "Connection failed" {
					tp.Root.Role(RoleAlert)
				}
				Text(tp.Title)
			})
		}, 400, 300)
		tt.UseScreenReader()
		tt.Frame()

		// Custom RoleAlert override (even without Type: "error").
		handle(func() { c.AddToast(Toast{Title: "Connection failed"}) })
		tt.Frame()
		if got := tt.Announcements(); len(got) != 0 {
			t.Errorf("RoleAlert toast posted polite Announcements = %q, want empty", got)
		}
		if got := tt.Alerts(); !slices.Equal(got, []string{"Connection failed"}) {
			t.Errorf("RoleAlert toast Alerts = %q, want [\"Connection failed\"]", got)
		}
		tt.Frame()
		if got := tt.Alerts(); len(got) != 0 {
			t.Errorf("RoleAlert toast repeated Alerts = %q", got)
		}

		// RoleStatus toast announces politely once.
		handle(func() { c.AddToast(Toast{Title: "Copied"}) })
		tt.Frame()
		if got := tt.Announcements(); !slices.Equal(got, []string{"Copied"}) {
			t.Errorf("RoleStatus toast Announcements = %q, want [\"Copied\"]", got)
		}
		if got := tt.Alerts(); len(got) != 0 {
			t.Errorf("RoleStatus toast posted Alerts = %q, want empty", got)
		}
	})

	t.Run("BuiltIn Error Toast", func(t *testing.T) {
		var c *Context
		tt := NewTester(func() {
			c = Current()
			Button("Save")
		}, 400, 300)
		tt.UseScreenReader()
		tt.Frame()

		handle(func() { c.AddToast(Toast{Title: "Upload failed", Type: "error"}) })
		tt.Frame()
		accessNode(t, tt.Access(), RoleAlert, "Upload failed")
		if got := tt.Announcements(); len(got) != 0 {
			t.Errorf("built-in error toast posted Announcements = %q, want empty", got)
		}
		if got := tt.Alerts(); !slices.Equal(got, []string{"Upload failed"}) {
			t.Errorf("built-in error toast Alerts = %q, want [\"Upload failed\"]", got)
		}
	})
}

// TestButtonExpandedFalseIsExpandable verifies that a RoleButton with
// Expanded(false) sets AccessExpandable so macOS/Linux/Windows expose
// its initial collapsed state.
func TestButtonExpandedFalseIsExpandable(t *testing.T) {
	open := NewSignal(false)
	tt := NewTester(func() {
		Column().Children(func() {
			Button("Plain")
			Button("Details").Expanded(open).OnClick(func() { open.Set(!open.Peek()) })
		})
	}, 300, 200)

	plain := accessNode(t, tt.Access(), RoleButton, "Plain")
	if plain.States&(platform.AccessExpandable|platform.AccessExpanded) != 0 {
		t.Errorf("plain button states = %b, want neither Expandable nor Expanded", plain.States)
	}
	details := accessNode(t, tt.Access(), RoleButton, "Details")
	if details.States&platform.AccessExpandable == 0 || details.States&platform.AccessExpanded != 0 {
		t.Errorf("collapsed Details button states = %b, want AccessExpandable only", details.States)
	}
	if info := accessOf(t, tt, RoleButton, "Details"); !info.Expandable || info.Expanded {
		t.Errorf("collapsed Details AccessInfo = %+v, want Expandable=true Expanded=false", info)
	}

	open.Set(true)
	tt.Frame()
	if info := accessOf(t, tt, RoleButton, "Details"); !info.Expandable || !info.Expanded {
		t.Errorf("expanded Details AccessInfo = %+v, want Expandable=true Expanded=true", info)
	}
}

// TestPreferencesDifferentiateAndButtonShapes verifies
// DifferentiateWithoutColor and ShowButtonShapes flow through Preferences,
// Tester.SetPreferences, TesterOptions, and platformPreferences.
func TestPreferencesDifferentiateAndButtonShapes(t *testing.T) {
	var seen Preferences
	draws := 0
	tt := NewTester(func() {
		c := Current()
		Effect(func() { seen = c.Preferences() })
		Box().Style(style.Width(40), style.Height(40)).Draw(func(p *Painter, r Rect) {
			draws++
			_ = p.Preferences()
		})
	}, 200, 100)

	if seen.DifferentiateWithoutColor || seen.ShowButtonShapes {
		t.Fatalf("defaults: %+v, want false", seen)
	}
	before := draws
	tt.SetPreferences(Preferences{DifferentiateWithoutColor: true, ShowButtonShapes: true})
	tt.Frame()
	if !seen.DifferentiateWithoutColor || !seen.ShowButtonShapes {
		t.Errorf("after SetPreferences: %+v", seen)
	}
	if draws <= before {
		t.Errorf("changing accessibility display preferences did not repaint")
	}

	var first Preferences
	NewTesterWith(func() {
		first = Current().Preferences()
	}, 100, 100, TesterOptions{Preferences: Preferences{DifferentiateWithoutColor: true, ShowButtonShapes: true}})
	if !first.DifferentiateWithoutColor || !first.ShowButtonShapes {
		t.Errorf("first frame preferences = %+v", first)
	}

	got := platformPreferences(platform.Preferences{DifferentiateWithoutColor: true, ShowButtonShapes: true})
	if !got.DifferentiateWithoutColor || !got.ShowButtonShapes {
		t.Errorf("platformPreferences = %+v", got)
	}
}
