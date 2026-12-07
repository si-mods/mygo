package terminal

import (
	"image"
	imgcolor "image/color"
	"math"
	"slices"

	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Screen is an immutable snapshot of a terminal's active visible viewport:
// its grid dimensions, default colors, resolved cells, cursor, and visible
// Kitty graphics placements.
type Screen struct {
	Cols, Rows int
	Foreground imgcolor.RGBA
	Background imgcolor.RGBA
	Cursor     ScreenCursor
	Lines      []ScreenLine
	Images     []ScreenImage
}

// ScreenCursor describes the cursor within Screen.
type ScreenCursor struct {
	X, Y      int
	Visible   bool
	Wide      bool
	Style     CursorStyle
	Color     imgcolor.RGBA
	TextColor imgcolor.RGBA
}

// ScreenLine is one visible row of Screen.
type ScreenLine struct {
	Cells []ScreenCell
}

// ScreenCell is one resolved cell of a ScreenLine.
type ScreenCell struct {
	// Text is the cell's UTF-8 grapheme cluster, or empty for a blank cell,
	// an invisible cell, a wide-character spacer, or a Kitty placeholder.
	Text string
	// Width is 0 for a wide-character spacer, 1 for a normal cell, or 2 for
	// the leading cell of a wide character.
	Width uint8
	// FG and BG are the resolved foreground and background colors. ShapeFG is
	// FG before minimum-contrast adjustment, used for box drawing and blocks.
	FG, BG, ShapeFG imgcolor.RGBA
	HasBG           bool
	Bold            bool
	Italic          bool
	Faint           bool
	Inverse         bool
	Invisible       bool
	Strikethrough   bool
	Overline        bool
	// Underline is 0 for none, 1 single, 2 double, 3 curly, 4 dotted, 5 dashed.
	Underline         uint8
	UnderlineColor    imgcolor.RGBA
	HasUnderlineColor bool
}

// ScreenImage is a visible Kitty graphics placement on Screen.
type ScreenImage struct {
	Image *image.NRGBA
	// Src is the source rectangle within Image, in pixels.
	Src image.Rectangle
	// Col, Row, Cols, and Rows are the placement's grid position and span in
	// cells. When Width and Height are non-zero, they give the pixel span
	// computed for the terminal's current cell size with XOffset and YOffset.
	Col, Row         int
	Cols, Rows       int
	XOffset, YOffset int
	Width, Height    int
	// Z orders the placement relative to backgrounds and text: below -(1<<30)
	// draws under cell backgrounds, negative draws under text, and >= 0 draws
	// above text.
	Z int32
}

// Screen returns a read-only snapshot of the terminal's active visible
// viewport. It is safe to call from any goroutine, including on headless
// terminals without a view.
func (t *Terminal) Screen() Screen {
	t.mu.Lock()
	if t.term == nil {
		t.mu.Unlock()
		return Screen{}
	}
	t.rmu.Lock()
	defer t.rmu.Unlock()

	if err := t.rs.BeginUpdate(t.term); err != nil {
		t.mu.Unlock()
		return Screen{}
	}
	contrast := t.opts.MinimumContrast
	theme := t.curTheme
	if theme == nil {
		theme = t.opts.Theme
	}
	cellW, cellH := t.size.cellW, t.size.cellH
	if cellW <= 0 {
		cellW = 8
	}
	if cellH <= 0 {
		cellH = 16
	}

	// Read regular and virtual Kitty image placements while t.mu is held.
	decodedImgs := map[uint32]*image.NRGBA{}
	loadImage := func(id uint32) *image.NRGBA {
		if im, ok := decodedImgs[id]; ok {
			return im
		}
		raw, ok := t.term.Image(id)
		if !ok {
			decodedImgs[id] = nil
			return nil
		}
		im := decoded(raw)
		decodedImgs[id] = im
		return im
	}
	type screenVirtual struct {
		id         uint32
		img        *image.NRGBA
		cols, rows int
		z          int32
	}
	var images []ScreenImage
	var virtual map[uint32][]screenVirtual
	t.term.Placements(func(pl vt.Placement) {
		if pl.Virtual {
			im := loadImage(pl.ImageID)
			if im == nil {
				return
			}
			if virtual == nil {
				virtual = map[uint32][]screenVirtual{}
			}
			virtual[pl.ImageID] = append(virtual[pl.ImageID], screenVirtual{
				id: pl.ID, img: im, cols: pl.ParamCols, rows: pl.ParamRows, z: pl.Z,
			})
			return
		}
		if !pl.Visible || pl.SrcW <= 0 || pl.SrcH <= 0 {
			return
		}
		im := loadImage(pl.ImageID)
		if im == nil {
			return
		}
		images = append(images, ScreenImage{
			Image:   im,
			Src:     image.Rect(pl.SrcX, pl.SrcY, pl.SrcX+pl.SrcW, pl.SrcY+pl.SrcH),
			Col:     pl.Col,
			Row:     pl.Row,
			Cols:    pl.Cols,
			Rows:    pl.Rows,
			XOffset: pl.XOffset,
			YOffset: pl.YOffset,
			Width:   pl.Width,
			Height:  pl.Height,
			Z:       pl.Z,
		})
	})
	t.mu.Unlock()

	rs := t.rs
	rs.EndUpdate()
	defer rs.Clean()

	colors := rs.Colors()
	cols, rows := rs.Size()
	cu := rs.Cursor()

	fgDef := rgbaOf(color(colors.Foreground))
	bgDef := rgbaOf(color(colors.Background))
	curColor := fgDef
	if colors.HasCursor {
		curColor = rgbaOf(color(colors.Cursor))
	}
	curText := bgDef
	if theme != nil {
		if th := theme.Cursor; th.A > 0 && (!colors.HasCursor || colors.Cursor == rgb(th)) {
			curColor = rgbaOf(th)
		}
		if theme.CursorText.A > 0 {
			curText = rgbaOf(theme.CursorText)
		}
	}

	out := Screen{
		Cols:       cols,
		Rows:       rows,
		Foreground: fgDef,
		Background: bgDef,
		Cursor: ScreenCursor{
			X:         cu.X,
			Y:         cu.Y,
			Visible:   cu.InView && cu.Visible,
			Style:     screenCursorStyle(cu.Style),
			Color:     curColor,
			TextColor: curText,
		},
		Lines: make([]ScreenLine, rows),
	}
	if cu.WideTail && out.Cursor.X > 0 {
		out.Cursor.X--
	}

	def := resolveScreenStyle(vt.Style{}, colors, contrast)
	var buf []rune
	y := 0
	for rs.Rows(); y < rows && rs.NextRow(); y++ {
		rawCells := rs.RowCells()
		lineCells := make([]ScreenCell, cols)
		var styles []struct {
			id uint16
			r  resolved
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
			r := resolveScreenStyle(rs.CellStyle(x), colors, contrast)
			styles = append(styles, struct {
				id uint16
				r  resolved
			}{c.Style, r})
			return r
		}
		var holders []holderRun
		for x := 0; x < cols; x++ {
			if x >= len(rawCells) {
				lineCells[x] = ScreenCell{Width: 1, FG: fgDef, ShapeFG: fgDef, BG: bgDef}
				continue
			}
			c := rawCells[x]
			if c.Wide == vt.SpacerTail || c.Wide == vt.SpacerHead {
				lineCells[x] = ScreenCell{Width: 0, FG: fgDef, ShapeFG: fgDef, BG: bgDef}
				continue
			}
			w := uint8(1)
			if c.Wide == vt.WideChar {
				w = 2
			}
			st := styleOf(c, x)
			if c.HasBackground {
				bg := c.Background
				if c.Palette {
					bg = colors.Palette[c.Background.R]
				}
				st.bg, st.hasBg = color(bg), true
			}
			text := ""
			cp := c.Codepoint
			if cp == placeholder {
				var marks []rune
				if c.Grapheme {
					buf = rs.CellGraphemes(x, buf[:0])
					marks = buf
					if len(marks) > 0 && marks[0] == placeholder {
						marks = marks[1:]
					}
				}
				holders = addHolder(holders, x, readHolder(rs.CellStyle(x), marks))
			} else if cp != 0 && !st.invisible {
				if c.Grapheme {
					buf = rs.CellGraphemes(x, buf[:0])
					if len(buf) > 0 {
						text = string(buf)
					} else {
						text = string(cp)
					}
				} else if cp != ' ' {
					text = string(cp)
				}
			}
			sc := ScreenCell{
				Text:              text,
				Width:             w,
				FG:                rgbaOf(st.fg),
				BG:                rgbaOf(st.bg),
				ShapeFG:           rgbaOf(st.shapeFg),
				HasBG:             st.hasBg && st.bg != def.bg,
				Bold:              st.variant&1 != 0,
				Italic:            st.variant&2 != 0,
				Faint:             st.fg.A < 255 && st.fg.A > 0,
				Inverse:           st.inverse,
				Invisible:         st.invisible,
				Strikethrough:     st.strike,
				Overline:          st.overline,
				Underline:         uint8(st.underline),
				UnderlineColor:    rgbaOf(st.ulColor()),
				HasUnderlineColor: st.hasUl,
			}
			if cp != 0 && noMinContrast(cp) {
				sc.FG = sc.ShapeFG
			}
			lineCells[x] = sc
		}
		out.Lines[y] = ScreenLine{Cells: lineCells}
		if len(holders) > 0 && len(virtual) > 0 {
			for _, h := range holders {
				list := virtual[h.image]
				var best screenVirtual
				found := false
				for _, vi := range list {
					if h.placement != 0 {
						if vi.id == h.placement {
							best, found = vi, true
							break
						}
						continue
					}
					if !found || vi.id < best.id {
						best, found = vi, true
					}
				}
				if !found {
					continue
				}
				vi := virtualImage{
					id:   best.id,
					imgW: best.img.Bounds().Dx(),
					imgH: best.img.Bounds().Dy(),
					cols: best.cols,
					rows: best.rows,
				}
				src, dst, ok := holderRegion(h, vi, cellW, cellH)
				if !ok {
					continue
				}
				images = append(images, ScreenImage{
					Image:   best.img,
					Src:     image.Rect(int(math.Floor(float64(src.X))), int(math.Floor(float64(src.Y))), int(math.Ceil(float64(src.X+src.W))), int(math.Ceil(float64(src.Y+src.H)))),
					Col:     h.x,
					Row:     y,
					Cols:    h.w,
					Rows:    1,
					XOffset: int(math.Round(float64(dst.X))),
					YOffset: int(math.Round(float64(dst.Y))),
					Width:   int(math.Round(float64(dst.W))),
					Height:  int(math.Round(float64(dst.H))),
					Z:       best.z,
				})
			}
		}
	}
	for ; y < rows; y++ {
		lineCells := make([]ScreenCell, cols)
		for x := range lineCells {
			lineCells[x] = ScreenCell{Width: 1, FG: fgDef, ShapeFG: fgDef, BG: bgDef}
		}
		out.Lines[y] = ScreenLine{Cells: lineCells}
	}
	if out.Cursor.Visible && out.Cursor.Y >= 0 && out.Cursor.Y < len(out.Lines) && out.Cursor.X >= 0 && out.Cursor.X < len(out.Lines[out.Cursor.Y].Cells) {
		out.Cursor.Wide = out.Lines[out.Cursor.Y].Cells[out.Cursor.X].Width == 2
	}
	slices.SortStableFunc(images, func(a, b ScreenImage) int { return int(a.Z) - int(b.Z) })
	out.Images = images
	return out
}

// RenderImage renders the terminal's active visible viewport to an RGBA image
// at scale device pixels per DIP using MyGo's software renderer. It returns
// (nil, false) when the host has no native text engine (such as a minimal
// headless Linux system without Pango/Cairo) or when the terminal is closed.
//
// RenderImage is intended for headless or snapshot terminals; callers should
// not invoke it concurrently with an active window displaying the same Terminal.
func (t *Terminal) RenderImage(scale float32) (*image.RGBA, bool) {
	if len(ui.FontFamilies()) == 0 {
		return nil, false
	}
	if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
		scale = 1
	}
	t.mu.Lock()
	if t.term == nil {
		t.mu.Unlock()
		return nil, false
	}
	cols, rows := t.term.Size()
	f := t.font()
	px, py := t.opts.padding()
	oldV := t.v
	t.v = nil
	t.mu.Unlock()
	if cols <= 0 || rows <= 0 {
		t.mu.Lock()
		t.v = oldV
		t.mu.Unlock()
		return nil, false
	}

	fk := f.key(scale)
	font0 := fk.variant(0)
	m := font0.Metrics()
	adv := float32(0)
	for _, g := range ui.Shape(asciiPrintable, font0) {
		adv = max(adv, g.Advance)
	}
	if adv <= 0 {
		t.mu.Lock()
		t.v = oldV
		t.mu.Unlock()
		return nil, false
	}
	cellW := max(int(math.Ceil(float64(adv*fk.cellWidth*scale-0.05))), 1)
	cellH := max(int(math.Ceil(float64((m.Ascent+m.Descent+m.LineGap)*fk.lineHeight*scale-0.05))), 1)
	ox, oy := int(math.Round(float64(px*scale))), int(math.Round(float64(py*scale)))
	pixW := cols*cellW + 2*ox
	pixH := rows*cellH + 2*oy
	dipW := max(int(math.Ceil(float64(pixW)/float64(scale))), 1)
	dipH := max(int(math.Ceil(float64(pixH)/float64(scale))), 1)

	img := ui.Render(func() {
		View(t).Style(style.Width(style.Fill), style.Height(style.Fill))
	}, dipW, dipH, scale)

	t.mu.Lock()
	t.v = oldV
	if oldV == nil {
		t.draw.Store(nil)
	}
	t.mu.Unlock()

	if img == nil {
		return nil, false
	}
	b := img.Bounds()
	if b.Dx() == pixW && b.Dy() == pixH {
		return img, true
	}
	w, h := min(pixW, b.Dx()), min(pixH, b.Dy())
	cropped := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcOff := y * img.Stride
		dstOff := y * cropped.Stride
		copy(cropped.Pix[dstOff:dstOff+w*4], img.Pix[srcOff:srcOff+w*4])
	}
	return cropped, true
}

func resolveScreenStyle(s vt.Style, colors vt.Colors, contrast float32) resolved {
	pal := &colors.Palette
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
	r.fg, _ = col(s.FG, colors.Foreground)
	r.bg, r.hasBg = col(s.BG, colors.Background)
	r.ul, r.hasUl = col(s.UnderlineColor, colors.Foreground)
	if s.Inverse {
		r.fg, r.bg, r.hasBg, r.inverse = r.bg, r.fg, true, true
	}
	r.shapeFg = r.fg
	if contrast > 1 {
		r.fg = contrasted(r.fg, r.bg, contrast)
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

func screenCursorStyle(s vt.CursorStyle) CursorStyle {
	switch s {
	case vt.CursorBar:
		return CursorBar
	case vt.CursorUnderline:
		return CursorUnderline
	}
	return CursorBlock
}

func rgbaOf(c style.Color) imgcolor.RGBA {
	return imgcolor.RGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}
