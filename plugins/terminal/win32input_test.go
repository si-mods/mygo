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

// TestCommandKeysToAConPTY: a console's input record has no bit for Command,
// so on a Mac Command+C without a selection must not type a c into a program
// on Windows, and Command+Home goes as it does elsewhere.
func TestCommandKeysToAConPTY(t *testing.T) {
	loadLib(t)
	defer func(was string) { goos = was }(goos)
	goos = "darwin"
	press := func(output string, k ui.Key) (sent string, took bool) {
		conn := newPipe()
		term, err := New(Options{Conn: conn, ConPTY: func() bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		term.Feed([]byte(output))
		tt := newTester(func() { show(term) }, 400, 200)
		tt.Frame()
		took = term.v.keyDown(ui.KeyEvent{Mods: ui.Super, Key: k})
		term.v.KeyReleased(ui.KeyEvent{Mods: ui.Super, Key: k})
		return conn.take(term), took
	}
	if sent, took := press(win32On, ui.KeyC); sent != "" || took {
		t.Errorf("Command+C sent %q, taken %v", sent, took)
	}
	want, _ := press("", ui.KeyHome)
	if sent, _ := press(win32On, ui.KeyHome); sent != want {
		t.Errorf("Command+Home sent %q, want %q as without the mode", sent, want)
	}
}

// TestMirrorKeepsWin32Input: the other terminal's keys go to the same
// program, so it takes the mode too.
func TestMirrorKeepsWin32Input(t *testing.T) {
	loadLib(t)
	x := newMirrored(t, 20, 4, Options{})
	x.feed("on", win32On)
	if !x.dst.Win32Input() {
		t.Error("the mirror lost the mode")
	}
	x.feed("off", "\x1b[?9001l")
	if x.dst.Win32Input() {
		t.Error("the mirror kept the mode")
	}
}

// TestWindowsKeysToAConPTY: keys that come from Windows messages reach the
// console program as the messages told them, once each, with their releases.
func TestWindowsKeysToAConPTY(t *testing.T) {
	loadLib(t)
	defer func(was string) { goos = was }(goos)
	goos = "windows"
	for _, c := range []struct {
		name string
		ev   ui.KeyEvent
		text string // what the system types after the key
		want string
	}{
		{"a letter", ui.KeyEvent{Key: ui.KeyA, Win32: ui.Win32Key{VirtualKey: 'A', ScanCode: 30, Char: 'a'}}, "a",
			"\x1b[65;30;97;1;0;1_\x1b[65;30;97;0;0;1_"},
		{"Caps Lock on", ui.KeyEvent{Key: ui.KeyA, Win32: ui.Win32Key{VirtualKey: 'A', ScanCode: 30, Char: 'A', CapsLock: true}}, "A",
			"\x1b[65;30;65;1;128;1_\x1b[65;30;65;0;128;1_"},
		{"the keypad's 7", ui.KeyEvent{Key: ui.Key7, Win32: ui.Win32Key{VirtualKey: 0x67, ScanCode: 71, Char: '7', NumLock: true}}, "7",
			"\x1b[103;71;55;1;32;1_\x1b[103;71;55;0;32;1_"},
		{"the keypad's Enter", ui.KeyEvent{Key: ui.KeyEnter, Win32: ui.Win32Key{VirtualKey: 13, ScanCode: 28, Extended: true, Char: '\r'}}, "",
			"\x1b[13;28;13;1;256;1_\x1b[13;28;13;0;256;1_"},
		{"the right Ctrl", ui.KeyEvent{Key: ui.KeyA, Mods: ui.Ctrl, Win32: ui.Win32Key{VirtualKey: 'A', ScanCode: 30, Char: 1, CtrlRight: true}}, "",
			"\x1b[65;30;1;1;4;1_\x1b[65;30;1;0;4;1_"},
		{"AltGr on a German keyboard", ui.KeyEvent{Key: ui.KeyQ, Mods: ui.Ctrl | ui.Alt, Win32: ui.Win32Key{VirtualKey: 'Q', ScanCode: 16, Char: '@', AltRight: true}}, "@",
			"\x1b[81;16;64;1;9;1_\x1b[81;16;64;0;9;1_"},
		{"a German key with no name", ui.KeyEvent{Win32: ui.Win32Key{VirtualKey: 0xE2, ScanCode: 86, Char: '<'}}, "<",
			"\x1b[226;86;60;1;0;1_\x1b[226;86;60;0;0;1_"},
		{"Ctrl+Break", ui.KeyEvent{Mods: ui.Ctrl, Win32: ui.Win32Key{VirtualKey: 3, ScanCode: 70, Extended: true, Char: 3}}, "",
			"\x1b[3;70;3;1;264;1_\x1b[3;70;3;0;264;1_"},
	} {
		t.Run(c.name, func(t *testing.T) {
			conn := newPipe()
			term, err := New(Options{Conn: conn, NoDefaultKeybinds: true})
			if err != nil {
				t.Fatal(err)
			}
			defer term.Close()
			term.Feed([]byte(win32On))
			tt := newTester(func() { show(term) }, 400, 200)
			tt.Frame()
			v := term.v
			v.keyDown(c.ev)
			if c.text != "" {
				v.typed(c.text)
			}
			v.KeyReleased(c.ev)
			if got := conn.take(term); got != c.want {
				t.Errorf("sent %q, want %q", got, c.want)
			}
			// A program that did not ask for records reads the text alone.
			if c.text != "" {
				term.Feed([]byte("\x1b[?9001l"))
				v.keyDown(c.ev)
				v.typed(c.text)
				v.KeyReleased(c.ev)
				if got := conn.take(term); got != c.text {
					t.Errorf("without the mode sent %q, want %q", got, c.text)
				}
			}
		})
	}
}

// TestWindowsModifiersToAConPTY: Ctrl on its own reaches the program, and the
// selection it is held to copy stays.
func TestWindowsModifiersToAConPTY(t *testing.T) {
	loadLib(t)
	conn := newPipe()
	term, err := New(Options{Conn: conn, ConPTY: func() bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte(win32On + "hello"))
	tt := newTester(func() { show(term) }, 400, 200)
	tt.Frame()
	v := term.v
	v.selectAll()
	ctrl := ui.Win32Key{VirtualKey: 17, ScanCode: 29}
	if v.keyDown(ui.KeyEvent{Mods: ui.Ctrl, Win32: ctrl}) {
		t.Error("the view kept Ctrl from the system")
	}
	if !v.selected() {
		t.Error("Ctrl let go of the selection")
	}
	v.KeyReleased(ui.KeyEvent{Win32: ctrl})
	if got, want := conn.take(term), "\x1b[17;29;0;1;8;1_\x1b[17;29;0;0;0;1_"; got != want {
		t.Errorf("Ctrl sent %q, want %q", got, want)
	}
}

// TestWindowsKeysRolledOver: a key let go of after the next is down keeps its
// own record.
func TestWindowsKeysRolledOver(t *testing.T) {
	loadLib(t)
	conn := newPipe()
	term, err := New(Options{Conn: conn, ConPTY: func() bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte(win32On))
	tt := newTester(func() { show(term) }, 400, 200)
	tt.Frame()
	v := term.v
	one := ui.KeyEvent{Key: ui.Key1, Win32: ui.Win32Key{VirtualKey: 0x61, ScanCode: 79, Char: '1', NumLock: true}}
	b := ui.KeyEvent{Key: ui.KeyB, Win32: ui.Win32Key{VirtualKey: 'B', ScanCode: 48, Char: 'b', NumLock: true}}
	v.keyDown(one)
	v.typed("1")
	v.keyDown(b)
	v.KeyReleased(one)
	v.typed("b")
	v.KeyReleased(b)
	want := "\x1b[97;79;49;1;32;1_\x1b[66;48;98;1;32;1_\x1b[97;79;49;0;32;1_\x1b[66;48;98;0;32;1_"
	if got := conn.take(term); got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

// TestTextAfterAltKeysToAConPTY: Alt and a key type no text, so what an input
// method commits next is not taken for theirs.
func TestTextAfterAltKeysToAConPTY(t *testing.T) {
	loadLib(t)
	for name, ev := range map[string]ui.KeyEvent{
		"an unnamed key": {Mods: ui.Alt, Win32: ui.Win32Key{VirtualKey: 0xE2, ScanCode: 86, Char: '<'}},
		"a letter":       {Key: ui.KeyA, Mods: ui.Alt, Win32: ui.Win32Key{VirtualKey: 'A', ScanCode: 30, Char: 'a'}},
	} {
		conn := newPipe()
		term, err := New(Options{Conn: conn, NoDefaultKeybinds: true, ConPTY: func() bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		term.Feed([]byte(win32On))
		tt := newTester(func() { show(term) }, 400, 200)
		tt.Frame()
		term.v.keyDown(ev)
		conn.take(term)
		term.v.typed("你好")
		if got := conn.take(term); got != "你好" {
			t.Errorf("after Alt and %s, the text sent was %q", name, got)
		}
	}
}
