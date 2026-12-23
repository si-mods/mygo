package vt

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal/internal/library"
)

// loadLib loads the libghostty-vt of the terminal plugin, which it
// downloads into the user's cache when missing, or the one
// $MYGO_GHOSTTY_VT names; -short skips the tests then.
func loadLib(t *testing.T) {
	t.Helper()
	if testing.Short() && os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("downloads libghostty-vt")
	}
	manifest, err := os.ReadFile("../../mygo-plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	path, err := library.Find(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := Load(path); err != nil {
		t.Fatal(err)
	}
}

func rowText(r *RenderState) []string {
	var rows []string
	r.Rows()
	for r.NextRow() {
		var b strings.Builder
		for _, c := range r.RowCells() {
			if c.Codepoint == 0 {
				b.WriteByte(' ')
			} else if c.Wide != SpacerTail {
				b.WriteRune(c.Codepoint)
			}
		}
		rows = append(rows, strings.TrimRight(b.String(), " "))
	}
	return rows
}

func TestTerminal(t *testing.T) {
	loadLib(t)
	var replies []string
	var titled bool
	term, err := NewTerminal(20, 5, Effects{
		WritePTY:     func(p []byte) { replies = append(replies, string(p)) },
		TitleChanged: func() { titled = true },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	term.Write([]byte("Hello, \x1b[1;32mworld\x1b[0m!\r\nsecond line\x1b]2;the title\x07\x1b[6n"))
	if want := []string{"\x1b[2;12R"}; strings.Join(replies, "") != want[0] {
		t.Errorf("replies = %q, want %q", replies, want)
	}
	if !titled || term.Title() != "the title" {
		t.Errorf("title = %q (changed %v)", term.Title(), titled)
	}
	r, err := NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Free()
	if err := r.Update(term); err != nil {
		t.Fatal(err)
	}
	if cols, rows := r.Size(); cols != 20 || rows != 5 {
		t.Errorf("size = %d×%d", cols, rows)
	}
	if got := rowText(r); got[0] != "Hello, world!" || got[1] != "second line" {
		t.Errorf("rows = %q", got)
	}
	r.Rows()
	r.NextRow()
	cells := r.RowCells()
	if cells[7].Style == 0 {
		t.Fatal("w has the default style")
	}
	s := r.CellStyle(7)
	if !s.Bold || s.FG != (Color{Kind: 1, Index: 2}) {
		t.Errorf("style of w = %+v", s)
	}
	if got := term.Text(); got != "Hello, world!\nsecond line" {
		t.Errorf("text = %q", got)
	}
	if c := r.Cursor(); !c.InView || c.X != 11 || c.Y != 1 {
		t.Errorf("cursor = %+v", c)
	}
}

func TestWideAndGraphemes(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(10, 2, Effects{})
	defer term.Free()
	term.Write([]byte("\x1b[?2027h世👍🏽"))
	r, _ := NewRenderState()
	defer r.Free()
	r.Update(term)
	r.Rows()
	r.NextRow()
	cells := r.RowCells()
	if cells[0].Codepoint != '世' || cells[0].Wide != WideChar || cells[1].Wide != SpacerTail {
		t.Errorf("cells = %+v", cells[:2])
	}
	if !cells[2].Grapheme {
		t.Fatalf("cell 2 = %+v", cells[2])
	}
	if got := string(r.CellGraphemes(2, nil)); got != "👍🏽" {
		t.Errorf("graphemes = %q", got)
	}
}

// The rows of a shell's prompt (OSC 133): where it starts, and those its
// input wraps onto, which the terminal and a render state tell alike.
func TestRowPrompt(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(10, 5, Effects{})
	defer term.Free()
	term.Write([]byte("out\r\n\x1b]133;A\a$ \x1b]133;B\aecho hello world"))
	want := []struct {
		prompt RowPrompt
		wrap   bool
	}{{NoPrompt, false}, {PromptStart, true}, {PromptContinuation, false}, {NoPrompt, false}}
	r, _ := NewRenderState()
	defer r.Free()
	r.Update(term)
	r.Rows()
	for y, w := range want {
		r.NextRow()
		if p, wrap := term.Row(y); p != w.prompt || wrap != w.wrap {
			t.Errorf("row %d is %d, wrapping %v; want %d, %v", y, p, wrap, w.prompt, w.wrap)
		}
		if p := r.RowPrompt(); p != w.prompt {
			t.Errorf("render state's row %d is %d, want %d", y, p, w.prompt)
		}
	}
	if p, _ := term.Row(99); p != NoPrompt {
		t.Errorf("row 99 is %d", p)
	}
}

func TestEncoders(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(80, 24, Effects{})
	defer term.Free()
	k, err := NewKeyEncoder()
	if err != nil {
		t.Fatal(err)
	}
	defer k.Free()
	k.Sync(term, false, false)
	for _, c := range []struct {
		ev   KeyEvent
		want string
	}{
		{KeyEvent{Action: KeyPress, Key: KeyEnter}, "\r"},
		{KeyEvent{Action: KeyPress, Key: KeyC, Mods: ModCtrl, Unshifted: 'c'}, "\x03"},
		{KeyEvent{Action: KeyPress, Key: KeyArrowUp}, "\x1b[A"},
		{KeyEvent{Action: KeyPress, Key: KeyA, Text: "a", Unshifted: 'a'}, "a"},
		{KeyEvent{Action: KeyPress, Key: KeyA, Mods: ModShift, Consumed: ModShift, Text: "A", Unshifted: 'a'}, "A"},
		{KeyEvent{Action: KeyRelease, Key: KeyA, Unshifted: 'a'}, ""},
		{KeyEvent{Action: KeyPress, Key: KeyEscape}, "\x1b"},
		{KeyEvent{Action: KeyPress, Key: KeyF1}, "\x1bOP"},
	} {
		if got := string(k.Encode(c.ev)); got != c.want {
			t.Errorf("Encode(%+v) = %q, want %q", c.ev, got, c.want)
		}
	}
	term.Write([]byte("\x1b[?1h"))
	k.Sync(term, false, false)
	if got := string(k.Encode(KeyEvent{Action: KeyPress, Key: KeyArrowUp})); got != "\x1bOA" {
		t.Errorf("up in cursor key mode = %q", got)
	}

	m, err := NewMouseEncoder()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Free()
	m.Sync(term, 800, 480, 10, 20, 0, 0, false)
	if got := m.Encode(MousePress, ButtonLeft, 0, 5, 5); got != nil {
		t.Errorf("press without tracking = %q", got)
	}
	term.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	m.Sync(term, 800, 480, 10, 20, 0, 0, false)
	if got := string(m.Encode(MousePress, ButtonLeft, 0, 25, 45)); got != "\x1b[<0;3;3M" {
		t.Errorf("press = %q", got)
	}
	if got := string(m.Encode(MouseRelease, ButtonLeft, 0, 25, 45)); got != "\x1b[<0;3;3m" {
		t.Errorf("release = %q", got)
	}

	if got := string(EncodeFocus(true)); got != "\x1b[I" {
		t.Errorf("focus = %q", got)
	}
	if got := string(EncodePaste("a\nb", false)); got != "a\rb" {
		t.Errorf("paste = %q", got)
	}
	if got := string(EncodePaste("a\nb", true)); got != "\x1b[200~a\nb\x1b[201~" {
		t.Errorf("bracketed paste = %q", got)
	}
	if PasteIsSafe("rm -rf /\n") || !PasteIsSafe("ls") {
		t.Error("PasteIsSafe")
	}
}

func TestSelection(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(20, 3, Effects{})
	defer term.Free()
	term.Write([]byte("hello world\r\nsecond"))
	g, err := NewGesture(500e6, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Free(term)
	geo := Geometry{Columns: 20, CellWidth: 10, Height: 60}
	a, _ := term.CellAt(0, 0)
	g.Press(term, a, 2, 5, 1)
	b, _ := term.CellAt(4, 0)
	s, ok := g.Drag(term, b, 46, 5, geo, false)
	if !ok {
		t.Fatal("no selection")
	}
	term.SetSelection(&s)
	g.Release(term, &b)
	if text, ok := term.SelectionText(); !ok || text != "hello" {
		t.Errorf("selection = %q, %v", text, ok)
	}
	// A double click selects the word.
	c, _ := term.CellAt(7, 0)
	g.Press(term, c, 72, 5, 600e6)
	g.Release(term, &c)
	s, ok = g.Press(term, c, 72, 5, 700e6)
	if !ok {
		t.Fatal("double click selected nothing")
	}
	term.SetSelection(&s)
	if text, _ := term.SelectionText(); text != "world" {
		t.Errorf("word = %q", text)
	}
	all, _ := term.SelectAll()
	term.SetSelection(&all)
	if text, _ := term.SelectionText(); text != "hello world\nsecond" {
		t.Errorf("all = %q", text)
	}
	term.SetSelection(nil)
	if _, ok := term.SelectionText(); ok {
		t.Error("selection after clearing it")
	}
}

func TestScrollback(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(10, 3, Effects{})
	defer term.Free()
	for i := range 10 {
		term.Write([]byte(strings.Repeat(string(rune('0'+i)), 3) + "\r\n"))
	}
	sb := term.Scrollbar()
	if sb.Total != 11 || sb.Len != 3 || sb.Offset != 8 || !term.AtBottom() {
		t.Errorf("scrollbar = %+v", sb)
	}
	term.ScrollBy(-2)
	if term.AtBottom() || term.Scrollbar().Offset != 6 {
		t.Errorf("after scrolling up: %+v", term.Scrollbar())
	}
	r, _ := NewRenderState()
	defer r.Free()
	r.Update(term)
	if got := rowText(r); got[0] != "666" {
		t.Errorf("rows = %q", got)
	}
	term.ScrollToBottom()
	if !term.AtBottom() {
		t.Error("not at the bottom")
	}
	term.Resize(5, 3, 10, 20)
	if cols, rows := term.Size(); cols != 5 || rows != 3 {
		t.Errorf("size = %d×%d", cols, rows)
	}
}

// The keyboard's modes a Mirror passes on: modifyOtherKeys follows CSI > 4
// alone, not the pointer shape (OSC 22), and the Kitty keyboard flags
// their own sequences.
func TestKeyboardModes(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(20, 3, Effects{})
	defer term.Free()
	if term.ModifyOtherKeys() {
		t.Error("modifyOtherKeys on in a new terminal")
	}
	term.Write([]byte("\x1b]22;pointer\x1b\\"))
	if term.MouseShape() != 3 || term.ModifyOtherKeys() {
		t.Errorf("after OSC 22: shape %d, modifyOtherKeys %v", term.MouseShape(), term.ModifyOtherKeys())
	}
	term.Write([]byte("text\x1b[>4;2m"))
	if !term.ModifyOtherKeys() {
		t.Error("modifyOtherKeys off after CSI > 4 ; 2 m")
	}
	term.Write([]byte("\x1b[>4;1m"))
	if term.ModifyOtherKeys() {
		t.Error("modifyOtherKeys on after CSI > 4 ; 1 m")
	}
	term.Write([]byte("\x1b[>5u"))
	if f := term.KittyKeyboardFlags(); f != 5 {
		t.Errorf("kitty keyboard flags %d, want 5", f)
	}
	// A sequence split across writes sets it, with the Kitty protocol on
	// as well; a reset of the key formats, and of the terminal, clears it.
	term.Write([]byte("\x1b[>4"))
	term.Write([]byte(";2m"))
	if !term.ModifyOtherKeys() {
		t.Error("modifyOtherKeys off after a split CSI > 4 ; 2 m")
	}
	for _, reset := range []string{"\x1b[>m", "\x1b[>4n", "\x1bc"} {
		term.Write([]byte("\x1b[>4;2m" + reset))
		if term.ModifyOtherKeys() {
			t.Errorf("modifyOtherKeys on after %q", reset)
		}
	}
	term.Write([]byte("\x1b[>4;2m"))
	term.Reset()
	if term.ModifyOtherKeys() {
		t.Error("modifyOtherKeys on after Reset")
	}
}

// A search finds text in the scrollback and on the screen, ignoring the
// case of ASCII letters; selecting goes from the newest match to older
// ones, scrolling to them, and the viewport's matches are where it shows.
func TestSearch(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(20, 3, Effects{})
	defer term.Free()
	for i := range 10 {
		line := "line"
		if i%3 == 0 {
			line = "an Error here"
		}
		term.Write([]byte(line + "\r\n"))
	}
	s, err := NewSearch(term)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Free()
	run := func() {
		for range 1000 {
			switch s.Tick() {
			case SearchComplete:
				return
			case SearchFeedRequired:
				s.Feed()
			}
		}
		t.Fatal("the search never completed")
	}
	s.SetText("error")
	run()
	if n := s.Total(); n != 4 {
		t.Fatalf("total = %d, want 4", n)
	}
	if _, ok := s.Selected(); ok {
		t.Error("a match is selected before any was")
	}
	text := func() string {
		m, ok := s.SelectedMatch()
		if !ok {
			return ""
		}
		term.SetSelection(&m)
		got, _ := term.SelectionText()
		term.SetSelection(nil)
		return got
	}
	if !s.Select(false) {
		t.Fatal("nothing to select")
	}
	if i, _ := s.Selected(); i != 0 || text() != "Error" {
		t.Errorf("selected %d %q", i, text())
	}
	// The next, row 6, is above the screen: selecting it scrolls nothing,
	// and its row is where to scroll.
	s.Select(false)
	m, _ := s.SelectedMatch()
	a, _ := m.Ends()
	row, ok := term.ScreenRow(a)
	if i, _ := s.Selected(); i != 1 || !term.AtBottom() || !ok || row != 6 {
		t.Errorf("selected %d at row %d (%v), at the bottom: %v", i, row, ok, term.AtBottom())
	}
	if _, _, shown := term.ViewportPoint(a); shown {
		t.Error("a match above the viewport shows")
	}
	term.ScrollToRow(row)
	s.Feed()
	var shown int
	for _, m := range s.ViewportMatches(nil) {
		a, b := m.Ends()
		x0, y0, ok0 := term.ViewportPoint(a)
		x1, y1, ok1 := term.ViewportPoint(b)
		if ok0 && ok1 && y0 < 3 {
			shown++
			if x0 != 3 || x1 != 7 || y0 != y1 {
				t.Errorf("match at %d,%d–%d,%d", x0, y0, x1, y1)
			}
		}
	}
	if shown != 1 {
		t.Errorf("%d matches show, want 1", shown)
	}
	s.Select(true)
	s.Select(true)
	if i, _ := s.Selected(); i != 3 {
		t.Errorf("selected %d after wrapping back, want 3", i)
	}
	s.SetText("")
	run()
	if s.Total() != 0 {
		t.Errorf("total = %d with no text", s.Total())
	}
}

// A paste with mode 5522 set tells the program what the clipboard holds;
// the program's read with the event's password is granted and served in
// chunks; a terminal that does not answer a read stays silent.
func TestPasteEvent(t *testing.T) {
	loadLib(t)
	png := bytes.Repeat([]byte("\x89PNG\r\n\x1a\n0123456789"), 500) // over two chunks
	var out bytes.Buffer
	term, err := NewTerminal(80, 24, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
		ClipboardRead: func(req ClipboardRead) (ClipboardReply, ClipboardAnswer) {
			if !req.Granted {
				return ClipboardReply{}, ClipboardRefused
			}
			return ClipboardReply{Contents: map[string][]byte{"image/png": png, "text/plain": []byte("hi")}}, ClipboardAnswered
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	if term.PasteEvent([]string{"text/plain", "image/png"}) {
		t.Fatal("an event without the mode")
	}
	term.Write([]byte("\x1b[?5522h"))
	if !term.PasteEvent([]string{"text/plain", "image/png"}) {
		t.Fatal("no event with the mode")
	}
	event := out.String()
	out.Reset()
	// ESC]5522;type=read:status=OK:pw=<b64>ESC\ ... DATA ... DONE
	_, after, ok := strings.Cut(event, ":pw=")
	if !ok || !strings.Contains(event, "status=DATA:mime=Lg==") || !strings.HasSuffix(event, "status=DONE:pw="+after[:strings.Index(after, "\x1b")]+"\x1b\\") {
		t.Fatalf("event = %q", event)
	}
	pw := after[:strings.Index(after, "\x1b")]
	listing, _ := base64.StdEncoding.DecodeString(event[strings.Index(event, "Lg==:pw="+pw+";")+len("Lg==:pw="+pw+";") : strings.Index(event, "\x1b\\\x1b]5522;type=read:status=DONE")])
	if string(listing) != "text/plain image/png\n" {
		t.Errorf("listing = %q", listing)
	}

	// The program reads the PNG with the password.
	name := base64.StdEncoding.EncodeToString([]byte("Paste event"))
	mime := base64.StdEncoding.EncodeToString([]byte("image/png"))
	term.Write([]byte("\x1b]5522;type=read:pw=" + pw + ":name=" + name + ";" + mime + "\x1b\\"))
	reply := out.String()
	out.Reset()
	if !strings.HasPrefix(reply, "\x1b]5522;type=read:status=OK\x1b\\") || !strings.HasSuffix(reply, "\x1b]5522;type=read:status=DONE\x1b\\") {
		t.Fatalf("reply = %.80q…", reply)
	}
	var got []byte
	for pkt := range strings.SplitSeq(reply, "\x1b\\") {
		if _, data, ok := strings.Cut(pkt, "status=DATA:mime="+mime+";"); ok {
			b, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, b...)
		}
	}
	if !bytes.Equal(got, png) {
		t.Errorf("read %d bytes, want %d", len(got), len(png))
	}

	// The password is used up: the same read again is not granted, and
	// unanswered, which leaves the program nothing at all.
	term.Write([]byte("\x1b]5522;type=read:pw=" + pw + ":name=" + name + ";" + mime + "\x1b\\"))
	if out.Len() != 0 {
		t.Errorf("an unanswered read wrote %q", out.String())
	}
	// A later query is answered as usual.
	term.Write([]byte("\x1b[6n"))
	if out.String() != "\x1b[1;1R" {
		t.Errorf("after silence, the cursor report = %q", out.String())
	}
	// A read that writes no refusal (OSC 52's) does not silence the next.
	term.Write([]byte("\x1b]52;c;?\x1b\\"))
	if term.silent {
		t.Error("an OSC 52 read left the terminal silent")
	}
}

// A deferred read (ClipboardDeferred) holds the library's refusal back,
// and AnswerClipboard answers it, allowed or denied, with the selector,
// terminator and refusal the library wrote.
func TestDeferredClipboardRead(t *testing.T) {
	loadLib(t)
	var out bytes.Buffer
	var deferred *DeferredClipboardRead
	term, err := NewTerminal(80, 24, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
		ClipboardRead: func(req ClipboardRead) (ClipboardReply, ClipboardAnswer) {
			deferred = &DeferredClipboardRead{}
			return ClipboardReply{Deferred: deferred}, ClipboardDeferred
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	text := map[string][]byte{"text/plain": []byte("hello")}
	for _, c := range []struct {
		name     string
		read     string
		allow    bool
		contents map[string][]byte
		want     string
	}{
		{"allow c", "\x1b]52;c;?\x1b\\", true, text, "\x1b]52;c;aGVsbG8=\x1b\\"},
		{"deny c", "\x1b]52;c;?\x1b\\", false, nil, "\x1b]52;c;\x1b\\"},
		{"deny s bel", "\x1b]52;s;?\x07", false, nil, "\x1b]52;s;\x07"},
		{"allow p", "\x1b]52;p;?\x1b\\", true, text, "\x1b]52;p;aGVsbG8=\x1b\\"},
		{"allow empty", "\x1b]52;c;?\x1b\\", true, nil, "\x1b]52;c;\x1b\\"},
	} {
		out.Reset()
		deferred = nil
		term.Write([]byte(c.read))
		if out.Len() != 0 {
			t.Fatalf("%s: a deferred read wrote %q before it was answered", c.name, out.String())
		}
		if deferred == nil {
			t.Fatalf("%s: the read was not deferred", c.name)
		}
		term.AnswerClipboard(deferred, c.allow, c.contents, nil)
		if got := out.String(); got != c.want {
			t.Errorf("%s: answered %q, want %q", c.name, got, c.want)
		}
	}
	// A nil handle answers nothing.
	out.Reset()
	term.AnswerClipboard(nil, true, text, nil)
	if out.Len() != 0 {
		t.Errorf("a nil deferred read wrote %q", out.String())
	}
}

// A deferred Kitty protocol read is answered exactly as the library would
// answer a reply: compare a read answered synchronously with the same read
// deferred and answered through AnswerClipboard, for an id, a listing,
// chunks, and a denial.
func TestDeferredClipboardReadKitty(t *testing.T) {
	loadLib(t)
	png := bytes.Repeat([]byte("\x89PNG\r\n\x1a\n0123456789"), 300) // over one 4096-byte chunk
	contents := map[string][]byte{"image/png": png, "text/plain": []byte("hi")}
	available := []string{"text/plain", "image/png"}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	want := func(t *testing.T, read string, req func(ClipboardRead) (ClipboardReply, ClipboardAnswer)) string {
		t.Helper()
		var out bytes.Buffer
		term, err := NewTerminal(80, 24, Effects{
			WritePTY:      func(p []byte) { out.Write(p) },
			ClipboardRead: req,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Free()
		term.Write([]byte(read))
		return out.String()
	}
	for _, c := range []struct {
		name  string
		read  string
		reply ClipboardReply
		deny  bool
	}{
		{"plain", "\x1b]5522;type=read;" + b64("text/plain") + "\x1b\\", ClipboardReply{Contents: contents}, false},
		{"id", "\x1b]5522;type=read:id=abc.123;" + b64("text/plain") + "\x1b\\", ClipboardReply{Contents: contents}, false},
		{"listing", "\x1b]5522;type=read:id=9;" + b64("text/plain image/png .") + "\x1b\\", ClipboardReply{Contents: contents, Available: available}, false},
		{"listing only", "\x1b]5522;type=read;Lg==\x1b\\", ClipboardReply{Available: available}, false},
		{"primary", "\x1b]5522;type=read:loc=primary:id=x;dGV4dC9wbGFpbg==\x1b\\", ClipboardReply{Contents: contents}, false},
		{"bel", "\x1b]5522;type=read:id=7;" + b64("text/plain") + "\x07", ClipboardReply{Contents: contents}, false},
		{"deny", "\x1b]5522;type=read:id=d;" + b64("text/plain") + "\x1b\\", ClipboardReply{}, true},
	} {
		sync := want(t, c.read, func(req ClipboardRead) (ClipboardReply, ClipboardAnswer) {
			return c.reply, ClipboardAnswered
		})
		var deferred *DeferredClipboardRead
		out := &bytes.Buffer{}
		term, err := NewTerminal(80, 24, Effects{
			WritePTY: func(p []byte) { out.Write(p) },
			ClipboardRead: func(req ClipboardRead) (ClipboardReply, ClipboardAnswer) {
				deferred = &DeferredClipboardRead{}
				return ClipboardReply{Deferred: deferred}, ClipboardDeferred
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		term.Write([]byte(c.read))
		if out.Len() != 0 {
			t.Fatalf("%s: a deferred read wrote %q before it was answered", c.name, out.String())
		}
		term.AnswerClipboard(deferred, !c.deny, c.reply.Contents, c.reply.Available)
		term.Free()
		if got := out.String(); got != sync {
			t.Errorf("%s: deferred %q, synchronous %q", c.name, got, sync)
		}
		if sync == "" {
			t.Errorf("%s: the library answered nothing", c.name)
		}
	}

	// A listing the clipboard has nothing for is still sent, as the
	// library's own encoder writes it.
	var listing *DeferredClipboardRead
	out := &bytes.Buffer{}
	term, err := NewTerminal(80, 24, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
		ClipboardRead: func(req ClipboardRead) (ClipboardReply, ClipboardAnswer) {
			listing = &DeferredClipboardRead{}
			return ClipboardReply{Deferred: listing}, ClipboardDeferred
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	term.Write([]byte("\x1b]5522;type=read;Lg==\x1b\\"))
	term.AnswerClipboard(listing, true, nil, nil)
	term.Free()
	wantEmpty := "\x1b]5522;type=read:status=OK\x1b\\" +
		"\x1b]5522;type=read:status=DATA:mime=Lg==\x1b\\" +
		"\x1b]5522;type=read:status=DONE\x1b\\"
	if got := out.String(); got != wantEmpty {
		t.Errorf("an empty listing: %q, want %q", got, wantEmpty)
	}
}

// TestSnapshot encodes a terminal's whole state and restores it into
// another, the scrollback, cursor and an unfinished escape sequence
// included.
func TestSnapshot(t *testing.T) {
	loadLib(t)
	term, err := NewTerminal(20, 5, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	term.Write([]byte("\x1b[1;32mgreen\x1b[0m line\r\n"))
	for i := range 12 {
		term.Write([]byte("row " + strconv.Itoa(i) + "\r\n"))
	}
	// Unfinished input, which a snapshot carries as the continuation.
	term.Write([]byte("end\x1b["))
	x, y := term.Cursor()
	text := term.Text()
	total := term.Scrollbar().Total
	if total <= 5 {
		t.Fatalf("scrollbar total = %d, want scrollback", total)
	}

	snap, err := term.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap) < 10 || string(snap[:8]) != "GHOSTSNP" {
		t.Fatalf("snapshot starts %q", snap[:min(len(snap), 8)])
	}
	if v := binary.LittleEndian.Uint16(snap[8:10]); v != 1 {
		t.Fatalf("snapshot version = %d, want 1", v)
	}

	other, err := DecodeSnapshot(snap, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Free()
	if cols, rows := other.Size(); cols != 20 || rows != 5 {
		t.Errorf("size = %d×%d, want 20×5", cols, rows)
	}
	if got := other.Text(); got != text {
		t.Errorf("text = %q, want %q", got, text)
	}
	if ox, oy := other.Cursor(); ox != x || oy != y {
		t.Errorf("cursor = %d,%d, want %d,%d", ox, oy, x, y)
	}
	if got := other.Scrollbar().Total; got != total {
		t.Errorf("scrollback = %d rows, want %d", got, total)
	}
	// The unfinished escape sequence goes on in the restored terminal.
	term.Write([]byte("A"))
	other.Write([]byte("A"))
	if tx, ty := term.Cursor(); tx != x || ty != y-1 {
		t.Errorf("cursor after the sequence = %d,%d, want %d,%d", tx, ty, x, y-1)
	}
	if ox, oy := other.Cursor(); ox != x || oy != y-1 {
		t.Errorf("restored cursor after the sequence = %d,%d, want %d,%d", ox, oy, x, y-1)
	}
}

// TestStyles reads every attribute of a style, and its colors of each
// kind, from a cell (a GhosttyStyle), and again after a snapshot.
func TestStyles(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(10, 2, Effects{})
	defer term.Free()
	term.Write([]byte("\x1b[1;2;3;5;7;8;9;53;4:3;38;5;196;48;2;1;2;3;58;2;250;128;7mx\x1b[0;4my"))
	want := Style{
		FG: Color{Kind: 1, Index: 196}, BG: Color{Kind: 2, RGB: RGB{1, 2, 3}}, UnderlineColor: Color{Kind: 2, RGB: RGB{250, 128, 7}},
		Bold: true, Italic: true, Faint: true, Blink: true, Inverse: true, Invisible: true, Strikethrough: true, Overline: true,
		Underline: UnderlineCurly,
	}
	check := func(term *Terminal) {
		t.Helper()
		r, _ := NewRenderState()
		defer r.Free()
		r.Update(term)
		r.Rows()
		r.NextRow()
		r.RowCells()
		if got := r.CellStyle(0); got != want {
			t.Errorf("style = %+v, want %+v", got, want)
		}
		if got := r.CellStyle(1); got != (Style{Underline: UnderlineSingle}) {
			t.Errorf("style of y = %+v", got)
		}
		if got := r.CellStyle(2); got != (Style{}) {
			t.Errorf("default style = %+v", got)
		}
	}
	check(term)
	if got, w := want.SGR(), "\x1b[0;1;2;3;4:3;5;7;8;9;53;38:5:196;48:2::1:2:3;58:2::250:128:7m"; got != w {
		t.Errorf("SGR = %q, want %q", got, w)
	}
	snap, err := term.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	other, err := DecodeSnapshot(snap, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Free()
	check(other)
}

// TestGridRefs follows a selection's grid references to their cells, and
// extends, shows and clears it.
func TestGridRefs(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(10, 3, Effects{})
	defer term.Free()
	term.Write([]byte("one\r\ntwo\r\nthree\r\nfour"))
	all, ok := term.SelectAll()
	if !ok {
		t.Fatal("SelectAll")
	}
	start, end := all.Ends()
	if row, ok := term.ScreenRow(start); !ok || row != 0 {
		t.Errorf("start row = %d, %v", row, ok)
	}
	if x, y, shown := term.ViewportPoint(end); !shown || x != 3 || y != 2 {
		t.Errorf("end = %d,%d (shown %v)", x, y, shown)
	}
	if _, _, shown := term.ViewportPoint(start); shown {
		t.Error("the start, in the scrollback, shows")
	}
	a, _ := term.CellAt(1, 0)
	b, _ := term.CellAt(2, 1)
	if x, y, _ := term.ViewportPoint(&b); x != 2 || y != 1 {
		t.Errorf("CellAt(2, 1) = %d,%d", x, y)
	}
	term.SetSelection(&Selection{start: a, end: a})
	if !term.ExtendSelection(b) {
		t.Fatal("ExtendSelection")
	}
	if text, _ := term.SelectionText(); text != "wo\nthr" {
		t.Errorf("extended selection = %q", text)
	}
	r, _ := NewRenderState()
	defer r.Free()
	r.Update(term)
	r.Rows()
	var rows [][2]int
	for r.NextRow() {
		if s, e, ok := r.RowSelection(); ok {
			rows = append(rows, [2]int{s, e})
		}
	}
	if want := [][2]int{{1, 9}, {0, 2}}; len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] {
		t.Errorf("selected columns = %v, want %v", rows, want)
	}
	term.SetSelection(nil)
	if term.ExtendSelection(b) {
		t.Error("extended no selection")
	}
}

// TestFormatter formats text, soft-wrapped lines joined, and escape
// sequences that restore the screen, its modes and cursor but not the
// palette, row by row.
func TestFormatter(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(5, 4, Effects{})
	defer term.Free()
	term.Write([]byte("\x1b]4;1;rgb:12/34/56\x07\x1b[?2004h\x1b[31mabcdefg\x1b[0m  \r\nx"))
	if got := term.Text(); got != "abcdefg\nx" {
		t.Errorf("text = %q", got)
	}
	vt := string(term.VT())
	for _, want := range []string{"abcde\x1b[0m\r\n", "fg", "\x1b[?2004h", "\x1b[3;2H"} {
		if !strings.Contains(vt, want) {
			t.Errorf("VT %q lacks %q", vt, want)
		}
	}
	if strings.Contains(vt, "\x1b]4;") {
		t.Errorf("VT %q sets the palette", vt)
	}
	other, _ := NewTerminal(5, 4, Effects{})
	defer other.Free()
	other.Write([]byte(vt))
	if got := other.Text(); got != "abcde\nfg\nx" {
		t.Errorf("text replayed = %q", got)
	}
	if !other.Mode(ModeBracketedPaste) {
		t.Error("bracketed paste not replayed")
	}
	if x, y := other.Cursor(); x != 1 || y != 2 {
		t.Errorf("cursor replayed = %d,%d", x, y)
	}
}

// TestEffects reads what notifications, progress reports and clipboard
// writes carry (the callbacks' payloads), and the default cursor.
func TestEffects(t *testing.T) {
	loadLib(t)
	var notes, progress, clips []string
	term, _ := NewTerminal(10, 2, Effects{
		Notify:   func(title, body string) { notes = append(notes, title+"|"+body) },
		Progress: func(state, p int) { progress = append(progress, strconv.Itoa(state)+":"+strconv.Itoa(p)) },
		Clipboard: func(text string, primary bool) bool {
			clips = append(clips, text+"|"+strconv.FormatBool(primary))
			return true
		},
	})
	defer term.Free()
	term.Write([]byte("\x1b]777;notify;the title;the body\x07\x1b]9;4;1;42\x07\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("copied")) + "\x07"))
	term.Write([]byte("\x1b]52;p;" + base64.StdEncoding.EncodeToString([]byte("primary")) + "\x07"))
	if want := "the title|the body"; len(notes) != 1 || notes[0] != want {
		t.Errorf("notifications = %q, want %q", notes, want)
	}
	if want := "1:42"; len(progress) != 1 || progress[0] != want {
		t.Errorf("progress = %q, want %q", progress, want)
	}
	if want := []string{"copied|false", "primary|true"}; strings.Join(clips, ",") != strings.Join(want, ",") {
		t.Errorf("clipboard writes = %q, want %q", clips, want)
	}
	term.SetDefaultCursor(CursorUnderline, true)
	term.Write([]byte("\x1b[2 q\x1b[0 q"))
	r, _ := NewRenderState()
	defer r.Free()
	r.Update(term)
	if c := r.Cursor(); c.Style != CursorUnderline || !c.Blinking {
		t.Errorf("default cursor = %+v", c)
	}
}

// TestEncodeText encodes the text a key types, which can differ from its
// unshifted character, and motion once per cell.
func TestEncodeText(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(80, 24, Effects{})
	defer term.Free()
	k, _ := NewKeyEncoder()
	defer k.Free()
	k.Sync(term, false, false)
	ev := KeyEvent{Action: KeyPress, Key: KeyE, Mods: ModAlt, Consumed: ModAlt, Text: "é", Unshifted: 'e'}
	if got := string(k.Encode(ev)); got != "é" {
		t.Errorf("é = %q", got)
	}
	// The Kitty keyboard protocol reporting every key with its text.
	term.Write([]byte("\x1b[>25u"))
	k.Sync(term, false, false)
	if got := string(k.Encode(KeyEvent{Action: KeyPress, Key: KeyA, Text: "a", Unshifted: 'a'})); got != "\x1b[97;;97u" {
		t.Errorf("a with its text = %q", got)
	}
	m, _ := NewMouseEncoder()
	defer m.Free()
	term.Write([]byte("\x1b[?1003h\x1b[?1006h"))
	m.Sync(term, 800, 480, 10, 20, 0, 0, false)
	if got := string(m.Encode(MouseMotion, ButtonNone, 0, 25, 45)); got != "\x1b[<35;3;3M" {
		t.Errorf("motion = %q", got)
	}
	if got := m.Encode(MouseMotion, ButtonNone, 0, 28, 50); got != nil {
		t.Errorf("motion in the same cell = %q", got)
	}
}

// TestImage reads an image of the Kitty graphics protocol, its pixels and
// its placement.
func TestImage(t *testing.T) {
	loadLib(t)
	term, _ := NewTerminal(20, 10, Effects{})
	defer term.Free()
	term.SetImageLimit(1 << 20)
	term.Resize(20, 10, 10, 20)
	pixels := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	term.Write([]byte("\x1b[2;3H\x1b_Ga=T,f=32,s=2,v=2,i=7,p=3,c=4,r=2,q=2;" + base64.StdEncoding.EncodeToString(pixels) + "\x1b\\"))
	img, ok := term.Image(7)
	if !ok || img.Width != 2 || img.Height != 2 || img.Format != ImageRGBA || !bytes.Equal(img.Pixels, pixels) {
		t.Fatalf("image = %+v, %v", img, ok)
	}
	if g := term.ImageGeneration(7); g == 0 || g != img.Generation {
		t.Errorf("generation = %d, image's %d", g, img.Generation)
	}
	if _, ok := term.Image(8); ok || term.ImageGeneration(8) != 0 {
		t.Error("an image that is not there")
	}
	var ps []Placement
	term.Placements(func(p Placement) { ps = append(ps, p) })
	if len(ps) != 1 {
		t.Fatalf("placements = %+v", ps)
	}
	p := ps[0]
	if p.ImageID != 7 || p.ID != 3 || p.Virtual || p.Col != 2 || p.Row != 1 || !p.Visible || p.Cols != 4 || p.Rows != 2 ||
		p.ParamCols != 4 || p.ParamRows != 2 || p.Width != 40 || p.Height != 40 || p.SrcW != 2 || p.SrcH != 2 {
		t.Errorf("placement = %+v", p)
	}
}

func TestDedentSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		text     string
		startCol int
		want     string
	}{
		{"single line", "hello", 5, "hello"},
		{"start col zero", "     a\n     b", 0, "     a\n     b"},
		{"matching indent", "a\n     b\n     c", 5, "a\nb\nc"},
		{"preserves relative indent", "def f():\n      return 1", 4, "def f():\n  return 1"},
		{"skips blank lines", "a\n    b\n\n    c", 4, "a\nb\n\nc"},
		{"partial common indent", "a\n  b\n    c", 5, "a\nb\n  c"},
		{"no common indent", "world\nsecond", 6, "world\nsecond"},
		{"only blank tail", "a\n\n", 4, "a\n\n"},
	} {
		if got := dedentSelection(tc.text, tc.startCol); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func writeRichCells(term *Terminal) {
	// Row 0: plain text + trailing empty cells.
	term.Write([]byte("hi\r\n"))
	// Row 1: styled text, bold 'a', plain 'a', hyperlinked 'a'.
	term.Write([]byte("a\x1b[1;38;5;196;48;2;1;2;3ma\x1b[0m\x1b]8;;https://example.com\x07a\x1b]8;;\x07\r\n"))
	// Row 2: palette background-only cells (tag 2, non-zero and index 0).
	term.Write([]byte("\x1b[48;5;42m\x1b[4X\x1b[4C\x1b[48;5;0m\x1b[3X\x1b[0m\r\n"))
	// Row 3: RGB background-only cells (tag 3, non-zero and 0,0,0).
	term.Write([]byte("\x1b[48;2;10;20;30m\x1b[4X\x1b[4C\x1b[48;2;0;0;0m\x1b[3X\x1b[0m\r\n"))
	// Row 4: wide char, grapheme clusters (plain and styled), plain 'e', grapheme e+acute.
	term.Write([]byte("\x1b[?2027h世👍🏽\x1b[31m👍🏽\x1b[0me\u0065\u0301\r\n"))
	// Row 5-6: wide char at end of 12-col row produces SpacerHead on col 11.
	term.Write([]byte("12345678901世"))
}

func TestRowCellsRawAndUnpack(t *testing.T) {
	loadLib(t)
	term, err := NewTerminal(12, 8, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	writeRichCells(term)

	r, err := NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Free()
	if err := r.Update(term); err != nil {
		t.Fatal(err)
	}

	var sawStyle, sawGrapheme, sawHyperlink, sawWide, sawSpacerTail, sawSpacerHead, sawPaletteBG, sawRGBBG, sawEmpty bool
	r.Rows()
	for y := 0; r.NextRow(); y++ {
		raw := slices.Clone(r.RowCellsRaw())
		unpacked := slices.Clone(r.UnpackRowCells(raw))
		r.PrepareRowCells()

		prepStyles := make([]Style, len(unpacked))
		prepGraphemes := make([]string, len(unpacked))
		for x, c := range unpacked {
			if c.Style != 0 {
				prepStyles[x] = r.CellStyle(x)
			}
			if c.Grapheme {
				prepGraphemes[x] = string(r.CellGraphemes(x, nil))
			}
		}

		want := r.RowCells()
		if !slices.Equal(unpacked, want) {
			t.Fatalf("row %d: UnpackRowCells(RowCellsRaw()) != RowCells()\ngot:  %+v\nwant: %+v", y, unpacked, want)
		}
		for x, c := range unpacked {
			if c.Style != 0 && r.CellStyle(x) != prepStyles[x] {
				t.Fatalf("row %d col %d: PrepareRowCells style mismatch", y, x)
			}
			if c.Grapheme && string(r.CellGraphemes(x, nil)) != prepGraphemes[x] {
				t.Fatalf("row %d col %d: PrepareRowCells graphemes mismatch", y, x)
			}
			if c == (Cell{}) {
				sawEmpty = true
			}
			if c.Style != 0 {
				sawStyle = true
			}
			if c.Grapheme {
				sawGrapheme = true
			}
			if c.Hyperlink {
				sawHyperlink = true
			}
			switch c.Wide {
			case WideChar:
				sawWide = true
			case SpacerTail:
				sawSpacerTail = true
			case SpacerHead:
				sawSpacerHead = true
			}
			if c.HasBackground && c.Palette {
				sawPaletteBG = true
			}
			if c.HasBackground && !c.Palette {
				sawRGBBG = true
			}
		}
	}
	for name, ok := range map[string]bool{
		"style": sawStyle, "grapheme": sawGrapheme, "hyperlink": sawHyperlink,
		"wide": sawWide, "spacerTail": sawSpacerTail, "spacerHead": sawSpacerHead,
		"paletteBG": sawPaletteBG, "rgbBG": sawRGBBG, "empty": sawEmpty,
	} {
		if !ok {
			t.Errorf("test input did not produce %s cell", name)
		}
	}
}

func TestRawCellHelpers(t *testing.T) {
	loadLib(t)
	term, err := NewTerminal(12, 8, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	writeRichCells(term)

	r, err := NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Free()
	if err := r.Update(term); err != nil {
		t.Fatal(err)
	}

	type sample struct {
		raw uint64
		c   Cell
	}
	type contentKey struct {
		cp         rune
		grapheme   bool
		wide       Wide
		hasBG, pal bool
		bg         RGB
	}
	keyOf := func(c Cell) contentKey {
		return contentKey{c.Codepoint, c.Grapheme, c.Wide, c.HasBackground, c.Palette, c.Background}
	}

	var samples []sample
	var seenTags [4]bool
	var emptyRaw, plainARaw, boldARaw, linkARaw, plainERaw, graphemeERaw, pal0Raw, rgb0Raw uint64
	var foundEmpty, foundPlainA, foundBoldA, foundLinkA, foundPlainE, foundGraphemeE, foundPal0, foundRGB0 bool

	r.Rows()
	for y := 0; r.NextRow(); y++ {
		raw := slices.Clone(r.RowCellsRaw())
		unpacked := r.UnpackRowCells(raw)
		for x, rawCell := range raw {
			c := unpacked[x]
			tag := cell.tag.of(rawCell)
			if tag < 4 {
				seenTags[tag] = true
			}
			if got, want := RawCellEmpty(rawCell), c == (Cell{}); got != want {
				t.Errorf("row %d col %d: RawCellEmpty = %v, want %v (cell %+v)", y, x, got, want, c)
			}
			if got, want := RawCellStyleID(rawCell), c.Style; got != want {
				t.Errorf("row %d col %d: RawCellStyleID = %d, want %d", y, x, got, want)
			}
			if got, want := RawCellIsGrapheme(rawCell), c.Grapheme; got != want {
				t.Errorf("row %d col %d: RawCellIsGrapheme = %v, want %v", y, x, got, want)
			}
			// Flipping styleID or hyperlink must not change RawCellKeyBits,
			// and makes RawCellEmpty false.
			withMeta := rawCell | cell.styleID.mask() | cell.hyperlink.mask()
			if RawCellKeyBits(withMeta) != RawCellKeyBits(rawCell) {
				t.Errorf("row %d col %d: RawCellKeyBits changed with style/hyperlink bits", y, x)
			}
			if RawCellEmpty(withMeta) {
				t.Errorf("row %d col %d: RawCellEmpty true with style/hyperlink bits", y, x)
			}

			samples = append(samples, sample{rawCell, c})
			if c == (Cell{}) && !foundEmpty {
				emptyRaw, foundEmpty = rawCell, true
			}
			if y == 1 && x == 0 {
				plainARaw, foundPlainA = rawCell, true
			}
			if y == 1 && x == 1 {
				boldARaw, foundBoldA = rawCell, true
			}
			if y == 1 && x == 2 {
				linkARaw, foundLinkA = rawCell, true
			}
			if y == 2 && x == 4 {
				if !c.HasBackground || !c.Palette || c.Background.R != 0 {
					t.Fatalf("row 2 col 4 = %+v, want palette index 0 background", c)
				}
				pal0Raw, foundPal0 = rawCell, true
			}
			if y == 3 && x == 4 {
				if !c.HasBackground || c.Palette || c.Background != (RGB{}) {
					t.Fatalf("row 3 col 4 = %+v, want RGB(0,0,0) background", c)
				}
				rgb0Raw, foundRGB0 = rawCell, true
			}
			if y == 4 && x == 6 {
				plainERaw, foundPlainE = rawCell, true
			}
			if y == 4 && x == 7 {
				graphemeERaw, foundGraphemeE = rawCell, true
			}
		}
	}

	for tag, seen := range seenTags {
		if !seen {
			t.Errorf("did not observe cell tag %d", tag)
		}
	}
	if !foundEmpty || !foundPlainA || !foundBoldA || !foundLinkA || !foundPal0 || !foundRGB0 || !foundPlainE || !foundGraphemeE {
		t.Fatalf("missing expected cells: empty=%v plainA=%v boldA=%v linkA=%v pal0=%v rgb0=%v plainE=%v graphemeE=%v",
			foundEmpty, foundPlainA, foundBoldA, foundLinkA, foundPal0, foundRGB0, foundPlainE, foundGraphemeE)
	}

	// Unused union padding bits on a tag-0 empty cell must be ignored by RawCellEmpty and RawCellKeyBits.
	unionPadBits := (cell.r.mask() | cell.g.mask() | cell.b.mask()) &^ cell.emptyMask
	if unionPadBits != 0 {
		paddedEmpty := emptyRaw | unionPadBits
		if !RawCellEmpty(paddedEmpty) {
			t.Errorf("RawCellEmpty false when unused union padding bits set: %#x", paddedEmpty)
		}
		if RawCellKeyBits(paddedEmpty) != RawCellKeyBits(emptyRaw) {
			t.Errorf("RawCellKeyBits changed when unused union padding bits set")
		}
	}

	// Same 'a' with different style/hyperlink shares RawCellKeyBits.
	if RawCellKeyBits(plainARaw) != RawCellKeyBits(boldARaw) || RawCellKeyBits(plainARaw) != RawCellKeyBits(linkARaw) {
		t.Errorf("RawCellKeyBits differs for same char with different style/hyperlink: plain=%#x bold=%#x link=%#x",
			RawCellKeyBits(plainARaw), RawCellKeyBits(boldARaw), RawCellKeyBits(linkARaw))
	}
	// Tag-0 empty, tag-2 palette index 0, tag-3 RGB (0,0,0) all have distinct keys.
	if RawCellKeyBits(emptyRaw) == RawCellKeyBits(pal0Raw) || RawCellKeyBits(emptyRaw) == RawCellKeyBits(rgb0Raw) || RawCellKeyBits(pal0Raw) == RawCellKeyBits(rgb0Raw) {
		t.Errorf("RawCellKeyBits collided across zero-valued tags: empty=%#x pal0=%#x rgb0=%#x",
			RawCellKeyBits(emptyRaw), RawCellKeyBits(pal0Raw), RawCellKeyBits(rgb0Raw))
	}
	// Plain 'e' (tag 0) vs grapheme 'e'+acute (tag 1) have distinct keys.
	if RawCellKeyBits(plainERaw) == RawCellKeyBits(graphemeERaw) {
		t.Errorf("RawCellKeyBits collided between tag 0 and tag 1 for 'e'")
	}

	for i, a := range samples {
		for j, b := range samples {
			sameBits := RawCellKeyBits(a.raw) == RawCellKeyBits(b.raw)
			sameContent := keyOf(a.c) == keyOf(b.c)
			if sameBits != sameContent {
				t.Fatalf("sample %d vs %d: RawCellKeyBits equal=%v, unpacked content equal=%v (%+v vs %+v)",
					i, j, sameBits, sameContent, a.c, b.c)
			}
		}
	}
}

func TestZeroAllocHotPath(t *testing.T) {
	loadLib(t)

	// Verify Terminal.Write stays safe when given a stack-allocated slice and
	// a callback triggers stack growth.
	var echoed []byte
	stackTerm, err := NewTerminal(20, 4, Effects{
		WritePTY: func(p []byte) {
			var grow func(int) int
			grow = func(n int) int {
				var pad [1024]byte
				pad[0] = byte(n)
				if n <= 0 {
					return int(pad[0])
				}
				return int(pad[0]) + grow(n-1)
			}
			_ = grow(16)
			echoed = append(echoed, p...)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stackTerm.Free()
	func() {
		var stackBuf [16]byte
		copy(stackBuf[:], "ok\x1b[6n")
		stackTerm.Write(stackBuf[:6])
	}()
	if string(echoed) != "\x1b[1;3R" || stackTerm.Text() != "ok" {
		t.Fatalf("stack Write failed: echoed=%q text=%q", echoed, stackTerm.Text())
	}

	term, err := NewTerminal(40, 10, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	writePayload := []byte("\x1b[?2027h\x1b[1;32mhello\x1b[0m 👍🏽 world\r\n")
	term.Write(writePayload)

	r, err := NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Free()
	if err := r.Update(term); err != nil {
		t.Fatal(err)
	}
	// Warm up reusable buffers in r and grapheme runes slice.
	graphemes := make([]rune, 0, 16)
	r.Rows()
	for r.NextRow() {
		raw := r.RowCellsRaw()
		r.UnpackRowCells(raw)
		r.PrepareRowCells()
		for x, rawCell := range raw {
			if RawCellStyleID(rawCell) != 0 {
				_ = r.CellStyle(x)
			}
			if RawCellIsGrapheme(rawCell) {
				graphemes = r.CellGraphemes(x, graphemes[:0])
			}
		}
	}

	checkZero := func(name string, fn func()) {
		t.Helper()
		if n := testing.AllocsPerRun(100, fn); n != 0 && !raceEnabled {
			t.Errorf("%s allocated %v times per run, want 0", name, n)
		}
	}

	checkZero("Terminal.Write", func() {
		term.Write(writePayload)
	})
	checkZero("Terminal.AltScreen", func() {
		_ = term.AltScreen()
	})
	checkZero("Terminal.MouseTracking", func() {
		_ = term.MouseTracking()
	})
	checkZero("Terminal.MouseShape", func() {
		_ = term.MouseShape()
	})
	checkZero("Terminal.AtBottom", func() {
		_ = term.AtBottom()
	})
	checkZero("Terminal.Cursor", func() {
		_, _ = term.Cursor()
	})
	checkZero("Terminal.Scrollbar", func() {
		_ = term.Scrollbar()
	})
	checkZero("Terminal.Size", func() {
		_, _ = term.Size()
	})
	checkZero("Terminal.Mode", func() {
		_ = term.Mode(ModeBracketedPaste)
	})
	// Re-seed one clean frame with styled and grapheme cells on row 0.
	term.Write([]byte("\x1b[2J\x1b[H\x1b[1;32mstyled\x1b[0m 👍🏽\r\nsecond"))
	r.Update(term)
	r.Clean()

	checkZero("RenderState.BeginUpdate+EndUpdate", func() {
		if err := r.BeginUpdate(term); err != nil {
			t.Fatal(err)
		}
		r.EndUpdate()
	})
	checkZero("RenderState.Clean", func() {
		r.Clean()
	})
	checkZero("RenderState.Dirty", func() {
		_ = r.Dirty()
	})
	checkZero("RenderState.Size", func() {
		_, _ = r.Size()
	})
	checkZero("RenderState.Colors", func() {
		_ = r.Colors()
	})
	checkZero("RenderState.Cursor", func() {
		_ = r.Cursor()
	})
	checkZero("RenderState.Rows+NextRow", func() {
		r.Rows()
		for r.NextRow() {
		}
	})
	checkZero("RenderState.RowCellsRaw", func() {
		r.Rows()
		for r.NextRow() {
			_ = r.RowCellsRaw()
		}
	})
	checkZero("RenderState.UnpackRowCells", func() {
		r.Rows()
		for r.NextRow() {
			raw := r.RowCellsRaw()
			_ = r.UnpackRowCells(raw)
		}
	})
	checkZero("RenderState.PrepareRowCells", func() {
		r.Rows()
		for r.NextRow() {
			r.PrepareRowCells()
		}
	})
	checkZero("RenderState.RowMeta", func() {
		r.Rows()
		for r.NextRow() {
			_ = r.RowDirty()
			_ = r.RowWrapped()
			_ = r.RowPrompt()
			_ = r.RowID()
			_, _, _ = r.RowSelection()
		}
	})

	// Position row iterator on row 0 and prepare cells to test CellStyle and
	// CellGraphemes directly.
	r.Rows()
	if !r.NextRow() {
		t.Fatal("missing row 0")
	}
	r.PrepareRowCells()
	checkZero("RenderState.CellStyle", func() {
		_ = r.CellStyle(0)
	})
	checkZero("RenderState.CellGraphemes", func() {
		graphemes = r.CellGraphemes(7, graphemes[:0])
	})
	if got := string(graphemes); got != "👍🏽" {
		t.Errorf("CellGraphemes = %q, want %q", got, "👍🏽")
	}
}

func TestTextAndSelectionStripKittyPlaceholders(t *testing.T) {
	loadLib(t)
	term, err := NewTerminal(40, 6, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	term.SetModeDefault(ModeGraphemes, true)

	// Row 0: normal text.
	// Row 1: pure Kitty Unicode placeholder row (row 0, cols 0..2).
	// Row 2: framed Kitty Unicode placeholder row (as omp renders cards).
	// Row 3: inline placeholder between words plus normal combining accent.
	ph := func(row, col rune) string {
		return string([]rune{PlaceholderRune, row, col})
	}
	term.Write([]byte(
		"before\r\n" +
			ph(0x0305, 0x0305) + ph(0x0305, 0x030d) + ph(0x0305, 0x030e) + "\r\n" +
			ph(0x030d, 0x0305) + ph(0x030d, 0x030d) + "   │\r\n" +
			"left" + ph(0x030e, 0x0305) + "right e\u0301",
	))

	got := term.Text()
	if strings.ContainsRune(got, PlaceholderRune) {
		t.Fatalf("Text() leaked Kitty placeholder rune: %q", got)
	}
	want := "before\n\n     │\nleft right e\u0301"
	if got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}

	// SelectionText must strip placeholders too.
	sel, ok := term.SelectAll()
	if !ok {
		t.Fatal("SelectAll failed")
	}
	term.SetSelection(&sel)
	selText, ok := term.SelectionText()
	if !ok {
		t.Fatal("SelectionText failed")
	}
	if strings.ContainsRune(selText, PlaceholderRune) {
		t.Fatalf("SelectionText() leaked Kitty placeholder rune: %q", selText)
	}
	if selText != want {
		t.Errorf("SelectionText() = %q, want %q", selText, want)
	}

	// VT snapshot must still keep the placeholder cells so rendering/mirroring works.
	if !strings.ContainsRune(string(term.VT()), PlaceholderRune) {
		t.Fatalf("VT() stripped Kitty placeholder rune; snapshots must preserve virtual placements")
	}
}
