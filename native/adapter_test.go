package native

import (
	"runtime"
	"testing"
)

func TestGPUAdapterLUID(t *testing.T) {
	low, high, ok := GPUAdapterLUID()
	if runtime.GOOS != "windows" {
		if ok || low != 0 || high != 0 {
			t.Fatalf("GPUAdapterLUID() on %s = (%#x, %d, %v), want (0, 0, false)", runtime.GOOS, low, high, ok)
		}
		return
	}
	if !ok {
		if low != 0 || high != 0 {
			t.Fatalf("GPUAdapterLUID() returned non-zero (%#x, %d) with ok=false", low, high)
		}
		t.Skip("no hardware GPU device available")
	}
	low2, high2, ok2 := GPUAdapterLUID()
	if !ok2 || low2 != low || high2 != high {
		t.Fatalf("repeated GPUAdapterLUID() = (%#x, %d, %v), want (%#x, %d, true)", low2, high2, ok2, low, high)
	}
}
