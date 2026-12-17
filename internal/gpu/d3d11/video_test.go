//go:build windows

package d3d11

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/gpu/d3d11/device"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
	nativetex "github.com/egoist/mygo/internal/texture"
)

// TestDrawsVideoAsTheCPURenderer draws frames of video in NV12 from their
// planes in memory, which the shader converts as the CPU renderer does,
// then frames in BGRA that another device drew into textures it shares,
// as Media Foundation does, which the renderer reads where they are.
func TestDrawsVideoAsTheCPURenderer(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gputest.VideoScene()
	r, err := New(hiddenWindow(t, s.Width, s.Height))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()
	for range 2 {
		for _, op := range s.Ops {
			op.Image.Changed()
		}
		if err := r.draw(s); err != nil {
			t.Fatal(err)
		}
		pix, stride := r.readBack(t)
		gputest.Compare(t, "d3d11-video", pix, stride, s)
	}
	for _, op := range s.Ops {
		if tex := r.images[op.Image.ID()]; tex == nil || tex.chroma == nil {
			t.Fatal("a frame of video drew from RGBA, not its planes")
		}
	}

	// The frames converted to BGRA, in textures of another device.
	dev, ctx, _, err := device.New()
	if err != nil {
		t.Fatal(err)
	}
	defer free(&dev)
	defer free(&ctx)
	var shared []uintptr
	defer func() {
		for _, h := range shared {
			syscall.CloseHandle(syscall.Handle(h))
		}
	}()
	done := map[*scene.Image]bool{}
	for i, op := range s.Ops {
		img := op.Image
		if done[img] {
			continue
		}
		done[img] = true
		rgba := img.Surface.RGBA(nil, img.W, img.H)
		bgra := make([]byte, len(rgba))
		for k := 0; k < len(rgba); k += 4 {
			bgra[k], bgra[k+1], bgra[k+2], bgra[k+3] = rgba[k+2], rgba[k+1], rgba[k], rgba[k+3]
		}
		h := newSharedTexture(t, dev, ctx, img.W, img.H, bgra)
		shared = append(shared, h)
		img.Surface = &scene.Surface{Format: scene.SurfaceBGRA, Native: h, NativeID: uint64(i + 1)}
		img.Restore = func() []byte { return rgba }
		img.Pix = nil
		img.Changed()
	}
	for range 3 {
		if err := r.draw(s); err != nil {
			t.Fatal(err)
		}
		pix, stride := r.readBack(t)
		gputest.Compare(t, "d3d11-video-shared", pix, stride, s)
	}
	if len(r.video.shared) != len(shared) {
		t.Fatalf("the renderer opened %d shared textures, not %d", len(r.video.shared), len(shared))
	}
	if len(r.video.acquired) != 0 {
		t.Fatal("the frame kept the keyed mutexes of the textures it read")
	}
}

// TestDrawsNativeTextureDXGI verifies that native.Texture (internal/texture)
// can present a D3D11 shared BGRA texture from a non-UI goroutine, wake its
// watchers, draw through the D3D11 renderer with zero CPU copy alongside a
// ui.Video-style shared texture without NativeID collision, expose an optional
// CPU readback via Restore, and clear back to empty.
func TestDrawsNativeTextureDXGI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const halfW, w, h = 64, 128, 64
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	dev, ctx, _, err := device.New()
	if err != nil {
		t.Fatal(err)
	}
	defer free(&dev)
	defer free(&ctx)

	// Left half: ui.Video-style shared texture in solid red (BGRA: 0x10, 0x20, 0xe0, 0xff).
	redBGRA := make([]byte, halfW*h*4)
	for i := 0; i < len(redBGRA); i += 4 {
		redBGRA[i], redBGRA[i+1], redBGRA[i+2], redBGRA[i+3] = 0x10, 0x20, 0xe0, 0xff
	}
	redHandle := newSharedTexture(t, dev, ctx, halfW, h, redBGRA)
	defer syscall.CloseHandle(syscall.Handle(redHandle))
	videoImg := scene.NewImageRGBA(halfW, h, nil)
	videoImg.Surface = &scene.Surface{Format: scene.SurfaceBGRA, Native: redHandle, NativeID: scene.NextNativeID()}
	videoImg.Changed()

	// Right half: native.Texture in solid green (BGRA: 0x20, 0xe0, 0x10, 0xff).
	greenBGRA := make([]byte, halfW*h*4)
	greenRGBA := make([]byte, halfW*h*4)
	for i := 0; i < len(greenBGRA); i += 4 {
		greenBGRA[i], greenBGRA[i+1], greenBGRA[i+2], greenBGRA[i+3] = 0x20, 0xe0, 0x10, 0xff
		greenRGBA[i], greenRGBA[i+1], greenRGBA[i+2], greenRGBA[i+3] = 0x10, 0xe0, 0x20, 0xff
	}
	greenHandle := newSharedTexture(t, dev, ctx, halfW, h, greenBGRA)
	defer syscall.CloseHandle(syscall.Handle(greenHandle))
	shared := nativetex.Share(greenHandle)

	tex := nativetex.New()
	key := new(int)
	var woke atomic.Int32
	if img := tex.Frame(key, func() { woke.Add(1) }); img != nil {
		t.Fatal("expected nil frame before PresentDXGI")
	}

	done := make(chan struct{})
	go func() {
		tex.PresentDXGI(shared, halfW, h, func(dst []byte) []byte { return append(dst[:0], greenRGBA...) })
		close(done)
	}()
	<-done

	if got := woke.Load(); got != 1 {
		t.Fatalf("PresentDXGI woke watcher %d times, want 1", got)
	}
	if sw, sh := tex.Size(); sw != halfW || sh != h {
		t.Fatalf("Size = %vx%v, want %dx%d", sw, sh, halfW, h)
	}

	img := tex.Frame(key, func() { woke.Add(1) })
	if img == nil {
		t.Fatal("expected non-nil frame after PresentDXGI")
	}
	if img.Restore == nil || len(img.Restore()) != len(greenRGBA) {
		t.Fatal("expected Restore to return RGBA fallback pixels")
	}

	s := &scene.Scene{
		Width:  w,
		Height: h,
		Clear:  scene.Color{R: 0, G: 0, B: 0, A: 255},
		Ops: []scene.Op{
			{
				Kind:  scene.OpImage,
				Rect:  scene.Rect{X: 0, Y: 0, W: halfW, H: h},
				Image: videoImg,
				Src:   scene.Rect{W: halfW, H: h},
			},
			{
				Kind:  scene.OpImage,
				Rect:  scene.Rect{X: halfW, Y: 0, W: halfW, H: h},
				Image: img,
				Src:   scene.Rect{W: halfW, H: h},
			},
		},
	}
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	// readBack returns BGRA rows (see d3d11_test.go).
	pix, stride := r.readBack(t)
	leftOff := (h/2)*stride + (halfW/2)*4
	if b, g, rv, a := pix[leftOff], pix[leftOff+1], pix[leftOff+2], pix[leftOff+3]; absDiff(rv, 0xe0) > 2 || absDiff(g, 0x20) > 2 || absDiff(b, 0x10) > 2 || a != 0xff {
		t.Fatalf("left pixel (video) = RGBA(%#x,%#x,%#x,%#x), want RGBA(0xe0,0x20,0x10,0xff)", rv, g, b, a)
	}
	rightOff := (h/2)*stride + (halfW+halfW/2)*4
	if b, g, rv, a := pix[rightOff], pix[rightOff+1], pix[rightOff+2], pix[rightOff+3]; absDiff(rv, 0x10) > 2 || absDiff(g, 0xe0) > 2 || absDiff(b, 0x20) > 2 || a != 0xff {
		t.Fatalf("right pixel (native.Texture) = RGBA(%#x,%#x,%#x,%#x), want RGBA(0x10,0xe0,0x20,0xff)", rv, g, b, a)
	}
	if len(r.video.shared) != 2 {
		t.Fatalf("renderer opened %d shared textures, want 2", len(r.video.shared))
	}
	if len(r.video.acquired) != 0 {
		t.Fatal("renderer kept keyed mutex acquired after draw")
	}

	cleared := make(chan struct{})
	go func() {
		tex.Clear()
		close(cleared)
	}()
	<-cleared

	if got := woke.Load(); got != 2 {
		t.Fatalf("Clear woke watcher %d times total, want 2", got)
	}
	if sw, sh := tex.Size(); sw != 0 || sh != 0 {
		t.Fatalf("Size after Clear = %vx%v, want 0x0", sw, sh)
	}
	if img := tex.Frame(key, func() { woke.Add(1) }); img != nil {
		t.Fatalf("expected nil frame after Clear, got %+v", img)
	}
}

// TestDrawsNativeTextureDXGIRing3 verifies that rotating a 3-slot ring of
// DXGI_FORMAT_B8G8R8A8_UNORM shared textures (with MISC_SHARED_NTHANDLE and
// MISC_SHARED_KEYEDMUTEX) on a producer device created for device.AdapterLUID()
// draws every frame cleanly without leaking SRVs or shared handles in
// r.video.shared across sweep intervals.
func TestDrawsNativeTextureDXGIRing3(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 64
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	released := false
	defer func() {
		if !released {
			r.Release()
		}
	}()

	dev, ctx := newProducerDeviceOnLUID(t)
	defer free(&dev)
	defer free(&ctx)

	type ringSlot struct {
		tex    uintptr
		mutex  uintptr
		handle uintptr
		shared *nativetex.SharedTexture
	}
	var ring [3]ringSlot
	for i := range ring {
		tex, mutex, handle := createSharedSlot(t, dev, w, h)
		defer free(&tex)
		defer free(&mutex)
		defer syscall.CloseHandle(syscall.Handle(handle))
		ring[i] = ringSlot{
			tex:    tex,
			mutex:  mutex,
			handle: handle,
			shared: nativetex.Share(handle),
		}
	}

	ntex := nativetex.New()
	key := new(int)
	pix := make([]byte, w*h*4)
	for frame := range 270 {
		slot := &ring[frame%len(ring)]
		bVal := byte(16 + (frame*29)%220)
		gVal := byte(32 + (frame*53)%200)
		rVal := byte(48 + (frame*79)%190)
		for i := 0; i < len(pix); i += 4 {
			pix[i], pix[i+1], pix[i+2], pix[i+3] = bVal, gVal, rVal, 0xff
		}
		if hr := call(slot.mutex, keyedAcquireSync, 0, 1000); failed(hr) || hr == waitTimeout {
			t.Fatalf("frame %d: producer AcquireSync failed: %#x", frame, uint32(hr))
		}
		call(ctx, ctxUpdateSubresource, slot.tex, 0, 0, uintptr(unsafe.Pointer(&pix[0])), uintptr(4*w), 0)
		call(slot.mutex, keyedReleaseSync, 0)
		call(ctx, ctxFlush)

		ntex.PresentDXGI(slot.shared, w, h, nil)
		img := ntex.Frame(key, func() {})
		if img == nil {
			t.Fatalf("frame %d: expected non-nil frame", frame)
		}
		s := &scene.Scene{
			Width:  w,
			Height: h,
			Clear:  scene.Color{R: 0, G: 0, B: 0, A: 255},
			Ops: []scene.Op{{
				Kind:  scene.OpImage,
				Rect:  scene.Rect{W: w, H: h},
				Image: img,
				Src:   scene.Rect{W: w, H: h},
			}},
		}
		if err := r.draw(s); err != nil {
			t.Fatalf("frame %d: draw: %v", frame, err)
		}
		if r.frame-r.swept >= sweepEvery {
			r.swept = r.frame
			r.sweep()
		}
		out, stride := r.readBack(t)
		off := (h/2)*stride + (w/2)*4
		if absDiff(out[off], bVal) > 2 || absDiff(out[off+1], gVal) > 2 || absDiff(out[off+2], rVal) > 2 || out[off+3] != 0xff {
			t.Fatalf("frame %d: pixel BGRA=(%#x,%#x,%#x,%#x), want (%#x,%#x,%#x,0xff)",
				frame, out[off], out[off+1], out[off+2], out[off+3], bVal, gVal, rVal)
		}
		wantOpened := min(frame+1, len(ring))
		if len(r.video.shared) != wantOpened {
			t.Fatalf("frame %d: renderer opened %d shared textures, want %d", frame, len(r.video.shared), wantOpened)
		}
		if len(r.video.acquired) != 0 {
			t.Fatalf("frame %d: renderer left %d keyed mutexes acquired", frame, len(r.video.acquired))
		}
	}

	r.Release()
	released = true
	if len(r.video.shared) != 0 {
		t.Fatalf("renderer kept %d shared textures after Release", len(r.video.shared))
	}
}

func newProducerDeviceOnLUID(t *testing.T) (dev, ctx uintptr) {
	t.Helper()
	low, high, ok := device.AdapterLUID()
	if !ok {
		d, c, _, err := device.New()
		if err != nil {
			t.Fatal(err)
		}
		return d, c
	}
	dxgi := syscall.NewLazyDLL(device.SystemDir() + `\dxgi.dll`)
	d3d := syscall.NewLazyDLL(device.SystemDir() + `\d3d11.dll`)
	var factory uintptr
	iidIDXGIFactory1 := guid{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	if hr, _, _ := dxgi.NewProc("CreateDXGIFactory1").Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); failed(hr) {
		t.Fatalf("CreateDXGIFactory1: %#x", uint32(hr))
	}
	defer free(&factory)
	const enumAdapters1, getDesc = 12, 8
	var matched uintptr
	for i := uintptr(0); ; i++ {
		var adapter uintptr
		if failed(call(factory, enumAdapters1, i, uintptr(unsafe.Pointer(&adapter)))) {
			break
		}
		var desc struct {
			description                 [128]uint16
			vendor, device, subSys, rev uint32
			video, system, shared       uintptr
			luidLow                     uint32
			luidHigh                    int32
		}
		okDesc := !failed(call(adapter, getDesc, uintptr(unsafe.Pointer(&desc))))
		if okDesc && desc.luidLow == low && desc.luidHigh == high {
			matched = adapter
			break
		}
		free(&adapter)
	}
	if matched == 0 {
		t.Fatalf("no DXGI adapter matched AdapterLUID (%#x, %d)", low, high)
	}
	defer free(&matched)
	levels := []uint32{0xb000, 0xa100, 0xa000}
	var level uint32
	const bgraSupport = 0x20
	if hr, _, _ := d3d.NewProc("D3D11CreateDevice").Call(matched, 0, 0, bgraSupport,
		uintptr(unsafe.Pointer(&levels[0])), uintptr(len(levels)), 7,
		uintptr(unsafe.Pointer(&dev)), uintptr(unsafe.Pointer(&level)), uintptr(unsafe.Pointer(&ctx))); failed(hr) {
		t.Fatalf("D3D11CreateDevice on matched adapter: %#x", uint32(hr))
	}
	return dev, ctx
}

func absDiff(a, b byte) byte {
	if a > b {
		return a - b
	}
	return b - a
}

// newSharedTexture returns the NT handle of a w×h texture in BGRA of dev with
// a keyed mutex, holding pix, which dev wrote under the mutex.
func newSharedTexture(t *testing.T, dev, ctx uintptr, w, h int, pix []byte) uintptr {
	t.Helper()
	tex, mutex, handle := createSharedSlot(t, dev, w, h)
	defer free(&tex)
	defer free(&mutex)
	call(mutex, keyedAcquireSync, 0, 1000)
	call(ctx, ctxUpdateSubresource, tex, 0, 0, uintptr(unsafe.Pointer(&pix[0])), uintptr(4*w), 0)
	call(mutex, keyedReleaseSync, 0)
	call(ctx, ctxFlush)
	return handle
}

func createSharedSlot(t *testing.T, dev uintptr, w, h int) (tex, mutex, handle uintptr) {
	t.Helper()
	const (
		miscSharedKeyedMutex = 0x100
		miscSharedNTHandle   = 0x800
		sharedRead           = 0x80000000
		sharedWrite          = 1
		createSharedHandle   = 13 // IDXGIResource1
	)
	iidIDXGIResource1 := guid{0x30961379, 0x4609, 0x4a41, [8]byte{0x99, 0x8e, 0x54, 0xfe, 0x56, 0x7e, 0xe0, 0xc1}}
	desc := texture2DDesc{Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1, Format: formatB8G8R8A8Unorm, SampleCount: 1,
		Usage: usageDefault, BindFlags: bindShaderResource, MiscFlags: miscSharedKeyedMutex | miscSharedNTHandle}
	var res uintptr
	if hr := call(dev, devCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&tex))); failed(hr) {
		t.Fatalf("cannot create a shared texture: %#x", uint32(hr))
	}
	if failed(call(tex, 0, uintptr(unsafe.Pointer(&iidIDXGIKeyedMutex)), uintptr(unsafe.Pointer(&mutex)))) {
		free(&tex)
		t.Fatal("no keyed mutex")
	}
	if failed(call(tex, 0, uintptr(unsafe.Pointer(&iidIDXGIResource1)), uintptr(unsafe.Pointer(&res)))) {
		free(&mutex)
		free(&tex)
		t.Fatal("no IDXGIResource1")
	}
	defer free(&res)
	if hr := call(res, createSharedHandle, 0, sharedRead|sharedWrite, 0, uintptr(unsafe.Pointer(&handle))); failed(hr) {
		free(&mutex)
		free(&tex)
		t.Fatalf("cannot share the texture: %#x", uint32(hr))
	}
	return tex, mutex, handle
}
