package terminal

import (
	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/ui"
)

// placeholder is the character of a cell that shows part of an image
// placed virtually (Kitty graphics' Unicode placeholders), as yazi shows
// its previews: the cell's foreground color is the image's id, its
// underline color the placement's, and its combining marks the row and
// column of the image it shows.
const placeholder = vt.PlaceholderRune

// StripPlaceholders replaces Kitty graphics Unicode placeholder clusters
// (U+10EEEE plus row/column/id diacritics) with spaces and trims trailing
// spaces on affected lines.
func StripPlaceholders(s string) string { return vt.StripPlaceholders(s) }

// holderRun is a run of placeholder cells of a row, from column x for w
// columns, that show one row of a virtual placement of an image, from
// cell row, col of it.
type holderRun struct {
	x, w             int
	image, placement uint32
	row, col         int
	high             int // the image id's high byte, -1 when left out
}

// holderCell is what a placeholder cell says: row, col and high are -1
// when it leaves them out.
type holderCell struct {
	image, placement uint32 // image's low 24 bits
	row, col, high   int
}

// readHolder reads a placeholder cell of a style and combining marks.
// Marks not in the table count as left out, as in Kitty and Ghostty.
func readHolder(s vt.Style, marks []rune) holderCell {
	h := holderCell{image: colorID(s.FG), placement: colorID(s.UnderlineColor), row: -1, col: -1, high: -1}
	if len(marks) > 0 {
		h.row = diacritic(marks[0])
	}
	if len(marks) > 1 {
		h.col = diacritic(marks[1])
	}
	if len(marks) > 2 {
		if d := diacritic(marks[2]); d < 256 {
			h.high = d
		}
	}
	return h
}

// colorID is the id a color gives: a palette index, or 24 bits of RGB.
func colorID(c vt.Color) uint32 {
	switch c.Kind {
	case 1:
		return uint32(c.Index)
	case 2:
		return uint32(c.RGB.R)<<16 | uint32(c.RGB.G)<<8 | uint32(c.RGB.B)
	}
	return 0
}

// addHolder adds a placeholder cell at column x to the row's runs: it
// continues the run to its left when it is of the same image and
// placement and leaves out what would continue it, or says the same, and
// starts a run otherwise, at row and column 0 of what it leaves out.
func addHolder(runs []holderRun, x int, h holderCell) []holderRun {
	if n := len(runs); n > 0 {
		r := &runs[n-1]
		if r.x+r.w == x && r.image&0xffffff == h.image && r.placement == h.placement &&
			(h.row < 0 || h.row == r.row) && (h.col < 0 || h.col == r.col+r.w) && (h.high < 0 || h.high == r.high) {
			r.w++
			return runs
		}
	}
	r := holderRun{x: x, w: 1, image: h.image, placement: h.placement, row: max(h.row, 0), col: max(h.col, 0), high: h.high}
	if h.high >= 0 {
		r.image |= uint32(h.high) << 24
	}
	return append(runs, r)
}

// virtualImage is a virtual placement of an image, which placeholder
// cells show: cols and rows are the cells the image fits in, 0 for those
// its size takes.
type virtualImage struct {
	id         uint32
	bmp        *ui.Bitmap
	imgW, imgH int
	cols, rows int
	layer      int
}

// virtualFor returns the virtual placement that placeholders of an image
// and placement show: placement's, or for 0 the image's of the lowest id.
func (v *view) virtualFor(image, placement uint32) (virtualImage, bool) {
	var best virtualImage
	found := false
	for _, vi := range v.virtual[image] {
		if placement != 0 {
			if vi.id == placement {
				return vi, true
			}
			continue
		}
		if !found || vi.id < best.id {
			best, found = vi, true
		}
	}
	return best, found
}

// holderRegion returns the part of a virtual placement's image that a run
// of placeholders shows, src in the image's pixels, and where it goes, dst
// from the run's top left in device pixels: the image fits the
// placement's cells, centered, as in Ghostty. ok is false when the run
// shows none of it.
func holderRegion(h holderRun, vi virtualImage, cw, ch int) (src, dst ui.Rect, ok bool) {
	cols, rows := vi.cols, vi.rows
	if rows <= 0 {
		rows = (vi.imgH + ch - 1) / ch
	}
	if cols <= 0 {
		cols = (vi.imgW + cw - 1) / cw
	}
	if cols <= 0 || rows <= 0 || vi.imgW <= 0 || vi.imgH <= 0 {
		return src, dst, false
	}
	iw, ih := float32(vi.imgW), float32(vi.imgH)
	pw, ph := float32(cols*cw), float32(rows*ch)
	scale := min(pw/iw, ph/ih)
	img := ui.Rect{X: (pw - iw*scale) / 2, Y: (ph - ih*scale) / 2, W: iw * scale, H: ih * scale}
	run := ui.Rect{X: float32(h.col * cw), Y: float32(h.row * ch), W: float32(h.w * cw), H: float32(ch)}
	x0, y0 := max(img.X, run.X), max(img.Y, run.Y)
	x1, y1 := min(img.X+img.W, run.X+run.W), min(img.Y+img.H, run.Y+run.H)
	if x1 <= x0 || y1 <= y0 {
		return src, dst, false
	}
	src = ui.Rect{X: (x0 - img.X) / scale, Y: (y0 - img.Y) / scale, W: (x1 - x0) / scale, H: (y1 - y0) / scale}
	dst = ui.Rect{X: x0 - run.X, Y: y0 - run.Y, W: x1 - x0, H: y1 - y0}
	return src, dst, true
}

// drawHolders draws what placeholder cells show of the virtual
// placements of a layer, within grid.
func (v *view) drawHolders(p *ui.Painter, layer int, ox, oy float32, y int, grid ui.Rect) {
	s := v.scale
	{
		for _, h := range v.lines[y].holders {
			vi, ok := v.virtualFor(h.image, h.placement)
			if !ok || vi.layer != layer {
				continue
			}
			src, dst, ok := holderRegion(h, vi, v.cellW, v.cellH)
			if !ok {
				continue
			}
			dst.X = ox + (float32(h.x*v.cellW)+dst.X)/s
			dst.Y = oy + (float32(y*v.cellH)+dst.Y)/s
			dst.W, dst.H = dst.W/s, dst.H/s
			p.Clip(grid, 0, func() { p.ImageRegion(vi.bmp, src, dst) })
		}
	}
}

// diacritic returns the number a combining mark stands for in a
// placeholder's row, column or id, -1 for none.
func diacritic(r rune) int {
	return vt.PlaceholderDiacritic(r)
}
