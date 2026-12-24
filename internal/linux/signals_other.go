//go:build linux && !android && loong64

package linux

// guardSignals and guardJSSignals do nothing on loong64: the trampoline in
// signals_*.s exists for amd64 and arm64, whose kernel struct sigaction and
// ucontext layouts it relies on.
func guardSignals()   {}
func guardJSSignals() {}
