package scene

import (
	"image"
	"testing"
)

func TestExpandBackdropsPartialVsOverlap(t *testing.T) {
	barBackdrop := image.Rect(400, 1500, 2480, 1740)
	needs := []image.Rectangle{barBackdrop}

	// Non-overlapping damage must stay partial and not expand to the backdrop.
	spinner := []image.Rectangle{image.Rect(40, 80, 64, 104)}
	got := ExpandBackdrops(needs, append([]image.Rectangle(nil), spinner...))
	if len(got) != 1 || got[0] != spinner[0] {
		t.Fatalf("non-overlapping damage expanded unexpectedly: got %v, want %v", got, spinner)
	}

	// Overlapping damage must expand to include barBackdrop.
	overlap := []image.Rectangle{image.Rect(500, 1490, 900, 1520)}
	got2 := ExpandBackdrops(needs, overlap)
	want2 := overlap[0].Union(barBackdrop)
	if len(got2) != 1 || got2[0] != want2 {
		t.Fatalf("overlapping damage = %v, want [%v]", got2, want2)
	}
}
