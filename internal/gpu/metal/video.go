//go:build darwin

package metal

import (
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"sync"
	"unsafe"
	"weak"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
)

// Frames of video (scene.Surface) reach the GPU as the decoder left them:
// a CVPixelBuffer backed by an IOSurface (Surface.Native), which a
// CVMetalTextureCache wraps as a texture for each of its planes without a
// copy, or planes in memory, which are uploaded. CoreVideo is loaded with
// the first frame of video, so that windows showing none do not map it.

const pixelFormatRG8Unorm = 30

var (
	cvOnce sync.Once
	cvErr  error

	cvMetalTextureCacheCreate                 func(allocator, attrs, device, texAttrs uintptr, out *uintptr) int32
	cvMetalTextureCacheCreateTextureFromImage func(allocator, cache, image, attrs uintptr, format uint, w, h, plane uint, out *uintptr) int32
	cvMetalTextureGetTexture                  func(tex uintptr) uintptr
	cvMetalTextureCacheFlush                  func(cache uintptr, options uint64)
	cvPixelBufferGetWidthOfPlane              func(buf uintptr, plane uint) uint
	cvPixelBufferGetHeightOfPlane             func(buf uintptr, plane uint) uint
	cvPixelBufferGetWidth                     func(buf uintptr) uint
	cvPixelBufferGetHeight                    func(buf uintptr) uint
)

func loadCoreVideo() error {
	cvOnce.Do(func() {
		h, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			cvErr = err
			return
		}
		defer func() {
			if v := recover(); v != nil {
				cvErr = v.(error)
			}
		}()
		purego.RegisterLibFunc(&cvMetalTextureCacheCreate, h, "CVMetalTextureCacheCreate")
		purego.RegisterLibFunc(&cvMetalTextureCacheCreateTextureFromImage, h, "CVMetalTextureCacheCreateTextureFromImage")
		purego.RegisterLibFunc(&cvMetalTextureGetTexture, h, "CVMetalTextureGetTexture")
		purego.RegisterLibFunc(&cvMetalTextureCacheFlush, h, "CVMetalTextureCacheFlush")
		purego.RegisterLibFunc(&cvPixelBufferGetWidthOfPlane, h, "CVPixelBufferGetWidthOfPlane")
		purego.RegisterLibFunc(&cvPixelBufferGetHeightOfPlane, h, "CVPixelBufferGetHeightOfPlane")
		purego.RegisterLibFunc(&cvPixelBufferGetWidth, h, "CVPixelBufferGetWidth")
		purego.RegisterLibFunc(&cvPixelBufferGetHeight, h, "CVPixelBufferGetHeight")
	})
	return cvErr
}

// videoState is what the renderer keeps of frames of video: the texture
// cache, and the CVMetalTextures (CF objects) that frames in flight read,
// released once the frame of their slot completed.
type videoState struct {
	cache uintptr
	// pipe draws frames of video into images (yuvvideo.MetalSource),
	// compiled with the first, 0 until then or when it does not compile
	// (tried), and uniforms holds the uniforms of an update.
	pipe     id
	tried    bool
	uniforms [yuvvideo.MetalUniformSize]byte
	// Only images backed by native video frames need a sweep each frame.
	images []uint64
	// held are the CVMetalTextures given up while the frame of a slot was
	// built, which frames in flight may read still: released once that
	// slot's frame completed (waitSlot), which the queue finishes after
	// those before it.
	held [ringSize][]uintptr
}

// surfaceTexture returns the texture of a frame of video: its luma, for
// NV12, whose chroma chromaTexture returns.
func (r *Renderer) surfaceTexture(img *scene.Image, s *scene.Surface) id {
	t := r.images[img.ID()]
	if t != nil && t.ver == img.Version() && t.w == img.W && t.h == img.H && (t.chroma != 0 || s.Format != scene.SurfaceNV12) {
		t.lastFrame, t.lastSlot = r.frame, r.inUse
		return t.tex
	}
	if s.Native != 0 {
		if r.wrapSurface(img, s) {
			t = r.images[img.ID()]
			t.lastFrame, t.lastSlot = r.frame, r.inUse
			return t.tex
		}
		return 0
	}
	// Planes in memory: uploaded into textures of their own.
	cw, ch := (img.W+1)/2, (img.H+1)/2
	if t != nil && (t.cv != [2]uintptr{} || t.chroma == 0 || t.w != img.W || t.h != img.H) {
		r.dropTexture(t)
		delete(r.images, img.ID())
		t = nil
	}
	if t == nil {
		luma := r.newTexture(img.W, img.H, pixelFormatR8Unorm, usageShaderRead, s.Planes[0].Pix, s.Planes[0].Stride)
		chroma := r.newTexture(cw, ch, pixelFormatRG8Unorm, usageShaderRead, s.Planes[1].Pix, s.Planes[1].Stride)
		if luma == 0 || chroma == 0 {
			release(&luma)
			release(&chroma)
			return 0
		}
		t = &texture{tex: luma, chroma: chroma, w: img.W, h: img.H, ver: img.Version()}
		r.images[img.ID()] = t
	} else {
		if t.lastFrame != 0 && r.frame >= t.lastFrame && r.frame-t.lastFrame < ringSize && r.inflight[t.lastSlot] != 0 {
			r.waitSlot(t.lastSlot)
		}
		replace := sel("replaceRegion:mipmapLevel:withBytes:bytesPerRow:")
		msgReplaceRegion(t.tex, replace, mtlRegion{W: uint(img.W), H: uint(img.H), D: 1}, 0, unsafe.Pointer(&s.Planes[0].Pix[0]), uint(s.Planes[0].Stride))
		msgReplaceRegion(t.chroma, replace, mtlRegion{W: uint(cw), H: uint(ch), D: 1}, 0, unsafe.Pointer(&s.Planes[1].Pix[0]), uint(s.Planes[1].Stride))
		t.ver = img.Version()
	}
	t.lastFrame, t.lastSlot = r.frame, r.inUse
	return t.tex
}

// wrapSurface makes the textures of a frame in a CVPixelBuffer, without a
// copy, the image's: its luma and chroma for NV12, else its BGRA.
func (r *Renderer) wrapSurface(img *scene.Image, s *scene.Surface) bool {
	if loadCoreVideo() != nil {
		return false
	}
	v := &r.video
	if v.cache == 0 {
		if cvMetalTextureCacheCreate(0, 0, r.device, 0, &v.cache) != 0 {
			v.cache = 0
			return false
		}
	}
	var cv [2]uintptr
	wrap := func(plane uint, format uint, w, h uint) bool {
		return cvMetalTextureCacheCreateTextureFromImage(0, v.cache, s.Native, 0, format, w, h, plane, &cv[plane]) == 0 && cv[plane] != 0
	}
	ok := false
	if s.Format == scene.SurfaceNV12 {
		ok = wrap(0, pixelFormatR8Unorm, cvPixelBufferGetWidthOfPlane(s.Native, 0), cvPixelBufferGetHeightOfPlane(s.Native, 0)) &&
			wrap(1, pixelFormatRG8Unorm, cvPixelBufferGetWidthOfPlane(s.Native, 1), cvPixelBufferGetHeightOfPlane(s.Native, 1))
	} else {
		ok = wrap(0, pixelFormatBGRA8Unorm, cvPixelBufferGetWidth(s.Native), cvPixelBufferGetHeight(s.Native))
	}
	if !ok {
		for _, c := range cv {
			if c != 0 {
				purego.SyscallN(cfRelease, c)
			}
		}
		return false
	}
	t := r.images[img.ID()]
	if t == nil || t.cv == [2]uintptr{} {
		v.images = append(v.images, img.ID())
	}
	if t == nil {
		t = &texture{}
		r.images[img.ID()] = t
	} else {
		r.dropTexture(t)
	}
	*t = texture{w: img.W, h: img.H, ver: img.Version(), cv: cv}
	t.tex = cvMetalTextureGetTexture(cv[0])
	if cv[1] != 0 {
		t.chroma = cvMetalTextureGetTexture(cv[1])
	}
	return true
}

// chromaTexture returns the texture of the chroma of a frame of video in
// NV12, after imageTexture returned that of its luma, or 0.
func (r *Renderer) chromaTexture(img *scene.Image) uintptr {
	if t := r.images[img.ID()]; t != nil {
		return t.chroma
	}
	return 0
}

// dropTexture frees an image's textures: at once those the renderer
// made, and those wrapping a CVPixelBuffer once the frames in flight,
// which may read them, completed.
func (r *Renderer) dropTexture(t *texture) {
	if t.cv != [2]uintptr{} {
		for _, c := range t.cv {
			if c != 0 {
				r.video.held[r.inUse] = append(r.video.held[r.inUse], c)
			}
		}
		t.cv, t.tex, t.chroma = [2]uintptr{}, 0, 0
		return
	}
	for i := range t.ring {
		if t.ring[i] == t.tex {
			t.tex = 0
		}
		release(&t.ring[i])
		t.ringFrame[i], t.ringSlot[i] = 0, 0
	}
	release(&t.tex)
	release(&t.chroma)
}

// sweepVideo retires native frames as soon as a submitted frame no longer
// uses them. Even one 4K BGRA buffer costs about 32 MiB. Keep the normal
// slot lifetime so the GPU can finish reading the previous picture.
func (r *Renderer) sweepVideo() {
	keep := r.video.images[:0]
	for _, key := range r.video.images {
		t := r.images[key]
		if t == nil || t.cv == [2]uintptr{} {
			continue
		}
		if t.lastFrame == r.frame {
			keep = append(keep, key)
			continue
		}
		r.dropTexture(t)
		delete(r.images, key)
	}
	r.video.images = keep
}

// Synchronous offscreen draws have no in-flight slot to wait on later.
// Their command buffer has already completed.
func (r *Renderer) finishOffscreenVideo() {
	if len(r.video.images) != 0 {
		r.sweepVideo()
	}
	r.releaseHeld(r.inUse)
}

// releaseHeld releases the CVMetalTextures given up while the frame of a
// slot was built, once it completed.
func (r *Renderer) releaseHeld(slot int) {
	held := r.video.held[slot]
	for _, c := range held {
		purego.SyscallN(cfRelease, c)
	}
	r.video.held[slot] = held[:0]
	if len(held) > 0 && r.video.cache != 0 {
		cvMetalTextureCacheFlush(r.video.cache, 0)
	}
}

// releaseVideo frees what frames of video left, the frames in flight
// done.
func (r *Renderer) releaseVideo() {
	r.video.images = nil
	for i := range r.video.held {
		r.releaseHeld(i)
	}
	if r.video.cache != 0 {
		purego.SyscallN(cfRelease, r.video.cache)
		r.video.cache = 0
	}
	release(&r.video.pipe)
	r.video.tried = false
}

// Images that video draws into (scene.Video) keep their pixels in a
// texture of the renderer's, in RGBA8, which drawVideo draws the updates
// it lacks into, in the frame's command buffer before the frame samples
// it: the shader of package yuvvideo reads each update's pictures, as
// the textures that CVPixelBuffers wrap without a copy or as planes
// uploaded, over its rects. Sweeps and trims keep these textures while
// their images live, as nothing else has their pixels.

// drawVideos is drawVideo once EnableVideo ran: apps that draw no video
// into images link none of it.
var drawVideos func(r *Renderer, cb id, img *scene.Image)

// EnableVideo has renderers draw the updates of images that video draws
// into (scene.Video), as ui's Bitmap.UpdateVideo does before its first.
// Call it on the main thread.
func EnableVideo() { drawVideos = (*Renderer).drawVideo }

// videoPipeline returns the pipeline drawing frames of video, compiled
// with the first, or 0 when it does not compile: the images then show
// their pixels, which Restore draws on the CPU.
func (r *Renderer) videoPipeline() id {
	v := &r.video
	if v.tried {
		return v.pipe
	}
	v.tried = true
	var errObj id
	lib := send(r.device, "newLibraryWithSource:options:error:", nsString(yuvvideo.MetalSource), 0, uintptr(unsafe.Pointer(&errObj)))
	if lib == 0 {
		fmt.Fprintf(os.Stderr, "metal: cannot compile the shader of video: %s\n", describe(errObj))
		return 0
	}
	defer release(&lib)
	vs := send(lib, "newFunctionWithName:", nsString("videoVS"))
	defer release(&vs)
	fs := send(lib, "newFunctionWithName:", nsString("videoPS"))
	defer release(&fs)
	if vs == 0 || fs == 0 {
		fmt.Fprintln(os.Stderr, "metal: the shader of video has no videoVS or videoPS")
		return 0
	}
	desc := send(send(class("MTLRenderPipelineDescriptor"), "alloc"), "init")
	defer release(&desc)
	send(desc, "setVertexFunction:", vs)
	send(desc, "setFragmentFunction:", fs)
	ca := send(send(desc, "colorAttachments"), "objectAtIndexedSubscript:", 0)
	send(ca, "setPixelFormat:", uintptr(pixelFormatRGBA8Unorm))
	errObj = 0
	if v.pipe = send(r.device, "newRenderPipelineStateWithDescriptor:error:", desc, uintptr(unsafe.Pointer(&errObj))); v.pipe == 0 {
		fmt.Fprintf(os.Stderr, "metal: cannot create the pipeline of video: %s\n", describe(errObj))
	}
	return v.pipe
}

// drawVideo encodes into cb drawing the updates of an image that video
// draws into which its texture lacks, into the texture, which it makes,
// transparent, for an image new to it: nothing for an image drawn
// already this frame.
func (r *Renderer) drawVideo(cb id, img *scene.Image) {
	pipe := r.videoPipeline()
	if pipe == 0 {
		return
	}
	t := r.images[img.ID()]
	if t != nil && (!t.video || t.w != img.W || t.h != img.H) {
		r.dropTexture(t)
		delete(r.images, img.ID())
		t = nil
	}
	fresh := t == nil
	if fresh {
		tex := r.newTexture(img.W, img.H, pixelFormatRGBA8Unorm, usageRenderTarget|usageShaderRead, nil, 0)
		if tex == 0 {
			return
		}
		t = &texture{tex: tex, w: img.W, h: img.H, video: true, owner: weak.Make(img)}
		r.images[img.ID()] = t
	}
	t.lastFrame = r.frame
	video := img.Video
	todo := video.Updates
	for len(todo) > 0 && todo[0].Seq <= t.videoSeq {
		todo = todo[1:]
	}
	if len(todo) == 0 && !fresh {
		return
	}
	rpd := send(renderPass, "renderPassDescriptor")
	ca := send(send(rpd, "colorAttachments"), "objectAtIndexedSubscript:", 0)
	send(ca, "setTexture:", t.tex)
	if fresh {
		send(ca, "setLoadAction:", loadActionClear)
		msgSetClearColor(ca, sel("setClearColor:"), mtlClearColor{})
	} else {
		send(ca, "setLoadAction:", loadActionLoad)
	}
	send(ca, "setStoreAction:", storeActionStore)
	enc := send(cb, "renderCommandEncoderWithDescriptor:", rpd)
	if enc == 0 {
		return
	}
	send(enc, "setRenderPipelineState:", pipe)
	var uploaded []id
	for _, u := range todo {
		var tex [4]id
		ok := r.videoTextures(&u.Main, tex[:2], &uploaded)
		if ok && (u.Mode == scene.VideoAVC444v1 || u.Mode == scene.VideoAVC444v2) {
			ok = r.videoTextures(&u.Aux, tex[2:], &uploaded)
		}
		t.videoSeq = u.Seq
		if !ok {
			continue // drawn by none: its rects keep what they were
		}
		words := yuvvideo.UniformWords(u.Mode, scene.VideoCoeffs(u.Matrix), u.Main.W, u.Main.H, u.Aux.W, u.Aux.H)
		b := r.video.uniforms[:]
		at := yuvvideo.MetalUniforms
		lanes := [][]uint32{words[0:1], words[1:5], words[5:9], words[9:11]}
		for i, l := range lanes {
			for j, w := range l {
				binary.LittleEndian.PutUint32(b[at[i]+4*j:], w)
			}
		}
		send(enc, "setFragmentBytes:length:atIndex:", uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
		for i, x := range tex {
			send(enc, "setFragmentTexture:atIndex:", or(x, r.empty), uintptr(i))
		}
		for _, rc := range u.Rects {
			rc = rc.Intersect(image.Rect(0, 0, img.W, img.H))
			if rc.Empty() {
				continue
			}
			r.setScissor(enc, gpu.Scissor{Left: int32(rc.Min.X), Top: int32(rc.Min.Y), Right: int32(rc.Max.X), Bottom: int32(rc.Max.Y)})
			send(enc, "drawPrimitives:vertexStart:vertexCount:instanceCount:", primitiveTriStrip, 0, 4, 1)
		}
	}
	send(enc, "endEncoding")
	// The command buffer holds the textures it reads until it completes.
	for i := range uploaded {
		release(&uploaded[i])
	}
	video.Drawn = max(video.Drawn, t.videoSeq)
	t.ver = img.Version()
}

// videoTextures sets tex to the textures of a picture's luma and chroma:
// those wrapping its CVPixelBuffer, held with the buffer until the
// frame completed, or those its planes uploaded into, appended to
// uploaded. It reports false when it has none.
func (r *Renderer) videoTextures(p *scene.VideoPicture, tex []id, uploaded *[]id) bool {
	s := &p.Surface
	if s.Native != 0 {
		if s.Format == scene.SurfaceAYUV || loadCoreVideo() != nil {
			return false
		}
		v := &r.video
		if v.cache == 0 && cvMetalTextureCacheCreate(0, 0, r.device, 0, &v.cache) != 0 {
			v.cache = 0
			return false
		}
		for plane, format := range [2]uint{pixelFormatR8Unorm, pixelFormatRG8Unorm} {
			var cv uintptr
			w, h := cvPixelBufferGetWidthOfPlane(s.Native, uint(plane)), cvPixelBufferGetHeightOfPlane(s.Native, uint(plane))
			if cvMetalTextureCacheCreateTextureFromImage(0, v.cache, s.Native, 0, format, w, h, uint(plane), &cv) != 0 || cv == 0 {
				return false
			}
			v.held[r.inUse] = append(v.held[r.inUse], cv)
			tex[plane] = cvMetalTextureGetTexture(cv)
		}
		// The buffer too, which its owner may release before the frame
		// completes.
		purego.SyscallN(cfRetain, s.Native)
		v.held[r.inUse] = append(v.held[r.inUse], s.Native)
		return tex[0] != 0 && tex[1] != 0
	}
	if s.Format == scene.SurfaceAYUV {
		if s.Planes[0].Pix == nil || p.W <= 0 || p.H <= 0 {
			return false
		}
		ayuv := r.newTexture(p.W, p.H, pixelFormatRGBA8Unorm, usageShaderRead, s.Planes[0].Pix, s.Planes[0].Stride)
		*uploaded = append(*uploaded, ayuv)
		tex[0] = ayuv
		return ayuv != 0
	}
	if s.Planes[0].Pix == nil || s.Planes[1].Pix == nil || p.W <= 0 || p.H <= 0 {
		return false
	}
	luma := r.newTexture(p.W, p.H, pixelFormatR8Unorm, usageShaderRead, s.Planes[0].Pix, s.Planes[0].Stride)
	chroma := r.newTexture((p.W+1)/2, (p.H+1)/2, pixelFormatRG8Unorm, usageShaderRead, s.Planes[1].Pix, s.Planes[1].Stride)
	*uploaded = append(*uploaded, luma, chroma)
	tex[0], tex[1] = luma, chroma
	return luma != 0 && chroma != 0
}
