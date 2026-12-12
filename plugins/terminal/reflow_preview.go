package terminal

import (
	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// previewSeg maps a contiguous column slice [srcX0, srcX1) from authoritative
// row v.lines[srcRow] onto destination column dstX of a preview visual row.
type previewSeg struct {
	srcRow int16
	srcX0  int16
	srcX1  int16
	dstX   int16
}

// previewRow is one visual row produced by arithmetic soft-reflow preview.
type previewRow struct {
	segStart int32
	segEnd   int32
}

// reflowPreviewState holds reusable zero-allocation buffers for render-only
// preview during live resizes when ResizeByConn keeps the VT grid at its
// previous column width: either arithmetic soft-reflow (previewReflow) for
// normal shell output, or structural edge-stretch/pinning (previewTUI) for
// alternate-screen, mouse-tracked, and box-drawn TUIs.
type reflowPreviewState struct {
	active  bool
	kind    previewKind
	cols    int
	top     int
	rows    []previewRow
	segs    []previewSeg
	tuiRows []tuiRowPlan
	cursorX int
	cursorY int
}

// layoutPreview computes visual rows for targetCols by pure integer arithmetic
// over cached v.lines without mutating the VT emulator or re-shaping glyphs.
func (v *view) layoutPreview(targetCols int) {
	p := &v.preview
	p.rows = p.rows[:0]
	p.segs = p.segs[:0]
	p.cols = targetCols
	p.cursorX, p.cursorY = 0, 0
	if targetCols <= 0 || len(v.lines) == 0 {
		p.top = 0
		return
	}

	gridCols := v.gridCols
	if gridCols <= 0 {
		gridCols = targetCols
	}

	curInView := v.cursor.InView
	curX, curY := v.cursor.X, v.cursor.Y
	if v.cursor.WideTail && curX > 0 {
		curX--
	}
	cursorMapped := false
	lastContent := 0

	nRows := len(v.lines)
	for r0 := 0; r0 < nRows; {
		rk := r0
		for rk+1 < nRows && v.lines[rk].wrapped {
			rk++
		}

		// Fast path for an empty non-wrapped row.
		if r0 == rk && v.lines[r0].usedCols == 0 {
			rowIdx := len(p.rows)
			segAt := int32(len(p.segs))
			p.rows = append(p.rows, previewRow{segStart: segAt, segEnd: segAt})
			if curInView && curY == r0 {
				p.cursorX = min(max(curX, 0), targetCols-1)
				p.cursorY = rowIdx
				cursorMapped = true
				lastContent = max(lastContent, rowIdx)
			}
			r0 = rk + 1
			continue
		}

		segStart := int32(len(p.segs))
		dstX := 0
		flushRow := func() {
			rowIdx := len(p.rows)
			segEnd := int32(len(p.segs))
			p.rows = append(p.rows, previewRow{segStart: segStart, segEnd: segEnd})
			if segEnd > segStart {
				lastContent = max(lastContent, rowIdx)
			}
			segStart = segEnd
			dstX = 0
		}

		for r := r0; r <= rk; r++ {
			line := &v.lines[r]
			rowEnd := line.usedCols
			if r < rk {
				rowEnd = gridCols
				if line.spacerTail && rowEnd > 0 {
					rowEnd--
				}
			}
			if rowEnd > gridCols {
				rowEnd = gridCols
			}

			wide := line.wide
			wideIdx := 0
			for srcX := 0; srcX < rowEnd; {
				if dstX >= targetCols {
					flushRow()
				}
				rem := targetCols - dstX
				take := min(rowEnd-srcX, rem)

				// Keep a 2-column wide character whole at the right edge.
				if take > 0 && dstX+take == targetCols {
					edgeCol := srcX + take - 1
					for wideIdx < len(wide) && int(wide[wideIdx]) < edgeCol {
						wideIdx++
					}
					if wideIdx < len(wide) && int(wide[wideIdx]) == edgeCol {
						if take > 1 {
							take--
						} else if dstX > 0 {
							flushRow()
							continue
						}
					}
				}

				if curInView && curY == r && !cursorMapped && curX >= srcX && curX < srcX+take {
					p.cursorX = dstX + (curX - srcX)
					p.cursorY = len(p.rows)
					cursorMapped = true
					lastContent = max(lastContent, p.cursorY)
				}

				p.segs = append(p.segs, previewSeg{
					srcRow: int16(r),
					srcX0:  int16(srcX),
					srcX1:  int16(srcX + take),
					dstX:   int16(dstX),
				})
				srcX += take
				dstX += take
			}

			if curInView && curY == r && !cursorMapped {
				extra := max(curX-rowEnd, 0)
				if dstX+extra >= targetCols && dstX > 0 {
					remBefore := targetCols - dstX
					flushRow()
					extra = max(extra-remBefore, 0)
				}
				p.cursorX = min(dstX+extra, targetCols-1)
				p.cursorY = len(p.rows)
				cursorMapped = true
				lastContent = max(lastContent, p.cursorY)
			}
		}

		flushRow()
		r0 = rk + 1
	}

	effectiveRows := max(lastContent+1, min(len(p.rows), v.rows))
	top := max(0, effectiveRows-v.rows)
	if curInView && cursorMapped {
		top = min(max(0, p.cursorY-v.rows+1), top)
	}
	p.top = top
}

// drawPreviewRow paints preview visual row y by translating cached runs,
// backgrounds, boxes, and decorations from v.lines without re-shaping.
func (v *view) drawPreviewRow(p *ui.Painter, y int, r ui.Rect) {
	if y < v.preview.top || y < 0 || y >= len(v.preview.rows) {
		return
	}
	v.painted++
	s := v.scale
	ox, oy, cw, ch, base := v.grid(r)
	ry := oy + float32(y)*ch
	prow := v.preview.rows[y]
	segs := v.preview.segs[prow.segStart:prow.segEnd]

	for _, seg := range segs {
		src := &v.lines[seg.srcRow]
		x0, x1 := int(seg.srcX0), int(seg.srcX1)
		dx := float32(int(seg.dstX)-x0) * cw
		for _, b := range src.bgs {
			bx0 := max(b.x0, x0)
			bx1 := min(b.x1, x1)
			if bx1 > bx0 {
				p.Fill(ui.Rect{X: ox + dx + float32(bx0)*cw, Y: ry, W: float32(bx1-bx0) * cw, H: ch}, b.c, 0)
			}
		}
	}

	cur, curColor, curText, block := v.cursorRect(ox, oy, cw, ch)
	curHere := v.preview.cursorY == y && cur.W > 0 && v.painter == nil
	if block && curHere {
		p.Fill(cur, curColor, 0)
	}

	for _, seg := range segs {
		src := &v.lines[seg.srcRow]
		x0, x1 := int(seg.srcX0), int(seg.srcX1)
		dx := float32(int(seg.dstX)-x0) * cw
		drawPreviewSegmentText(p, v, src, x0, x1, ox+dx, ry, cw, ch, base, style.Color{})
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

	// Text under a block cursor in the cursor's contrasting text color.
	p.Clip(cur, 0, func() {
		for _, seg := range segs {
			dst0 := int(seg.dstX)
			dst1 := dst0 + int(seg.srcX1-seg.srcX0)
			if v.preview.cursorX < dst0 || v.preview.cursorX >= dst1 {
				continue
			}
			srcCol := int(seg.srcX0) + (v.preview.cursorX - dst0)
			src := &v.lines[seg.srcRow]
			dx := float32(dst0-int(seg.srcX0)) * cw
			for _, run := range src.runs {
				for i, col := range run.cols {
					if int(col) == srcCol {
						p.Glyphs(run.glyphs[i:i+1], ox+dx, ry+base+run.dy, curText)
					}
				}
			}
			for _, b := range src.boxes {
				if b.x == srcCol {
					drawBox(p, b.r, ui.Rect{X: ox + dx + float32(b.x)*cw, Y: ry, W: cw, H: ch}, curText)
				}
			}
		}
	})
}

func drawPreviewSegmentText(p *ui.Painter, v *view, src *rowCache, x0, x1 int, segOX, ry, cw, ch, base float32, over style.Color) {
	pick := func(c style.Color) style.Color {
		if over.A > 0 {
			return over
		}
		return c
	}
	for _, run := range src.runs {
		c := pick(run.c)
		n := len(run.cols)
		for i := 0; i < n; {
			col := int(run.cols[i])
			if col < x0 || col >= x1 {
				i++
				continue
			}
			j := i + 1
			for j < n {
				c2 := int(run.cols[j])
				if c2 < x0 || c2 >= x1 {
					break
				}
				j++
			}
			p.Glyphs(run.glyphs[i:j], segOX, ry+base+run.dy, c)
			i = j
		}
	}
	for _, b := range src.boxes {
		if b.x >= x0 && b.x < x1 {
			drawBox(p, b.r, ui.Rect{X: segOX + float32(b.x)*cw, Y: ry, W: cw, H: ch}, pick(b.c))
		}
	}
	for _, d := range src.decos {
		dx0 := max(d.x0, x0)
		dx1 := min(d.x1, x1)
		if dx1 > dx0 {
			dd := deco{x0: dx0, x1: dx1, kind: d.kind, c: pick(d.c)}
			v.drawDeco(p, dd, segOX, ry, cw, ch, base)
		}
	}
}

// extendPreviewPadding mirrors extendPadding using preview visual rows and
// v.preview.top so PaddingExtend / PaddingExtendAlways stays aligned with
// soft-reflowed rows during live resize.
func (v *view) extendPreviewPadding(p *ui.Painter, r ui.Rect, ox, oy, cw, ch float32) {
	if len(v.preview.rows) == 0 {
		return
	}
	always := v.t.opts.PaddingColor == PaddingExtendAlways
	cols := v.preview.cols
	if cols <= 0 {
		cols = v.cols
	}
	left, right := r.X, r.X+r.W
	gx1 := ox + float32(cols)*cw
	top := min(v.preview.top, len(v.preview.rows)-1)
	rowExtends := func(prow previewRow) bool {
		if always {
			return true
		}
		segs := v.preview.segs[prow.segStart:prow.segEnd]
		if len(segs) == 0 {
			return false
		}
		covered := 0
		for _, seg := range segs {
			if !v.lines[seg.srcRow].filled {
				return false
			}
			covered += int(seg.srcX1 - seg.srcX0)
		}
		return covered >= cols
	}
	for y := top; y < len(v.preview.rows); y++ {
		prow := v.preview.rows[y]
		if !rowExtends(prow) {
			continue
		}
		segs := v.preview.segs[prow.segStart:prow.segEnd]
		if len(segs) == 0 {
			continue
		}
		ry := oy + float32(y)*ch
		first := segs[0]
		if first.dstX == 0 && ox > left {
			src := &v.lines[first.srcRow]
			for _, b := range src.bgs {
				if !b.cursor && b.x0 <= int(first.srcX0) && b.x1 > int(first.srcX0) {
					p.Fill(ui.Rect{X: left, Y: ry, W: ox - left, H: ch}, b.c, 0)
					break
				}
			}
		}
		last := segs[len(segs)-1]
		lastEnd := int(last.dstX) + int(last.srcX1-last.srcX0)
		if lastEnd >= cols && right > gx1 {
			src := &v.lines[last.srcRow]
			endCol := int(last.srcX1) - 1
			for _, b := range src.bgs {
				if !b.cursor && b.x0 <= endCol && b.x1 > endCol {
					p.Fill(ui.Rect{X: gx1, Y: ry, W: right - gx1, H: ch}, b.c, 0)
					break
				}
			}
		}
	}
	vertical := func(prow previewRow, y0, y1 float32) {
		if y1 <= y0 || !rowExtends(prow) {
			return
		}
		for _, seg := range v.preview.segs[prow.segStart:prow.segEnd] {
			src := &v.lines[seg.srcRow]
			sx0, sx1 := int(seg.srcX0), int(seg.srcX1)
			for _, b := range src.bgs {
				if b.cursor {
					continue
				}
				bx0 := max(b.x0, sx0)
				bx1 := min(b.x1, sx1)
				if bx1 <= bx0 {
					continue
				}
				dx0 := int(seg.dstX) + (bx0 - sx0)
				dx1 := int(seg.dstX) + (bx1 - sx0)
				x0, x1 := ox+float32(dx0)*cw, ox+float32(dx1)*cw
				if dx0 == 0 {
					x0 = left
				}
				if dx1 >= cols {
					x1 = right
				}
				p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, b.c, 0)
			}
		}
	}
	vertical(v.preview.rows[top], r.Y, oy)
	vertical(v.preview.rows[len(v.preview.rows)-1], oy+float32(len(v.preview.rows)-top)*ch, r.Y+r.H)
}
