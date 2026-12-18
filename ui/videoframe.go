package ui

import (
	"fmt"
	"image"
	"runtime"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
)

// VideoMode is how UpdateVideo makes a frame's pixels of its pictures.
type VideoMode uint8

const (
	// VideoYUV420 converts the main picture alone, each pixel with the
	// chroma of its 2×2 block, as [MS-RDPEGFX]'s AVC420 does.
	VideoYUV420 VideoMode = iota
	// VideoAVC444v1 and VideoAVC444v2 combine the main picture with the
	// auxiliary one, which carries the chroma the main one lacks, into
	// full chroma (4:4:4), as [MS-RDPEGFX] 3.3.8.3.2 (AVC444) and
	// 3.3.8.3.3 (AVC444v2) pack them, and undo the filter of the main
	// picture's chroma: a sample whose recovered value is within 30 of
	// its block's average keeps the average.
	VideoAVC444v1
	VideoAVC444v2
	// VideoAYUV444 converts a packed 4:4:4 AYUV main picture (V, U, Y, A
	// byte order, 4 bytes per pixel, as Windows DXVA outputs for HEVC 4:4:4).
	VideoAYUV444
)

// A VideoPicture is a decoded picture of video, which a VideoUpdate draws
// from: on the GPU, as a hardware decoder leaves it, or in memory.
type VideoPicture struct {
	// PixelBuffer, on macOS, is a CVPixelBufferRef in NV12 (the pixel
	// formats '420f' and '420v') backed by an IOSurface, as VideoToolbox
	// decodes into: the GPU reads its planes where they are, without a
	// copy. UpdateVideo retains it until the GPU drew the frame, or the
	// bitmap dropped it: the app releases its own reference when it
	// likes, even as soon as UpdateVideo returns, but must not write into
	// the buffer while the bitmap holds it, which a decoder's pool does
	// not, as it reuses only buffers nobody retains. 0 on other systems.
	PixelBuffer uintptr
	// SharedHandle, on Windows, is a DXGI NT shared handle of an
	// ID3D11Texture2D with an IDXGIKeyedMutex (in DXGI_FORMAT_NV12 for
	// VideoYUV420 and AVC444, or DXGI_FORMAT_AYUV or R8G8B8A8_UNORM for
	// VideoAYUV444). UpdateVideo duplicates the handle until the GPU
	// draws the frame or the bitmap drops it, so the caller may close its
	// own handle as soon as UpdateVideo returns, while synchronizing writes
	// to the texture via IDXGIKeyedMutex. SharedID identifies the handle
	// uniquely among shared textures in the process. Both are 0 on other
	// systems.
	SharedHandle uintptr
	SharedID     uint64
	// Width and Height are the PixelBuffer's or SharedHandle's size in
	// pixels, which may be more than the frame's, as decoders pad
	// pictures to whole macroblocks.
	Width, Height int
	// Planes, unless PixelBuffer or SharedHandle is set, are the picture
	// in memory (NV12, I420, or AYUV for VideoAYUV444), of the size they
	// say, more than the frame's or not: Format, Width, Height, Planes
	// and Strides count, the frame's Matrix and FullRange in place of
	// theirs. UpdateVideo reads them before it returns, and copies what
	// the GPU reads later: the app may reuse them then.
	Planes *YUVImage
}

// size returns the picture's size, 0×0 for none.
func (p *VideoPicture) size() (w, h int) {
	if p.PixelBuffer != 0 || p.SharedHandle != 0 {
		return p.Width, p.Height
	}
	if p.Planes != nil {
		return p.Planes.Width, p.Planes.Height
	}
	return 0, 0
}

// A VideoUpdate is pictures of video for UpdateVideo to draw into regions
// of a bitmap, as a remote desktop's H.264 updates its screen.
type VideoUpdate struct {
	Mode VideoMode
	// Width and Height are the bitmap's size in pixels: the surface the
	// pictures update, which may be smaller than they are.
	Width, Height int
	// Main is the picture VideoYUV420 converts, and AVC444's main view
	// (its luma and the average of its chroma); Aux is AVC444's
	// auxiliary view, unused for VideoYUV420. A frame of AVC444 that
	// updates only the chroma gives the last main picture again.
	Main, Aux VideoPicture
	// Matrix converts the samples to RGB, and FullRange tells that they
	// take all of 0 to 255: MS-RDPEGFX's are BT709 and full range. The
	// conversion is in integers, the matrix's coefficients times 256,
	// rounded, as MS-RDPEGFX 3.3.8.3.1 converts.
	Matrix    YUVMatrix
	FullRange bool
	// Rects are the regions the frame updates, in the bitmap's pixels;
	// nil for all of it. The bitmap keeps its pixels elsewhere as they
	// were, and where no frame drew yet, transparent. Only what both
	// pictures cover (Main alone, for VideoYUV420) is drawn.
	Rects []image.Rectangle
}

// videoOnGPU tells that GPU renderers draw frames of video into their
// own textures (Metal, Direct3D 11), which keep the bitmap's pixels:
// else UpdateVideo draws them on the CPU.
var videoOnGPU = runtime.GOOS == "darwin" || runtime.GOOS == "ios" || runtime.GOOS == "windows"

// maxVideoUpdates is how many updates a bitmap holds before it drops
// those that later ones draw over whole: a window that does not draw, as
// a minimized one, holds them until it does.
const maxVideoUpdates = 8

// bitmapVideo is what a bitmap that video draws into keeps: its pixels
// in memory, for the CPU, and the updates they hold; the planes of
// updates in memory, for reuse; and the number of the last update.
type bitmapVideo struct {
	pix   []byte
	cpu   uint64 // the Seq of the last update in pix
	seq   uint64
	spare [][]byte
}

// UpdateVideo draws the regions of a frame of video, f.Rects, into the
// bitmap, which keeps its pixels elsewhere: each frame of a remote
// desktop's H.264 stream updates some of its screen. It converts 4:2:0
// pictures, and combines AVC444's pairs of them into full chroma
// (f.Mode), every Image showing the bitmap painting it again.
//
// On macOS the GPU draws the frame, with Metal, as it next draws a frame
// of the window: from a PixelBuffer, which it reads without a copy, the
// CPU does no work on the pixels. The bitmap's pixels stay on the GPU,
// for one window to show: CPU renderers and captures draw on the CPU
// only the frames the GPU did not draw yet. Elsewhere UpdateVideo draws
// the frame on the CPU, from Planes, before it returns.
//
// A frame of another size than the bitmap's starts over, transparent. A
// renderer that lost the bitmap's texture, as one of another window, has
// only the frames it did not draw yet: an app that may move the bitmap
// has the stream redraw it all (a refresh of the remote desktop) once it
// did.
//
// Call it on the main thread, in the view or through Window.Update. It
// panics on a frame its pictures cannot hold, of no pictures, or of a
// mode or a matrix it does not know.
func (b *Bitmap) UpdateVideo(f *VideoUpdate) {
	if b.img.Scene != nil {
		return // an effect's layer, which the engine draws
	}
	mode := scene.VideoMode(f.Mode)
	aux := f.Mode == VideoAVC444v1 || f.Mode == VideoAVC444v2
	f.check(aux)
	matrix := scene.YUVMatrix(f.Matrix)
	if f.FullRange {
		matrix += scene.FullRange
	}
	b.keepPixels()
	img := b.img
	if img.Video == nil || img.W != f.Width || img.H != f.Height {
		resized := b.w != f.Width || b.h != f.Height
		b.endVideo()
		img = scene.NewImageRGBA(f.Width, f.Height, nil)
		img.Video = &scene.Video{}
		v := &bitmapVideo{}
		b.video = v
		img.Restore = func() []byte { return v.restore(img) }
		// Pixel buffers the bitmap held when it goes: renderers retain
		// their own while they read them.
		runtime.AddCleanup(img, releaseUpdates, img.Video)
		b.img, b.w, b.h, b.levels = img, f.Width, f.Height, nil
		if resized {
			b.resized()
		}
	}
	mw, mh := f.Main.size()
	aw, ah := f.Aux.size()
	rects := f.Rects
	if rects == nil {
		rects = []image.Rectangle{image.Rect(0, 0, f.Width, f.Height)}
	}
	var clipped []image.Rectangle
	for _, r := range rects {
		if r = yuvvideo.Bounds(r.Intersect(image.Rect(0, 0, f.Width, f.Height)), mode, mw, mh, aw, ah); !r.Empty() {
			clipped = append(clipped, r)
		}
	}
	if len(clipped) == 0 {
		return
	}
	v := b.video
	if !videoOnGPU {
		main, auxp := f.Main.cpu(), f.Aux.cpu()
		dst := v.rgba(f.Width, f.Height)
		k := scene.VideoCoeffs(matrix)
		for _, r := range clipped {
			yuvvideo.Draw(dst, mode, k, &main, &auxp, r)
		}
		v.cpu = v.seq
		img.Pix = v.pix
		img.Changed()
		b.repaint()
		return
	}
	enableVideo()
	video := img.Video
	// The updates a GPU renderer drew, or else the CPU's.
	done := video.Drawn
	if done == 0 {
		done = v.cpu
	}
	n := 0
	for _, u := range video.Updates {
		if u.Seq <= done {
			v.release(u)
		} else {
			video.Updates[n] = u
			n++
		}
	}
	clear(video.Updates[n:])
	video.Updates = video.Updates[:n]
	main, ok := v.picture(&f.Main, mode)
	if !ok {
		return
	}
	u := &scene.VideoUpdate{Mode: mode, Matrix: matrix, Main: main, Rects: clipped}
	if aux {
		auxp, ok := v.picture(&f.Aux, mode)
		if !ok {
			v.release(u)
			return
		}
		u.Aux = auxp
	}
	v.seq++
	u.Seq = v.seq
	video.Updates = append(video.Updates, u)
	if len(video.Updates) > maxVideoUpdates {
		video.Updates = v.compact(video.Updates)
	}
	img.Pix = nil
	img.Changed()
	b.repaint()
}

// check panics on a frame UpdateVideo cannot draw.
func (f *VideoUpdate) check(aux bool) {
	if f.Mode > VideoAYUV444 {
		panic(fmt.Sprintf("ui: a VideoUpdate of mode %d", f.Mode))
	}
	if f.Matrix > BT2020 {
		panic(fmt.Sprintf("ui: a VideoUpdate of matrix %d", f.Matrix))
	}
	if f.Width <= 0 || f.Height <= 0 {
		panic(fmt.Sprintf("ui: a VideoUpdate of %d×%d", f.Width, f.Height))
	}
	pics := []*VideoPicture{&f.Main}
	if aux {
		pics = append(pics, &f.Aux)
	}
	for _, p := range pics {
		if p.PixelBuffer != 0 && p.SharedHandle != 0 {
			panic("ui: a VideoPicture has both PixelBuffer and SharedHandle")
		}
		if p.PixelBuffer != 0 {
			if f.Mode == VideoAYUV444 {
				panic("ui: a VideoUpdate of VideoAYUV444 cannot use a PixelBuffer")
			}
			checkPixelBuffer(p)
			continue
		}
		if p.SharedHandle != 0 {
			checkSharedHandle(p)
			continue
		}
		if p.Planes == nil {
			panic("ui: a VideoUpdate without a picture")
		}
		p.Planes.checkPlanes()
		if f.Mode == VideoAYUV444 && p.Planes.Format != AYUV {
			panic(fmt.Sprintf("ui: a VideoUpdate of VideoAYUV444 with format %d", p.Planes.Format))
		}
		if f.Mode != VideoAYUV444 && p.Planes.Format == AYUV {
			panic(fmt.Sprintf("ui: a VideoUpdate of mode %d with AYUV planes", f.Mode))
		}
	}
}

// checkPlanes panics unless img's planes hold its size, as surface does.
func (img *YUVImage) checkPlanes() {
	w, h := img.Width, img.Height
	if w <= 0 || h <= 0 {
		panic(fmt.Sprintf("ui: a YUVImage of %d×%d", w, h))
	}
	cw, ch := (w+1)/2, (h+1)/2
	switch img.Format {
	case NV12:
		img.plane(0, w, h)
		img.plane(1, 2*cw, ch)
	case I420:
		img.plane(0, w, h)
		img.plane(1, cw, ch)
		img.plane(2, cw, ch)
	case AYUV:
		img.plane(0, 4*w, h)
	default:
		panic(fmt.Sprintf("ui: a YUVImage of format %d", img.Format))
	}
}

// cpu returns the picture's planes in memory, for the CPU.
func (p *VideoPicture) cpu() yuvvideo.Picture {
	img := p.Planes
	if p.PixelBuffer != 0 || p.SharedHandle != 0 || img == nil {
		return yuvvideo.Picture{}
	}
	if img.Format == AYUV {
		return yuvvideo.AYUV(img.Width, img.Height, scene.Plane{Pix: img.Planes[0], Stride: img.Strides[0]})
	}
	if img.Format == NV12 {
		return yuvvideo.NV12(img.Width, img.Height, scene.Plane{Pix: img.Planes[0], Stride: img.Strides[0]}, scene.Plane{Pix: img.Planes[1], Stride: img.Strides[1]})
	}
	return yuvvideo.Picture{W: img.Width, H: img.Height, Y: img.Planes[0], YStride: img.Strides[0],
		Cb: img.Planes[1], Cr: img.Planes[2], CStride: img.Strides[1], CStep: 1}
}

// rgba returns the bitmap's pixels in memory, transparent where no frame
// drew yet.
func (v *bitmapVideo) rgba(w, h int) *image.RGBA {
	if len(v.pix) != 4*w*h {
		v.pix = make([]byte, 4*w*h)
	}
	return &image.RGBA{Pix: v.pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
}

// picture returns p for renderers: its pixel buffer retained, its shared
// DXGI handle duplicated, or its planes copied. It returns false when
// duplicating a shared handle fails.
func (v *bitmapVideo) picture(p *VideoPicture, mode scene.VideoMode) (scene.VideoPicture, bool) {
	if p.PixelBuffer != 0 {
		retainPixelBuffer(p.PixelBuffer)
		return scene.VideoPicture{Surface: scene.Surface{Format: scene.SurfaceNV12, Native: p.PixelBuffer}, W: p.Width, H: p.Height}, true
	}
	if p.SharedHandle != 0 {
		dup := retainSharedHandle(p.SharedHandle)
		if dup == 0 {
			return scene.VideoPicture{}, false
		}
		format := scene.SurfaceNV12
		if mode == scene.VideoAYUV444 {
			format = scene.SurfaceAYUV
		}
		return scene.VideoPicture{Surface: scene.Surface{Format: format, Native: dup, NativeID: p.SharedID, Shared: true}, W: p.Width, H: p.Height}, true
	}
	img := p.Planes
	w, h := img.Width, img.Height
	if img.Format == AYUV {
		pix := v.buffer(4 * w * h)
		for y := range h {
			copy(pix[4*w*y:][:4*w], img.Planes[0][y*img.Strides[0]:][:4*w])
		}
		s := scene.Surface{Format: scene.SurfaceAYUV, Planes: [2]scene.Plane{{Pix: pix, Stride: 4 * w}}}
		return scene.VideoPicture{Surface: s, W: w, H: h}, true
	}
	cw, ch := (w+1)/2, (h+1)/2
	luma, chroma := v.buffer(w*h), v.buffer(2*cw*ch)
	for y := range h {
		copy(luma[y*w:][:w], img.Planes[0][y*img.Strides[0]:][:w])
	}
	for y := range ch {
		row := chroma[2*cw*y:][:2*cw]
		if img.Format == NV12 {
			copy(row, img.Planes[1][y*img.Strides[1]:][:2*cw])
		} else {
			interleave(row, img.Planes[1][y*img.Strides[1]:][:cw], img.Planes[2][img.Strides[2]*y:][:cw])
		}
	}
	s := scene.Surface{Format: scene.SurfaceNV12, Planes: [2]scene.Plane{{Pix: luma, Stride: w}, {Pix: chroma, Stride: 2 * cw}}}
	return scene.VideoPicture{Surface: s, W: w, H: h}, true
}

// buffer returns n bytes, of a spare buffer where one is large enough.
func (v *bitmapVideo) buffer(n int) []byte {
	for i, s := range v.spare {
		if cap(s) >= n {
			v.spare = append(v.spare[:i], v.spare[i+1:]...)
			return s[:n]
		}
	}
	return make([]byte, n)
}

// releaseNative releases a retained pixel buffer or closes a duplicated
// shared handle.
func releaseNative(s *scene.Surface) {
	if s.Shared {
		releaseSharedHandle(s.Native)
	} else {
		releasePixelBuffer(s.Native)
	}
}

// release lets go of an update's pictures: a pixel buffer's reference, a
// shared handle's duplicate, or planes for reuse.
func (v *bitmapVideo) release(u *scene.VideoUpdate) {
	for _, p := range [2]*scene.VideoPicture{&u.Main, &u.Aux} {
		if p.Surface.Native != 0 {
			releaseNative(&p.Surface)
		} else if len(v.spare) < 4 {
			for _, pl := range p.Surface.Planes {
				if pl.Pix != nil {
					v.spare = append(v.spare, pl.Pix)
				}
			}
		}
		*p = scene.VideoPicture{}
	}
}

// releaseUpdates lets go of the pixel buffers and shared handles of updates
// no renderer drew when their image went.
func releaseUpdates(video *scene.Video) {
	for _, u := range video.Updates {
		for _, p := range [2]*scene.VideoPicture{&u.Main, &u.Aux} {
			if p.Surface.Native != 0 {
				releaseNative(&p.Surface)
				p.Surface.Native = 0
				p.Surface.Shared = false
			}
		}
	}
	video.Updates = nil
}

// compact drops the updates that later ones draw over whole, all their
// rects, and returns those left.
func (v *bitmapVideo) compact(updates []*scene.VideoUpdate) []*scene.VideoUpdate {
	n := 0
	for i, u := range updates {
		covered := i < len(updates)-1
		for _, r := range u.Rects {
			if !covered {
				break
			}
			covered = coveredBy(r, updates[i+1:])
		}
		if covered {
			v.release(u)
		} else {
			updates[n] = u
			n++
		}
	}
	clear(updates[n:])
	return updates[:n]
}

// coveredBy tells whether the rects of later updates cover r whole: r
// less each of them, in pieces, leaves nothing. It gives up, false, past
// a few hundred pieces.
func coveredBy(r image.Rectangle, later []*scene.VideoUpdate) bool {
	pieces := []image.Rectangle{r}
	for _, u := range later {
		for _, c := range u.Rects {
			var next []image.Rectangle
			for _, p := range pieces {
				next = subtract(next, p, c)
			}
			if pieces = next; len(pieces) == 0 {
				return true
			}
			if len(pieces) > 256 {
				return false
			}
		}
	}
	return false
}

// subtract appends to dst the pieces of p outside c, at most 4.
func subtract(dst []image.Rectangle, p, c image.Rectangle) []image.Rectangle {
	in := p.Intersect(c)
	if in.Empty() {
		return append(dst, p)
	}
	for _, s := range []image.Rectangle{
		{p.Min, image.Pt(p.Max.X, in.Min.Y)},                        // above
		{image.Pt(p.Min.X, in.Max.Y), p.Max},                        // below
		{image.Pt(p.Min.X, in.Min.Y), image.Pt(in.Min.X, in.Max.Y)}, // left
		{image.Pt(in.Max.X, in.Min.Y), image.Pt(p.Max.X, in.Max.Y)}, // right
	} {
		if !s.Empty() {
			dst = append(dst, s)
		}
	}
	return dst
}

// restore draws on the CPU the updates of img that the pixels in memory
// do not hold yet, for the CPU renderer and captures, and returns them.
func (v *bitmapVideo) restore(img *scene.Image) []byte {
	if img.Video == nil {
		return nil
	}
	dst := v.rgba(img.W, img.H)
	complete := true
	for _, u := range img.Video.Updates {
		if u.Seq <= v.cpu {
			continue
		}
		main, unlockMain := cpuPicture(&u.Main)
		aux, unlockAux := cpuPicture(&u.Aux)
		k := scene.VideoCoeffs(u.Matrix)
		needAux := u.Mode == scene.VideoAVC444v1 || u.Mode == scene.VideoAVC444v2
		ok := main.Y != nil && (!needAux || aux.Y != nil)
		if ok {
			for _, r := range u.Rects {
				yuvvideo.Draw(dst, u.Mode, k, &main, &aux, r)
			}
		} else {
			complete = false
		}
		unlockMain()
		unlockAux()
		if ok && complete {
			v.cpu = u.Seq
		}
	}
	return v.pix
}

// cpuPicture returns the planes of p in memory, those of its pixel
// buffer locked until unlock.
func cpuPicture(p *scene.VideoPicture) (pic yuvvideo.Picture, unlock func()) {
	if p.Surface.Native != 0 {
		if p.Surface.Shared {
			return yuvvideo.Picture{}, func() {}
		}
		return lockPixelBuffer(p.Surface.Native, p.W, p.H)
	}
	if p.Surface.Planes[0].Pix == nil {
		return yuvvideo.Picture{}, func() {}
	}
	if p.Surface.Format == scene.SurfaceAYUV {
		return yuvvideo.AYUV(p.W, p.H, p.Surface.Planes[0]), func() {}
	}
	return yuvvideo.NV12(p.W, p.H, p.Surface.Planes[0], p.Surface.Planes[1]), func() {}
}

// endVideo lets go of the updates of the frames of video the bitmap
// shows, as it shows something else.
func (b *Bitmap) endVideo() {
	if b.img.Video == nil {
		return
	}
	if v := b.video; v != nil {
		for _, u := range b.img.Video.Updates {
			v.release(u)
		}
	}
	b.img.Video.Updates = nil
	b.video = nil
}
