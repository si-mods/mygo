package ui

import (
	"math"
	"testing"

	sty "github.com/egoist/mygo/style"
)

func TestFontMetricsCapHeight(t *testing.T) {
	m := (Font{Size: 14}).Metrics()
	if m.CapHeight <= 0 || m.CapHeight > m.Ascent {
		t.Fatalf("CapHeight = %v (Ascent=%v), want (0, Ascent]", m.CapHeight, m.Ascent)
	}
}

func TestCapCenterThemeAndStyleInheritance(t *testing.T) {
	const rowH float32 = 24
	const size float32 = 12
	capH := (Font{Size: size}).Metrics().CapHeight

	var themedEl, optedOutEl Element
	tt := NewTester(func() {
		th := *LightTheme()
		th.CapCenter = true
		Current().SetTheme(&th)
		Column().Children(func() {
			Row().Style(sty.Width(200), sty.Height(rowH), sty.Align(sty.Center)).Children(func() {
				themedEl = Text("HOST").Style(sty.FontSize(size), sty.LineHeight(1.35))
			})
			Row().Style(sty.Width(200), sty.Height(rowH), sty.Align(sty.Center), sty.CapCenter(false)).Children(func() {
				optedOutEl = Text("HOST").Style(sty.FontSize(size), sty.LineHeight(1.35))
			})
		})
	}, 240, 80)
	defer tt.Close()

	baseThemed := baselineAt(t, tt, themedEl)
	wantMid := rowH/2 + size*0.025
	capMid := baseThemed - capH/2
	if math.Abs(float64(capMid-wantMid)) > 0.05 {
		t.Errorf("CapCenter theme optical center = %v, want %v (baseline=%v cap=%v)", capMid, wantMid, baseThemed, capH)
	}

	// Verify explicit s.CapCenter(false) overrides Theme.CapCenter.
	var plainEl Element
	ttPlain := NewTester(func() {
		Row().Style(sty.Width(200), sty.Height(rowH), sty.Align(sty.Center)).Children(func() {
			plainEl = Text("HOST").Style(sty.FontSize(size), sty.LineHeight(1.35))
		})
	}, 240, 40)
	defer ttPlain.Close()

	wantPlainRel := baselineAt(t, ttPlain, plainEl)
	gotOptOutRel := baselineAt(t, tt, optedOutEl) - rowH
	if math.Abs(float64(gotOptOutRel-wantPlainRel)) > 0.05 {
		t.Errorf("CapCenter(false) override baseline = %v, want plain %v", gotOptOutRel, wantPlainRel)
	}
}

func TestCapCenterThemeToggle(t *testing.T) {
	var ctx *Context
	var label Element
	tt := NewTester(func() {
		ctx = Current()
		th := *LightTheme()
		ctx.SetTheme(&th)
		Row().Style(sty.Width(200), sty.Height(24), sty.Align(sty.Center)).Children(func() {
			label = Text("HOST").Style(sty.FontSize(12))
		})
	}, 240, 40)
	defer tt.Close()

	capH := (Font{Size: 12}).Metrics().CapHeight
	th := *LightTheme()
	th.CapCenter = true
	ctx.SetTheme(&th)
	tt.Frame()
	capMid := baselineAt(t, tt, label) - capH/2
	wantMid := float32(12) + 12*0.025
	if math.Abs(float64(capMid-wantMid)) > 0.05 {
		t.Errorf("after toggling Theme.CapCenter=true, optical center = %v, want %v", capMid, wantMid)
	}
}
