//go:build windows

package d3d11

import (
	"image"
	"math/rand/v2"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/gpu/d3d11/device"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
	nativetex "github.com/egoist/mygo/internal/texture"
	"github.com/egoist/mygo/internal/yuvvideo"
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

func randomNV12Planes(rng *rand.Rand, w, h int) [2]scene.Plane {
	var p [2]scene.Plane
	for i, size := range [2][2]int{{w, h}, {2 * ((w + 1) / 2), (h + 1) / 2}} {
		p[i].Stride = size[0] + 7
		p[i].Pix = make([]byte, p[i].Stride*size[1])
		for k := range p[i].Pix {
			p[i].Pix[k] = byte(rng.IntN(256))
		}
	}
	return p
}

func randomI420AsNV12(rng *rand.Rand, w, h int) (yuvvideo.Picture, [2]scene.Plane) {
	cw, ch := (w+1)/2, (h+1)/2
	yStride, cStride := w+5, cw+3
	y := make([]byte, yStride*h)
	cb := make([]byte, cStride*ch)
	cr := make([]byte, cStride*ch)
	for _, buf := range [][]byte{y, cb, cr} {
		for k := range buf {
			buf[k] = byte(rng.IntN(256))
		}
	}
	nv12Chroma := make([]byte, 2*cw*ch)
	for row := range ch {
		for col := range cw {
			nv12Chroma[row*2*cw+2*col] = cb[row*cStride+col]
			nv12Chroma[row*2*cw+2*col+1] = cr[row*cStride+col]
		}
	}
	cpuPic := yuvvideo.Picture{W: w, H: h, Y: y, Cb: cb, Cr: cr, YStride: yStride, CStride: cStride, CStep: 1}
	planes := [2]scene.Plane{
		{Pix: y, Stride: yStride},
		{Pix: nv12Chroma, Stride: 2 * cw},
	}
	return cpuPic, planes
}

func randomAYUVPlane(rng *rand.Rand, w, h int) scene.Plane {
	stride := 4*w + 12
	pix := make([]byte, stride*h)
	for k := range pix {
		pix[k] = byte(rng.IntN(256))
	}
	return scene.Plane{Pix: pix, Stride: stride}
}

func tryCreateSharedVideoTexture(t *testing.T, dev, ctx uintptr, format uint32, w, h int, data []byte, pitch int) (handle uintptr, hr uintptr) {
	t.Helper()
	const (
		miscSharedKeyedMutex = 0x100
		miscSharedNTHandle   = 0x800
		sharedRead           = 0x80000000
		sharedWrite          = 1
		createSharedHandle   = 13 // IDXGIResource1
	)
	iidIDXGIResource1 := guid{0x30961379, 0x4609, 0x4a41, [8]byte{0x99, 0x8e, 0x54, 0xfe, 0x56, 0x7e, 0xe0, 0xc1}}
	desc := texture2DDesc{
		Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1, Format: format, SampleCount: 1,
		Usage: usageDefault, BindFlags: bindShaderResource, MiscFlags: miscSharedKeyedMutex | miscSharedNTHandle,
	}
	init := subresourceData{SysMem: uintptr(unsafe.Pointer(&data[0])), SysMemPitch: uint32(pitch)}
	var tex uintptr
	if hr = call(dev, devCreateTexture2D, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&init)), uintptr(unsafe.Pointer(&tex))); failed(hr) {
		return 0, hr
	}
	defer free(&tex)
	var mutex, res uintptr
	if hr = call(tex, 0, uintptr(unsafe.Pointer(&iidIDXGIKeyedMutex)), uintptr(unsafe.Pointer(&mutex))); failed(hr) {
		return 0, hr
	}
	defer free(&mutex)
	if hr = call(tex, 0, uintptr(unsafe.Pointer(&iidIDXGIResource1)), uintptr(unsafe.Pointer(&res))); failed(hr) {
		return 0, hr
	}
	defer free(&res)
	if hr = call(res, createSharedHandle, 0, sharedRead|sharedWrite, 0, uintptr(unsafe.Pointer(&handle))); failed(hr) {
		return 0, hr
	}
	// Seed keyed mutex key 0 on initial transition so OpenSharedResource1 acquires key 0.
	if hr = call(mutex, keyedAcquireSync, 0, 1000); failed(hr) || hr == waitTimeout {
		syscall.CloseHandle(syscall.Handle(handle))
		t.Fatalf("producer AcquireSync failed: %#x", uint32(hr))
	}
	call(mutex, keyedReleaseSync, 0)
	call(ctx, ctxFlush)
	return handle, 0
}

// TestDrawsVideoUpdates verifies GPU drawVideo against yuvvideo.Draw
// pixel-for-pixel across VideoYUV420 (NV12 and I420), VideoAVC444v1,
// VideoAVC444v2, VideoAYUV444, partial scissor rects, multiple matrices, and
// frame persistence.
func TestDrawsVideoUpdates(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 40
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	rng := rand.New(rand.NewPCG(1, 2))
	clearCol := scene.Color{R: 25, G: 50, B: 75, A: 255}
	img := scene.NewImageRGBA(w, h, nil)
	img.Video = &scene.Video{}
	s := &scene.Scene{
		Width:  w,
		Height: h,
		Clear:  clearCol,
		Ops: []scene.Op{{
			Kind:  scene.OpImage,
			Rect:  scene.Rect{W: w, H: h},
			Image: img,
			Src:   scene.Rect{W: w, H: h},
		}},
	}
	want := image.NewRGBA(image.Rect(0, 0, w, h))
	var seq uint64

	addNV12 := func(mode scene.VideoMode, mat scene.YUVMatrix, rects ...image.Rectangle) {
		seq++
		planes := randomNV12Planes(rng, w, h)
		mainCPU := yuvvideo.NV12(w, h, planes[0], planes[1])
		u := &scene.VideoUpdate{
			Seq:    seq,
			Mode:   mode,
			Matrix: mat,
			Main:   scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceNV12, Planes: planes}, W: w, H: h},
			Rects:  rects,
		}
		var auxCPU yuvvideo.Picture
		if mode == scene.VideoAVC444v1 || mode == scene.VideoAVC444v2 {
			auxPlanes := randomNV12Planes(rng, w, 48)
			auxCPU = yuvvideo.NV12(w, 48, auxPlanes[0], auxPlanes[1])
			u.Aux = scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceNV12, Planes: auxPlanes}, W: w, H: 48}
		}
		img.Video.Updates = append(img.Video.Updates, u)
		img.Changed()
		for _, rc := range rects {
			yuvvideo.Draw(want, mode, scene.VideoCoeffs(mat), &mainCPU, &auxCPU, rc)
		}
	}

	addI420 := func(mat scene.YUVMatrix, rects ...image.Rectangle) {
		seq++
		mainCPU, planes := randomI420AsNV12(rng, w, h)
		u := &scene.VideoUpdate{
			Seq:    seq,
			Mode:   scene.VideoYUV420,
			Matrix: mat,
			Main:   scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceNV12, Planes: planes}, W: w, H: h},
			Rects:  rects,
		}
		img.Video.Updates = append(img.Video.Updates, u)
		img.Changed()
		for _, rc := range rects {
			yuvvideo.Draw(want, scene.VideoYUV420, scene.VideoCoeffs(mat), &mainCPU, nil, rc)
		}
	}

	addAYUV := func(mat scene.YUVMatrix, rects ...image.Rectangle) {
		seq++
		plane := randomAYUVPlane(rng, w, h)
		mainCPU := yuvvideo.AYUV(w, h, plane)
		u := &scene.VideoUpdate{
			Seq:    seq,
			Mode:   scene.VideoAYUV444,
			Matrix: mat,
			Main:   scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceAYUV, Planes: [2]scene.Plane{plane}}, W: w, H: h},
			Rects:  rects,
		}
		img.Video.Updates = append(img.Video.Updates, u)
		img.Changed()
		for _, rc := range rects {
			yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(mat), &mainCPU, nil, rc)
		}
	}

	check := func(name string) {
		t.Helper()
		if err := r.draw(s); err != nil {
			t.Fatalf("%s: draw: %v", name, err)
		}
		pix, stride := r.readBack(t)
		for y := range h {
			for x := range w {
				o := want.PixOffset(x, y)
				wr, wg, wb, wa := want.Pix[o], want.Pix[o+1], want.Pix[o+2], want.Pix[o+3]
				if wa == 0 {
					wr, wg, wb = clearCol.R, clearCol.G, clearCol.B
				}
				got := pix[y*stride+x*4:][:4] // BGRA
				if got[2] != wr || got[1] != wg || got[0] != wb || got[3] != 255 {
					t.Fatalf("%s at (%d,%d): got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,255)",
						name, x, y, got[2], got[1], got[0], got[3], wr, wg, wb)
				}
			}
		}
	}

	// Partial scissor rects leave untouched background equal to clearCol.
	addNV12(scene.VideoYUV420, scene.BT709+scene.FullRange, image.Rect(4, 2, 24, 18))
	check("yuv420-nv12-partial")

	// I420-interleaved NV12 in another partial rect preserves prior rect & untouched background.
	addI420(scene.BT601, image.Rect(28, 10, 56, 30))
	check("yuv420-i420-partial")

	// AVC444v1 and AVC444v2 queued together in overlapping & boundary-clipped rects.
	addNV12(scene.VideoAVC444v1, scene.BT709+scene.FullRange, image.Rect(3, 1, 31, 21))
	addNV12(scene.VideoAVC444v2, scene.BT2020, image.Rect(20, 15, 70, 44), image.Rect(1, 28, 15, 37))
	check("avc444-v1-v2")

	// AYUV 4:4:4 partial rect preserves previous AVC444/NV12/background pixels elsewhere.
	addAYUV(scene.BT709+scene.FullRange, image.Rect(10, 6, 46, 28))
	check("ayuv444-partial")

	// Full-frame AYUV update with BT2020+FullRange covers everything.
	addAYUV(scene.BT2020+scene.FullRange, image.Rect(0, 0, w, h))
	check("ayuv444-full")

	if img.Video.Drawn != seq {
		t.Fatalf("img.Video.Drawn = %d, want %d", img.Video.Drawn, seq)
	}

	// Clearing updates preserves previously rendered GPU texture contents.
	img.Video.Updates = nil
	img.Changed()
	check("persist-after-clear")

	if tex := r.images[img.ID()]; tex == nil || !tex.video {
		t.Fatal("image does not hold a persistent GPU video target texture")
	}

	// Switching away from Video restores normal RGBA upload on the same scene.Image.
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = 90, 120, 150, 255
	}
	img.Video = nil
	img.Pix = pix
	img.Changed()
	if err := r.draw(s); err != nil {
		t.Fatalf("rgba after video: draw: %v", err)
	}
	if tex := r.images[img.ID()]; tex == nil || tex.video || tex.rtv != 0 {
		t.Fatal("image retained video target after switching to RGBA")
	}
	out, stride := r.readBack(t)
	if got := out[10*stride+10*4:][:4]; got[2] != 90 || got[1] != 120 || got[0] != 150 || got[3] != 255 {
		t.Fatalf("rgba after video at (10,10) = RGBA(%d,%d,%d,%d), want (90,120,150,255)", got[2], got[1], got[0], got[3])
	}
}

// TestDrawsVideoUpdatesShared verifies drawVideo opening DXGI NT shared handles
// via OpenSharedResource1 and IDXGIKeyedMutex across NV12 (VideoYUV420,
// VideoAVC444v2) and AYUV (R8G8B8A8_UNORM and AYUV when supported).
func TestDrawsVideoUpdatesShared(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 48
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	dev, ctx := newProducerDeviceOnLUID(t)
	defer free(&dev)
	defer free(&ctx)

	rng := rand.New(rand.NewPCG(9, 10))
	clearCol := scene.Color{R: 12, G: 34, B: 56, A: 255}
	img := scene.NewImageRGBA(w, h, nil)
	img.Video = &scene.Video{}
	s := &scene.Scene{
		Width:  w,
		Height: h,
		Clear:  clearCol,
		Ops: []scene.Op{{
			Kind:  scene.OpImage,
			Rect:  scene.Rect{W: w, H: h},
			Image: img,
			Src:   scene.Rect{W: w, H: h},
		}},
	}
	want := image.NewRGBA(image.Rect(0, 0, w, h))

	var handles []uintptr
	defer func() {
		for _, hnd := range handles {
			syscall.CloseHandle(syscall.Handle(hnd))
		}
	}()

	makeSharedNV12 := func(pw, ph int) (scene.VideoPicture, yuvvideo.Picture, uintptr) {
		cw, ch := pw/2, ph/2
		yStride, cStride := pw, pw
		buf := make([]byte, pw*ph+pw*ch)
		for i := range buf {
			buf[i] = byte(rng.IntN(256))
		}
		hnd, hr := tryCreateSharedVideoTexture(t, dev, ctx, formatNV12, pw, ph, buf, pw)
		if hr != 0 {
			return scene.VideoPicture{}, yuvvideo.Picture{}, hr
		}
		handles = append(handles, hnd)
		p := scene.VideoPicture{
			Surface: scene.Surface{Format: scene.SurfaceNV12, Native: hnd, NativeID: scene.NextNativeID()},
			W:       pw,
			H:       ph,
		}
		cpu := yuvvideo.NV12(pw, ph, scene.Plane{Pix: buf[:pw*ph], Stride: yStride}, scene.Plane{Pix: buf[pw*ph : pw*ph+2*cw*ch], Stride: cStride})
		return p, cpu, 0
	}

	makeSharedRGBAorAYUV := func(dxgiFmt uint32, pw, ph int) (scene.VideoPicture, yuvvideo.Picture, uintptr) {
		buf := make([]byte, 4*pw*ph)
		for i := range buf {
			buf[i] = byte(rng.IntN(256))
		}
		hnd, hr := tryCreateSharedVideoTexture(t, dev, ctx, dxgiFmt, pw, ph, buf, 4*pw)
		if hr != 0 {
			return scene.VideoPicture{}, yuvvideo.Picture{}, hr
		}
		handles = append(handles, hnd)
		p := scene.VideoPicture{
			Surface: scene.Surface{Format: scene.SurfaceAYUV, Native: hnd, NativeID: scene.NextNativeID()},
			W:       pw,
			H:       ph,
		}
		cpu := yuvvideo.AYUV(pw, ph, scene.Plane{Pix: buf, Stride: 4 * pw})
		return p, cpu, 0
	}

	check := func(name string) {
		t.Helper()
		if err := r.draw(s); err != nil {
			t.Fatalf("%s: draw: %v", name, err)
		}
		pix, stride := r.readBack(t)
		for y := range h {
			for x := range w {
				o := want.PixOffset(x, y)
				wr, wg, wb, wa := want.Pix[o], want.Pix[o+1], want.Pix[o+2], want.Pix[o+3]
				if wa == 0 {
					wr, wg, wb = clearCol.R, clearCol.G, clearCol.B
				}
				got := pix[y*stride+x*4:][:4]
				if got[2] != wr || got[1] != wg || got[0] != wb || got[3] != 255 {
					t.Fatalf("%s at (%d,%d): got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,255)",
						name, x, y, got[2], got[1], got[0], got[3], wr, wg, wb)
				}
			}
		}
		if len(r.video.acquired) != 0 {
			t.Fatalf("%s: renderer left %d keyed mutexes acquired", name, len(r.video.acquired))
		}
	}

	var seq uint64
	// 1. Shared RGBA8 as packed AYUV (always supported on D3D11 shared NT handles).
	ayuvPic, ayuvCPU, hr := makeSharedRGBAorAYUV(formatR8G8B8A8Unorm, w, h)
	if hr != 0 {
		t.Fatalf("cannot create shared R8G8B8A8_UNORM texture: %#x", uint32(hr))
	}
	seq++
	rc := image.Rect(4, 4, 30, 24)
	img.Video.Updates = append(img.Video.Updates, &scene.VideoUpdate{
		Seq: seq, Mode: scene.VideoAYUV444, Matrix: scene.BT709 + scene.FullRange,
		Main: ayuvPic, Rects: []image.Rectangle{rc},
	})
	img.Changed()
	yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(scene.BT709+scene.FullRange), &ayuvCPU, nil, rc)
	check("shared-ayuv-rgba8")
	t.Log("shared-ayuv-rgba8: OK")

	// 2. Shared DXGI_FORMAT_AYUV when the driver supports sharing it.
	if dxvaPic, dxvaCPU, hr := makeSharedRGBAorAYUV(formatAYUV, w, h); hr == 0 {
		seq++
		rc2 := image.Rect(28, 6, 60, 26)
		img.Video.Updates = append(img.Video.Updates, &scene.VideoUpdate{
			Seq: seq, Mode: scene.VideoAYUV444, Matrix: scene.BT601,
			Main: dxvaPic, Rects: []image.Rectangle{rc2},
		})
		img.Changed()
		yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(scene.BT601), &dxvaCPU, nil, rc2)
		check("shared-ayuv-dxgi")
		t.Log("shared-ayuv-dxgi: OK")
	} else {
		t.Logf("shared-ayuv-dxgi: skipped on driver (hr=%#x)", uint32(hr))
	}

	// 3. Shared DXGI_FORMAT_NV12 for VideoYUV420 and VideoAVC444v2 when supported by the adapter.
	if mPic, mCPU, hr := makeSharedNV12(w, h); hr == 0 {
		seq++
		rc3 := image.Rect(0, 24, 32, h)
		img.Video.Updates = append(img.Video.Updates, &scene.VideoUpdate{
			Seq: seq, Mode: scene.VideoYUV420, Matrix: scene.BT709 + scene.FullRange,
			Main: mPic, Rects: []image.Rectangle{rc3},
		})
		img.Changed()
		yuvvideo.Draw(want, scene.VideoYUV420, scene.VideoCoeffs(scene.BT709+scene.FullRange), &mCPU, nil, rc3)
		check("shared-nv12-420")
		surfImg := scene.NewImageRGBA(w, h, nil)
		surfImg.Surface = &mPic.Surface
		if got := r.chromaView(surfImg); got == 0 {
			t.Fatal("chromaView returned 0 for shared NV12 surface with NativeID")
		}
		tmpSurf := scene.Surface{Format: scene.SurfaceNV12, Native: mPic.Surface.Native}
		tmpImg := scene.NewImageRGBA(w, h, nil)
		tmpImg.Surface = &tmpSurf
		t1 := r.openShared(&tmpSurf)
		t2 := r.openShared(&tmpSurf)
		if t1 == nil || t2 != t1 || len(r.video.tempShared) != 1 || len(r.video.acquired) != 1 {
			r.releaseShared()
			t.Fatalf("repeated openShared with NativeID==0: t1=%p t2=%p tempShared=%d acquired=%d", t1, t2, len(r.video.tempShared), len(r.video.acquired))
		}
		if got := r.chromaView(tmpImg); got == 0 || got != t1.chroma.srv {
			r.releaseShared()
			t.Fatalf("chromaView for temp shared NV12 = %#x, want %#x", got, t1.chroma.srv)
		}
		r.releaseShared()
		t.Log("shared-nv12-420: OK")

		if aPic, aCPU, hr := makeSharedNV12(w, h); hr == 0 {
			seq++
			rc4 := image.Rect(32, 24, w, h)
			img.Video.Updates = append(img.Video.Updates, &scene.VideoUpdate{
				Seq: seq, Mode: scene.VideoAVC444v2, Matrix: scene.BT709 + scene.FullRange,
				Main: mPic, Aux: aPic, Rects: []image.Rectangle{rc4},
			})
			img.Changed()
			yuvvideo.Draw(want, scene.VideoAVC444v2, scene.VideoCoeffs(scene.BT709+scene.FullRange), &mCPU, &aCPU, rc4)
			check("shared-nv12-avc444v2")
			t.Log("shared-nv12-avc444v2: OK")
		} else {
			t.Logf("shared-nv12-avc444v2 aux: skipped (hr=%#x)", uint32(hr))
		}
	} else {
		t.Logf("shared-nv12: skipped on driver (hr=%#x)", uint32(hr))
	}
}

// TestDrawsVideoUpdatesSharedAfterOriginalClosed verifies that when a caller
// duplicates a D3D11 shared texture's NT handle (matching ui.Bitmap.UpdateVideo)
// and immediately closes the original handle, the renderer still opens the
// duplicate and renders pixel-for-pixel.
func TestDrawsVideoUpdatesSharedAfterOriginalClosed(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 48
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	dev, ctx := newProducerDeviceOnLUID(t)
	defer free(&dev)
	defer free(&ctx)

	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		t.Fatalf("GetCurrentProcess: %v", err)
	}
	dupAndCloseOrig := func(orig uintptr) uintptr {
		t.Helper()
		var dup syscall.Handle
		if err := syscall.DuplicateHandle(proc, syscall.Handle(orig), proc, &dup, 0, false, syscall.DUPLICATE_SAME_ACCESS); err != nil {
			syscall.CloseHandle(syscall.Handle(orig))
			t.Fatalf("DuplicateHandle: %v", err)
		}
		if err := syscall.CloseHandle(syscall.Handle(orig)); err != nil {
			syscall.CloseHandle(dup)
			t.Fatalf("CloseHandle(orig): %v", err)
		}
		t.Cleanup(func() { _ = syscall.CloseHandle(dup) })
		return uintptr(dup)
	}

	rng := rand.New(rand.NewPCG(15, 16))
	clearCol := scene.Color{R: 12, G: 34, B: 56, A: 255}
	img := scene.NewImageRGBA(w, h, nil)
	img.Video = &scene.Video{}
	s := &scene.Scene{
		Width:  w,
		Height: h,
		Clear:  clearCol,
		Ops: []scene.Op{{
			Kind:  scene.OpImage,
			Rect:  scene.Rect{W: w, H: h},
			Image: img,
			Src:   scene.Rect{W: w, H: h},
		}},
	}
	want := image.NewRGBA(image.Rect(0, 0, w, h))

	buf := make([]byte, 4*w*h)
	for i := range buf {
		buf[i] = byte(rng.IntN(256))
	}
	orig, hr := tryCreateSharedVideoTexture(t, dev, ctx, formatR8G8B8A8Unorm, w, h, buf, 4*w)
	if hr != 0 {
		t.Fatalf("cannot create shared R8G8B8A8_UNORM texture: %#x", uint32(hr))
	}
	dup := dupAndCloseOrig(orig)
	rc := image.Rect(4, 6, 36, 30)
	img.Video.Updates = append(img.Video.Updates, &scene.VideoUpdate{
		Seq: 1, Mode: scene.VideoAYUV444, Matrix: scene.BT709 + scene.FullRange,
		Main: scene.VideoPicture{
			Surface: scene.Surface{Format: scene.SurfaceAYUV, Native: dup, NativeID: scene.NextNativeID(), Shared: true},
			W:       w,
			H:       h,
		},
		Rects: []image.Rectangle{rc},
	})
	img.Changed()
	cpu := yuvvideo.AYUV(w, h, scene.Plane{Pix: buf, Stride: 4 * w})
	yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(scene.BT709+scene.FullRange), &cpu, nil, rc)

	if err := r.draw(s); err != nil {
		t.Fatalf("draw: %v", err)
	}
	if len(r.video.acquired) != 0 {
		t.Fatalf("renderer left %d keyed mutexes acquired", len(r.video.acquired))
	}
	pix, stride := r.readBack(t)
	for y := range h {
		for x := range w {
			o := want.PixOffset(x, y)
			wr, wg, wb, wa := want.Pix[o], want.Pix[o+1], want.Pix[o+2], want.Pix[o+3]
			if wa == 0 {
				wr, wg, wb = clearCol.R, clearCol.G, clearCol.B
			}
			got := pix[y*stride+x*4:][:4]
			if got[2] != wr || got[1] != wg || got[0] != wb || got[3] != 255 {
				t.Fatalf("at (%d,%d): got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,255)",
					x, y, got[2], got[1], got[0], got[3], wr, wg, wb)
			}
		}
	}
}

// TestOpenSharedRepeatedZeroNativeID verifies that repeating a SharedHandle
// with NativeID == 0 within the same frame reuses the tempShared entry and
// already-acquired keyed mutex instead of opening a second COM pointer and
// deadlocking on acquireTimeout.
func TestOpenSharedRepeatedZeroNativeID(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 48
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	dev, ctx := newProducerDeviceOnLUID(t)
	defer free(&dev)
	defer free(&ctx)

	rng := rand.New(rand.NewPCG(11, 12))
	buf := make([]byte, 4*w*h)
	for i := range buf {
		buf[i] = byte(rng.IntN(256))
	}
	hnd, hr := tryCreateSharedVideoTexture(t, dev, ctx, formatR8G8B8A8Unorm, w, h, buf, 4*w)
	if hr != 0 {
		t.Fatalf("cannot create shared R8G8B8A8_UNORM texture: %#x", uint32(hr))
	}
	defer syscall.CloseHandle(syscall.Handle(hnd))

	surf := scene.Surface{Format: scene.SurfaceAYUV, Native: hnd, NativeID: 0}
	t1 := r.openShared(&surf)
	t2 := r.openShared(&surf)
	if t1 == nil || t2 != t1 || len(r.video.tempShared) != 1 || len(r.video.acquired) != 1 {
		r.releaseShared()
		t.Fatalf("repeated openShared(NativeID=0): t1=%p t2=%p tempShared=%d acquired=%d",
			t1, t2, len(r.video.tempShared), len(r.video.acquired))
	}
	r.releaseShared()

	clearCol := scene.Color{R: 12, G: 34, B: 56, A: 255}
	img := scene.NewImageRGBA(w, h, nil)
	img.Video = &scene.Video{}
	rc1 := image.Rect(2, 4, 26, 22)
	rc2 := image.Rect(34, 18, 60, 40)
	pic := scene.VideoPicture{Surface: surf, W: w, H: h}
	img.Video.Updates = []*scene.VideoUpdate{
		{Seq: 1, Mode: scene.VideoAYUV444, Matrix: scene.BT709 + scene.FullRange, Main: pic, Rects: []image.Rectangle{rc1}},
		{Seq: 2, Mode: scene.VideoAYUV444, Matrix: scene.BT601, Main: pic, Rects: []image.Rectangle{rc2}},
	}
	img.Changed()
	s := &scene.Scene{
		Width:  w,
		Height: h,
		Clear:  clearCol,
		Ops: []scene.Op{{
			Kind:  scene.OpImage,
			Rect:  scene.Rect{W: w, H: h},
			Image: img,
			Src:   scene.Rect{W: w, H: h},
		}},
	}
	if err := r.draw(s); err != nil {
		t.Fatalf("draw: %v", err)
	}
	if len(r.video.tempShared) != 0 || len(r.video.acquired) != 0 {
		t.Fatalf("after draw: tempShared=%d acquired=%d, want 0, 0", len(r.video.tempShared), len(r.video.acquired))
	}
	cpu := yuvvideo.AYUV(w, h, scene.Plane{Pix: buf, Stride: 4 * w})
	want := image.NewRGBA(image.Rect(0, 0, w, h))
	yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(scene.BT709+scene.FullRange), &cpu, nil, rc1)
	yuvvideo.Draw(want, scene.VideoAYUV444, scene.VideoCoeffs(scene.BT601), &cpu, nil, rc2)
	pix, stride := r.readBack(t)
	for y := range h {
		for x := range w {
			o := want.PixOffset(x, y)
			wr, wg, wb, wa := want.Pix[o], want.Pix[o+1], want.Pix[o+2], want.Pix[o+3]
			if wa == 0 {
				wr, wg, wb = clearCol.R, clearCol.G, clearCol.B
			}
			got := pix[y*stride+x*4:][:4]
			if got[2] != wr || got[1] != wg || got[0] != wb || got[3] != 255 {
				t.Fatalf("at (%d,%d): got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,255)",
					x, y, got[2], got[1], got[0], got[3], wr, wg, wb)
			}
		}
	}
}

// TestUpdateDirtyPartialUpload verifies that D3D11 imageView uses D3D11_BOX
// partial UpdateSubresource uploads when t.ver+1 == img.Version() and
// len(img.Dirty) > 0, leaving untouched GPU texels preserved even if CPU pixels
// outside Dirty changed, and falls back to full upload on skipped versions,
// Changed(), and >32 rects coalesced to their bounding box.
func TestUpdateDirtyPartialUpload(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const w, h = 64, 48
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip("no Direct3D 11:", err)
	}
	defer r.Release()

	fillRect := func(pix []byte, rc image.Rectangle, cr, cg, cb byte) {
		for y := rc.Min.Y; y < rc.Max.Y; y++ {
			for x := rc.Min.X; x < rc.Max.X; x++ {
				o := (y*w + x) * 4
				pix[o], pix[o+1], pix[o+2], pix[o+3] = cr, cg, cb, 255
			}
		}
	}
	checkPixel := func(step string, pix []byte, stride, x, y int, wr, wg, wb byte) {
		t.Helper()
		got := pix[y*stride+x*4:][:4] // BGRA
		if got[2] != wr || got[1] != wg || got[0] != wb || got[3] != 255 {
			t.Fatalf("%s at (%d,%d): got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,255)",
				step, x, y, got[2], got[1], got[0], got[3], wr, wg, wb)
		}
	}

	buf := make([]byte, w*h*4)
	fillRect(buf, image.Rect(0, 0, w, h), 20, 40, 80)
	img := scene.NewImageRGBA(w, h, buf)
	s := &scene.Scene{
		Width:  w,
		Height: h,
		Ops: []scene.Op{{
			Kind:  scene.OpImage,
			Rect:  scene.Rect{W: w, H: h},
			Image: img,
			Src:   scene.Rect{W: w, H: h},
		}},
	}
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	out, stride := r.readBack(t)
	checkPixel("initial", out, stride, 2, 2, 20, 40, 80)
	checkPixel("initial", out, stride, 10, 10, 20, 40, 80)

	// Mutate r1, r2 AND silently mutate (1,1)-(4,4) outside Dirty rects.
	r1 := image.Rect(6, 4, 22, 18)
	r2 := image.Rect(36, 24, 58, 42)
	fillRect(buf, r1, 220, 30, 40)
	fillRect(buf, r2, 40, 200, 70)
	fillRect(buf, image.Rect(1, 1, 4, 4), 255, 255, 255)
	img.ChangedDirty([]image.Rectangle{r1, r2})
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	out, stride = r.readBack(t)
	checkPixel("partial-r1", out, stride, 10, 10, 220, 30, 40)
	checkPixel("partial-r2", out, stride, 45, 30, 40, 200, 70)
	// Outside Dirty must keep OLD GPU pixel (20,40,80), not the silent CPU write!
	checkPixel("partial-outside", out, stride, 2, 2, 20, 40, 80)

	// More than 32 dirty rects coalesce to their bounding box.
	var many []image.Rectangle
	for i := range 40 {
		x, y := 8+(i%8)*6, 6+(i/8)*6
		rc := image.Rect(x, y, x+2, y+2)
		fillRect(buf, rc, 180, 90, 210)
		many = append(many, rc)
	}
	img.ChangedDirty(many)
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	out, stride = r.readBack(t)
	checkPixel("coalesced-in", out, stride, 8, 6, 180, 90, 210)
	checkPixel("coalesced-in-last", out, stride, 8+7*6+1, 6+4*6+1, 180, 90, 210)
	// (2,2) is outside the coalesced bounding box [8,6..52,32], so it still keeps (20,40,80)!
	checkPixel("coalesced-outside", out, stride, 2, 2, 20, 40, 80)

	// Skipped frame version (t.ver+1 != img.Version()) triggers full upload.
	img.ChangedDirty([]image.Rectangle{r1})
	img.ChangedDirty([]image.Rectangle{r1})
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	out, stride = r.readBack(t)
	checkPixel("skipped-version-full", out, stride, 2, 2, 255, 255, 255)

	// Changed() (len(Dirty) == 0) triggers full upload.
	fillRect(buf, image.Rect(1, 1, 4, 4), 11, 22, 33)
	img.Changed()
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	out, stride = r.readBack(t)
	checkPixel("changed-full", out, stride, 2, 2, 11, 22, 33)
}
