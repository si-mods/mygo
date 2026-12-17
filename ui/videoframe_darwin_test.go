//go:build darwin

package ui

import "testing"

// stubPixelBuffers skips the test on macOS, whose pixel buffers are
// CoreVideo's own.
func stubPixelBuffers(t testing.TB, held map[uintptr]int) {
	t.Skip("pixel buffers are CoreVideo's on macOS")
}
