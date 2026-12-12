package terminal

import (
	"slices"

	"github.com/egoist/mygo/plugins/terminal/internal/vt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type previewKind uint8

const (
	previewNone previewKind = iota
	previewReflow
	previewTUI
)

type tuiRowKind uint8

const (
	tuiRowPlain tuiRowKind = iota
	tuiRowRule
	tuiRowBoxHoriz
	tuiRowBoxVert
)

// tuiRowPlan describes how one authoritative VT row stretches or trims to
// targetCols without mutating the VT emulator or re-shaping glyphs.
type tuiRowPlan struct {
	kind       tuiRowKind
	rightCol   int16
	pinCol     int16
	rightRune  rune
	rightColor style.Color
	fillRune   rune
	fillColor  style.Color
}

func isHorizRule(r rune) bool {
	return r == '─' || r == '━' || r == '═'
}

func isVertBorder(r rune) bool {
	return r == '│' || r == '┃' || r == '║'
}

func isBoxCorner(r rune) bool {
	switch r {
	case '┌', '┐', '└', '┘', '╭', '╮', '╯', '╰', '╔', '╗', '╚', '╝',
		'╒', '╓', '╕', '╖', '╘', '╙', '╛', '╜':
		return true
	}
	return false
}

func isRightBorder(r rune) bool {
	switch r {
	case '│', '┃', '║',
		'┐', '┘', '╮', '╯', '╗', '╝', '╕', '╖', '╛', '╜',
		'┤', '╣', '┫', '┨', '╡', '╢', '┥', '┦', '┧', '┩', '┪':
		return true
	}
	return false
}

func isHorizRulePart(r rune) bool {
	if isHorizRule(r) {
		return true
	}
	switch r {
	case '┬', '┴', '┼', '├', '┤', '╞', '╡', '╤', '╧', '╪', '╟', '╢', '╠', '╣', '╦', '╩', '╬',
		'┳', '┻', '╋', '┣', '┫':
		return true
	}
	return false
}

// looksLikeFixedLayout reports whether cached screen rows belong to a
// fixed-layout / box-drawn TUI (such as a normal-screen Ink or agent UI)
// rather than ordinary scrolling shell text. Pure integer scan, zero allocs.
func looksLikeFixedLayout(lines []rowCache, cols int) bool {
	if len(lines) == 0 || cols < 16 {
		return false
	}
	minRule := max(16, cols/2)
	minPainted := max(12, cols*3/4)
	corners := 0
	vertRows := 0
	paintedRows := 0
	topLimit := min(2, len(lines))
	bottomStart := max(0, len(lines)-3)

	for y := range lines {
		line := &lines[y]
		// 1. Scan box-drawing cells for horizontal rules, corners, and vertical borders.
		if len(line.boxes) > 0 {
			runLen := 0
			lastRuleX := -2
			hasEdgeVert := false
			vertCount := 0
			for _, b := range line.boxes {
				if isBoxCorner(b.r) {
					corners++
				}
				if isVertBorder(b.r) {
					vertCount++
					if b.x <= 1 || b.x >= cols-2 {
						hasEdgeVert = true
					}
				}
				if isHorizRulePart(b.r) {
					if b.x == lastRuleX+1 {
						runLen++
					} else {
						runLen = 1
					}
					lastRuleX = b.x
					if runLen >= minRule {
						return true
					}
				} else {
					runLen = 0
					lastRuleX = -2
				}
			}
			if hasEdgeVert || vertCount >= 2 {
				vertRows++
			}
		}

		// 2. Scan painted background spans for full-width status/header/footer bars.
		painted := 0
		if line.filled {
			painted = cols
		} else {
			for _, b := range line.bgs {
				if !b.cursor && b.x1 > b.x0 {
					painted += b.x1 - b.x0
				}
			}
		}
		if painted >= minPainted {
			paintedRows++
			if y < topLimit || y >= bottomStart {
				return true
			}
		}
	}
	return corners >= 2 || vertRows >= 3 || paintedRows >= 2
}

// layoutTUIPreview builds 1:1 structural stretch/pin plans for targetCols over
// cached v.lines without mutating the VT emulator or re-shaping glyphs.
func (v *view) layoutTUIPreview(targetCols int) {
	p := &v.preview
	p.rows = p.rows[:0]
	p.segs = p.segs[:0]
	p.cols = targetCols
	p.top = v.top
	p.cursorX, p.cursorY = 0, 0
	if targetCols <= 0 || len(v.lines) == 0 {
		p.tuiRows = p.tuiRows[:0]
		return
	}

	gridCols := v.gridCols
	if gridCols <= 0 {
		gridCols = targetCols
	}

	if v.cursor.InView {
		cx := v.cursor.X
		if v.cursor.WideTail && cx > 0 {
			cx--
		}
		p.cursorX = min(max(cx, 0), targetCols-1)
		p.cursorY = min(max(v.cursor.Y, 0), len(v.lines)-1)
	}

	nRows := len(v.lines)
	if cap(p.tuiRows) < nRows {
		p.tuiRows = make([]tuiRowPlan, nRows)
	}
	p.tuiRows = p.tuiRows[:nRows]

	for y := range nRows {
		p.tuiRows[y] = planTUIRow(&v.lines[y], gridCols, targetCols)
	}
}

func planTUIRow(line *rowCache, gridCols, targetCols int) tuiRowPlan {
	boxes := line.boxes
	if len(boxes) == 0 {
		return tuiRowPlan{kind: tuiRowPlain}
	}
	last := boxes[len(boxes)-1]
	rightCol := last.x
	if rightCol < gridCols-2 || rightCol >= gridCols {
		return tuiRowPlan{kind: tuiRowPlain}
	}
	rightMargin := gridCols - 1 - rightCol
	pinCol := targetCols - 1 - rightMargin

	// Case 1: Full-width right border or corner (box top/bottom/divider or interior edge).
	if isRightBorder(last.r) {
		minPin := 1
		if boxes[0].x < rightCol {
			minPin = boxes[0].x + 1
		}
		if pinCol < minPin || pinCol >= targetCols {
			return tuiRowPlan{kind: tuiRowPlain}
		}
		if len(boxes) >= 2 {
			prev := boxes[len(boxes)-2]
			if prev.x == rightCol-1 && isHorizRule(prev.r) {
				return tuiRowPlan{
					kind:       tuiRowBoxHoriz,
					rightCol:   int16(rightCol),
					pinCol:     int16(pinCol),
					rightRune:  last.r,
					rightColor: last.c,
					fillRune:   prev.r,
					fillColor:  prev.c,
				}
			}
		}
		return tuiRowPlan{
			kind:       tuiRowBoxVert,
			rightCol:   int16(rightCol),
			pinCol:     int16(pinCol),
			rightRune:  last.r,
			rightColor: last.c,
		}
	}

	// Case 2: Full-width horizontal divider rule without right corner (e.g. ──────────).
	if isHorizRule(last.r) {
		runLen := 1
		for i := len(boxes) - 2; i >= 0; i-- {
			if boxes[i].x == boxes[i+1].x-1 && boxes[i].r == last.r {
				runLen++
			} else {
				break
			}
		}
		if runLen >= 4 && pinCol >= 0 && pinCol < targetCols {
			return tuiRowPlan{
				kind:      tuiRowRule,
				rightCol:  int16(rightCol),
				pinCol:    int16(pinCol),
				fillRune:  last.r,
				fillColor: last.c,
			}
		}
	}

	return tuiRowPlan{kind: tuiRowPlain}
}

// adjustTUIBg maps an authoritative bgSpan [x0, x1) into targetCols according
// to plan so full-width bars and shaded box interiors stretch or trim smoothly.
func adjustTUIBg(b bgSpan, plan tuiRowPlan, gridCols, targetCols int) (x0, x1 int) {
	x0, x1 = b.x0, b.x1
	if b.cursor {
		return min(x0, targetCols), min(x1, targetCols)
	}
	switch plan.kind {
	case tuiRowBoxHoriz, tuiRowBoxVert:
		rc := int(plan.rightCol)
		pc := int(plan.pinCol)
		if x0 == rc && x1 == rc+1 {
			return pc, min(pc+1, targetCols)
		}
		switch {
		case x1 >= gridCols:
			x1 = targetCols
		case x1 == rc+1:
			x1 = min(pc+1, targetCols)
		case x1 == rc:
			x1 = pc
		}
	case tuiRowRule:
		rc := int(plan.rightCol)
		pc := int(plan.pinCol)
		if x1 >= gridCols {
			x1 = targetCols
		} else if x1 == rc+1 {
			x1 = min(pc+1, targetCols)
		}
	default:
		if x1 >= gridCols {
			x1 = targetCols
		}
	}
	if x0 > targetCols {
		x0 = targetCols
	}
	if x1 > targetCols {
		x1 = targetCols
	}
	return x0, x1
}

// drawTUIPreviewRow paints authoritative row y with structural edge-stretching
// and right-border pinning for targetCols, without re-shaping any glyph runs.
func (v *view) drawTUIPreviewRow(p *ui.Painter, y int, r ui.Rect) {
	if y < v.preview.top || y < 0 || y >= len(v.lines) || y >= len(v.preview.tuiRows) {
		return
	}
	v.painted++
	s := v.scale
	ox, oy, cw, ch, base := v.grid(r)
	ry := oy + float32(y)*ch
	line := &v.lines[y]
	plan := v.preview.tuiRows[y]
	targetCols := v.preview.cols
	if targetCols <= 0 {
		targetCols = v.cols
	}
	gridCols := v.gridCols
	if gridCols <= 0 {
		gridCols = targetCols
	}

	// 1. Backgrounds (stretched or trimmed cleanly).
	for _, b := range line.bgs {
		bx0, bx1 := adjustTUIBg(b, plan, gridCols, targetCols)
		if bx1 > bx0 {
			p.Fill(ui.Rect{X: ox + float32(bx0)*cw, Y: ry, W: float32(bx1-bx0) * cw, H: ch}, b.c, 0)
		}
	}

	// 2. Block cursor background.
	cur, curColor, curText, block := v.cursorRect(ox, oy, cw, ch)
	curHere := v.preview.cursorY == y && cur.W > 0 && v.painter == nil
	if block && curHere {
		p.Fill(cur, curColor, 0)
	}

	// 3. Content clip boundary (exclusive column).
	clipCol := targetCols
	switch plan.kind {
	case tuiRowBoxHoriz, tuiRowBoxVert:
		clipCol = min(int(plan.rightCol), int(plan.pinCol))
	case tuiRowRule:
		clipCol = min(int(plan.rightCol)+1, int(plan.pinCol)+1)
	}
	// Keep a 2-col wide glyph from bleeding across clipCol into a pinned border or view edge.
	glyphLimit := clipCol
	if glyphLimit > 0 && slices.Contains(line.wide, int16(glyphLimit-1)) {
		glyphLimit--
	}

	drawPreviewSegmentText(p, v, line, 0, glyphLimit, ox, ry, cw, ch, base, style.Color{})
	// If glyphLimit stepped back 1 col for a wide char, still draw any box/deco at clipCol-1.
	if glyphLimit < clipCol {
		for _, b := range line.boxes {
			if b.x == glyphLimit {
				drawBox(p, b.r, ui.Rect{X: ox + float32(b.x)*cw, Y: ry, W: cw, H: ch}, b.c)
			}
		}
	}

	// 4. Stretched horizontal rules and right-pinned box borders/corners.
	switch plan.kind {
	case tuiRowBoxHoriz:
		for x := int(plan.rightCol); x < int(plan.pinCol); x++ {
			drawBox(p, plan.fillRune, ui.Rect{X: ox + float32(x)*cw, Y: ry, W: cw, H: ch}, plan.fillColor)
		}
		drawBox(p, plan.rightRune, ui.Rect{X: ox + float32(plan.pinCol)*cw, Y: ry, W: cw, H: ch}, plan.rightColor)
	case tuiRowBoxVert:
		drawBox(p, plan.rightRune, ui.Rect{X: ox + float32(plan.pinCol)*cw, Y: ry, W: cw, H: ch}, plan.rightColor)
	case tuiRowRule:
		for x := int(plan.rightCol) + 1; x <= int(plan.pinCol); x++ {
			drawBox(p, plan.fillRune, ui.Rect{X: ox + float32(x)*cw, Y: ry, W: cw, H: ch}, plan.fillColor)
		}
	}

	// 5. Cursor foreground / hollow border.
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
	p.Clip(cur, 0, func() {
		cx := v.preview.cursorX
		if (plan.kind == tuiRowBoxHoriz || plan.kind == tuiRowBoxVert) && cx == int(plan.pinCol) {
			drawBox(p, plan.rightRune, ui.Rect{X: ox + float32(cx)*cw, Y: ry, W: cw, H: ch}, curText)
			return
		}
		if cx < glyphLimit {
			for _, run := range line.runs {
				for i, col := range run.cols {
					if int(col) == cx {
						p.Glyphs(run.glyphs[i:i+1], ox, ry+base+run.dy, curText)
					}
				}
			}
		}
		if cx < clipCol {
			for _, b := range line.boxes {
				if b.x == cx {
					drawBox(p, b.r, ui.Rect{X: ox + float32(b.x)*cw, Y: ry, W: cw, H: ch}, curText)
				}
			}
		}
	})
}

// extendTUIPreviewPadding extends PaddingExtend / PaddingExtendAlways into the
// view padding using adjusted TUI background spans for targetCols.
func (v *view) extendTUIPreviewPadding(p *ui.Painter, r ui.Rect, ox, oy, cw, ch float32) {
	if len(v.lines) == 0 || len(v.preview.tuiRows) < len(v.lines) {
		return
	}
	always := v.t.opts.PaddingColor == PaddingExtendAlways
	extends := func(line *rowCache) bool { return always || line.filled }
	cols := v.preview.cols
	if cols <= 0 {
		cols = v.cols
	}
	gridCols := v.gridCols
	if gridCols <= 0 {
		gridCols = cols
	}
	left, right := r.X, r.X+r.W
	gx1 := ox + float32(cols)*cw
	top := min(v.preview.top, len(v.lines)-1)

	for y := top; y < len(v.lines); y++ {
		line := &v.lines[y]
		if !extends(line) || len(line.bgs) == 0 {
			continue
		}
		plan := v.preview.tuiRows[y]
		ry := oy + float32(y)*ch
		if first := line.bgs[0]; first.x0 == 0 && !first.cursor && ox > left {
			p.Fill(ui.Rect{X: left, Y: ry, W: ox - left, H: ch}, first.c, 0)
		}
		last := line.bgs[len(line.bgs)-1]
		if !last.cursor && right > gx1 {
			_, bx1 := adjustTUIBg(last, plan, gridCols, cols)
			if bx1 >= cols {
				p.Fill(ui.Rect{X: gx1, Y: ry, W: right - gx1, H: ch}, last.c, 0)
			}
		}
	}

	vertical := func(y int, y0, y1 float32) {
		line := &v.lines[y]
		if y1 <= y0 || !extends(line) {
			return
		}
		plan := v.preview.tuiRows[y]
		for _, b := range line.bgs {
			if b.cursor {
				continue
			}
			bx0, bx1 := adjustTUIBg(b, plan, gridCols, cols)
			if bx1 <= bx0 {
				continue
			}
			x0, x1 := ox+float32(bx0)*cw, ox+float32(bx1)*cw
			if bx0 == 0 {
				x0 = left
			}
			if bx1 >= cols {
				x1 = right
			}
			p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, b.c, 0)
		}
	}
	vertical(top, r.Y, oy)
	vertical(len(v.lines)-1, oy+float32(len(v.lines)-top)*ch, r.Y+r.H)
}
