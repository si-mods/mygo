package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestTerminalAccessibility(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	// Write enough lines to push earlier rows into scrollback.
	for i := range 30 {
		term.Feed(fmt.Appendf(nil, "hist-%02d\r\n", i))
	}
	term.Feed([]byte("hello world\r\nsecond line"))

	tt := newTester(func() { show(term) }, 400, 120)
	tt.UseScreenReader()
	tt.Frame()

	findTerminal := func(t *testing.T, tree *platform.AccessTree, label string) platform.AccessNode {
		t.Helper()
		for _, n := range tree.Nodes {
			if n.Role == platform.RoleTextField && n.Label == label {
				return n
			}
		}
		t.Fatalf("no RoleTextField node labeled %q in %+v", label, tree.Nodes)
		return platform.AccessNode{}
	}

	node := findTerminal(t, tt.Access(), "Terminal")
	if node.States&platform.AccessMultiline == 0 {
		t.Errorf("terminal states = %#x, want AccessMultiline", node.States)
	}
	if node.Actions&platform.ActionSetValue != 0 {
		t.Errorf("terminal actions = %#x, must not set ActionSetValue", node.Actions)
	}
	if node.Actions&platform.ActionFocus == 0 {
		t.Errorf("terminal actions = %#x, want ActionFocus", node.Actions)
	}
	if !strings.Contains(node.Value, "hello world\nsecond line") {
		t.Fatalf("Value = %q, want visible viewport text containing hello world / second line", node.Value)
	}
	// Earliest scrollback row must NOT be dumped into Value at bottom.
	if strings.Contains(node.Value, "hist-00") {
		t.Errorf("Value unexpectedly included scrollback row hist-00: %q", node.Value)
	}

	// Caret placement: cursor sits at end of "second line".
	wantCaret := len([]rune("second line"))
	idx := strings.Index(node.Value, "second line")
	if idx < 0 {
		t.Fatalf("missing second line in %q", node.Value)
	}
	wantPos := len([]rune(node.Value[:idx])) + wantCaret
	if node.SelStart != wantPos || node.SelEnd != wantPos {
		t.Errorf("cursor SelStart=%d SelEnd=%d, want (%d, %d) in %q", node.SelStart, node.SelEnd, wantPos, wantPos, node.Value)
	}

	// LineBoxes must match each visible line index in ascending order and cover rows.
	lines := strings.Split(node.Value, "\n")
	if len(node.LineBoxes) != len(lines) || len(node.LineBoxes) == 0 {
		t.Fatalf("len(LineBoxes) = %d, want %d lines", len(node.LineBoxes), len(lines))
	}
	for i, lb := range node.LineBoxes {
		if lb.Line != i {
			t.Errorf("LineBoxes[%d].Line = %d, want %d", i, lb.Line, i)
		}
		if lb.Bounds.W != node.Bounds.W || lb.Bounds.H <= 0 {
			t.Errorf("LineBoxes[%d].Bounds = %+v, view Bounds = %+v", i, lb.Bounds, node.Bounds)
		}
		if i > 0 && lb.Bounds.Y <= node.LineBoxes[i-1].Bounds.Y {
			t.Errorf("LineBoxes[%d].Bounds.Y (%v) <= previous (%v)", i, lb.Bounds.Y, node.LineBoxes[i-1].Bounds.Y)
		}
	}

	// Active drag selection overrides cursor with rune selection range.
	// Find which viewport row "hello world" sits on.
	vpLines := strings.Split(node.Value, "\n")
	helloRow := -1
	for i, l := range vpLines {
		if l == "hello world" {
			helloRow = i
			break
		}
	}
	if helloRow < 0 {
		t.Fatalf("could not find hello world line in %q", vpLines)
	}
	x0, y0 := cellCenter(term, 1, helloRow)
	tt.Press(x0-2, y0)
	x1, y1 := cellCenter(term, 4, helloRow+1)
	tt.Move(x1+2, y1)
	tt.Release(x1+2, y1)

	node = findTerminal(t, tt.Access(), "Terminal")
	selRunes := []rune(node.Value)
	if node.SelStart >= node.SelEnd || node.SelEnd > len(selRunes) {
		t.Fatalf("invalid selection range [%d,%d] for %d runes", node.SelStart, node.SelEnd, len(selRunes))
	}
	gotSel := string(selRunes[node.SelStart:node.SelEnd])
	wantSel := "ello world\nsecon"
	if gotSel != wantSel {
		t.Errorf("selected rune slice = %q, want %q", gotSel, wantSel)
	}

	// Selection scrolled offscreen falls back cleanly to cursor or (0,0) without panic.
	term.ScrollToRow(0)
	tt.Frame()
	scrolledNode := findTerminal(t, tt.Access(), "Terminal")
	if !strings.Contains(scrolledNode.Value, "hist-00") {
		t.Errorf("after ScrollToRow(0), Value = %q, want hist-00", scrolledNode.Value)
	}
	if scrolledNode.SelStart != scrolledNode.SelEnd || scrolledNode.SelStart != 0 {
		t.Errorf("with selection and cursor offscreen, SelStart=%d SelEnd=%d, want (0, 0)", scrolledNode.SelStart, scrolledNode.SelEnd)
	}

	// Live output updates AX tree under UseScreenReader without manual invalidation.
	term.ScrollToBottom()
	tt.Frame()
	term.mu.Lock()
	term.term.SetSelection(nil)
	term.mu.Unlock()
	term.Feed([]byte("\r\nfresh output 😀"))
	tt.Frame()
	updated := findTerminal(t, tt.Access(), "Terminal")
	if !strings.Contains(updated.Value, "fresh output 😀") {
		t.Errorf("after Feed, Value = %q, missing fresh output", updated.Value)
	}
	// Caret after emoji (1 rune, 4 UTF-8 bytes, 2 UTF-16 units): SelStart/SelEnd are rune offsets.
	uRunes := []rune(updated.Value)
	if updated.SelStart != updated.SelEnd || updated.SelStart <= 0 || uRunes[updated.SelStart-1] != '😀' {
		t.Errorf("caret rune offset %d not right after emoji in %q", updated.SelStart, updated.Value)
	}

	// Custom Label override set by caller after terminal.View(t) is preserved.
	tt2 := newTester(func() {
		View(term).Style(fill).Label("Custom Terminal").Focus()
	}, 400, 120)
	tt2.UseScreenReader()
	tt2.Frame()
	custom := findTerminal(t, tt2.Access(), "Custom Terminal")
	if !strings.Contains(custom.Value, "fresh output 😀") {
		t.Errorf("custom labeled terminal Value = %q", custom.Value)
	}

	// Closed terminal degrades gracefully without panic on AX access reads.
	term.Close()
	tt2.Frame()
	closed := findTerminal(t, tt2.Access(), "Custom Terminal")
	if closed.Value != "" || closed.SelStart != 0 || closed.SelEnd != 0 || len(closed.LineBoxes) != 0 {
		t.Errorf("closed terminal AX node = %+v, want empty value/sel/LineBoxes", closed)
	}
}

func TestTerminalAccessWideCharsAndClampedSelection(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	term.Feed([]byte("a中文b\r\nnext"))
	tt := newTester(func() { show(term) }, 400, 100)
	tt.UseScreenReader()
	tt.Frame()

	// Select across wide CJK chars ("中文") on row 0 via pointer drag.
	x0, y0 := cellCenter(term, 1, 0)
	tt.Press(x0-2, y0)
	x1, y1 := cellCenter(term, 4, 0) // right half (SpacerTail) of '文'
	tt.Move(x1+2, y1)
	tt.Release(x1+2, y1)

	var node platform.AccessNode
	for _, n := range tt.Access().Nodes {
		if n.Role == platform.RoleTextField {
			node = n
			break
		}
	}
	runes := []rune(node.Value)
	if node.SelStart >= node.SelEnd || node.SelEnd > len(runes) {
		t.Fatalf("bad selection [%d,%d] in %q", node.SelStart, node.SelEnd, node.Value)
	}
	if got := string(runes[node.SelStart:node.SelEnd]); got != "中文" {
		t.Errorf("wide char selection = %q, want %q", got, "中文")
	}

	// Clamped multi-row selection with SelectAll across scrollback + viewport.
	for i := range 20 {
		term.Feed(fmt.Appendf(nil, "\r\nmore-%02d", i))
	}
	tt.Frame()
	term.mu.Lock()
	selAll, ok := term.term.SelectAll()
	if !ok {
		term.mu.Unlock()
		t.Fatal("SelectAll failed")
	}
	term.term.SetSelection(&selAll)
	term.mu.Unlock()
	tt.Frame()

	for _, n := range tt.Access().Nodes {
		if n.Role == platform.RoleTextField {
			node = n
			break
		}
	}
	if node.SelStart != 0 || node.SelEnd != len([]rune(node.Value)) {
		t.Errorf("SelectAll clamped to viewport = [%d,%d], want [0,%d] for %q", node.SelStart, node.SelEnd, len([]rune(node.Value)), node.Value)
	}
}
