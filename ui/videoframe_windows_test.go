//go:build windows

package ui

import (
	"errors"
	"image"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/scene"
)

var (
	modKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procCreateEventW         = modKernel32.NewProc("CreateEventW")
	procGetHandleInformation = modKernel32.NewProc("GetHandleInformation")
)

func handleValid(h uintptr) (bool, error) {
	var flags uint32
	r1, _, err := procGetHandleInformation.Call(h, uintptr(unsafe.Pointer(&flags)))
	if r1 != 0 {
		return true, nil
	}
	return false, err
}

// TestBitmapUpdateVideoSharedHandleDuplicate verifies that UpdateVideo
// duplicates a real Windows kernel handle, keeps the duplicate valid after the
// caller immediately closes its own handle, and closes the duplicate when the
// update is retired.
func TestBitmapUpdateVideoSharedHandleDuplicate(t *testing.T) {
	onGPU(t, true)
	h, _, err := procCreateEventW.Call(0, 0, 0, 0)
	if h == 0 {
		t.Fatalf("CreateEventW: %v", err)
	}
	orig := uintptr(h)

	bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	retired := false
	t.Cleanup(func() {
		if !retired {
			bm.Update(image.NewRGBA(image.Rect(0, 0, 8, 8)))
		}
	})
	bm.UpdateVideo(&VideoUpdate{
		Mode: VideoYUV420, Width: 8, Height: 8,
		Main: VideoPicture{SharedHandle: orig, SharedID: scene.NextNativeID(), Width: 8, Height: 8},
	})
	if err := syscall.CloseHandle(syscall.Handle(orig)); err != nil {
		t.Fatalf("CloseHandle(orig): %v", err)
	}

	if bm.img.Video == nil || len(bm.img.Video.Updates) != 1 {
		t.Fatalf("updates = %v, want 1", bm.img.Video)
	}
	surf := bm.img.Video.Updates[0].Main.Surface
	if !surf.Shared || surf.Native == 0 || surf.Native == orig {
		t.Fatalf("stored surface = %+v, want Shared=true and distinct non-zero handle (orig=%#x)", surf, orig)
	}
	dup := surf.Native
	if ok, err := handleValid(dup); !ok {
		t.Fatalf("duplicated handle %#x invalid after closing orig: %v", dup, err)
	}

	bm.Update(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	retired = true
	const errorInvalidHandle = syscall.Errno(6)
	if ok, err := handleValid(dup); ok {
		t.Fatalf("duplicated handle %#x still valid after Update retired it", dup)
	} else if !errors.Is(err, errorInvalidHandle) {
		t.Fatalf("GetHandleInformation(closed dup) err = %v, want ERROR_INVALID_HANDLE", err)
	}
}

// TestBitmapUpdateVideoSharedHandleHeld verifies refcount tracking across
// compaction, GPU draw retirement, Update, and duplicate-failure rollback
// (including releasing Main when Aux fails).
func TestBitmapUpdateVideoSharedHandleHeld(t *testing.T) {
	onGPU(t, true)
	held := map[uintptr]int{}
	stubSharedHandles(t, held)
	const w, h = 64, 32
	bm := NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	next := uintptr(500)
	update := func(r image.Rectangle) {
		next++
		bm.UpdateVideo(&VideoUpdate{
			Mode: VideoAVC444v2, Width: w, Height: h,
			Main:  VideoPicture{SharedHandle: next, SharedID: uint64(next), Width: w, Height: h},
			Aux:   VideoPicture{SharedHandle: next + 1000, SharedID: uint64(next + 1000), Width: w, Height: h},
			Rects: []image.Rectangle{r},
		})
	}
	count := func() (n int) {
		for _, c := range held {
			n += c
		}
		return n
	}

	update(image.Rect(0, 0, 32, 32))
	for range 20 {
		update(image.Rect(32, 0, 64, 32))
	}
	ups := bm.img.Video.Updates
	if len(ups) > maxVideoUpdates || ups[0].Seq != 1 || ups[len(ups)-1].Seq != 21 {
		t.Fatalf("updates len=%d first=%d last=%d", len(ups), ups[0].Seq, ups[len(ups)-1].Seq)
	}
	if n := count(); n != 2*len(ups) {
		t.Fatalf("%d shared handles held for %d updates", n, len(ups))
	}

	bm.img.Video.Drawn = 21
	update(image.Rect(0, 0, 8, 8))
	if n := count(); n != 2 || len(bm.img.Video.Updates) != 1 {
		t.Fatalf("%d shared handles held for %d updates after Drawn=21", n, len(bm.img.Video.Updates))
	}

	// Failure to duplicate Main or Aux must not enqueue an update or leak Main.
	savedRetain := retainSharedHandle
	retainSharedHandle = func(h uintptr) uintptr {
		if h == 900 || h == 1901 {
			return 0
		}
		held[h]++
		return h
	}
	prevSeq := bm.video.seq
	bm.UpdateVideo(&VideoUpdate{
		Mode: VideoYUV420, Width: w, Height: h,
		Main: VideoPicture{SharedHandle: 900, SharedID: 900, Width: w, Height: h},
	})
	bm.UpdateVideo(&VideoUpdate{
		Mode: VideoAVC444v2, Width: w, Height: h,
		Main: VideoPicture{SharedHandle: 901, SharedID: 901, Width: w, Height: h},
		Aux:  VideoPicture{SharedHandle: 1901, SharedID: 1901, Width: w, Height: h},
	})
	retainSharedHandle = savedRetain
	if bm.video.seq != prevSeq || len(bm.img.Video.Updates) != 1 || count() != 2 || held[901] != 0 {
		t.Fatalf("failed retain mutated state: seq=%d (want %d) updates=%d held=%v", bm.video.seq, prevSeq, len(bm.img.Video.Updates), held)
	}

	bm.Update(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if n := count(); n != 0 {
		t.Fatalf("%d shared handles still held after Update: %v", n, held)
	}
}
