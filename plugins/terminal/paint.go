package terminal

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The padding around the grid when Options.Padding leaves it zero, in
// DIPs.
const padX, padY = 6, 4

// padding returns the padding around the grid, in DIPs.
func (o *Options) padding() (x, y float32) {
	if o.Padding == (Padding{}) {
		return padX, padY
	}
	return max(o.Padding.X, 0), max(o.Padding.Y, 0)
}

// rowCache is what a row of the screen draws, made when it changes:
// backgrounds, runs of glyphs, lines and drawn characters, in cells.
type rowCache struct {
	ok    bool
	bgs   []bgSpan
	runs  []glyphRun
	decos []deco
	boxes []boxCell
	selA  int
	selB  int
	sel   bool
	wide  []int16 // the columns of wide characters
	// holders are the runs of placeholder cells, which show images.
	holders []holderRun
	// filled tells that every cell has a background of its own, other
	// than the default, from which PaddingExtend extends.
	filled bool
	// wrapped reports whether this row soft-wraps into the next (RowWrapped),
	// usedCols is the rightmost non-empty column+1, and spacerTail marks a
	// wide-character SpacerHead at the last column.
	wrapped    bool
	usedCols   int
	spacerTail bool
	// key is what the row was made from (rowKey), and hash its hash.
	key  []byte
	hash uint64
}

// clear empties the row, keeping its slices for the next.
func (l *rowCache) clear() {
	*l = rowCache{bgs: l.bgs[:0], runs: l.runs[:0], decos: l.decos[:0], boxes: l.boxes[:0], wide: l.wide[:0], holders: l.holders[:0], key: l.key[:0]}
}

type bgSpan struct {
	x0, x1 int
	c      style.Color
	// cursor tells that the span is one character in inverse video, as
	// a program draws its own cursor: its background does not extend
	// into the padding.
	cursor bool
}

// glyphRun is the glyphs of a run of cells of one style, placed in their
// cells, with X from the left of the grid in DIPs, on the baseline moved
// down by dy.
type glyphRun struct {
	glyphs []ui.Glyph
	cols   []int16 // the column of each glyph
	c      style.Color
	dy     float32
}

type deco struct {
	x0, x1 int
	kind   int // an underline style, decoStrike or decoOverline
	c      style.Color
}

const (
	decoStrike   = 10
	decoOverline = 11
)

// boxCell is a character drawn rather than taken from the font: box
// drawing, blocks and Powerline's separators.
type boxCell struct {
	x int
	r rune
	c style.Color
}

// layout sizes the grid for a box of the element at a scale.
func (v *view) layout(r ui.Rect, scale float32) {
	t := v.t
	t.mu.Lock()
	f := t.font()
	fk := f.key(scale)
	t.mu.Unlock()
	if fk != v.font {
		v.font, v.scale = fk, scale
		for i := range v.fonts {
			v.fonts[i] = fk.variant(i)
		}
		m := v.fonts[0].Metrics()
		adv := float32(0)
		for _, g := range ui.Shape(asciiPrintable, v.fonts[0]) {
			adv = max(adv, g.Advance)
		}
		v.fitW = max(int(math.Round(float64(adv*scale))), 1)
		v.cellW = max(int(math.Round(float64(adv*fk.cellWidth*scale))), 1)
		v.cellH = max(int(math.Round(float64((m.Ascent+m.Descent+m.LineGap)*fk.lineHeight*scale))), 1)
		v.baseline = int(math.Round(float64((float32(v.cellH)-(m.Ascent+m.Descent)*scale)/2 + m.Ascent*scale)))
		v.shaped.clear()
		v.ascii = [4]asciiTable{}
		v.lines = v.lines[:0]
	}
	v.size = [2]float32{r.W, r.H}
	px, py := t.opts.padding()
	v.ox, v.oy = int(math.Round(float64(px*scale))), int(math.Round(float64(py*scale)))
	w, h := int(math.Round(float64(r.W*scale)))-2*v.ox, int(math.Round(float64(r.H*scale)))-2*v.oy
	v.cols, v.rows = max(w/v.cellW, 1), max(h/v.cellH, 1)
}

const asciiPrintable = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

// updateRows makes the rows of the frame from the render state. A row the
// render state did not mark as changed keeps its place. A row it marked
// takes a row of the last frame, prev, made from the same cells, as a
// row that scrolled up does, and only a row that shows something new is
// made again. all tells that any row may have changed, as when the screen
// scrolled, which marks every row.
//
// The rows of the frame go into v.spare's places, which become v.lines,
// and prev's become v.spare. A row moves by swapping places with the row
// it replaces, so that each row's slices are its own and the next frame
// reuses them.
func (v *view) updateRows(rs *vt.RenderState, prev []rowCache, all bool, cols, rows int) {
	next := v.spare
	if cap(next) < rows {
		next = make([]rowCache, rows)
	}
	next = next[:rows]
	if cap(v.taken) < len(prev) {
		v.taken = make([]bool, len(prev))
	} else {
		v.taken = v.taken[:len(prev)]
		clear(v.taken)
	}
	if cap(v.moved) < rows {
		v.moved = make([]bool, rows)
	} else {
		v.moved = v.moved[:rows]
		clear(v.moved)
	}
	v.fromRow = growIntSlice(v.fromRow, rows)
	y := 0
	take := func(line *rowCache, j int) {
		*line, prev[j] = prev[j], *line
		v.taken[j] = true
		v.moved[y] = j != y
		v.fromRow[y] = j
	}
	for rs.Rows(); y < rows && rs.NextRow(); y++ {
		line := &next[y]
		// A row the render state left as it was keeps its place, unless a
		// row above showing the same took it: that row's slot then holds
		// one from an older frame.
		if !all && prev[y].ok && !v.taken[y] && !rs.RowDirty() {
			take(line, y)
			continue
		}
		raw := rs.RowCellsRaw()
		selA, selB, hasSel := rs.RowSelection()
		wrapped := rs.RowWrapped()
		var prepared bool
		v.key, prepared = v.rowKeyRaw(v.key[:0], rs, raw, cols, selA, selB, hasSel, wrapped)
		h := maphash.Bytes(rowSeed, v.key)
		if j := v.sameRow(prev, y, h, v.key); j >= 0 {
			take(line, j)
			continue
		}
		cells := rs.UnpackRowCells(raw)
		v.buildRow(line, rs, cells, cols, wrapped, selA, selB, hasSel, prepared)
		line.key, line.hash = append(line.key[:0], v.key...), h
		v.moved[y] = true
		v.fromRow[y] = -1
		v.built++
	}
	for ; y < rows; y++ {
		next[y].clear()
		v.moved[y] = true
		v.fromRow[y] = -1
	}
	v.lines, v.spare = next, v.lines
}

func growIntSlice(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	return s[:n]
}

func hasMatchOnRow(matches []matchSpan, y int) bool {
	for _, m := range matches {
		if m.y == y {
			return true
		}
	}
	return false
}

// rowSeed seeds the hashes of rows' keys.
var rowSeed = maphash.MakeSeed()

// sameRow returns the index of a row of prev not taken yet made from key,
// whose hash is h, trying the one at y first; or -1.
func (v *view) sameRow(prev []rowCache, y int, h uint64, key []byte) int {
	same := func(j int) bool {
		l := &prev[j]
		return !v.taken[j] && l.ok && l.hash == h && bytes.Equal(l.key, key)
	}
	if y < len(prev) && same(y) {
		return y
	}
	for j := range prev {
		if same(j) {
			return j
		}
	}
	return -1
}

// rowKeyRaw appends to k what buildRow makes the render state's current row
// from, directly from the packed GhosttyCell values without unpacking: the
// cells of its columns, their styles, graphemes and backgrounds, and its
// selection. The ids of styles are the row's page's own: each style is
// written in full where it first appears, and cached in v.keyStyles /
// v.keyStyleVals for buildRow. The empty cells that end the row are only
// counted. It returns k and whether rs.PrepareRowCells was called.
func (v *view) rowKeyRaw(k []byte, rs *vt.RenderState, raw []uint64, cols, selA, selB int, hasSel, wrapped bool) ([]byte, bool) {
	u32 := binary.LittleEndian.AppendUint32
	raw = raw[:min(len(raw), cols)]
	n := len(raw)
	for len(raw) > 0 && vt.RawCellEmpty(raw[len(raw)-1]) {
		raw = raw[:len(raw)-1]
	}
	k = slices.Grow(k, 17+10*len(raw))
	k = u32(k, uint32(cols))
	k = u32(k, uint32(n))
	k = u32(k, uint32(selA))
	k = u32(k, uint32(selB))
	k = append(k, bit(hasSel)|bit(wrapped)<<1)
	ids := v.keyStyles[:0]
	vals := v.keyStyleVals[:0]
	prepared := false
	lastSID := uint16(0)
	lastIdx := uint16(0)
	for x, c := range raw {
		k = binary.LittleEndian.AppendUint64(k, vt.RawCellKeyBits(c))
		// The style's place among the row's, from 1, or 0 for the
		// default, and the style itself where it first appears.
		sid := vt.RawCellStyleID(c)
		switch {
		case sid == 0:
			k = binary.LittleEndian.AppendUint16(k, 0)
		case sid == lastSID:
			k = binary.LittleEndian.AppendUint16(k, lastIdx)
		default:
			if idx := slices.Index(ids, sid); idx >= 0 {
				lastIdx = uint16(idx + 1)
				k = binary.LittleEndian.AppendUint16(k, lastIdx)
			} else {
				if !prepared {
					rs.PrepareRowCells()
					prepared = true
				}
				st := rs.CellStyle(x)
				ids = append(ids, sid)
				vals = append(vals, st)
				lastIdx = uint16(len(ids))
				k = binary.LittleEndian.AppendUint16(k, lastIdx)
				k = appendStyle(k, st)
			}
			lastSID = sid
		}
		if vt.RawCellIsGrapheme(c) {
			if !prepared {
				rs.PrepareRowCells()
				prepared = true
			}
			v.graphemes = rs.CellGraphemes(x, v.graphemes[:0])
			k = u32(k, uint32(len(v.graphemes)))
			for _, r := range v.graphemes {
				k = u32(k, uint32(r))
			}
		}
	}
	v.keyStyles = ids
	v.keyStyleVals = vals
	return k, prepared
}

// appendStyle appends a style to a row's key.
func appendStyle(k []byte, s vt.Style) []byte {
	for _, c := range [...]vt.Color{s.FG, s.BG, s.UnderlineColor} {
		k = append(k, c.Kind, c.Index, c.RGB.R, c.RGB.G, c.RGB.B)
	}
	k = append(k, bit(s.Bold)|bit(s.Italic)<<1|bit(s.Faint)<<2|bit(s.Blink)<<3|bit(s.Inverse)<<4|bit(s.Invisible)<<5|bit(s.Strikethrough)<<6|bit(s.Overline)<<7)
	return binary.LittleEndian.AppendUint32(k, uint32(s.Underline))
}

func bit(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// resolved is a cell's style with its colors resolved.
type resolved struct {
	fg, bg, ul       style.Color
	shapeFg          style.Color // fg without the minimum contrast (noMinContrast)
	hasBg, hasUl     bool
	variant          int // 1 bold, 2 italic
	inverse          bool
	invisible        bool
	underline        int
	strike, overline bool
}

func (v *view) resolve(s vt.Style) resolved {
	pal := &v.colors.Palette
	col := func(c vt.Color, def vt.RGB) (style.Color, bool) {
		switch c.Kind {
		case 1:
			return color(pal[c.Index]), true
		case 2:
			return color(c.RGB), true
		}
		return color(def), false
	}
	var r resolved
	r.fg, _ = col(s.FG, v.colors.Foreground)
	r.bg, r.hasBg = col(s.BG, v.colors.Background)
	r.ul, r.hasUl = col(s.UnderlineColor, v.colors.Foreground)
	if s.Inverse {
		r.fg, r.bg, r.hasBg, r.inverse = r.bg, r.fg, true, true
	}
	r.shapeFg = r.fg
	if v.contrast > 1 {
		r.fg = contrasted(r.fg, r.bg, v.contrast)
	}
	if s.Faint {
		r.fg, r.shapeFg = r.fg.Alpha(0.5), r.shapeFg.Alpha(0.5)
	}
	if s.Bold {
		r.variant |= 1
	}
	if s.Italic {
		r.variant |= 2
	}
	r.invisible, r.underline, r.strike, r.overline = s.Invisible, s.Underline, s.Strikethrough, s.Overline
	return r
}

// contrasted returns fg with at least the given contrast ratio with bg, as
// WCAG reckons it: fg itself when it has it, else fg mixed toward black
// or white, whichever contrasts more with bg, as little as reaches it.
func contrasted(fg, bg style.Color, ratio float32) style.Color {
	lb := luminance(bg)
	if contrast(luminance(fg), lb) >= ratio {
		return fg
	}
	to := style.RGB(0, 0, 0)
	if contrast(1, lb) > contrast(0, lb) {
		to = style.RGB(255, 255, 255)
	}
	lo, hi := float32(0), float32(1)
	for range 8 {
		mid := (lo + hi) / 2
		if contrast(luminance(fg.Mix(to, mid)), lb) >= ratio {
			hi = mid
		} else {
			lo = mid
		}
	}
	return fg.Mix(to, hi)
}

// luminance returns the relative luminance of an sRGB color, from 0 for
// black to 1 for white.
func luminance(c style.Color) float32 {
	return float32(0.2126*linear[c.R] + 0.7152*linear[c.G] + 0.0722*linear[c.B])
}

// linear holds each sRGB component value in linear light, from 0 to 1.
var linear = func() (t [256]float64) {
	for v := range t {
		f := float64(v) / 255
		if f <= 0.04045 {
			t[v] = f / 12.92
		} else {
			t[v] = math.Pow((f+0.055)/1.055, 2.4)
		}
	}
	return t
}()

// contrast returns the contrast ratio of two luminances, from 1 to 21.
func contrast(a, b float32) float32 {
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

type resolvedStyle struct {
	id uint16
	r  resolved
}

// buildRow makes the cache of the render state's current row, whose
// cells UnpackRowCells returned.
func (v *view) buildRow(line *rowCache, rs *vt.RenderState, cells []vt.Cell, cols int, wrapped bool, selA, selB int, hasSel, prepared bool) {
	line.clear()
	line.ok, line.filled = true, true
	line.wrapped = wrapped
	line.selA, line.selB, line.sel = selA, selB, hasSel
	cells = cells[:min(len(cells), cols)]
	if line.sel {
		// Expand a selection that starts on a wide character's trailing
		// spacer or ends on its leading cell so wide characters are never
		// highlighted in half.
		n := len(cells)
		if line.selA > 0 && line.selA < n && cells[line.selA].Wide == vt.SpacerTail {
			line.selA--
		}
		if line.selB >= 0 && line.selB < n && cells[line.selB].Wide == vt.WideChar && line.selB+1 < cols {
			line.selB++
		}
	}
	def := resolved{fg: color(v.colors.Foreground), bg: color(v.colors.Background)}
	def.shapeFg = def.fg
	styles := v.buildStyles[:0]
	rawStyleOf := func(c vt.Cell, x int) vt.Style {
		if c.Style == 0 {
			return vt.Style{}
		}
		if idx := slices.Index(v.keyStyles, c.Style); idx >= 0 {
			return v.keyStyleVals[idx]
		}
		if !prepared {
			rs.PrepareRowCells()
			prepared = true
		}
		return rs.CellStyle(x)
	}
	styleOf := func(c vt.Cell, x int) resolved {
		if c.Style == 0 {
			return def
		}
		for _, s := range styles {
			if s.id == c.Style {
				return s.r
			}
		}
		r := v.resolve(rawStyleOf(c, x))
		styles = append(styles, resolvedStyle{c.Style, r})
		return r
	}
	runText := v.runText[:0]
	runCols := v.runCols[:0]
	runWidths := v.runWidths[:0]
	var runFg style.Color
	var runVariant int
	flush := func() {
		v.shapeRun(line, runText, runCols, runWidths, runFg, runVariant)
		runText, runCols, runWidths = runText[:0], runCols[:0], runWidths[:0]
	}
	buf := v.cellBuf[:0]
	lastStyleID := uint16(0)
	lastStyle := def
	for x, c := range cells {
		if c.Wide == vt.SpacerHead {
			if x == cols-1 {
				line.spacerTail = true
			}
			continue
		}
		if c.Wide == vt.SpacerTail {
			continue
		}
		w := 1
		if c.Wide == vt.WideChar {
			w = 2
			line.wide = append(line.wide, int16(x))
		}
		st := lastStyle
		if c.Style != lastStyleID {
			st = styleOf(c, x)
			lastStyleID, lastStyle = c.Style, st
		}
		if c.HasBackground {
			bg := c.Background
			if c.Palette {
				bg = v.colors.Palette[c.Background.R]
			}
			st.bg, st.hasBg = color(bg), true
		}
		if !st.hasBg || st.bg == def.bg {
			line.filled = false
		}
		if st.hasBg && st.bg != def.bg {
			line.usedCols = max(line.usedCols, x+w)
			if n := len(line.bgs); n > 0 && line.bgs[n-1].x1 == x && line.bgs[n-1].c == st.bg {
				line.bgs[n-1].x1, line.bgs[n-1].cursor = x+w, false
			} else {
				line.bgs = append(line.bgs, bgSpan{x, x + w, st.bg, st.inverse})
			}
		}
		if st.underline != 0 {
			line.usedCols = max(line.usedCols, x+w)
			v.addDeco(line, x, x+w, st.underline, st.ulColor())
		}
		if st.strike {
			line.usedCols = max(line.usedCols, x+w)
			v.addDeco(line, x, x+w, decoStrike, st.fg)
		}
		if st.overline {
			line.usedCols = max(line.usedCols, x+w)
			v.addDeco(line, x, x+w, decoOverline, st.fg)
		}
		cp := c.Codepoint
		if cp == 0 || st.invisible {
			cp = ' '
		}
		if cp == placeholder {
			line.usedCols = max(line.usedCols, x+w)
			var marks []rune
			if c.Grapheme {
				if !prepared {
					rs.PrepareRowCells()
					prepared = true
				}
				buf = rs.CellGraphemes(x, buf[:0])
				marks = buf
				if len(marks) > 0 && marks[0] == placeholder {
					marks = marks[1:]
				}
			}
			line.holders = addHolder(line.holders, x, readHolder(rawStyleOf(c, x), marks))
			cp = ' '
		}
		if noMinContrast(cp) {
			st.fg = st.shapeFg
		}
		if drawn(cp) {
			line.usedCols = max(line.usedCols, x+w)
			line.boxes = append(line.boxes, boxCell{x, cp, st.fg})
			cp = ' '
		}
		if cp != ' ' || c.Grapheme {
			line.usedCols = max(line.usedCols, x+w)
		}
		if len(runText) > 0 && (st.variant != runVariant || st.fg != runFg) {
			if cp == ' ' {
				// A space draws nothing: it can join any run.
				st.variant, st.fg = runVariant, runFg
			} else {
				flush()
			}
		}
		if len(runText) == 0 {
			runFg, runVariant = st.fg, st.variant
		}
		if !c.Grapheme || cp == ' ' {
			runText = append(runText, cp)
			runCols = append(runCols, int16(x))
			runWidths = append(runWidths, int8(w))
			continue
		}
		if !prepared {
			rs.PrepareRowCells()
			prepared = true
		}
		buf = rs.CellGraphemes(x, buf[:0])
		if len(buf) == 0 {
			buf = append(buf, cp)
		}
		for i, r := range buf {
			runText = append(runText, r)
			runCols = append(runCols, int16(x))
			ww := int8(0) // the runes after the first share its cell
			if i == 0 {
				ww = int8(w)
			}
			runWidths = append(runWidths, ww)
		}
	}
	flush()
	v.buildStyles = styles
	v.runText, v.runCols, v.runWidths = runText, runCols, runWidths
	v.cellBuf = buf
}

func (r resolved) ulColor() style.Color {
	if r.hasUl {
		return r.ul
	}
	return r.fg
}

func (v *view) addDeco(line *rowCache, x0, x1, kind int, c style.Color) {
	if n := len(line.decos); n > 0 {
		d := &line.decos[n-1]
		if d.x1 == x0 && d.kind == kind && d.c == c {
			d.x1 = x1
			return
		}
	}
	line.decos = append(line.decos, deco{x0, x1, kind, c})
}

type asciiTable struct {
	ready, plainOK, alphaOK bool
	glyphs                  [95]ui.Glyph
	offs                    [95]float32
	fits                    [95]bool
}

const (
	asciiFullProbe  = "-> => != === <= >= :: // /* */ ++ -- && || << >> ** ?? .. __ ## $$ %% @@ ~~ ^^ \\\\ <| |> <> [] () {} ;; '' \"\" www fi fl ff 0x 0X 2x3 AV To Wa mi wm il"
	asciiAlphaProbe = "fi fl ff www 0x 0X 2x3 a, 1 AV To Wa mi wm il"
)

func (v *view) asciiTable(variant int) *asciiTable {
	t := &v.ascii[variant&3]
	if t.ready {
		return t
	}
	t.ready = true
	if v.scale <= 0 || v.cellW <= 0 || v.fitW <= 0 {
		return t
	}
	var buf [95 * 2]byte
	for i := range 95 {
		buf[2*i] = ' '
		buf[2*i+1] = byte(0x20 + i)
	}
	f := v.fonts[variant&3]
	shaped := ui.Shape(string(buf[:]), f)
	var counts [95]int
	space0 := 0
	for _, g := range shaped {
		if g.Cluster == 0 {
			space0++
		}
		if g.Cluster >= 0 && g.Cluster < len(buf) && g.Cluster%2 == 1 {
			idx := (g.Cluster - 1) / 2
			counts[idx]++
			if counts[idx] == 1 {
				t.glyphs[idx] = g
			}
		}
	}
	cw, fw := float32(v.cellW)/v.scale, float32(v.fitW)/v.scale
	for i := range 95 {
		if counts[i] != 1 {
			continue
		}
		g := t.glyphs[i]
		if g.Runes != 1 || g.RTL || !(g.Advance > 0) || fw/g.Advance < 0.95 {
			continue
		}
		if i == 0 && space0 != 1 {
			continue
		}
		t.offs[i] = float32(math.Round(float64((cw-g.Advance)/2*v.scale))) / v.scale
		t.fits[i] = true
	}
	probeOK := func(probe string) bool {
		gs := ui.Shape(probe, f)
		if len(gs) != len(probe) {
			return false
		}
		for k, g := range gs {
			if g.Cluster != k || g.Runes != 1 {
				return false
			}
			idx := int(probe[k] - 0x20)
			if counts[idx] != 1 {
				return false
			}
			want := t.glyphs[idx]
			if math.Abs(float64(g.Advance-want.Advance)) >= 1e-4 {
				return false
			}
			got := g
			got.Cluster, got.Runes, got.X, got.Advance = want.Cluster, want.Runes, want.X, want.Advance
			if got != want {
				return false
			}
		}
		return true
	}
	t.plainOK = probeOK(asciiFullProbe)
	if t.plainOK {
		t.alphaOK = true
	} else {
		t.alphaOK = probeOK(asciiAlphaProbe)
	}
	return t
}

func isAlphaFastASCII(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == ','
}

func (v *view) shapeRunASCII(line *rowCache, t *asciiTable, text []rune, cols []int16, widths []int8, fg style.Color) bool {
	needAlpha := !t.plainOK
	var prev rune
	for k, r := range text {
		if r < 0x20 || r > 0x7e || widths[k] != 1 || !t.fits[r-0x20] {
			return false
		}
		if needAlpha {
			if !isAlphaFastASCII(r) {
				return false
			}
			switch prev {
			case 'f':
				if r == 'f' || r == 'i' || r == 'l' {
					return false
				}
			case 'w':
				if r == 'w' {
					return false
				}
			default:
				if prev >= '0' && prev <= '9' && (r == 'x' || r == 'X') {
					return false
				}
			}
			prev = r
		}
	}
	cw := float32(v.cellW) / v.scale
	out := line.nextRun(fg, 0)
	out.glyphs = slices.Grow(out.glyphs, len(text))
	out.cols = slices.Grow(out.cols, len(text))
	for k, r := range text {
		idx := r - 0x20
		gl := t.glyphs[idx]
		gl.Cluster, gl.Runes = k, 1
		gl.X = float32(cols[k])*cw + t.offs[idx]
		out.glyphs = append(out.glyphs, gl)
		out.cols = append(out.cols, cols[k])
	}
	line.runs = append(line.runs, out)
	return true
}

// shapeRun shapes a run of cells and places its glyphs in their cells.
func (v *view) shapeRun(line *rowCache, text []rune, cols []int16, widths []int8, fg style.Color, variant int) {
	// Trailing spaces draw nothing.
	for len(text) > 0 && text[len(text)-1] == ' ' {
		text, cols, widths = text[:len(text)-1], cols[:len(cols)-1], widths[:len(widths)-1]
	}
	if len(text) == 0 {
		return
	}
	if t := v.asciiTable(variant); t.plainOK || t.alphaOK {
		if v.shapeRunASCII(line, t, text, cols, widths, fg) {
			return
		}
	}
	shaped := v.shape(text, variant, 1)
	cw, fw := float32(v.cellW)/v.scale, float32(v.fitW)/v.scale
	out := line.nextRun(fg, 0)
	// The glyphs of a cell, or of the cells a ligature spans, keep their
	// places relative to each other and are centered in the cells, as the
	// glyphs of fallback fonts, wider or narrower than a cell, are. Those
	// too wide, as emoji are, shrink to fit, as in Ghostty: to cells at the
	// font's own advance, so that Font.CellWidth spaces glyphs without
	// resizing them. They shrink toward the middle of the cell, in runs of
	// their own, rather than sink to the baseline.
	mid := (float32(v.baseline) - float32(v.cellH)/2) / v.scale // the middle, above the baseline
	for i := 0; i < len(shaped); {
		first := max(0, min(shaped[i].Cluster, len(cols)-1))
		col := cols[first]
		last := first // the last rune of the group
		x0, x1 := shaped[i].X, shaped[i].X+shaped[i].Advance
		j := i
		for {
			g := shaped[j]
			last = max(last, min(g.Cluster+max(g.Runes, 1), len(cols))-1)
			x0, x1 = min(x0, g.X), max(x1, g.X+g.Advance)
			if j+1 >= len(shaped) || cols[max(0, min(shaped[j+1].Cluster, len(cols)-1))] != col {
				break
			}
			j++
		}
		span := 0
		for k := first; k <= last; k++ {
			span += int(widths[k])
		}
		room := float32(max(span, 1)) * cw
		fit := float32(max(span, 1)) * fw
		group := shaped[i : j+1]
		dy := float32(0)
		if f := fit / (x1 - x0); f < 0.95 && x1 > x0 {
			// Too wide: the same text, smaller.
			f = max(f, 0.5)
			small := v.shape(text[first:last+1], variant, f)
			if len(small) > 0 {
				group, dy = small, -(1-f)*mid
				x0, x1 = small[0].X, small[0].X+small[0].Advance
				for _, g := range small {
					x0, x1 = min(x0, g.X), max(x1, g.X+g.Advance)
				}
			}
		}
		off := float32(math.Round(float64((room-(x1-x0))/2*v.scale))) / v.scale
		cellX := float32(col) * cw
		if dy != out.dy {
			if len(out.glyphs) > 0 {
				line.runs = append(line.runs, out)
			}
			out = line.nextRun(fg, dy)
		}
		for _, gl := range group {
			gl.X = cellX + off + (gl.X - x0)
			out.glyphs = append(out.glyphs, gl)
			out.cols = append(out.cols, col)
		}
		i = j + 1
	}
	line.runs = append(line.runs, out)
}

// nextRun returns an empty run of glyphs to append to the row next, with
// the slices of the run that was there when the row was made before.
func (l *rowCache) nextRun(c style.Color, dy float32) glyphRun {
	r := glyphRun{c: c, dy: dy}
	if n := len(l.runs); n < cap(l.runs) {
		old := l.runs[:n+1][n]
		r.glyphs, r.cols = old.glyphs[:0], old.cols[:0]
	}
	return r
}

// shape shapes text in a variant of the font, at a fraction of its size,
// from the cache. The cache's key is the variant, the fraction and the
// text in UTF-8, written in v.shapeKey: text shaped before costs no
// string.
func (v *view) shape(text []rune, variant int, scale float32) []ui.Glyph {
	k := append(v.shapeKey[:0], byte(variant))
	k = binary.LittleEndian.AppendUint32(k, math.Float32bits(scale))
	for _, r := range text {
		k = utf8.AppendRune(k, r)
	}
	v.shapeKey = k
	if g, ok := v.shaped.get(k); ok {
		return g
	}
	key := string(k)
	f := v.fonts[variant&3]
	f.Size *= scale
	g := ui.Shape(key[keyText:], f)
	v.shaped.put(key, g)
	return g
}

// keyText is where the text starts in a key of the cache of shaped text.
const keyText = 5

// drawSlot paints the row currently assigned to element slot, recovering
// the root view's box from the slot's Shift offset.
func (v *view) drawSlot(p *ui.Painter, slot int, r ui.Rect) {
	if v.scale == 0 {
		return
	}
	if v.preview.active {
		v.drawRow(p, slot, r)
		return
	}
	if slot < 0 || slot >= len(v.slotRow) {
		return
	}
	y := v.slotRow[slot]
	if y < 0 || y >= len(v.lines) {
		return
	}
	rootY := r.Y - v.slotShift[slot]
	if math.Abs(float64(rootY-v.box.Y)) < 1e-3 {
		rootY = v.box.Y
	}
	rootRect := ui.Rect{X: r.X, Y: rootY, W: r.W, H: r.H}
	v.drawRow(p, y, rootRect)
}

// drawRow paints row y of the grid in the view's box r: its
// backgrounds, the selection, the search's matches, the images and what
// placeholders show in it, its text, the hovered link's underline and the
// cursor, when it is in the row.
func (v *view) drawRow(p *ui.Painter, y int, r ui.Rect) {
	if v.scale == 0 {
		return
	}
	if v.preview.active {
		if v.preview.kind == previewTUI {
			v.drawTUIPreviewRow(p, y, r)
		} else {
			v.drawPreviewRow(p, y, r)
		}
		return
	}
	if y >= len(v.lines) {
		return
	}
	v.painted++
	s := v.scale
	ox, oy, cw, ch, base := v.grid(r)
	line := &v.lines[y]
	ry := oy + float32(y)*ch
	band := ui.Rect{X: r.X, Y: ry, W: r.W, H: ch}
	selection := v.theme.Selection
	if selection.A == 0 {
		selection = color(v.colors.Foreground).Alpha(0.3)
	}
	v.drawImages(p, belowBackground, ox, oy, y, band)
	for _, b := range line.bgs {
		p.Fill(ui.Rect{X: ox + float32(b.x0)*cw, Y: ry, W: float32(b.x1-b.x0) * cw, H: ch}, b.c, 0)
	}
	if line.sel {
		p.Fill(ui.Rect{X: ox + float32(line.selA)*cw, Y: ry, W: float32(line.selB-line.selA+1) * cw, H: ch}, selection, 0)
	}
	var spanBuf [4]matchSpan
	spans := spanBuf[:0]
	var matchText, selMatchText style.Color
	if len(v.matches) > 0 {
		var match, selMatch style.Color
		match, matchText, selMatch, selMatchText = v.searchColors()
		for _, m := range v.matches {
			if m.y == y {
				c := match
				if m.selected {
					c = selMatch
				}
				p.Fill(ui.Rect{X: ox + float32(m.x0)*cw, Y: ry, W: float32(m.x1-m.x0+1) * cw, H: ch}, c, 0)
				spans = append(spans, m)
			}
		}
	}
	v.drawImages(p, belowText, ox, oy, y, band)
	cur, curColor, curText, block := v.cursorRect(ox, oy, cw, ch)
	// A CursorPainter paints the cursor in the root and the overlay.
	curHere := v.cursor.Y == y && cur.W > 0 && v.painter == nil
	if block && curHere {
		p.Fill(cur, curColor, 0)
	}
	text := func(over style.Color) { v.drawText(p, line, ox, ry, cw, ch, base, over) }
	switch {
	case len(spans) > 0:
		// The text of matches takes their text's color in their cells,
		// the rest its own.
		slices.SortFunc(spans, func(a, b matchSpan) int { return a.x0 - b.x0 })
		left := r.X
		for _, m := range spans {
			a, b := ox+float32(m.x0)*cw, ox+float32(m.x1+1)*cw
			c := matchText
			if m.selected {
				c = selMatchText
			}
			p.Clip(ui.Rect{X: left, Y: ry - ch, W: a - left, H: 3 * ch}, 0, func() { text(style.Color{}) })
			p.Clip(ui.Rect{X: a, Y: ry - ch, W: b - a, H: 3 * ch}, 0, func() { text(c) })
			left = b
		}
		p.Clip(ui.Rect{X: left, Y: ry - ch, W: r.X + r.W - left, H: 3 * ch}, 0, func() { text(style.Color{}) })
	case !line.sel || v.theme.SelectionText.A == 0:
		text(style.Color{})
	default:
		// The selected text takes the selection's color in its cells,
		// as far as its glyphs reach.
		a, b := ox+float32(line.selA)*cw, ox+float32(line.selB+1)*cw
		p.Clip(ui.Rect{X: r.X, Y: ry - ch, W: a - r.X, H: 3 * ch}, 0, func() { text(style.Color{}) })
		p.Clip(ui.Rect{X: a, Y: ry - ch, W: b - a, H: 3 * ch}, 0, func() { text(v.theme.SelectionText) })
		p.Clip(ui.Rect{X: b, Y: ry - ch, W: r.X + r.W - b, H: 3 * ch}, 0, func() { text(style.Color{}) })
	}
	v.drawImages(p, aboveText, ox, oy, y, band)
	if h := v.hover; h.on() && y >= h.row && y <= h.last {
		a, b := h.cells(y, v.cols)
		v.drawDeco(p, deco{a, b, vt.UnderlineSingle, v.linkColor(line, a, b)}, ox, ry, cw, ch, base)
	}
	if !curHere {
		return
	}
	if !block {
		if v.focused || v.cursor.Style != vt.CursorBlock {
			p.Fill(cur, curColor, 0)
		} else {
			p.Border(cur, curColor, 1/s, 0)
		}
		return
	}
	// The text under a block cursor, in the cursor's text color.
	p.Clip(cur, 0, func() {
		for _, run := range line.runs {
			for i, col := range run.cols {
				if int(col) == v.cursor.X {
					p.Glyphs(run.glyphs[i:i+1], ox, ry+base+run.dy, curText)
				}
			}
		}
		for _, b := range line.boxes {
			if b.x == v.cursor.X {
				drawBox(p, b.r, ui.Rect{X: ox + float32(b.x)*cw, Y: ry, W: cw, H: ch}, curText)
			}
		}
	})
}

// drawOverlay paints what goes over the rows: an input method's
// composition and the scroll bar.
func (v *view) drawOverlay(p *ui.Painter, r ui.Rect) {
	if v.scale == 0 || v.theme == nil {
		return
	}
	v.paintCursor(p, CursorOver, r)
	if v.preedit != "" && v.focused {
		ox, oy, cw, ch, base := v.grid(r)
		v.drawPreedit(p, ox, oy, cw, ch, base)
	}
	v.drawScrollbar(p, r)
}

var (
	defaultSearchColor        = style.Hex("#ffe082")
	defaultSearchTextColor    = style.Hex("#000000")
	defaultSearchSelColor     = style.Hex("#f2a57e")
	defaultSearchSelTextColor = style.Hex("#000000")
)

// searchColors returns the colors of the search's matches and their text,
// then the selected match's: the theme's, else Ghostty's.
func (v *view) searchColors() (match, matchText, sel, selText style.Color) {
	th := v.theme
	or := func(c, def style.Color) style.Color {
		if c.A == 0 {
			return def
		}
		return c
	}
	return or(th.Search, defaultSearchColor), or(th.SearchText, defaultSearchTextColor), or(th.SearchSelected, defaultSearchSelColor), or(th.SearchSelectedText, defaultSearchSelTextColor)
}

// extendPadding paints the padding around the grid with the backgrounds
// of the cells nearest to it (Options.PaddingColor): a row's beside it,
// and the top and the bottom rows' above and below the grid, out to the
// corners.
func (v *view) extendPadding(p *ui.Painter, r ui.Rect, ox, oy, cw, ch float32) {
	if v.preview.active {
		if v.preview.kind == previewTUI {
			v.extendTUIPreviewPadding(p, r, ox, oy, cw, ch)
		} else {
			v.extendPreviewPadding(p, r, ox, oy, cw, ch)
		}
		return
	}
	if len(v.lines) == 0 {
		return
	}
	always := v.t.opts.PaddingColor == PaddingExtendAlways
	extends := func(line *rowCache) bool { return always || line.filled }
	cols := v.cols
	left, right := r.X, r.X+r.W
	gx1 := ox + float32(cols)*cw
	// The span's left and right in the view: the edges' spans reach the
	// view's edges.
	span := func(b bgSpan) (x0, x1 float32) {
		x0, x1 = ox+float32(b.x0)*cw, ox+float32(b.x1)*cw
		if b.x0 == 0 {
			x0 = left
		}
		if b.x1 >= cols {
			x1 = right
		}
		return x0, x1
	}
	top := min(v.top, len(v.lines)-1)
	for y := top; y < len(v.lines); y++ {
		line := &v.lines[y]
		if !extends(line) || len(line.bgs) == 0 {
			continue
		}
		ry := oy + float32(y)*ch
		if first := line.bgs[0]; first.x0 == 0 && !first.cursor && ox > left {
			p.Fill(ui.Rect{X: left, Y: ry, W: ox - left, H: ch}, first.c, 0)
		}
		if last := line.bgs[len(line.bgs)-1]; last.x1 >= cols && !last.cursor && right > gx1 {
			p.Fill(ui.Rect{X: gx1, Y: ry, W: right - gx1, H: ch}, last.c, 0)
		}
	}
	vertical := func(line *rowCache, y0, y1 float32) {
		if y1 <= y0 || !extends(line) {
			return
		}
		for _, b := range line.bgs {
			if b.cursor {
				continue
			}
			x0, x1 := span(b)
			p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, b.c, 0)
		}
	}
	vertical(&v.lines[top], r.Y, oy)
	vertical(&v.lines[len(v.lines)-1], oy+float32(len(v.lines)-top)*ch, r.Y+r.H)
}

// drawText draws the glyphs, drawn characters and lines of a row, in their
// colors or, when over is not zero, in over.
func (v *view) drawText(p *ui.Painter, line *rowCache, ox, ry, cw, ch, base float32, over style.Color) {
	pick := func(c style.Color) style.Color {
		if over.A > 0 {
			return over
		}
		return c
	}
	for _, run := range line.runs {
		p.Glyphs(run.glyphs, ox, ry+base+run.dy, pick(run.c))
	}
	for _, b := range line.boxes {
		drawBox(p, b.r, ui.Rect{X: ox + float32(b.x)*cw, Y: ry, W: cw, H: ch}, pick(b.c))
	}
	for _, d := range line.decos {
		d.c = pick(d.c)
		v.drawDeco(p, d, ox, ry, cw, ch, base)
	}
}

// linkColor is the color of the hovered link's underline in the line's
// columns a up to b: its text's, or the foreground's.
func (v *view) linkColor(line *rowCache, a, b int) style.Color {
	for _, run := range line.runs {
		for _, col := range run.cols {
			if int(col) >= a && int(col) < b {
				return run.c
			}
		}
	}
	return color(v.colors.Foreground)
}

// cursorRect returns the cursor's rectangle and colors, and whether it is
// a filled block, whose text shows in the cursor's text color. A cursor
// that does not show has an empty rectangle.
func (v *view) cursorRect(ox, oy, cw, ch float32) (r ui.Rect, c, text style.Color, block bool) {
	cu := v.cursor
	if !cu.InView || !cu.Visible || v.preedit != "" {
		return
	}
	if v.blinkOff {
		return
	}
	c, text = v.cursorColors()
	cx, cy := cu.X, cu.Y
	if cu.WideTail && cx > 0 {
		cx--
	}
	w := cw
	if v.preview.active {
		if v.wideAt(cy, cx) {
			w *= 2
		}
		cx, cy = v.preview.cursorX, v.preview.cursorY
	} else if v.wideAt(cy, cx) {
		w *= 2
	}
	r = ui.Rect{X: ox + float32(cx)*cw, Y: oy + float32(cy)*ch, W: w, H: ch}
	px := 1 / v.scale
	style := cu.Style
	if !v.focused && style == vt.CursorBlock {
		style = vt.CursorBlockHollow
	}
	switch style {
	case vt.CursorBar:
		r.W = max(float32(math.Round(float64(1.5*v.scale))), 1) * px
	case vt.CursorUnderline:
		h := max(float32(math.Round(float64(1.5*v.scale))), 1) * px
		r.Y, r.H = r.Y+r.H-h, h
	case vt.CursorBlockHollow:
		return r, c, text, false // stroked
	default:
		block = true
	}
	return r, c, text, block
}

// cursorColors returns the cursor's color and that of the text under a
// block.
func (v *view) cursorColors() (c, text style.Color) {
	c = color(v.colors.Foreground)
	if v.colors.HasCursor {
		c = color(v.colors.Cursor)
	}
	// The terminal's colors are opaque: the theme's cursor keeps its alpha
	// unless a program set another (OSC 12).
	if th := v.theme.Cursor; th.A > 0 && (!v.colors.HasCursor || v.colors.Cursor == rgb(th)) {
		c = th
	}
	text = color(v.colors.Background)
	if v.theme.CursorText.A > 0 {
		text = v.theme.CursorText
	}
	return c, text
}

// wideAt reports whether the cell at column x of row y holds a wide
// character.
func (v *view) wideAt(y, x int) bool {
	return y < len(v.lines) && slices.Contains(v.lines[y].wide, int16(x))
}

// drawDeco draws an underline, a strikethrough or an overline.
func (v *view) drawDeco(p *ui.Painter, d deco, ox, ry, cw, ch, base float32) {
	px := 1 / v.scale
	thick := max(float32(math.Round(float64(v.font.size*v.scale/14))), 1) * px
	x0, x1 := ox+float32(d.x0)*cw, ox+float32(d.x1)*cw
	ul := ry + base + max(float32(math.Round(float64(v.font.size*v.scale/10))), 1)*px
	switch d.kind {
	case decoStrike:
		p.Fill(ui.Rect{X: x0, Y: ry + base - v.font.size*0.3, W: x1 - x0, H: thick}, d.c, 0)
	case decoOverline:
		p.Fill(ui.Rect{X: x0, Y: ry, W: x1 - x0, H: thick}, d.c, 0)
	case vt.UnderlineDouble:
		p.Fill(ui.Rect{X: x0, Y: ul - thick, W: x1 - x0, H: thick}, d.c, 0)
		p.Fill(ui.Rect{X: x0, Y: ul + thick, W: x1 - x0, H: thick}, d.c, 0)
	case vt.UnderlineCurly:
		var path ui.Path
		amp := 1.5 * thick
		period := cw
		n := int((x1 - x0) / period * 8)
		path.MoveTo(x0, ul)
		for i := 1; i <= n; i++ {
			x := x0 + (x1-x0)*float32(i)/float32(n)
			path.LineTo(x, ul+amp*float32(math.Sin(float64((x-x0)/period*2*math.Pi))))
		}
		p.StrokePath(&path, thick, d.c)
	case vt.UnderlineDotted, vt.UnderlineDashed:
		step, dash := 2*thick, thick
		if d.kind == vt.UnderlineDashed {
			step, dash = cw/2, cw/4
		}
		for x := x0; x < x1; x += step {
			p.Fill(ui.Rect{X: x, Y: ul, W: min(dash, x1-x), H: thick}, d.c, 0)
		}
	default:
		p.Fill(ui.Rect{X: x0, Y: ul, W: x1 - x0, H: thick}, d.c, 0)
	}
}

// drawPreedit draws an input method's composition over the cursor.
func (v *view) drawPreedit(p *ui.Painter, ox, oy, cw, ch, base float32) {
	g := ui.Shape(v.preedit, v.fonts[0])
	w := float32(0)
	for _, gl := range g {
		w = max(w, gl.X+gl.Advance)
	}
	x, y := ox+float32(v.cursor.X)*cw, oy+float32(v.cursor.Y)*ch
	p.Fill(ui.Rect{X: x, Y: y, W: w, H: ch}, color(v.colors.Background), 0)
	fg := color(v.colors.Foreground)
	p.Glyphs(g, x, y+base, fg)
	p.Fill(ui.Rect{X: x, Y: y + ch - 1/v.scale, W: w, H: 1 / v.scale}, fg, 0)
}

// drawScrollbar shows where the viewport is in the scrollback, as a
// scroll container's bar does (ui.Scrollbar), while the pointer is over
// the terminal or drags the thumb, or always where the desktop keeps
// scroll bars showing (ui.Preferences); in the terminal's text color, as
// its colors are its own.
func (v *view) drawScrollbar(p *ui.Painter, r ui.Rect) {
	v.barStyle = ui.ScrollbarStyle{}.Resolve(p.Theme())
	if !v.inView && !v.barHeld && !p.Preferences().AlwaysShowScrollbars {
		return
	}
	b := bar(v.scrollbar, r)
	b.Style = v.barStyle
	p.Scrollbar(b, ui.ScrollbarState{Hovered: v.barHover, Dragging: v.barHeld, Color: color(v.colors.Foreground)})
}

// bar returns the scroll bar of the scrollback sb, along the right edge of
// box.
func bar(sb vt.Scrollbar, box ui.Rect) ui.Scrollbar {
	return ui.Scrollbar{Box: box, View: float32(sb.Len), Content: float32(sb.Total), Offset: float32(sb.Offset)}
}

// lru caches shaped text.
type lru struct {
	cap  int
	m    map[string]*lruEntry
	head lruEntry // a ring of the entries, most recent first
}

type lruEntry struct {
	k          string
	g          []ui.Glyph
	prev, next *lruEntry
}

func (c *lru) init(n int) {
	c.cap = n
	c.clear()
}

func (c *lru) clear() {
	c.m = map[string]*lruEntry{}
	c.head.prev, c.head.next = &c.head, &c.head
}

// get returns the glyphs of the key k, written in bytes.
func (c *lru) get(k []byte) ([]ui.Glyph, bool) {
	e := c.m[string(k)]
	if e == nil {
		return nil, false
	}
	c.unlink(e)
	c.front(e)
	return e.g, true
}

func (c *lru) put(k string, g []ui.Glyph) {
	if len(c.m) >= c.cap {
		last := c.head.prev
		c.unlink(last)
		delete(c.m, last.k)
	}
	e := &lruEntry{k: k, g: g}
	c.m[k] = e
	c.front(e)
}

func (c *lru) unlink(e *lruEntry) { e.prev.next, e.next.prev = e.next, e.prev }

func (c *lru) front(e *lruEntry) {
	e.prev, e.next = &c.head, c.head.next
	c.head.next.prev = e
	c.head.next = e
}
