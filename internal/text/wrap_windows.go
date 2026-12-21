//go:build windows && (amd64 || arm64)

package text

import (
	"math"
	"slices"
)

// DirectWrite's wrapping from one line (wrap.go). DirectWrite lays a text out
// again at each width, a text layout of its own with its runs analyzed and
// shaped anew. Plain Latin and safe CJK/mixed paragraphs wrapped across widths
// are shaped once into one line instead, kept while frames wrap them, and
// their lines take their glyphs from it. A line DirectWrite could break
// otherwise has the whole text laid out by DirectWrite.

// wholeKey is a text of a text format (formatKey), which its hash stands for.
type wholeKey struct {
	format formatKey
	text   uint64
}

// keptWhole is a text shaped into one line, nil when it does not come out
// with a glyph for each rune from left to right, kept across frames.
type keptWhole struct {
	text  []rune
	whole *shapedWhole
	used  uint64
}

// keptWholeFrames is how many frames a text stays kept unused: windows take
// turns, so a text wrapping again in each frame of its window may wait for
// the others'.
const keptWholeFrames = 8

// wrapsFromWhole reports whether text of a style and spans, wrapped to width
// in a direction, may be wrapped from its one line.
func wrapsFromWhole(text []rune, style Style, spans []Span, width float32, rtl, wholeWords bool) bool {
	return width > 0 && len(spans) == 0 && !rtl && !wholeWords && style.tabStop <= 0 && style.LetterSpacing == 0 && style.Features == "" &&
		!keepsAnyWords(style.Lang, nil) && plainOrCJK(text) && !languageShapes(text, style.Lang)
}

// wrapWhole wraps text from its one line, or returns nil for DirectWrite to
// wrap it.
func (e *dwrite) wrapWhole(text []rune, style Style, width float32) []shapedLine {
	family, custom := e.family(style.Family)
	format := formatKey{style.Family, family, custom, style.weight(), style.Italic, style.FontSize(), style.Lang}
	f := e.wrapFonts[format]
	if f == nil {
		f = &wrapFont{}
		e.wrapFonts[format] = f
	}
	if f.disagreed {
		return nil
	}
	key := wholeKey{format, textHash(e.textSeed, text)}
	kept := e.wholes[key]
	// Texts of one hash are rare: one takes the other's place.
	if kept == nil || !slices.Equal(kept.text, text) {
		// A long paragraph starting with a long non-plain word, as compact
		// JSON, usually falls back to DirectWrite. Estimate in ems to skip
		// the speculative layout without losing reuse on a cache hit.
		if float32(len(text))*style.FontSize() > 4*width {
			i := 0
			for i < len(text) && text[i] != ' ' {
				i++
			}
			if float32(i)*style.FontSize() >= width && !plainWord(text[:i]) {
				return nil
			}
		}
		kept = &keptWhole{text: slices.Clone(text), whole: e.shapeWhole(text, style)}
		e.wholes[key] = kept
	}
	kept.used = e.frame
	w := kept.whole
	if w == nil {
		return nil
	}
	n := len(text)
	// As shapeText wraps.
	limit := float64(width) + 1e-3
	var lines []shapedLine
	mark := len(e.shapeScratch.lines)
	for start := 0; start < n; {
		end, pen, plain := start, w.pens[start], true
		last := rune(0) // the last character of the last segment that fits
		hadSpace := false
		for i := start; i < n; {
			segEnd, next, segPlain := nextWrapSegment(text, i)
			fits := w.pens[segEnd]-pen <= limit
			plain = segPlain
			if !fits {
				break
			}
			if segEnd > i {
				last = text[segEnd-1]
			}
			hadSpace = next > segEnd
			i = next
			end = i
		}
		if end == start || end < n && (!plain || !breaksAcross(last, text[end], hadSpace)) {
			// The first segment does not fit, the next may break inside, or
			// the boundary before it may not break.
			return nil
		}
		// DirectWrite shapes the whole text before breaking it into lines,
		// whose glyphs keep their advances, and draws the spaces ending a
		// line as a run of their own. Multi-font lines (e.g. Latin + CJK)
		// split runs whenever the resolved font changes.
		glyphs := e.glyphRoom(end - start)
		for i := start; i < end; i++ {
			glyphs[i-start] = Glyph{Font: w.fontAt(i), ID: w.ids[i], X: float32(w.pens[i] - pen), Advance: w.advances[i], Cluster: i}
		}
		spaces := end
		for spaces > start && text[spaces-1] == ' ' {
			spaces--
		}
		var runs []shapedRun
		runMark := len(e.shapeScratch.runs)
		if w.fonts == nil && w.runIDs == nil {
			if spaces > start {
				runs = e.addRun(runMark, shapedRun{font: w.font, start: start, end: spaces, glyphs: glyphs[: spaces-start : spaces-start]})
			}
			if spaces < end {
				runs = e.addRun(runMark, shapedRun{font: w.font, start: spaces, end: end, glyphs: glyphs[spaces-start:]})
			}
		} else {
			sameRun := func(a, b int) bool {
				if w.fontAt(a) != w.fontAt(b) {
					return false
				}
				return w.runIDs == nil || w.runIDs[a] == w.runIDs[b]
			}
			for rStart := start; rStart < spaces; {
				rf := w.fontAt(rStart)
				rEnd := rStart + 1
				for rEnd < spaces && sameRun(rStart, rEnd) {
					rEnd++
				}
				runs = e.addRun(runMark, shapedRun{font: rf, start: rStart, end: rEnd, glyphs: glyphs[rStart-start : rEnd-start : rEnd-start]})
				rStart = rEnd
			}
			for rStart := spaces; rStart < end; {
				rf := w.fontAt(rStart)
				rEnd := rStart + 1
				for rEnd < end && sameRun(rStart, rEnd) {
					rEnd++
				}
				runs = e.addRun(runMark, shapedRun{font: rf, start: rStart, end: rEnd, glyphs: glyphs[rStart-start : rEnd-start : rEnd-start]})
				rStart = rEnd
			}
		}
		lines = e.addLine(mark, shapedLine{start: start, end: end, runs: runs})
		start = end
	}
	f.lines++
	if f.checked < wrapCheckedFirst || f.lines%wrapCheckedEvery == 0 {
		shaped := e.shapeText(text, style, nil, width, false, false)
		if !sameLines(lines, shaped) {
			f.disagreed = true
			return shaped
		}
		f.checked++
	}
	return lines
}

// breaksAcross reports whether a line surely breaks at the spaces between a
// word ending with last and one starting with next, both plain, which most
// do. Unicode's line breaking keeps an opening bracket with what follows it
// across spaces, and a quotation mark with an opening bracket after it
// (UAX #14, LB14 and LB15).
func breaksAcross(last, next rune, hadSpace bool) bool {
	if !hadSpace && isCJKNoEnd(next) && last != 0 && !isCJKChar(last) {
		// UAX #14 LB30: DirectWrite keeps Latin words attached to an adjacent
		// opening CJK bracket without an intervening space (e.g. "MyGo（").
		return false
	}
	switch last {
	case '(', '[', '{':
		return false
	case '"', '\'':
		return next != '(' && next != '[' && next != '{'
	}
	return true
}

// shapeWhole shapes text into one line, or returns nil if it does not come
// out with a glyph for each rune from left to right. Multi-font fallback runs
// (such as Latin + CJK) are retained in w.fonts.
func (e *dwrite) shapeWhole(text []rune, style Style) *shapedWhole {
	lines := e.shapeText(text, style, nil, 0, false, false)
	n := len(text)
	if len(lines) != 1 || len(lines[0].runs) == 0 || lines[0].runs[0].font == nil || len(lines[0].runs) > math.MaxUint16 {
		return nil
	}
	font := lines[0].runs[0].font
	w := &shapedWhole{font: font, sameMetrics: true, ids: make([]uint32, n), advances: make([]float32, n), pens: make([]float64, n+1)}
	multiFont := false
	multiRun := len(lines[0].runs) > 1
	if multiRun {
		w.runIDs = make([]uint16, n)
	}
	i := 0
	for rIdx, run := range lines[0].runs {
		if run.font == nil || run.start != i {
			return nil
		}
		if run.font != font && !multiFont {
			multiFont = true
			w.fonts = make([]*Font, n)
			for k := range i {
				w.fonts[k] = font
			}
		}
		if run.font.Ascent != font.Ascent || run.font.Descent != font.Descent {
			w.sameMetrics = false
		}
		for _, g := range run.glyphs {
			if i == n || g.Cluster != i || g.Y != 0 || g.RTL || g.Font != run.font {
				return nil
			}
			w.ids[i], w.advances[i], w.pens[i] = g.ID, g.Advance, float64(g.X)
			if multiFont {
				w.fonts[i] = run.font
			}
			if multiRun {
				w.runIDs[i] = uint16(rIdx)
			}
			i++
		}
		if run.end != i {
			return nil
		}
	}
	if i != n {
		return nil
	}
	w.pens[n] = w.pens[n-1] + float64(w.advances[n-1])
	return w
}

// endFrame lets go of the texts that stopped wrapping again.
func (e *dwrite) endFrame() {
	e.frame++
	for k, t := range e.wholes {
		if e.frame-t.used > keptWholeFrames {
			delete(e.wholes, k)
		}
	}
}

// releaseShaping lets go of all texts kept, as windows go idle.
func (e *dwrite) releaseShaping() { clear(e.wholes) }

// measureWrappedLines counts the lines text wraps into at width from its
// one line, kept by wrapWhole, allocating nothing (heightMeasurer). It
// reports false where shape would not wrap the text from that line, as
// before the font's first wrappings were checked against DirectWrite's.
func (e *dwrite) measureWrappedLines(text []rune, style Style, width float32, rtl, wholeWords bool) (int, *Font, bool) {
	// As shape tries them: short ASCII (including numbers) is put together
	// otherwise.
	if !wrapsFromWhole(text, style, nil, width, rtl, wholeWords) || mayBeASCII(text, style, nil, rtl) {
		return 0, nil, false
	}
	family, custom := e.family(style.Family)
	format := formatKey{style.Family, family, custom, style.weight(), style.Italic, style.FontSize(), style.Lang}
	f := e.wrapFonts[format]
	if f == nil || f.disagreed || f.checked < wrapCheckedFirst {
		return 0, nil, false
	}
	kept := e.wholes[wholeKey{format, textHash(e.textSeed, text)}]
	if kept == nil || kept.whole == nil || !slices.Equal(kept.text, text) {
		return 0, nil, false
	}
	kept.used = e.frame
	w := kept.whole
	if w.fonts != nil && !w.sameMetrics {
		return 0, nil, false
	}
	n := len(text)
	// As wrapWhole breaks the lines.
	limit := float64(width) + 1e-3
	lines := 0
	for start := 0; start < n; {
		end, pen, plain := start, w.pens[start], true
		last := rune(0)
		hadSpace := false
		for i := start; i < n; {
			segEnd, next, segPlain := nextWrapSegment(text, i)
			fits := w.pens[segEnd]-pen <= limit
			plain = segPlain
			if !fits {
				break
			}
			if segEnd > i {
				last = text[segEnd-1]
			}
			hadSpace = next > segEnd
			i = next
			end = i
		}
		if end == start || end < n && (!plain || !breaksAcross(last, text[end], hadSpace)) {
			return 0, nil, false
		}
		lines++
		start = end
	}
	return lines, w.font, true
}
