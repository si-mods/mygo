//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"os"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Signal handlers that libraries install run on the stack of the thread
// they interrupt, unless they ask for the alternate one with SA_ONSTACK. A
// thread that runs Go code is on a goroutine stack, which is a small block
// of the Go heap: the kernel writes 1 to 3 KB of registers below the stack
// pointer there, and the handler its own frames, over whatever block comes
// before. Go gives its threads an alternate signal stack for this reason,
// and requires the flag on every handler (see os/signal, "Go programs that
// use cgo").
//
// WebKitGTK's JavaScriptCore, which the process loads with WebKit and
// whose VM starts with the first page script message or value, installs
// two kinds of handlers without it:
//
//   - SIGSEGV and SIGBUS, chained to Go's. A nil dereference that Go would
//     turn into a panic then ends the process: "signal 11 received but
//     handler not on signal stack", "non-Go code set up signal handler
//     without SA_ONSTACK flag".
//   - The GC signal (SIGUSR1, or the one configureJSCSignal picked, or
//     JSC_SIGNAL_FOR_GC), with which its garbage collector suspends the
//     main thread while it scans that thread's stack. The collector runs
//     on a thread of its own and suspends the main one wherever it is, Go
//     code included, again and again until it is back in C. Each time some
//     of the Go heap may be overwritten: "unknown caller pc", "unknown ABI
//     part kind", "found pointer to free object".
//
// guardSignals sets the flag on the first kind. The second cannot simply
// have it: the handler checks that it runs on the thread's own stack and
// has the collector retry if not, which would be forever. gcSignal
// (signals_*.s) takes its place, on the alternate stack, and switches back
// to the thread's own stack for the handler when that is where the thread
// was interrupted. Interrupted in Go code, the handler runs on the
// alternate stack, finds that it cannot suspend the thread there, and the
// collector retries as it did before, now without the damage.

const (
	saOnStack  = 0x08000000
	sigDefault = 0
	sigIgnore  = 1
	numSignals = 64
)

// kernelSigaction is the kernel's struct sigaction, the same on amd64 and
// arm64.
type kernelSigaction struct {
	handler  uintptr
	flags    uint64
	restorer uintptr
	mask     uint64
}

// sigaction calls rt_sigaction directly, bypassing libc, so that it sees
// and changes exactly what the kernel will run.
func sigaction(sig int, set, old *kernelSigaction) error {
	_, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig),
		uintptr(unsafe.Pointer(set)), uintptr(unsafe.Pointer(old)), unsafe.Sizeof(kernelSigaction{}.mask), 0, 0)
	if e != 0 {
		return e
	}
	return nil
}

// Read by gcSignal.
var (
	// The stack of the main thread, the one JavaScriptCore suspends.
	mainStackLo, mainStackHi uintptr
	// JavaScriptCore's handler.
	gcHandler uintptr
)

// gcSignal is the C signal handler in signals_*.s. It is never called from
// Go; the declaration keeps vet's asmdecl check satisfied.
func gcSignal()

// gcSignalThunk returns the address of gcSignal.
func gcSignalThunk() uintptr

// gcSignalNumber is the signal JavaScriptCore suspends threads with: the
// one configureJSCSignal configured, else JSC_SIGNAL_FOR_GC, else SIGUSR1.
func gcSignalNumber() int {
	return pickGCSignal(int(jscConfiguredSignal.Load()), os.Getenv("JSC_SIGNAL_FOR_GC"))
}

func pickGCSignal(configured int, env string) int {
	if configured > 0 && configured <= numSignals {
		return configured
	}
	if n, err := strconv.Atoi(env); err == nil && n > 0 && n <= numSignals {
		return n
	}
	return int(syscall.SIGUSR1)
}

// guardedAction returns the action sa becomes once guarded, and whether it
// changes. thunk is gcSignal's address, used for the GC signal gc when the
// main thread's stack is known (haveMainStack).
func guardedAction(sig, gc int, sa kernelSigaction, haveMainStack bool, thunk uintptr) (kernelSigaction, bool) {
	if sa.handler == sigDefault || sa.handler == sigIgnore || sa.flags&saOnStack != 0 {
		return sa, false
	}
	if sig == gc {
		if !haveMainStack {
			return sa, false
		}
		sa.handler = thunk
		// Nothing else may arrive while gcSignal is between stacks.
		sa.mask = ^uint64(0)
	}
	sa.flags |= saOnStack
	return sa, true
}

var guardMu sync.Mutex

// guardSignals makes the signal handlers that libraries installed run on
// the alternate stack. Call it on the main thread, after anything that may
// have installed one; it costs a few microseconds.
func guardSignals() {
	guardMu.Lock()
	defer guardMu.Unlock()
	gc := gcSignalNumber()
	for sig := 1; sig <= numSignals; sig++ {
		var sa kernelSigaction
		if sigaction(sig, nil, &sa) != nil {
			continue
		}
		haveMain := false
		if sig == gc && sa.handler != sigDefault && sa.handler != sigIgnore && sa.flags&saOnStack == 0 {
			haveMain = findMainStack()
		}
		next, changed := guardedAction(sig, gc, sa, haveMain, gcSignalThunk())
		if !changed {
			continue
		}
		if sig == gc {
			gcHandler = sa.handler
		}
		_ = sigaction(sig, &next, nil)
	}
}

var guardJSOnce sync.Once

// guardJSSignals is guardSignals for the first value a page hands the app:
// JavaScriptCore installs some of its handlers only when it creates its
// first VM, which in this process is when a page first sends one.
func guardJSSignals() { guardJSOnce.Do(guardSignals) }

// findMainStack finds the main thread's stack the way JavaScriptCore does,
// which compares against it. It must run on the main thread.
func findMainStack() bool {
	if mainStackHi != 0 {
		return true
	}
	var self func() uintptr
	var getAttr func(thread uintptr, attr unsafe.Pointer) int32
	var getStack func(attr unsafe.Pointer, addr, size *uintptr) int32
	var destroy func(attr unsafe.Pointer) int32
	if !bind(purego.RTLD_DEFAULT, &self, "pthread_self") ||
		!bind(purego.RTLD_DEFAULT, &getAttr, "pthread_getattr_np") ||
		!bind(purego.RTLD_DEFAULT, &getStack, "pthread_attr_getstack") ||
		!bind(purego.RTLD_DEFAULT, &destroy, "pthread_attr_destroy") {
		return false
	}
	var attr [16]uint64 // pthread_attr_t: 56 bytes on amd64, 64 on arm64
	if getAttr(self(), unsafe.Pointer(&attr)) != 0 {
		return false
	}
	defer destroy(unsafe.Pointer(&attr))
	var addr, size uintptr
	if getStack(unsafe.Pointer(&attr), &addr, &size) != 0 || addr == 0 || size == 0 {
		return false
	}
	mainStackLo, mainStackHi = addr, addr+size
	return true
}
