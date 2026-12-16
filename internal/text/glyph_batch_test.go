package text

import (
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// batchTestEngine wraps a stubEngine with configurable subpixel, hinting and
// multi-position placement so BeginGlyphs/GlyphBatch is exercised across
// subpixel, gray, hinted, unhinted and carry=1 paths on every OS.
type batchTestEngine struct {
	stubEngine
	subpixel bool
	posN     int
	posRound bool
}

func (e *batchTestEngine) textParams() (scene.TextParams, bool) {
	return scene.TextParams{}, e.subpixel
}

func (e *batchTestEngine) positions(*Font, float32, bool) (int, bool) {
	return e.posN, e.posRound
}

func (e *batchTestEngine) glyph(f *Font, id uint32, scale, dx float32, shade Shade, subpixel bool) bitmap {
	if id == 0 {
		return bitmap{}
	}
	w, h := 6, 8
	if subpixel {
		pix := make([]byte, w*h*4)
		for i := range pix {
			pix[i] = byte(100 + int(shade) + int(dx*10))
		}
		return bitmap{left: 1, top: -6, w: w, h: h, pix: pix, subpixel: true}
	}
	pix := make([]byte, w*h)
	for i := range pix {
		pix[i] = byte(120 + int(shade) + int(dx*10))
	}
	return bitmap{left: 1, top: -6, w: w, h: h, pix: pix}
}

func (e *batchTestEngine) unhintedGlyph(f *Font, id uint32, scale, dx float32, shade Shade, subpixel bool) bitmap {
	if id == 0 {
		return bitmap{}
	}
	b := e.glyph(f, id, scale, dx, shade, subpixel)
	b.left += 2
	b.top -= 1
	return b
}

func TestBeginGlyphsMatchesGlyph(t *testing.T) {
	run := func(t *testing.T, makeSys func() *System, glyphs []Glyph, opaque, hint bool, scale float32) {
		t.Helper()
		ref := makeSys()
		got := makeSys()
		ref.TextParams()
		got.TextParams()

		pens := []float32{0, 0.1, 0.25, 0.49, 0.875, 0.99, 12.34, 47.95}
		shades := []Shade{0, 1, 2, 3, Thick, Flat}
		grays := []bool{false, true}

		for pass := range 3 {
			if pass == 2 {
				ref.clearFastGlyphs()
				got.clearFastGlyphs()
			}
			b := got.BeginGlyphs(scale, opaque, hint)
			if b.Baseline(13.25) != ref.Baseline(13.25) {
				b.End()
				t.Fatalf("pass %d: Baseline mismatch: got %v, want %v", pass, b.Baseline(13.25), ref.Baseline(13.25))
			}
			// Nil font must match Glyph(nil, ...).
			nilGot, nilCarry := b.Glyph(nil, 1, 1.5, 0, false)
			nilWant := ref.Glyph(nil, 1, scale, 1.5, 0, opaque, hint)
			nilGot.Left += nilCarry
			if nilGot != nilWant {
				b.End()
				t.Fatalf("nil font mismatch: got %+v, want %+v", nilGot, nilWant)
			}
			for _, g := range glyphs {
				for _, pen := range pens {
					for _, sh := range shades {
						for _, gray := range grays {
							gi, carry := b.Glyph(g.Font, g.ID, pen, sh, gray)
							gi.Left += carry
							want := ref.Glyph(g.Font, g.ID, scale, pen, sh, opaque && !gray, hint)
							if gi != want {
								b.End()
								t.Fatalf("pass %d scale=%v opaque=%v hint=%v gray=%v shade=%v pen=%v id=%d: got %+v, want %+v",
									pass, scale, opaque, hint, gray, sh, pen, g.ID, gi, want)
							}
						}
					}
				}
			}
			b.End()
		}
	}

	t.Run("system engine", func(t *testing.T) {
		params := Params{Text: "Hello, world! 0123 \u00e9", Style: Style{Size: 15}}
		for _, scale := range []float32{1.0, 1.5, 2.0} {
			for _, opaque := range []bool{false, true} {
				for _, hint := range []bool{false, true} {
					s1 := newSystem()
					s2 := newSystem()
					s1.TextParams()
					s2.TextParams()
					l1 := s1.Layout(params)
					l2 := s2.Layout(params)
					if len(l1.Lines) == 0 || len(l1.Lines[0].Glyphs) == 0 || len(l2.Lines) == 0 {
						t.Fatal("layout produced no glyphs")
					}
					g1 := l1.Lines[0].Glyphs
					g2 := l2.Lines[0].Glyphs
					if len(g1) != len(g2) {
						t.Fatalf("glyph count mismatch: %d vs %d", len(g1), len(g2))
					}
					for pass := range 3 {
						if pass == 2 {
							s1.clearFastGlyphs()
							s2.clearFastGlyphs()
						}
						b := s2.BeginGlyphs(scale, opaque, hint)
						if b.Baseline(17.4) != s1.Baseline(17.4) {
							b.End()
							t.Fatalf("Baseline mismatch")
						}
						for i := range g1 {
							for _, pen := range []float32{0.0, 0.25, 0.875, 0.99, 10.4} {
								for _, sh := range []Shade{0, 2, Thick, Flat} {
									for _, gray := range []bool{false, true} {
										gi, carry := b.Glyph(g2[i].Font, g2[i].ID, pen, sh, gray)
										gi.Left += carry
										want := s1.Glyph(g1[i].Font, g1[i].ID, scale, pen, sh, opaque && !gray, hint)
										// Coordinates in separate systems' atlases match because both Systems ran identical operations in identical order.
										if gi != want {
											b.End()
											t.Fatalf("pass %d scale=%v opaque=%v hint=%v gray=%v shade=%v pen=%v i=%d: got %+v, want %+v",
												pass, scale, opaque, hint, gray, sh, pen, i, gi, want)
										}
									}
								}
							}
						}
						b.End()
					}
				}
			}
		}
	})

	t.Run("subpixel unhinted carry", func(t *testing.T) {
		f := &Font{Size: 14, shaded: true, thickens: true}
		gs := []Glyph{
			{Font: f, ID: 0}, // empty / space
			{Font: f, ID: 42},
			{Font: f, ID: 65},
		}
		for _, scale := range []float32{1.0, 1.25, 1.5, 2.0} {
			for _, opaque := range []bool{false, true} {
				for _, hint := range []bool{false, true} {
					makeSys := func() *System {
						s := newSystem()
						s.eng = &batchTestEngine{subpixel: true, posN: 4, posRound: true}
						return s
					}
					run(t, makeSys, gs, opaque, hint, scale)
				}
			}
		}
	})
}

func TestBeginGlyphsZeroAllocs(t *testing.T) {
	s := newSystem()
	eng := &batchTestEngine{subpixel: true, posN: 4, posRound: true}
	s.eng = eng
	s.TextParams()
	f := &Font{Size: 14, shaded: true}

	// Warm caches (places, glyphs, glyphFast).
	b := s.BeginGlyphs(1.5, true, true)
	for id := uint32(1); id <= 8; id++ {
		b.Glyph(f, id, float32(id)*7.25, 0, false)
	}
	b.End()

	allocs := testing.AllocsPerRun(50, func() {
		b := s.BeginGlyphs(1.5, true, true)
		_ = b.Baseline(14.0)
		for id := uint32(1); id <= 8; id++ {
			gi, carry := b.Glyph(f, id, float32(id)*7.25, 0, false)
			_ = math.Floor(float64(id)) + float64(gi.Left+carry)
		}
		b.End()
	})
	if allocs != 0 {
		t.Fatalf("warm BeginGlyphs batch allocated %.0f times, want 0", allocs)
	}
}
