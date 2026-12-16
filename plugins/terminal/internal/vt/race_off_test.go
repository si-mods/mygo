//go:build !race

package vt

// raceEnabled reports whether the race detector is enabled, under which
// sync.Pool drops pooled objects and causes per-call allocations.
const raceEnabled = false
