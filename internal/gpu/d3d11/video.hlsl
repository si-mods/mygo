// Converts decoded YCbCr video frames (4:2:0 NV12, AVC444v1, AVC444v2, and
// packed 4:4:4 AYUV) into RGBA8 using exact integer arithmetic matching
// internal/yuvvideo.

cbuffer VideoConstants : register(b0) {
	int Mode;
	int3 _pad0;
	int4 Sizes;	  // mainW, mainH, auxW, auxH
	int4 Coeffs;  // k[0], k[1], k[2], k[3]
	int2 Coeffs2; // k[4], k[5]
	int2 _pad1;
};

Texture2D<float4> T0 : register(t0);
Texture2D<float4> T1 : register(t1);
Texture2D<float4> T2 : register(t2);
Texture2D<float4> T3 : register(t3);

float4 videoVS(uint vid : SV_VertexID) : SV_Position {
	float2 corner = float2(vid & 1, vid >> 1);
	return float4(corner * 2 - 1, 0, 1);
}

int sample8(float c) {
	return int(c * 255.0 + 0.5);
}

int mainY(int x, int y) {
	return sample8(T0.Load(int3(x, y, 0)).r);
}

int2 mainC(int x, int y) {
	float4 c = T1.Load(int3(x, y, 0));
	return int2(sample8(c.r), sample8(c.g));
}

int auxY(int x, int y) {
	return sample8(T2.Load(int3(x, y, 0)).r);
}

int2 auxC(int x, int y) {
	float4 c = T3.Load(int3(x, y, 0));
	return int2(sample8(c.r), sample8(c.g));
}

int clamp8(int v) {
	return clamp(v, 0, 255);
}

int to8(int v) {
	if (v < 0) {
		return 0;
	}
	return min(v >> 8, 255);
}

int unfilter(int avg, int a, int b, int c) {
	int v = clamp8(4 * avg - a - b - c);
	int d = avg - v;
	if (d > 30 || d < -30) {
		return v;
	}
	return avg;
}

float4 videoPS(float4 pos : SV_Position) : SV_Target {
	int x = int(pos.x);
	int y = int(pos.y);
	int yVal;
	int u;
	int v;
	if (Mode == 3) {
		float4 ayuv = T0.Load(int3(x, y, 0));
		v = sample8(ayuv.r);
		u = sample8(ayuv.g);
		yVal = sample8(ayuv.b);
	} else {
		int bx = x / 2;
		int by = y / 2;
		int i = (x - 2 * bx) + 2 * (y - 2 * by);
		int2 m = mainC(bx, by);
		u = m.x;
		v = m.y;
		if (Mode != 0) {
			int aw = Sizes.z;
			int ah = Sizes.w;
			bool ok = false;
			int u1 = 0, u2 = 0, u3 = 0;
			int v1 = 0, v2 = 0, v3 = 0;
			if (Mode == 1) {
				int ur = (by / 8) * 16 + (by % 8);
				int vr = ur + 8;
				if (bx < (aw + 1) / 2 && by < (ah + 1) / 2 && vr < ah && 2 * bx + 1 < aw) {
					ok = true;
					int2 c = auxC(bx, by);
					u1 = c.x;
					v1 = c.y;
					u2 = auxY(2 * bx, ur);
					u3 = auxY(2 * bx + 1, ur);
					v2 = auxY(2 * bx, vr);
					v3 = auxY(2 * bx + 1, vr);
				}
			} else {
				int hw = aw / 2;
				int qw = aw / 4;
				if (2 * by + 1 < ah && bx < qw * 2) {
					ok = true;
					u1 = auxY(bx, 2 * by);
					v1 = auxY(hw + bx, 2 * by);
					u3 = auxY(bx, 2 * by + 1);
					v3 = auxY(hw + bx, 2 * by + 1);
					int2 a = auxC(bx / 2, by);
					int2 b = auxC(qw + bx / 2, by);
					if (bx % 2 == 0) {
						u2 = a.x;
						v2 = b.x;
					} else {
						u2 = a.y;
						v2 = b.y;
					}
				}
			}
			if (ok) {
				if (i == 0) {
					u = unfilter(u, u1, u2, u3);
					v = unfilter(v, v1, v2, v3);
				} else if (i == 1) {
					u = u1;
					v = v1;
				} else if (i == 2) {
					u = u2;
					v = v2;
				} else {
					u = u3;
					v = v3;
				}
			}
		}
		yVal = mainY(x, y);
	}
	int l = Coeffs.x * (yVal - Coeffs2.y);
	int cb = u - 128;
	int cr = v - 128;
	int r = to8(l + Coeffs.y * cr);
	int g = to8(l - Coeffs.z * cb - Coeffs.w * cr);
	int b = to8(l + Coeffs2.x * cb);
	return float4(r, g, b, 255) / 255.0;
}
