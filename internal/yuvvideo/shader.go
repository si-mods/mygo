package yuvvideo

import "github.com/egoist/mygo/internal/scene"

// Shader is Draw a pixel at a time, in MyGo's shading language (package
// internal/shader), for GPU renderers: compiled with entry points Vertex
// and Fragment and four textures, the main picture's luma (R8) and
// chroma (RG8, Cb and Cr), then the auxiliary picture's, read by their
// texels. Its uniforms: Mode, the scene.VideoMode; Sizes, the main
// picture's width and height, then the auxiliary one's; Coeffs, the
// first four of scene.VideoCoeffs, and Coeffs2 the last two. It draws
// the target's pixels opaque, those of the rectangles to update, which
// renderers scissor. MetalSource is it compiled for Metal.
const Shader = `package main

var Mode int
var Sizes ivec4
var Coeffs ivec4
var Coeffs2 ivec2

func Vertex(position vec2) vec4 {
	return vec4(position, 0, 1)
}

func sample(c float) int {
	return int(c*255 + 0.5)
}

func mainY(x, y int) int {
	return sample(__texelAt(__t0, vec2(float(x), float(y))+0.5).r)
}

func mainC(x, y int) ivec2 {
	c := __texelAt(__t1, vec2(float(x), float(y))+0.5)
	return ivec2(sample(c.r), sample(c.g))
}

func auxY(x, y int) int {
	return sample(__texelAt(__t2, vec2(float(x), float(y))+0.5).r)
}

func auxC(x, y int) ivec2 {
	c := __texelAt(__t3, vec2(float(x), float(y))+0.5)
	return ivec2(sample(c.r), sample(c.g))
}

func clamp8(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// to8 is clamp8(v >> 8), without shifting a negative int.
func to8(v int) int {
	if v < 0 {
		return 0
	}
	return clamp8(v / 256)
}

func unfilter(avg, a, b, c int) int {
	v := clamp8(4*avg - a - b - c)
	d := avg - v
	if d > 30 || d < -30 {
		return v
	}
	return avg
}

func Fragment(dst vec4) vec4 {
	x := int(dst.x)
	y := int(dst.y)
	yVal := 0
	u := 0
	v := 0
	if Mode == 3 {
		c := __texelAt(__t0, vec2(float(x), float(y))+0.5)
		v = sample(c.r)
		u = sample(c.g)
		yVal = sample(c.b)
	} else {
		bx := x / 2
		by := y / 2
		i := x - 2*bx + 2*(y-2*by)
		m := mainC(bx, by)
		u = m.x
		v = m.y
		if Mode != 0 {
			aw := Sizes.z
			ah := Sizes.w
			ok := false
			u1 := 0
			u2 := 0
			u3 := 0
			v1 := 0
			v2 := 0
			v3 := 0
			if Mode == 1 {
				ur := by/8*16 + by%8
				vr := ur + 8
				if bx < (aw+1)/2 && by < (ah+1)/2 && vr < ah && 2*bx+1 < aw {
					ok = true
					c := auxC(bx, by)
					u1 = c.x
					v1 = c.y
					u2 = auxY(2*bx, ur)
					u3 = auxY(2*bx+1, ur)
					v2 = auxY(2*bx, vr)
					v3 = auxY(2*bx+1, vr)
				}
			} else {
				hw := aw / 2
				qw := aw / 4
				if 2*by+1 < ah && bx < qw*2 {
					ok = true
					u1 = auxY(bx, 2*by)
					v1 = auxY(hw+bx, 2*by)
					u3 = auxY(bx, 2*by+1)
					v3 = auxY(hw+bx, 2*by+1)
					a := auxC(bx/2, by)
					b := auxC(qw+bx/2, by)
					if bx%2 == 0 {
						u2 = a.x
						v2 = b.x
					} else {
						u2 = a.y
						v2 = b.y
					}
				}
			}
			if ok {
				if i == 0 {
					u = unfilter(u, u1, u2, u3)
					v = unfilter(v, v1, v2, v3)
				} else if i == 1 {
					u = u1
					v = v1
				} else if i == 2 {
					u = u2
					v = v2
				} else {
					u = u3
					v = v3
				}
			}
		}
		yVal = mainY(x, y)
	}
	l := Coeffs.x * (yVal - Coeffs2.y)
	cb := u - 128
	cr := v - 128
	r := to8(l + Coeffs.y*cr)
	g := to8(l - Coeffs.z*cb - Coeffs.w*cr)
	b := to8(l + Coeffs2.x*cb)
	return vec4(float(r), float(g), float(b), 255) / 255
}
`

// Uniforms returns Shader's uniforms as the words of their lanes, in
// order: Mode, Sizes, Coeffs and Coeffs2, for drawing mode with k
// (scene.VideoCoeffs) from a main picture of mainW×mainH pixels and aux.
func Uniforms(mode scene.VideoMode, k [6]int32, mainW, mainH int, aux *Picture) []uint32 {
	var aw, ah int
	if aux != nil {
		aw, ah = aux.W, aux.H
	}
	return UniformWords(mode, k, mainW, mainH, aw, ah)
}

// UniformWords is Uniforms of an auxiliary picture of auxW×auxH pixels.
func UniformWords(mode scene.VideoMode, k [6]int32, mainW, mainH, auxW, auxH int) []uint32 {
	return []uint32{uint32(mode),
		uint32(mainW), uint32(mainH), uint32(auxW), uint32(auxH),
		uint32(k[0]), uint32(k[1]), uint32(k[2]), uint32(k[3]),
		uint32(k[4]), uint32(k[5])}
}

// metalWrapper is what MetalSource adds to the fragment function
// videoFragment that package msl makes of Shader: the vertex function,
// drawing the four vertices of a triangle strip over the target, and the
// fragment one, which reads the uniforms from buffer 0 and the textures
// from 0 to 3.
const metalWrapper = `
struct VideoVaryings {
	float4 position [[position]];
};

vertex VideoVaryings videoVS(uint vid [[vertex_id]]) {
	VideoVaryings o;
	o.position = float4(float(vid & 1) * 2 - 1, float(vid >> 1) * 2 - 1, 0, 1);
	return o;
}

fragment float4 videoPS(VideoVaryings in [[stage_in]], constant Uniforms& uniforms [[buffer(0)]],
	texture2d<float> T0 [[texture(0)]], texture2d<float> T1 [[texture(1)]],
	texture2d<float> T2 [[texture(2)]], texture2d<float> T3 [[texture(3)]]) {
	return videoFragment(uniforms, T0, T1, T2, T3, in.position);
}
`
