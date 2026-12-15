package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

func TestPointerOnlySuppressesActionPressKeepingPointerEvents(t *testing.T) {
	paneClicks := 0
	dragEvents := 0
	var dynEl Element

	tt := NewTester(func() {
		Column().Children(func() {
			Box().Role(RoleGroup).Label("Pane").Style(style.Width(120), style.Height(40)).
				OnPointer(func(ev PointerEvent) {
					if ev.Kind == PointerPress {
						paneClicks++
					}
				}).PointerOnly()
			Box().Role(RoleButton).Label("ClickPointerOnly").Style(style.Width(120), style.Height(40)).
				OnClick(func() {}).PointerOnly()
			Box().Role(RoleGroup).Label("Handle").Style(style.Width(120), style.Height(40)).
				OnPointer(func(ev PointerEvent) {
					if ev.Kind == PointerPress {
						dragEvents++
					}
				})
			dynEl = Box().Role(RoleGroup).Label("DynamicPane").Style(style.Width(120), style.Height(40)).
				OnPointer(func(PointerEvent) {})
		})
	}, 300, 260)

	tt.UseScreenReader()
	tt.Frame()

	tree := tt.Access()
	pane := accessNode(t, tree, RoleGroup, "Pane")
	if pane.Actions&platform.ActionPress != 0 {
		t.Errorf("PointerOnly pane unexpectedly exposes ActionPress: %+v", pane)
	}
	clickOnly := accessNode(t, tree, RoleButton, "ClickPointerOnly")
	if clickOnly.Actions&platform.ActionPress != 0 {
		t.Errorf("PointerOnly button unexpectedly exposes ActionPress: %+v", clickOnly)
	}
	handleNode := accessNode(t, tree, RoleGroup, "Handle")
	if handleNode.Actions&platform.ActionPress == 0 {
		t.Errorf("non-PointerOnly handle missing ActionPress: %+v", handleNode)
	}
	dynNode := accessNode(t, tree, RoleGroup, "DynamicPane")
	if dynNode.Actions&platform.ActionPress == 0 {
		t.Errorf("DynamicPane before PointerOnly missing ActionPress: %+v", dynNode)
	}

	if err := tt.Click("Pane"); err != nil {
		t.Fatalf("clicking PointerOnly pane: %v", err)
	}
	if err := tt.Click("Handle"); err != nil {
		t.Fatalf("clicking Handle: %v", err)
	}
	if paneClicks != 1 || dragEvents != 1 {
		t.Errorf("pointer handlers: paneClicks=%d dragEvents=%d, want 1, 1", paneClicks, dragEvents)
	}

	handle(func() { dynEl.PointerOnly() })
	tt.Frame()
	dynNode = accessNode(t, tt.Access(), RoleGroup, "DynamicPane")
	if dynNode.Actions&platform.ActionPress != 0 {
		t.Errorf("DynamicPane after PointerOnly still exposes ActionPress: %+v", dynNode)
	}
}

func TestRoleSplitterNoActionPressAndRanged(t *testing.T) {
	if !RoleSplitter.Ranged() {
		t.Fatal("RoleSplitter.Ranged() = false, want true")
	}

	hSize := NewSignal[float32](140)
	vSize := NewSignal[float32](80)
	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Split(hSize,
				func() { Box().Label("Left").Style(style.Width(style.Fill), style.Height(style.Fill)) },
				func() { Box().Label("Right").Style(style.Width(style.Fill), style.Height(style.Fill)) },
			).Style(style.Width(style.Fill), style.Height(150))
			SplitVertical(vSize,
				func() { Box().Label("Top").Style(style.Width(style.Fill), style.Height(style.Fill)) },
				func() { Box().Label("Bottom").Style(style.Width(style.Fill), style.Height(style.Fill)) },
			).Style(style.Width(style.Fill), style.Height(150))
			Box().Role(RoleSplitter).Label("CustomSplitter").Focusable().
				OnClick(func() {}).OnPointer(func(PointerEvent) {}).
				Style(style.Width(4), style.Height(80))
		})
	}, 400, 400)

	tt.UseScreenReader()
	tt.Frame()

	tree := tt.Access()
	splitters := 0
	for _, n := range tree.Nodes {
		if n.Role != RoleSplitter {
			continue
		}
		splitters++
		if n.Actions&platform.ActionPress != 0 {
			t.Errorf("RoleSplitter %q unexpectedly has ActionPress: %+v", n.Label, n)
		}
	}
	if splitters != 3 {
		t.Fatalf("found %d splitters, want 3", splitters)
	}
	custom := accessNode(t, tree, RoleSplitter, "CustomSplitter")
	if custom.Min != 0 || custom.Max != 0 {
		t.Errorf("CustomSplitter range = (%v..%v), want 0..0", custom.Min, custom.Max)
	}
}

func TestSelectableTextNoActionPressWhileLinksAndClickableKeepPress(t *testing.T) {
	textClicks := 0
	selClickOrder1 := 0
	selClickOrder2 := 0
	undoClicks := 0

	tt := NewTester(func() {
		Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			Text("Read only selectable").Selectable()
			Column().Label("SelectableBox").Selectable().Children(func() {
				Text("Inside selectable box")
			})
			Text("Clickable text").OnClick(func() { textClicks++ })
			Text("Sel then click").Selectable().OnClick(func() { selClickOrder1++ })
			Text("Click then sel").OnClick(func() { selClickOrder2++ }).Selectable()
			Link("Docs", "https://example.com/docs")
			Link("Undo", "").OnClick(func() { undoClicks++ })
			RichText(func() {
				Text("Read ")
				Link("the guide", "https://example.com/guide")
				Text(" now")
			})
		})
	}, 400, 400)

	tt.UseScreenReader()
	tt.Frame()

	tree := tt.Access()

	for _, label := range []string{"Read only selectable", "Inside selectable box", "Read the guide now"} {
		n := accessNode(t, tree, RoleText, label)
		if n.Actions&platform.ActionPress != 0 {
			t.Errorf("read-only/selectable text %q unexpectedly exposes ActionPress: %+v", label, n)
		}
	}

	selBox := accessNode(t, tree, RoleGroup, "SelectableBox")
	if selBox.Actions&platform.ActionPress != 0 {
		t.Errorf("SelectableBox unexpectedly exposes ActionPress: %+v", selBox)
	}

	for _, label := range []string{"Clickable text", "Sel then click", "Click then sel"} {
		n := accessNode(t, tree, RoleText, label)
		if n.Actions&platform.ActionPress == 0 {
			t.Errorf("clickable text %q missing ActionPress: %+v", label, n)
		}
		tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: n.ID, Action: platform.AccessPress})
	}
	if textClicks != 1 || selClickOrder1 != 1 || selClickOrder2 != 1 {
		t.Errorf("text click counts = (%d, %d, %d), want (1, 1, 1)", textClicks, selClickOrder1, selClickOrder2)
	}

	for _, label := range []string{"Docs", "Undo", "the guide"} {
		n := accessNode(t, tree, RoleLink, label)
		if n.Actions&platform.ActionPress == 0 {
			t.Errorf("link %q missing ActionPress: %+v", label, n)
		}
	}
	undo := accessNode(t, tree, RoleLink, "Undo")
	tt.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: undo.ID, Action: platform.AccessPress})
	if undoClicks != 1 {
		t.Errorf("Undo link click count = %d, want 1", undoClicks)
	}

	// Verify mouse drag-selection and copy still work on plain selectable text.
	r := box(t, tt, "Read only selectable")
	tt.Drag(Point{r.X + 1, r.Y + r.H/2}, Point{r.X + r.W, r.Y + r.H/2})
	tt.Key(Cmd, KeyC)
	if got := strings.TrimSpace(copied(tt)); got == "" {
		t.Error("expected selectable read-only text drag + Cmd+C to copy selected text")
	}
}
