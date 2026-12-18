//go:build windows

package d3d11

import (
	"fmt"
	"image"
	"unsafe"
	"weak"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/yuvvideo"
)

// Frames of video (scene.Surface) reach the GPU as the decoder left them:
// a texture in BGRA, NV12, or AYUV that Media Foundation / DXVA drew on a
// device of its own and shares by an NT handle (Surface.Native), which the
// renderer opens on its device once and reads under the texture's keyed
// mutex, or planes in memory, which it uploads, NV12's luma and chroma or
// AYUV's packed plane into textures of their own that the shader converts.

const (
	devOpenSharedResource1 = 48 // ID3D11Device1
	texGetDesc             = 10 // ID3D11Texture2D
	keyedAcquireSync       = 8  // IDXGIKeyedMutex
	keyedReleaseSync       = 9
	formatR8G8Unorm        = 49
	formatAYUV             = 100
	formatNV12             = 103
	srvDimTexture2D        = 4
	// acquireTimeout is how long, in ms, a frame waits for the decoder to
	// finish writing a frame of video into a shared texture.
	acquireTimeout = 100
	waitTimeout    = 0x102
)

var (
	iidID3D11Device1   = guid{0xa04bfb29, 0x08ef, 0x43d6, [8]byte{0xa4, 0x9c, 0xa9, 0xbd, 0xbd, 0xcb, 0xe6, 0x86}}
	iidIDXGIKeyedMutex = guid{0x9d8e1289, 0xd7b3, 0x465f, [8]byte{0x81, 0x26, 0x25, 0x0e, 0x34, 0x9a, 0xf8, 0x5d}}
)

type srvDesc struct {
	Format, ViewDimension      uint32
	MostDetailedMip, MipLevels uint32
	_, _                       uint32
}

// sharedTexture is a texture a decoder shares, opened on the renderer's
// device.
type sharedTexture struct {
	texture
	mutex  uintptr // IDXGIKeyedMutex
	handle uintptr
}

type videoScratch struct {
	luma, chroma, ayuv texture
}

// videoState is what the renderer keeps of frames of video and the GPU
// video update pipeline.
type videoState struct {
	device1 uintptr // ID3D11Device1, for OpenSharedResource1
	shared  map[uint64]*sharedTexture
	// acquired are the keyed mutexes the frame being drawn holds, released
	// once its draws are issued (releaseShared).
	acquired   []uintptr
	tempShared []*sharedTexture

	vs, ps, cb uintptr
	tried      bool
	scratch    [2]videoScratch
}

// surfaceView returns the view of the texture of a frame of video: its
// luma, for NV12 in memory, whose chroma chromaView returns.
func (r *Renderer) surfaceView(img *scene.Image, s *scene.Surface) uintptr {
	if s.Native != 0 {
		return r.sharedView(s)
	}
	t := r.images[img.ID()]
	cw, ch := (img.W+1)/2, (img.H+1)/2
	if t != nil && (t.chroma == nil || t.video || t.w != img.W || t.h != img.H) {
		freeTexture(t)
		t = nil
	}
	if t == nil {
		t = &texture{chroma: &texture{}}
		if r.planeTexture(t, img.W, img.H, formatR8Unorm, s.Planes[0]) != nil ||
			r.planeTexture(t.chroma, cw, ch, formatR8G8Unorm, s.Planes[1]) != nil {
			freeTexture(t)
			delete(r.images, img.ID())
			return 0
		}
		t.ver = img.Version()
		r.images[img.ID()] = t
	} else if t.ver != img.Version() {
		call(r.ctx, ctxUpdateSubresource, t.tex, 0, 0, uintptr(unsafe.Pointer(&s.Planes[0].Pix[0])), uintptr(s.Planes[0].Stride), 0)
		call(r.ctx, ctxUpdateSubresource, t.chroma.tex, 0, 0, uintptr(unsafe.Pointer(&s.Planes[1].Pix[0])), uintptr(s.Planes[1].Stride), 0)
		t.ver = img.Version()
	}
	t.lastFrame = r.frame
	return t.srv
}

// planeTexture makes t a texture of a plane of w×h texels in memory.
func (r *Renderer) planeTexture(t *texture, w, h int, format uint32, p scene.Plane) error {
	if err := r.newTexture(t, w, h, format, nil, 1); err != nil {
		return err
	}
	call(r.ctx, ctxUpdateSubresource, t.tex, 0, 0, uintptr(unsafe.Pointer(&p.Pix[0])), uintptr(p.Stride), 0)
	return nil
}

// chromaView returns the view of the chroma of a frame of video in NV12,
// after imageView returned that of its luma, or 0.
func (r *Renderer) chromaView(img *scene.Image) uintptr {
	if img.Surface != nil && img.Surface.Native != 0 {
		if t := r.video.findShared(img.Surface); t != nil && t.chroma != nil {
			return t.chroma.srv
		}
		return 0
	}
	if t := r.images[img.ID()]; t != nil && t.chroma != nil {
		return t.chroma.srv
	}
	return 0
}

// findShared looks up an already-opened shared texture by NativeID or, when
// NativeID is 0, by handle among the textures opened for the current frame.
func (v *videoState) findShared(s *scene.Surface) *sharedTexture {
	if s.NativeID != 0 {
		return v.shared[s.NativeID]
	}
	for _, t := range v.tempShared {
		if t.handle == s.Native {
			return t
		}
	}
	return nil
}

// openShared opens the texture a decoder shares, once (when s.NativeID != 0,
// or for the current frame when s.NativeID == 0), creates SRVs matching its
// DXGI format, and acquires its keyed mutex for the frame, which
// releaseShared releases once its draws are issued.
func (r *Renderer) openShared(s *scene.Surface) *sharedTexture {
	v := &r.video
	t := v.findShared(s)
	if t == nil {
		if v.device1 == 0 && failed(call(r.device, 0, uintptr(unsafe.Pointer(&iidID3D11Device1)), uintptr(unsafe.Pointer(&v.device1)))) {
			v.device1 = 0
			return nil
		}
		t = &sharedTexture{handle: s.Native}
		if failed(call(v.device1, devOpenSharedResource1, s.Native, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&t.tex)))) {
			return nil
		}
		if failed(call(t.tex, 0, uintptr(unsafe.Pointer(&iidIDXGIKeyedMutex)), uintptr(unsafe.Pointer(&t.mutex)))) {
			free(&t.tex)
			return nil
		}
		var desc texture2DDesc
		call(t.tex, texGetDesc, uintptr(unsafe.Pointer(&desc)))
		var ok bool
		switch desc.Format {
		case formatNV12:
			t.chroma = &texture{}
			yDesc := srvDesc{Format: formatR8Unorm, ViewDimension: srvDimTexture2D, MipLevels: 1}
			uvDesc := srvDesc{Format: formatR8G8Unorm, ViewDimension: srvDimTexture2D, MipLevels: 1}
			ok = !failed(call(r.device, devCreateShaderResourceView, t.tex, uintptr(unsafe.Pointer(&yDesc)), uintptr(unsafe.Pointer(&t.srv)))) &&
				!failed(call(r.device, devCreateShaderResourceView, t.tex, uintptr(unsafe.Pointer(&uvDesc)), uintptr(unsafe.Pointer(&t.chroma.srv))))
		case formatAYUV, formatR8G8B8A8Unorm:
			d := srvDesc{Format: formatR8G8B8A8Unorm, ViewDimension: srvDimTexture2D, MipLevels: 1}
			ok = !failed(call(r.device, devCreateShaderResourceView, t.tex, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&t.srv))))
		default:
			ok = !failed(call(r.device, devCreateShaderResourceView, t.tex, 0, uintptr(unsafe.Pointer(&t.srv))))
		}
		if !ok {
			freeTexture(&t.texture)
			free(&t.mutex)
			return nil
		}
		if s.NativeID != 0 {
			if v.shared == nil {
				v.shared = map[uint64]*sharedTexture{}
			}
			v.shared[s.NativeID] = t
		} else {
			v.tempShared = append(v.tempShared, t)
		}
	}
	if t.lastFrame != r.frame || !v.holds(t.mutex) {
		hr := call(t.mutex, keyedAcquireSync, 0, acquireTimeout)
		if failed(hr) || hr == waitTimeout {
			return nil
		}
		v.acquired = append(v.acquired, t.mutex)
	}
	t.lastFrame = r.frame
	return t
}

// sharedView opens the texture a decoder shares and returns its SRV.
func (r *Renderer) sharedView(s *scene.Surface) uintptr {
	t := r.openShared(s)
	if t == nil {
		return 0
	}
	return t.srv
}

func (v *videoState) holds(mutex uintptr) bool {
	for _, m := range v.acquired {
		if m == mutex {
			return true
		}
	}
	return false
}

// releaseShared releases the keyed mutexes of the shared textures the
// frame read, its draws issued.
func (r *Renderer) releaseShared() {
	for _, m := range r.video.acquired {
		call(m, keyedReleaseSync, 0)
	}
	r.video.acquired = r.video.acquired[:0]
	for _, t := range r.video.tempShared {
		freeTexture(&t.texture)
		free(&t.mutex)
	}
	r.video.tempShared = r.video.tempShared[:0]
}

// sweepShared closes the shared textures no frame read for a while.
func (r *Renderer) sweepShared(all bool) {
	for key, t := range r.video.shared {
		if all || r.frame-t.lastFrame > 240 {
			free(&t.mutex)
			freeTexture(&t.texture)
			delete(r.video.shared, key)
		}
	}
	if all {
		free(&r.video.device1)
	}
}

// videoPipeline creates the shaders and constant buffer for GPU video
// updates (video.hlsl) on first use.
func (r *Renderer) videoPipeline() bool {
	v := &r.video
	if v.tried {
		return v.vs != 0 && v.ps != 0 && v.cb != 0
	}
	v.tried = true
	code, err := shaderCode()
	if err != nil || len(code.videoVS) == 0 || len(code.videoPS) == 0 {
		return false
	}
	if failed(call(r.device, devCreateVertexShader, uintptr(unsafe.Pointer(&code.videoVS[0])), uintptr(len(code.videoVS)), 0, uintptr(unsafe.Pointer(&v.vs)))) ||
		failed(call(r.device, devCreatePixelShader, uintptr(unsafe.Pointer(&code.videoPS[0])), uintptr(len(code.videoPS)), 0, uintptr(unsafe.Pointer(&v.ps)))) {
		free(&v.vs)
		free(&v.ps)
		return false
	}
	bd := bufferDesc{ByteWidth: 64, Usage: usageDefault, BindFlags: bindConstantBuffer}
	if failed(call(r.device, devCreateBuffer, uintptr(unsafe.Pointer(&bd)), 0, uintptr(unsafe.Pointer(&v.cb)))) {
		free(&v.vs)
		free(&v.ps)
		return false
	}
	return true
}

// releaseVideo frees the video pipeline objects and scratch plane textures.
func (r *Renderer) releaseVideo() {
	v := &r.video
	for i := range v.scratch {
		freeTexture(&v.scratch[i].luma)
		freeTexture(&v.scratch[i].chroma)
		freeTexture(&v.scratch[i].ayuv)
	}
	free(&v.cb)
	free(&v.ps)
	free(&v.vs)
	v.tried = false
}

// newVideoTarget makes t a w×h RGBA8 texture that video updates draw into.
func (r *Renderer) newVideoTarget(t *texture, w, h int) error {
	freeTexture(t)
	desc := texture2DDesc{
		Width: uint32(w), Height: uint32(h), MipLevels: 1, ArraySize: 1,
		Format: formatR8G8B8A8Unorm, SampleCount: 1, Usage: usageDefault,
		BindFlags: bindShaderResource | bindRenderTarget,
	}
	if hr := call(r.device, devCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&t.tex))); failed(hr) {
		return fmt.Errorf("d3d11: cannot create a %dx%d video texture: %#x", w, h, uint32(hr))
	}
	if hr := call(r.device, devCreateShaderResourceView, t.tex, 0, uintptr(unsafe.Pointer(&t.srv))); failed(hr) {
		freeTexture(t)
		return fmt.Errorf("d3d11: cannot create a video texture view: %#x", uint32(hr))
	}
	if hr := call(r.device, devCreateRenderTargetView, t.tex, 0, uintptr(unsafe.Pointer(&t.rtv))); failed(hr) {
		freeTexture(t)
		return fmt.Errorf("d3d11: cannot create a video render target: %#x", uint32(hr))
	}
	t.w, t.h = w, h
	return nil
}

// uploadScratchPlane uploads a plane of w×h texels into reusable scratch
// texture t, reallocating only on size change.
func (r *Renderer) uploadScratchPlane(t *texture, w, h int, format uint32, bpp int, p scene.Plane) uintptr {
	if w <= 0 || h <= 0 || p.Stride < w*bpp || len(p.Pix) < p.Stride*(h-1)+w*bpp {
		return 0
	}
	if t.tex == 0 || t.w != w || t.h != h {
		if err := r.newTexture(t, w, h, format, nil, bpp); err != nil {
			return 0
		}
	}
	call(r.ctx, ctxUpdateSubresource, t.tex, 0, 0, uintptr(unsafe.Pointer(&p.Pix[0])), uintptr(p.Stride), 0)
	return t.srv
}

// videoSRVs prepares the source SRVs for p in srvs (luma+chroma for NV12,
// or single RGBA8/AYUV view for AYUV).
func (r *Renderer) videoSRVs(p *scene.VideoPicture, slot int, srvs []uintptr) bool {
	s := &p.Surface
	if s.Native != 0 {
		t := r.openShared(s)
		if t == nil {
			return false
		}
		srvs[0] = t.srv
		if s.Format == scene.SurfaceAYUV {
			return t.chroma == nil && t.srv != 0
		}
		if t.chroma == nil || t.chroma.srv == 0 {
			return false
		}
		srvs[1] = t.chroma.srv
		return t.srv != 0
	}
	sc := &r.video.scratch[slot]
	if s.Format == scene.SurfaceAYUV {
		srvs[0] = r.uploadScratchPlane(&sc.ayuv, p.W, p.H, formatR8G8B8A8Unorm, 4, s.Planes[0])
		return srvs[0] != 0
	}
	cw, ch := (p.W+1)/2, (p.H+1)/2
	srvs[0] = r.uploadScratchPlane(&sc.luma, p.W, p.H, formatR8Unorm, 1, s.Planes[0])
	srvs[1] = r.uploadScratchPlane(&sc.chroma, cw, ch, formatR8G8Unorm, 2, s.Planes[1])
	return srvs[0] != 0 && srvs[1] != 0
}

// drawVideo draws any pending scene.VideoUpdate items for img into its
// persistent RGBA8 texture on the GPU and returns its SRV.
func (r *Renderer) drawVideo(img *scene.Image) uintptr {
	if img.W <= 0 || img.H <= 0 || !r.videoPipeline() {
		return 0
	}
	t := r.images[img.ID()]
	if t != nil && (!t.video || t.w != img.W || t.h != img.H) {
		freeTexture(t)
		delete(r.images, img.ID())
		t = nil
	}
	fresh := t == nil
	if fresh {
		t = &texture{video: true, source: weak.Make(img)}
		if r.newVideoTarget(t, img.W, img.H) != nil {
			return 0
		}
		r.images[img.ID()] = t
	}
	t.lastFrame = r.frame
	video := img.Video
	todo := video.Updates
	for len(todo) > 0 && todo[0].Seq <= t.videoSeq {
		todo = todo[1:]
	}
	if len(todo) == 0 && !fresh {
		return t.srv
	}
	ctx := r.ctx
	var none [12]uintptr
	ctxCall(ctx, ctxPSSetShaderResources, 0, 12, uintptr(unsafe.Pointer(&none[0])))
	ctxCall(ctx, ctxOMSetRenderTargets, 1, uintptr(unsafe.Pointer(&t.rtv)), 0)
	if fresh {
		var zero [4]float32
		ctxCall(ctx, ctxClearRenderTargetView, t.rtv, uintptr(unsafe.Pointer(&zero[0])))
	}
	if len(todo) > 0 {
		vp := viewport{W: float32(img.W), H: float32(img.H), MaxDepth: 1}
		ctxCall(ctx, ctxRSSetViewports, 1, uintptr(unsafe.Pointer(&vp)))
		ctxCall(ctx, ctxOMSetBlendState, 0, 0, 0xffffffff)
		ctxCall(ctx, ctxRSSetState, r.raster)
		ctxCall(ctx, ctxIASetPrimitiveTopology, topologyTriangleStrip)
		ctxCall(ctx, ctxIASetInputLayout, 0)
		ctxCall(ctx, ctxVSSetShader, r.video.vs, 0, 0)
		ctxCall(ctx, ctxPSSetShader, r.video.ps, 0, 0)
		ctxCall(ctx, ctxPSSetConstantBuffers, 0, 1, uintptr(unsafe.Pointer(&r.video.cb)))
		for _, u := range todo {
			var srvs [4]uintptr
			ok := r.videoSRVs(&u.Main, 0, srvs[:2])
			if ok && (u.Mode == scene.VideoAVC444v1 || u.Mode == scene.VideoAVC444v2) {
				ok = r.videoSRVs(&u.Aux, 1, srvs[2:])
			}
			t.videoSeq = u.Seq
			if !ok {
				continue
			}
			k := scene.VideoCoeffs(u.Matrix)
			cb := [16]int32{
				int32(u.Mode), 0, 0, 0,
				int32(u.Main.W), int32(u.Main.H), int32(u.Aux.W), int32(u.Aux.H),
				k[0], k[1], k[2], k[3],
				k[4], k[5], 0, 0,
			}
			ctxCall(ctx, ctxUpdateSubresource, r.video.cb, 0, 0, uintptr(unsafe.Pointer(&cb[0])), 0, 0)
			ctxCall(ctx, ctxPSSetShaderResources, 0, 4, uintptr(unsafe.Pointer(&srvs[0])))
			for _, rc := range u.Rects {
				rc = yuvvideo.Bounds(rc, u.Mode, u.Main.W, u.Main.H, u.Aux.W, u.Aux.H).Intersect(image.Rect(0, 0, img.W, img.H))
				if rc.Empty() {
					continue
				}
				sc := gpu.Scissor{Left: int32(rc.Min.X), Top: int32(rc.Min.Y), Right: int32(rc.Max.X), Bottom: int32(rc.Max.Y)}
				ctxCall(ctx, ctxRSSetScissorRects, 1, uintptr(unsafe.Pointer(&sc)))
				ctxCall(ctx, ctxDrawInstanced, 4, 1, 0, 0)
			}
		}
		video.Drawn = max(video.Drawn, t.videoSeq)
	}
	t.ver = img.Version()
	// Restore render target, viewport, blend state, rasterizer state, and shader state.
	ctxCall(ctx, ctxPSSetShaderResources, 0, 4, uintptr(unsafe.Pointer(&none[0])))
	ctxCall(ctx, ctxOMSetRenderTargets, 1, uintptr(unsafe.Pointer(&r.drawing)), 0)
	if r.w > 0 && r.h > 0 {
		vp := viewport{W: float32(r.w), H: float32(r.h), MaxDepth: 1}
		ctxCall(ctx, ctxRSSetViewports, 1, uintptr(unsafe.Pointer(&vp)))
	}
	ctxCall(ctx, ctxOMSetBlendState, r.blend, 0, 0xffffffff)
	ctxCall(ctx, ctxRSSetState, r.raster)
	ctxCall(ctx, ctxIASetInputLayout, r.layout)
	ctxCall(ctx, ctxVSSetShader, r.vs, 0, 0)
	ctxCall(ctx, ctxPSSetShader, r.ps, 0, 0)
	ctxCall(ctx, ctxPSSetConstantBuffers, 0, 1, uintptr(unsafe.Pointer(&r.cbuf)))
	ctxCall(ctx, ctxPSSetSamplers, 0, 1, uintptr(unsafe.Pointer(&r.samp)))
	return t.srv
}

// freeTexture frees an image's texture, its render target view, and its chroma's.
func freeTexture(t *texture) {
	free(&t.rtv)
	free(&t.srv)
	free(&t.tex)
	if t.chroma != nil {
		free(&t.chroma.srv)
		free(&t.chroma.tex)
		t.chroma = nil
	}
}
