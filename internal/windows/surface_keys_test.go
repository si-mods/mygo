//go:build windows && (amd64 || arm64)

package windows

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// actingHandler acts on every key pressed, as a field moving the focus on
// Tab does, and records the text typed.
type actingHandler struct {
	platform.WindowHandler
	typed []string
}

func (h *actingHandler) SurfaceEvent(ev platform.SurfaceEvent) bool {
	switch ev.Kind {
	case platform.KeyPressed:
		if ev.Handled != nil {
			*ev.Handled = true
		}
		return true
	case platform.TextInput:
		h.typed = append(h.typed, ev.Text)
	}
	return false
}

// TestPostedCharacterAfterHandledKey checks that the character of a key a
// handler acted on types nothing, and that one posted once that key is up,
// by a program that types with WM_CHAR alone, does.
func TestPostedCharacterAfterHandledKey(t *testing.T) {
	const vkTab, down, up = 0x09, 0x000F0001, 0xC00F0001
	h := &actingHandler{}
	s := &surface{w: &window{h: h}, capture: true} // capture: no menu to look the key up in
	s.message(0, wmKeyDown, vkTab, down)
	s.message(0, wmChar, 'x', down)
	if len(h.typed) != 0 {
		t.Fatalf("the handled key typed %q", h.typed)
	}
	s.message(0, wmKeyUp, vkTab, up)
	s.message(0, wmChar, 'a', 1)
	s.message(0, wmChar, 'b', 1)
	if want := []string{"a", "b"}; !slices.Equal(h.typed, want) {
		t.Errorf("posted characters typed %q, want %q", h.typed, want)
	}
}
