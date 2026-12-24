package scene

import (
	"image"
	"testing"
)

// An effect reading images draws the same again until one of them changes:
// an icon lit by a shader, at rest, is not damage.
func TestEffectImagesByVersion(t *testing.T) {
	img, other := NewCanvas(8, 8), NewCanvas(8, 8)
	fx := &Effect{}
	frame := func(m *Image) *Scene {
		s := &Scene{Width: 100, Height: 100, Scale: 1}
		s.Effects = []EffectOp{{Effect: fx, Images: [4]*Image{m}}}
		s.Ops = []Op{{Kind: OpEffect, Rect: Rect{X: 10, Y: 10, W: 8, H: 8}}}
		return s
	}
	var d Differ
	damage := func(s *Scene) []image.Rectangle {
		out, known := d.Diff(s)
		if !known {
			t.Fatal("the damage is not known")
		}
		d.Remember(s)
		return out
	}
	d.Diff(frame(img))
	d.Remember(frame(img))
	if got := damage(frame(img)); len(got) != 0 {
		t.Errorf("the same image damages %v", got)
	}
	img.Changed()
	if got := damage(frame(img)); len(got) != 1 {
		t.Errorf("an image drawn anew damages %v, want where it shows", got)
	}
	if got := damage(frame(img)); len(got) != 0 {
		t.Errorf("shown already, it damages %v", got)
	}
	if got := damage(frame(other)); len(got) != 1 {
		t.Errorf("another image damages %v, want where it shows", got)
	}
}

// In kept-run diff mode, an effect reading an image stays unchanged until
// the image's version advances.
func TestEffectImagesByVersionKeptMode(t *testing.T) {
	img := NewCanvas(8, 8)
	fx := &Effect{}
	frame := func(id, from uint64) *Scene {
		s := &Scene{Width: 100, Height: 100, Scale: 1, Frame: id, KeptFrom: from}
		s.Effects = []EffectOp{{Effect: fx, Images: [4]*Image{img}}}
		s.Ops = []Op{{Kind: OpEffect, Rect: Rect{X: 10, Y: 10, W: 8, H: 8}}}
		if from != 0 {
			s.Kept = []KeptRun{{At: 0, From: 0, N: 1}}
		}
		return s
	}
	var d Differ
	f1 := frame(1, 0)
	d.Diff(f1)
	d.Remember(f1)

	f2 := frame(2, 1)
	got, known := d.Diff(f2)
	if !known || !d.ByKept() {
		t.Fatalf("expected kept-mode diff, known=%v byKept=%v", known, d.ByKept())
	}
	if len(got) != 0 {
		t.Errorf("unchanged effect image damaged %v", got)
	}
	d.Remember(f2)

	img.Changed()
	f3 := frame(3, 2)
	got, known = d.Diff(f3)
	if !known || !d.ByKept() {
		t.Fatalf("expected kept-mode diff, known=%v byKept=%v", known, d.ByKept())
	}
	if len(got) != 1 {
		t.Errorf("changed effect image damaged %v, want 1 rect", got)
	}
	d.Remember(f3)

	f4 := frame(4, 3)
	got, known = d.Diff(f4)
	if !known || len(got) != 0 {
		t.Errorf("already-shown effect image damaged %v (known=%v)", got, known)
	}
}
