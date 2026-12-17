//go:build windows

package native

import "github.com/egoist/mygo/internal/gpu/d3d11/device"

// GPUAdapterLUID returns the Windows DXGI adapter LUID (LowPart, HighPart) of
// the Direct3D 11 GPU device used by native UI, so offscreen D3D11 producers
// can create shared textures on the matching GPU adapter. Returns (0, 0, false)
// when no hardware GPU device is available. Safe from any goroutine.
func GPUAdapterLUID() (low uint32, high int32, ok bool) {
	return device.AdapterLUID()
}
