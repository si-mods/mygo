package scene

import (
	"image"
	"testing"
)

// Small marks far from each other stay small damage however many they are,
// and most of a page of rows that all changed merges into one rectangle.
func TestAddRectKeepsSmallMarksSmall(t *testing.T) {
	var marks []image.Rectangle
	for i := range 9 {
		marks = append(marks, image.Rect(40, 100+72*i, 64, 124+72*i))
	}
	marks = append(marks,
		image.Rect(700, 1500, 860, 1534),
		image.Rect(1500, 1500, 1548, 1548),
		image.Rect(1700, 1504, 1760, 1530),
	)
	var damage []image.Rectangle
	for _, m := range marks {
		damage = addRect(damage, m)
	}
	if len(damage) > maxRects {
		t.Errorf("%d rectangles, want %d at most", len(damage), maxRects)
	}
	sum := 0
	for _, d := range damage {
		sum += area(d)
	}
	for _, m := range marks {
		in := false
		for _, d := range damage {
			in = in || m.In(d)
		}
		if !in {
			t.Errorf("%v is in none of %v", m, damage)
		}
	}
	if sum > 40_000 {
		t.Errorf("the damage of 12 marks takes %d pixels: %v", sum, damage)
	}

	damage = nil
	for i := range 40 {
		damage = addRect(damage, image.Rect(600, 60*i, 2000, 60*i+50))
	}
	all := image.Rectangle{}
	for _, d := range damage {
		all = all.Union(d)
	}
	if len(damage) > maxRects || all != image.Rect(600, 0, 2000, 60*39+50) || area(damage[0]) < area(all)/2 {
		t.Errorf("a page of rows changed: %v, want most of it in one rectangle", damage)
	}
}

// When an outer clip disappears while ops stay identical, the shared suffix
// ops whose enclosing clip changed must still be damaged and not reported
// unchanged.
func TestDiffDamagesSuffixWhenOuterClipChanges(t *testing.T) {
	inner := Op{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Color: Color{R: 255, A: 255}}
	outer := Op{Kind: OpPushClip, Rect: Rect{X: 0, Y: 0, W: 100, H: 100}}
	withClip := &Scene{Width: 100, Height: 100, Ops: []Op{
		outer,
		{Kind: OpPushClip, Rect: Rect{X: 5, Y: 5, W: 40, H: 40}},
		inner,
		{Kind: OpPopClip},
		{Kind: OpPopClip},
	}}
	// Same op count: first PushClip replaced with a harmless op and outer PopClip
	// moved, wait — here we drop the outer clip and keep a different outer clip
	// before a shared suffix op.
	withoutClip := &Scene{Width: 100, Height: 100, Ops: []Op{
		{Kind: OpFill, Rect: Rect{X: 90, Y: 90, W: 2, H: 2}, Color: Color{G: 1, A: 255}},
		inner,
		{Kind: OpPopClip},
	}}
	var d Differ
	d.Diff(withClip)
	d.Remember(withClip)
	damage, known := d.Diff(withoutClip)
	if !known {
		t.Fatal("damage not known")
	}
	want := image.Rect(10, 10, 30, 30)
	covered := false
	for _, r := range damage {
		if want.In(r) {
			covered = true
		}
	}
	if !covered {
		t.Errorf("inner fill %v not covered by damage %v", want, damage)
	}
	if _, unchanged := d.Unchanged(1); unchanged {
		t.Errorf("op 1 reported unchanged despite enclosing clip change")
	}
}
