package terminal

import (
	"testing"

	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/ui"
)

const win32On = "\x1b[?9001h"

func newConPTY(t *testing.T, conPTY bool) *Terminal {
	t.Helper()
	loadLib(t)
	term, err := New(Options{Conn: newPipe(), ConPTY: func() bool { return conPTY }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	return term
}

var shiftEnter = KeyEvent{Key: vt.KeyEnter, Mods: ModShift, Unshifted: '\r'}

// The records are what the Windows console itself reports for the keys.
func TestWin32InputRecords(t *testing.T) {
	term := newConPTY(t, true)
	term.Feed([]byte(win32On))
	for _, c := range []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"Shift+Enter", shiftEnter, "\x1b[13;28;13;1;16;1_"},
		{"Ctrl+1", KeyEvent{Key: vt.KeyDigit1, Mods: ModCtrl, Unshifted: '1'}, "\x1b[49;2;0;1;8;1_"},
		{"Ctrl+[", KeyEvent{Key: vt.KeyBracketLeft, Mods: ModCtrl, Unshifted: '['}, "\x1b[219;26;27;1;8;1_"},
		{"Ctrl+Tab", KeyEvent{Key: vt.KeyTab, Mods: ModCtrl, Unshifted: '\t'}, "\x1b[9;15;0;1;8;1_"},
		{"Ctrl+Shift+6", KeyEvent{Key: vt.KeyDigit6, Mods: ModCtrl | ModShift, Unshifted: '6'}, "\x1b[54;7;30;1;24;1_"},
		{"Ctrl+Pause", KeyEvent{Key: vt.KeyPause, Mods: ModCtrl}, "\x1b[3;70;3;1;264;1_"},
		{"up released", KeyEvent{Key: vt.KeyArrowUp, Action: KeyRelease}, "\x1b[38;72;0;0;256;1_"},
	} {
		if got := string(term.EncodeKey(c.ev)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A window that takes its screen from a server's snapshot gets the mode with
// it: ConPTY asks for it once, as the console starts.
func TestWin32InputSurvivesSnapshots(t *testing.T) {
	src := newConPTY(t, true)
	src.Feed([]byte(win32On + "PS> "))
	want := string(src.EncodeKey(shiftEnter))

	replayed := newConPTY(t, true)
	replayed.Feed(append([]byte("\x1bc"), src.Snapshot()...))
	if got := string(replayed.EncodeKey(shiftEnter)); got != want || !replayed.Win32Input() {
		t.Errorf("after the escape sequences: %q, want %q", got, want)
	}

	b, err := src.GhosttySnapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := newConPTY(t, true)
	if err := restored.RestoreGhosttySnapshot(b); err != nil {
		t.Fatal(err)
	}
	if got := string(restored.EncodeKey(shiftEnter)); got != want {
		t.Errorf("after Ghostty's snapshot: %q, want %q", got, want)
	}
}

// The mode alone does not switch the encoding: any program can print it.
func TestWin32InputNeedsAConPTY(t *testing.T) {
	plain, asked := newConPTY(t, false), newConPTY(t, false)
	asked.Feed([]byte(win32On))
	if got, want := string(asked.EncodeKey(shiftEnter)), string(plain.EncodeKey(shiftEnter)); got != want {
		t.Errorf("without a ConPTY: %q, want %q", got, want)
	}
}

// ConPTY keeps the mode for the life of the console, so a program that asks
// for the Kitty keyboard protocol has to win over it.
func TestKittyKeyboardBeforeWin32Input(t *testing.T) {
	term := newConPTY(t, true)
	term.Feed([]byte(win32On + "\x1b[>1u"))
	if got, want := string(term.EncodeKey(shiftEnter)), "\x1b[13;2u"; got != want {
		t.Errorf("Shift+Enter: %q, want %q", got, want)
	}
}

// The view encodes as EncodeKey does.
func TestViewSendsWin32Input(t *testing.T) {
	loadLib(t)
	conn := newPipe()
	term, err := New(Options{Conn: conn, ConPTY: func() bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte(win32On))
	tt := newTester(func() { show(term) }, 400, 200)
	tt.KeyPress(ui.Shift, ui.KeyEnter)
	if got, want := conn.take(term), "\x1b[13;28;13;1;16;1_"; got != want {
		t.Errorf("Shift+Enter: %q, want %q", got, want)
	}
}
