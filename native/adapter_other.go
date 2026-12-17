//go:build !windows

package native

// GPUAdapterLUID returns the Windows DXGI adapter LUID (LowPart, HighPart) of
// the Direct3D 11 GPU device used by native UI. On non-Windows platforms it
// always returns (0, 0, false).
func GPUAdapterLUID() (low uint32, high int32, ok bool) {
	return 0, 0, false
}
