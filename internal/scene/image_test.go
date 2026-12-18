package scene

import (
	"image"
	"testing"
)

func TestResizeReusesMemoryUnlessMuchSmaller(t *testing.T) {
	m := NewImageRGBA(100, 100, make([]byte, 4*100*100))
	big := &m.Pix[0]
	// Smaller, down to a quarter of the memory: the same memory.
	m.Resize(60, 50)
	if m.W != 60 || m.H != 50 || len(m.Pix) != 4*60*50 || &m.Pix[0] != big {
		t.Fatalf("resized to %dx%d with %d of %d bytes, want 60x50 in the same memory", m.W, m.H, len(m.Pix), cap(m.Pix))
	}
	m.Resize(100, 100)
	if len(m.Pix) != 4*100*100 || &m.Pix[0] != big {
		t.Fatal("growing back within the memory allocated anew")
	}
	// Under a quarter of it: memory of its own size (#1407).
	m.Resize(40, 40)
	if len(m.Pix) != 4*40*40 || cap(m.Pix) != 4*40*40 {
		t.Fatalf("shrank to %d bytes keeping %d", len(m.Pix), cap(m.Pix))
	}
	m.Resize(0, 0)
	if cap(m.Pix) != 0 {
		t.Fatalf("an empty image keeps %d bytes", cap(m.Pix))
	}
	// A canvas no renderer drew in memory still has no pixels.
	c := &Image{Scene: &Scene{}}
	c.Resize(10, 10)
	if c.Pix != nil || c.W != 10 || c.H != 10 {
		t.Fatal("resizing a canvas made its pixels")
	}
}

func TestImageDirty(t *testing.T) {
	m := NewImageRGBA(100, 80, make([]byte, 4*100*80))
	v0 := m.Version()
	m.ChangedDirty([]image.Rectangle{
		image.Rect(-5, 2, 10, 12),
		image.Rect(200, 200, 210, 210), // outside bounds -> dropped
	})
	if m.Version() != v0+1 {
		t.Fatalf("version = %d, want %d", m.Version(), v0+1)
	}
	if len(m.Dirty) != 1 || m.Dirty[0] != image.Rect(0, 2, 10, 12) {
		t.Fatalf("Dirty = %v, want [(0,2)-(10,12)]", m.Dirty)
	}

	// More than 32 non-empty rects coalesce to their bounding box.
	var many []image.Rectangle
	for i := range 33 {
		many = append(many, image.Rect(i*2, 1, i*2+1, 4))
	}
	m.ChangedDirty(many)
	if len(m.Dirty) != 1 || m.Dirty[0] != image.Rect(0, 1, 65, 4) {
		t.Fatalf("coalesced Dirty = %v, want [(0,1)-(65,4)]", m.Dirty)
	}

	// Changed clears Dirty for a full upload.
	m.Changed()
	if m.Dirty != nil {
		t.Fatalf("Dirty after Changed = %v, want nil", m.Dirty)
	}

	m.SetDirty([]image.Rectangle{image.Rect(1, 1, 5, 5)})
	if len(m.Dirty) != 1 {
		t.Fatalf("Dirty after SetDirty = %v", m.Dirty)
	}
	m.ClearDirty()
	if m.Dirty != nil {
		t.Fatalf("Dirty after ClearDirty = %v, want nil", m.Dirty)
	}
}
