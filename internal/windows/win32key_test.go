//go:build windows && (amd64 || arm64)

package windows

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// TestDeadKeyBeforeEnter: an accent that Enter does not combine with is typed
// before it, and is not Enter's character.
func TestDeadKeyBeforeEnter(t *testing.T) {
	for _, tc := range []struct {
		vk      uintptr
		c, want uint16
	}{{0x0D, '~', '\r'}, {0x0D, '\r', '\r'}, {0x0D, '\n', '\n'}, {0x08, '`', 8}, {0x08, 0x7F, 0x7F}, {'E', 'é', 'é'}, {' ', '~', '~'}, {0x26, 0, 0}} {
		if got := keyChar(tc.vk, tc.c); got != tc.want {
			t.Errorf("vk %#x after %q: %q, want %q", tc.vk, rune(tc.c), rune(got), rune(tc.want))
		}
	}
}

// TestWin32Key: a key's message and the one TranslateMessage posts for it tell
// what a console's record has, and the character stays to be typed.
func TestWin32Key(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	getState, setState := user32.NewProc("GetKeyboardState"), user32.NewProc("SetKeyboardState")
	var saved [256]byte
	getState.Call(uintptr(unsafe.Pointer(&saved)))
	defer setState.Call(uintptr(unsafe.Pointer(&saved)))
	// A window that never shows: TranslateMessage posts to the key's window.
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const messageOnly = ^uintptr(2) // HWND_MESSAGE
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, messageOnly, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer procDestroyWindow.Call(hwnd)
	next := func() (m msg, ok bool) {
		r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0, pmRemove)
		return m, r != 0
	}
	const extended = 1 << 24
	for _, tc := range []struct {
		name  string
		vk    uintptr
		flags uintptr
		down  []byte
		locks []byte
		want  platform.Win32Key
	}{
		{"a letter", 'A', 0x1E << 16, nil, nil,
			platform.Win32Key{VirtualKey: 'A', ScanCode: 0x1E, Char: 'a'}},
		{"Shift+Enter", 0x0D, 0x1C << 16, []byte{vkShift}, nil,
			platform.Win32Key{VirtualKey: 0x0D, ScanCode: 0x1C, Char: '\r'}},
		{"the keypad's Enter", 0x0D, 0x1C<<16 | extended, nil, []byte{vkNumLock},
			platform.Win32Key{VirtualKey: 0x0D, ScanCode: 0x1C, Extended: true, Char: '\r', NumLock: true}},
		{"Ctrl+C with the right Ctrl", 'C', 0x2E << 16, []byte{vkControl, vkRControl}, nil,
			platform.Win32Key{VirtualKey: 'C', ScanCode: 0x2E, Char: 3, CtrlRight: true}},
		{"a letter with Caps Lock", 'A', 0x1E << 16, nil, []byte{vkCapital},
			platform.Win32Key{VirtualKey: 'A', ScanCode: 0x1E, Char: 'A', CapsLock: true}},
		{"Ctrl+Break", 0x03, 0x46<<16 | extended, []byte{vkControl, vkLControl}, nil,
			platform.Win32Key{VirtualKey: 0x03, ScanCode: 0x46, Extended: true, Char: 3}},
		{"an arrow", 0x26, 0x48<<16 | extended, nil, nil,
			platform.Win32Key{VirtualKey: 0x26, ScanCode: 0x48, Extended: true}},
	} {
		// Not in a subtest, whose goroutine has a thread, and a queue, of its own.
		var state [256]byte
		for _, vk := range tc.down {
			state[vk] = 0x80
		}
		for _, vk := range tc.locks {
			state[vk] = 1
		}
		setState.Call(uintptr(unsafe.Pointer(&state)))
		s := &surface{hwnd: hwnd}
		// As the message loop gets it: a message made here is not translated.
		postMessage(hwnd, wmKeyDown, tc.vk, 1|tc.flags)
		m, _ := next()
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		if got := s.win32Key(tc.vk, 1|tc.flags, false); got != tc.want {
			t.Errorf("%s pressed: %+v, want %+v", tc.name, got, tc.want)
		}
		if m, ok := next(); ok != (tc.want.Char != 0) || ok && (m.Message != wmChar || uint16(m.WParam) != tc.want.Char) {
			t.Errorf("%s: the character left to type: %+v %v, want %q", tc.name, m, ok, rune(tc.want.Char))
		}
		// WM_KEYUP brings no character: it is the press's.
		if got := s.win32Key(tc.vk, 1|3<<30|tc.flags, true); got != tc.want {
			t.Errorf("%s released: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
