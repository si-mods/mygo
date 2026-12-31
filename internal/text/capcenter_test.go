package text

import (
	"math"
	"testing"
)

func TestCapHeightMetric(t *testing.T) {
	s := newSystem()
	a12, _, _, cap12 := s.MetricsCap(Style{Size: 12})
	_, _, _, cap24 := s.MetricsCap(Style{Size: 24})
	if cap12 <= 0 || cap12 > a12 {
		t.Fatalf("capHeight at 12 DIP = %v (ascent=%v), want (0, ascent]", cap12, a12)
	}
	if math.Abs(float64(cap24-cap12*2)) > 0.5 {
		t.Errorf("capHeight at 24 DIP = %v, want ~2x %v", cap24, cap12)
	}
	// PingFang SC reports 0.86*size via CTFontGetCapHeight; measuring 'H' bounds keeps it near actual cap height.
	_, _, _, pfCap := s.MetricsCap(Style{Family: "PingFang SC", Size: 12})
	if pfCap > 12*0.80 {
		t.Errorf("PingFang SC capHeight at 12 DIP = %v (%.3f*size), want <= 0.80*size", pfCap, pfCap/12)
	}
}

func TestCapCenterBaseline(t *testing.T) {
	s := newSystem()
	for _, tc := range []struct {
		name  string
		style Style
		text  string
	}{
		{"default", Style{Size: 13}, "Hello"},
		{"lineHeight", Style{Size: 13, LineHeight: 1.5}, "Hello"},
		{"exactLineHeight", Style{Size: 13, LineHeight: 1.4, ExactLineHeight: true}, "Hello"},
		{"multiline", Style{Size: 13, LineHeight: 1.4}, "First\nSecond"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, capH := s.MetricsCap(tc.style)
			plain := s.Layout(Params{Text: tc.text, Style: tc.style})
			opt := tc.style
			opt.CapCenter = true
			centered := s.Layout(Params{Text: tc.text, Style: opt})
			if len(centered.Lines) != len(plain.Lines) {
				t.Fatalf("lines = %d, want %d", len(centered.Lines), len(plain.Lines))
			}
			for i, ln := range centered.Lines {
				if math.Abs(float64(ln.Height-plain.Lines[i].Height)) > 0.01 {
					t.Errorf("line %d height = %v, want unchanged %v", i, ln.Height, plain.Lines[i].Height)
				}
				wantBase := ln.Y + (ln.Height+capH)/2 + tc.style.FontSize()*0.025
				if math.Abs(float64(ln.Baseline-wantBase)) > 0.01 {
					t.Errorf("line %d baseline = %v, want %v (y=%v h=%v cap=%v)", i, ln.Baseline, wantBase, ln.Y, ln.Height, capH)
				}
			}
			if len(centered.Lines) == 2 {
				gotStep := centered.Lines[1].Baseline - centered.Lines[0].Baseline
				wantStep := plain.Lines[1].Baseline - plain.Lines[0].Baseline
				if math.Abs(float64(gotStep-wantStep)) > 0.01 {
					t.Errorf("baseline step = %v, want %v", gotStep, wantStep)
				}
			}
		})
	}
}
