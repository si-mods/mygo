//go:build !darwin

package ui

import "testing"

// stubPixelBuffers has pixel buffers be numbers, whose references held
// counts, for the test.
func stubPixelBuffers(t testing.TB, held map[uintptr]int) {
	check, retain, rel := checkPixelBuffer, retainPixelBuffer, releasePixelBuffer
	checkPixelBuffer = func(*VideoPicture) {}
	retainPixelBuffer = func(b uintptr) { held[b]++ }
	releasePixelBuffer = func(b uintptr) {
		if held[b]--; held[b] == 0 {
			delete(held, b)
		}
	}
	t.Cleanup(func() { checkPixelBuffer, retainPixelBuffer, releasePixelBuffer = check, retain, rel })
}
