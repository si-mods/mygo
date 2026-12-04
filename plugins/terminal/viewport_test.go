package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestViewport(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	term.Resize(40, 10)
	for i := range 50 {
		term.Feed(fmt.Appendf(nil, "line %d\r\n", i))
	}
	if got, want := term.Viewport(), (Viewport{Top: 41, Rows: 10, Cols: 40, Total: 51, AtBottom: true}); got != want {
		t.Errorf("Viewport = %+v, want %+v", got, want)
	}
	if row, alt := term.CursorRow(); row != 50 || alt {
		t.Errorf("CursorRow = %d, %v", row, alt)
	}

	term.ScrollToRow(5)
	if v := term.Viewport(); v.Top != 5 || v.AtBottom {
		t.Errorf("after ScrollToRow(5): %+v", v)
	}
	if s := term.RowText(0); !strings.HasPrefix(s, "line 5") {
		t.Errorf("RowText(0) = %q", s)
	}
	term.ScrollToRow(1000)
	if v := term.Viewport(); v.Top != 41 {
		t.Errorf("past the last row: %+v", v)
	}
	term.ScrollToRow(-3)
	if v := term.Viewport(); v.Top != 0 {
		t.Errorf("before the first row: %+v", v)
	}
	term.ScrollToBottom()
	if v := term.Viewport(); !v.AtBottom {
		t.Errorf("after ScrollToBottom: %+v", v)
	}

	// A full-screen program's screen has its own rows, and stays put.
	term.ScrollToRow(5)
	term.Feed([]byte("\x1b[?1049h\x1b[3;1H"))
	if v := term.Viewport(); !v.Alt {
		t.Errorf("on the alternate screen: %+v", v)
	}
	if row, alt := term.CursorRow(); row != 2 || !alt {
		t.Errorf("CursorRow on the alternate screen = %d, %v", row, alt)
	}
	before := term.Viewport()
	term.ScrollToRow(1)
	if v := term.Viewport(); v != before {
		t.Errorf("ScrollToRow moved the alternate screen: %+v, was %+v", v, before)
	}

	term.Close()
	if v := term.Viewport(); v != (Viewport{}) {
		t.Errorf("closed: %+v", v)
	}
	term.ScrollToRow(1)
	term.ScrollToBottom()
	if s := term.RowText(0); s != "" {
		t.Errorf("closed: RowText = %q", s)
	}
	if row, alt := term.CursorRow(); row != 0 || alt {
		t.Errorf("closed: CursorRow = %d, %v", row, alt)
	}
}

func TestRowMetrics(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if _, _, ok := term.RowMetrics(); ok {
		t.Error("RowMetrics: ok before a view drew it")
	}
	newTester(func() { View(term).Style(style.Width(style.Fill), style.Height(style.Fill)).AutoFocus() }, 400, 200)
	h, top, ok := term.RowMetrics()
	if !ok || h <= 0 || top < 0 {
		t.Errorf("RowMetrics = %v, %v, %v", h, top, ok)
	}
	// What the view draws its rows at: the row under a point is the one the
	// metrics say.
	term.mu.Lock()
	v := term.v
	_, row := v.cellAt(0, top+h*2.5)
	term.mu.Unlock()
	if row != 2 {
		t.Errorf("a point in the third row is in row %d", row)
	}
}

// A terminal sized by its server (Options.ResizeByConn) can have a screen
// taller than the view that shows it, as a session's does when another
// machine's window is larger. The view draws the rows around the cursor:
// where the cursor is, which a program with output at the top of a screen
// of its own keeps high, and the screen's last rows when it is at the
// bottom, where the prompts programs draw are. The rows above them stay
// out of sight.
func TestViewShowsTheRowsAroundTheCursorOfATallerScreen(t *testing.T) {
	loadLib(t)
	// A Conn told the size the view fits, which does not resize the screen.
	sizes := make(chan [2]int, 16)
	term, err := New(Options{Conn: sizedPipe{newPipe(), sizes}, ResizeByConn: true, Theme: LightTheme()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	const cols, screenRows = 20, 40
	term.Resize(cols, screenRows)
	tt := newTester(func() { View(term).Style(fill) }, 300, 200)
	tt.Frame()
	v := term.v
	if v.rows >= screenRows {
		t.Fatalf("the view shows %d rows of the screen's %d: it fits", v.rows, screenRows)
	}
	img := tt.Image()
	bg := img.RGBAAt(v.ox+v.cellW/2, v.oy+2)
	// ink reports whether the view's row has anything but the background.
	ink := func(row int) bool {
		y := v.oy + row*v.cellH
		for x := range v.cellW * cols {
			for dy := range v.cellH {
				if tt.Image().RGBAAt(v.ox+x, y+dy) != bg {
					return true
				}
			}
		}
		return false
	}

	// The cursor at the screen's top, the output a shell wrote there: the
	// view starts at the screen's own first row.
	term.Feed([]byte("\x1b[1;1HTOP"))
	tt.Frame()
	if v.top != 0 {
		t.Errorf("the cursor at the top, the view starts at row %d, want 0", v.top)
	}
	if !ink(0) {
		t.Error("the view's first row is empty: it drew below the cursor")
	}

	// The cursor at the screen's last row: the view ends with it.
	term.Feed([]byte("\x1b[40;1HBOTTOM"))
	tt.Frame()
	if want := screenRows - v.rows; v.top != want {
		t.Errorf("the cursor at the bottom, the view starts at row %d, want %d", v.top, want)
	}
	if ink(0) {
		t.Error("the view's first row shows ink: it drew the top of the screen")
	}
	if !ink(v.rows - 1) {
		t.Error("the view's last row is empty: the bottom of the screen is out of sight")
	}

	// The pointer maps to the rows the view shows: the view's last row is
	// the screen's last, with the cursor there.
	if _, row := v.cellAt(v.size[0]/2, v.size[1]-float32(v.cellH)/2); row != screenRows-1 {
		t.Errorf("the view's last row is the screen's %d, want %d", row, screenRows-1)
	}
}
