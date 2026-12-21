//go:build darwin && !ios

package metal

import (
	"image"
	"math/rand/v2"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
)

// TestDrawsVideoAsTheCPURenderer draws frames of video in NV12 from their
// planes in memory, then from CVPixelBuffers backed by IOSurfaces, which
// the renderer samples where they are, as the shader converts them as
// the CPU renderer does.
func TestDrawsVideoAsTheCPURenderer(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer r.Release()
	s := gputest.VideoScene()
	for range 2 {
		for _, op := range s.Ops {
			op.Image.Changed()
		}
		pix, err := r.renderOffscreen(s)
		if err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "metal-video", pix, s.Width*4, s)
	}
	for _, op := range s.Ops {
		if tex := r.images[op.Image.ID()]; tex == nil || tex.chroma == 0 {
			t.Fatal("a frame of video drew from RGBA, not its planes")
		}
	}

	// The same frames in CVPixelBuffers.
	if err := loadCoreVideo(); err != nil {
		t.Fatal(err)
	}
	var bufs []uintptr
	defer func() {
		for _, b := range bufs {
			purego.SyscallN(cfRelease, b)
		}
	}()
	done := map[*scene.Image]bool{}
	for _, op := range s.Ops {
		img := op.Image
		if done[img] {
			continue
		}
		done[img] = true
		b := pixelBuffer(t, img)
		bufs = append(bufs, b)
		img.Surface = &scene.Surface{Format: img.Surface.Format, Matrix: img.Surface.Matrix, Native: b, Planes: img.Surface.Planes}
		img.Changed()
	}
	for range 3 {
		pix, err := r.renderOffscreen(s)
		if err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "metal-video-iosurface", pix, s.Width*4, s)
		if len(r.video.held[r.inUse]) != 0 {
			t.Fatal("completed offscreen draw retained old video textures")
		}
		for img := range done {
			img.Changed()
		}
	}
	for _, op := range s.Ops {
		if tex := r.images[op.Image.ID()]; tex == nil || tex.cv[1] == 0 {
			t.Fatal("a frame in a CVPixelBuffer was not wrapped as textures")
		}
	}
}

// pixelBuffer returns a CVPixelBuffer backed by an IOSurface holding the
// planes of img's surface, in NV12 of the video range ('420v'), as
// AVFoundation's decoders give them.
func pixelBuffer(t *testing.T, img *scene.Image) uintptr {
	return nv12Buffer(t, img.W, img.H, img.Surface.Planes)
}

// nv12Buffer returns a w×h CVPixelBuffer backed by an IOSurface holding
// the NV12 planes, in the video range ('420v').
func nv12Buffer(t *testing.T, w, h int, planes [2]scene.Plane) uintptr {
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var (
		create     func(alloc uintptr, w, h uint, format uint32, attrs uintptr, out *uintptr) int32
		lock       func(buf uintptr, flags uint64) int32
		unlock     func(buf uintptr, flags uint64) int32
		base       func(buf uintptr, plane uint) unsafe.Pointer
		stride     func(buf uintptr, plane uint) uint
		dictCreate func(alloc uintptr, keys, values *uintptr, n int, kcb, vcb uintptr) uintptr
	)
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	purego.RegisterLibFunc(&lock, cv, "CVPixelBufferLockBaseAddress")
	purego.RegisterLibFunc(&unlock, cv, "CVPixelBufferUnlockBaseAddress")
	purego.RegisterLibFunc(&base, cv, "CVPixelBufferGetBaseAddressOfPlane")
	purego.RegisterLibFunc(&stride, cv, "CVPixelBufferGetBytesPerRowOfPlane")
	purego.RegisterLibFunc(&dictCreate, cf, "CFDictionaryCreate")
	sym := func(h uintptr, name string) uintptr {
		p, err := purego.Dlsym(h, name)
		if err != nil {
			t.Fatal(err)
		}
		return *(*uintptr)(ptr(p))
	}
	keyCB, _ := purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
	valueCB, _ := purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
	empty := dictCreate(0, nil, nil, 0, keyCB, valueCB)
	defer purego.SyscallN(cfRelease, empty)
	keys := []uintptr{sym(cv, "kCVPixelBufferIOSurfacePropertiesKey"), sym(cv, "kCVPixelBufferMetalCompatibilityKey")}
	values := []uintptr{empty, sym(cf, "kCFBooleanTrue")}
	attrs := dictCreate(0, &keys[0], &values[0], len(keys), keyCB, valueCB)
	defer purego.SyscallN(cfRelease, attrs)
	var buf uintptr
	const format420v = 0x34323076
	if create(0, uint(w), uint(h), format420v, attrs, &buf) != 0 {
		t.Fatal("cannot create a CVPixelBuffer")
	}
	lock(buf, 0)
	rows := [2]int{h, (h + 1) / 2}
	widths := [2]int{w, 2 * ((w + 1) / 2)}
	for p := range 2 {
		dst := unsafe.Slice((*byte)(base(buf, uint(p))), int(stride(buf, uint(p)))*rows[p])
		for y := range rows[p] {
			copy(dst[y*int(stride(buf, uint(p))):][:widths[p]], planes[p].Pix[y*planes[p].Stride:][:widths[p]])
		}
	}
	unlock(buf, 0)
	return buf
}

// randomNV12 returns NV12 planes of w×h random samples, rows padded.
func randomNV12(rng *rand.Rand, w, h int) [2]scene.Plane {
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

// TestDrawsVideoUpdates draws updates of each mode into an image's
// texture, in rects, from planes in memory and from CVPixelBuffers, over
// frames, and checks the frame shows what package yuvvideo draws on the
// CPU, the texture keeping its pixels between updates.
func TestDrawsVideoUpdates(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		unavailable(t, err)
	}
	defer r.Release()
	if err := loadCoreVideo(); err != nil {
		t.Fatal(err)
	}
	EnableVideo()
	const w, h = 64, 40
	rng := rand.New(rand.NewPCG(1, 2))
	img := scene.NewImageRGBA(w, h, nil)
	img.Video = &scene.Video{}
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 255, G: 255, B: 255, A: 255}}
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpImage, Rect: scene.Rect{W: w, H: h}, Image: img, Src: scene.Rect{W: w, H: h}})
	want := image.NewRGBA(image.Rect(0, 0, w, h))
	var bufs []uintptr
	defer func() {
		for _, b := range bufs {
			purego.SyscallN(cfRelease, b)
		}
	}()
	seq := uint64(0)
	picture := func(native bool, pw, ph int) (scene.VideoPicture, yuvvideo.Picture) {
		planes := randomNV12(rng, pw, ph)
		p := scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceNV12, Planes: planes}, W: pw, H: ph}
		if native {
			b := nv12Buffer(t, pw, ph, planes)
			bufs = append(bufs, b)
			p.Surface = scene.Surface{Format: scene.SurfaceNV12, Native: b}
		}
		return p, yuvvideo.NV12(pw, ph, planes[0], planes[1])
	}
	add := func(mode scene.VideoMode, native bool, rects ...image.Rectangle) {
		seq++
		m := scene.BT709 + scene.FullRange
		main, mainCPU := picture(native, w, h)
		u := &scene.VideoUpdate{Seq: seq, Mode: mode, Matrix: m, Main: main, Rects: rects}
		var auxCPU yuvvideo.Picture
		if mode != scene.VideoYUV420 {
			u.Aux, auxCPU = picture(native, w, 48)
		}
		img.Video.Updates = append(img.Video.Updates, u)
		img.Changed()
		for _, rc := range rects {
			yuvvideo.Draw(want, mode, scene.VideoCoeffs(m), &mainCPU, &auxCPU, rc)
		}
	}
	check := func(what string) {
		t.Helper()
		pix, err := r.renderOffscreen(s)
		if err != nil {
			t.Fatal(err)
		}
		worst := 0
		for y := range h {
			for x := range w {
				o := want.PixOffset(x, y)
				c := want.Pix[o : o+4]
				if c[3] == 0 {
					c = []byte{255, 255, 255, 255} // nothing drew: the white behind
				}
				got := pix[y*w*4+x*4:][:4] // BGRA
				for i, k := range [3]int{2, 1, 0} {
					d := int(got[k]) - int(c[i])
					worst = max(worst, d, -d)
				}
			}
		}
		if worst > 1 {
			t.Errorf("%s: the frame is up to %d off the CPU's", what, worst)
		}
	}
	add(scene.VideoYUV420, false, image.Rect(0, 0, w, h))
	check("4:2:0")
	add(scene.VideoAVC444v1, false, image.Rect(3, 1, 30, 21))
	add(scene.VideoAVC444v2, true, image.Rect(20, 15, 64, 40), image.Rect(1, 30, 9, 37))
	check("AVC444 in rects")
	if img.Video.Drawn != seq {
		t.Errorf("the renderer drew up to update %d of %d", img.Video.Drawn, seq)
	}
	img.Video.Updates = nil
	img.Changed()
	check("no update") // the texture keeps them
	if tex := r.images[img.ID()]; tex == nil || !tex.video {
		t.Fatal("the image has no texture of video")
	}
}

// A removed video must not keep a full-size IOSurface until the general
// image sweep. An idle window may never draw enough frames to reach it.
func TestVideoTextureRetirement(t *testing.T) {
	f, err := NewFrames()
	if err != nil {
		unavailable(t, err)
	}
	defer f.Release()
	if err := loadCoreVideo(); err != nil {
		t.Fatal(err)
	}
	s := gputest.VideoScene()
	s.Ops = s.Ops[:2]
	for _, op := range s.Ops {
		b := pixelBuffer(t, op.Image)
		defer purego.SyscallN(cfRelease, b)
		op.Image.Surface.Native = b
	}
	draw := func(s *scene.Scene) {
		t.Helper()
		if err := f.Draw(s); err != nil {
			t.Fatal(err)
		}
	}
	r := f.r
	draw(s)
	a, b := s.Ops[0].Image.ID(), s.Ops[1].Image.ID()
	first := r.images[a]
	if first == nil || r.images[b] == nil {
		t.Fatal("missing video textures")
	}
	one := *s
	one.Ops = s.Ops[:1]
	draw(&one)
	if r.images[a] != first || r.images[b] != nil {
		t.Error("did not keep just the visible video")
	}
	if len(r.video.held[r.inUse]) != 2 {
		t.Error("removed NV12 planes must survive until the slot completes")
	}
	// Use the same drain as an idle window, with no following frame to
	// revisit the slots and release any textures left in them.
	pool(func() { r.waitLast(); r.releaseTextures(true) })
	for i, held := range r.video.held {
		if len(held) != 0 {
			t.Errorf("idle slot %d still holds %d textures", i, len(held))
		}
	}
	if r.video.cache != 0 {
		t.Error("idle renderer still holds the CoreVideo cache")
	}
	draw(s)
	if r.images[a] == nil || r.images[b] == nil {
		t.Fatal("video did not resume after trimming")
	}
}
