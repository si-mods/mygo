//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

func TestPickGCSignal(t *testing.T) {
	for _, c := range []struct {
		name       string
		configured int
		env        string
		want       int
	}{
		{"default", 0, "", int(syscall.SIGUSR1)},
		{"configured by configureJSCSignal", jscGCSig, "", jscGCSig},
		{"configured wins over the environment", jscGCSig, "12", jscGCSig},
		{"environment", 0, "12", 12},
		{"environment out of range", 0, "65", int(syscall.SIGUSR1)},
		{"environment not a number", 0, "usr2", int(syscall.SIGUSR1)},
		{"environment zero", 0, "0", int(syscall.SIGUSR1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := pickGCSignal(c.configured, c.env); got != c.want {
				t.Errorf("pickGCSignal(%d, %q) = %d, want %d", c.configured, c.env, got, c.want)
			}
		})
	}
}

func TestGuardedAction(t *testing.T) {
	const thunk, handler = 0xdead0, 0xbeef0
	const gc = 10
	bare := kernelSigaction{handler: handler, flags: 0x04000000, restorer: 0x1234, mask: 1 << 3}
	for _, c := range []struct {
		name        string
		sig         int
		sa          kernelSigaction
		haveMain    bool
		wantChanged bool
		want        kernelSigaction
	}{
		{"default is left alone", 11, kernelSigaction{handler: sigDefault}, true, false, kernelSigaction{handler: sigDefault}},
		{"ignored is left alone", 11, kernelSigaction{handler: sigIgnore}, true, false, kernelSigaction{handler: sigIgnore}},
		{"already on the signal stack", 11, kernelSigaction{handler: handler, flags: saOnStack}, true, false, kernelSigaction{handler: handler, flags: saOnStack}},
		{"other signal gets the flag only", 11, bare, true, true, kernelSigaction{handler: handler, flags: bare.flags | saOnStack, restorer: 0x1234, mask: 1 << 3}},
		{"GC signal goes through the trampoline", gc, bare, true, true, kernelSigaction{handler: thunk, flags: bare.flags | saOnStack, restorer: 0x1234, mask: ^uint64(0)}},
		{"GC signal without the main stack is left alone", gc, bare, false, false, bare},
		{"GC signal already guarded", gc, kernelSigaction{handler: thunk, flags: saOnStack, mask: ^uint64(0)}, true, false, kernelSigaction{handler: thunk, flags: saOnStack, mask: ^uint64(0)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, changed := guardedAction(c.sig, gc, c.sa, c.haveMain, thunk)
			if changed != c.wantChanged || got != c.want {
				t.Errorf("guardedAction = (%+v, %v), want (%+v, %v)", got, changed, c.want, c.wantChanged)
			}
		})
	}
}

// A handler installed without SA_ONSTACK, as JavaScriptCore's are, runs on
// the alternate stack once guarded.
func TestGuardSignalsPutsHandlersOnTheSignalStack(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("JSC_SIGNAL_FOR_GC", "12") // SIGUSR2: nothing here sends it
	if s := jscConfiguredSignal.Load(); s != 0 {
		t.Skipf("JavaScriptCore was configured with signal %d in this process", s)
	}
	for _, sig := range []syscall.Signal{syscall.SIGUSR2, syscall.SIGIO} {
		var was kernelSigaction
		if err := sigaction(int(sig), nil, &was); err != nil {
			t.Fatal(err)
		}
		defer sigaction(int(sig), &was, nil)
		bare := was
		bare.flags &^= saOnStack
		if err := sigaction(int(sig), &bare, nil); err != nil {
			t.Fatal(err)
		}
		// The second time finds nothing to do.
		for range 2 {
			guardSignals()
		}
		var got kernelSigaction
		if err := sigaction(int(sig), nil, &got); err != nil {
			t.Fatal(err)
		}
		want := bare
		want.flags |= saOnStack
		if sig == syscall.SIGUSR2 {
			want.handler, want.mask = gcSignalThunk(), got.mask
			if got.mask&(1<<(syscall.SIGUSR1-1)) == 0 {
				t.Errorf("%v: another signal may arrive while its handler changes stacks (mask %#x)", sig, got.mask)
			}
			if gcHandler != bare.handler {
				t.Errorf("%v: gcSignal goes on to %#x, want the handler that was there, %#x", sig, gcHandler, bare.handler)
			}
		}
		if got != want {
			t.Errorf("%v: action %+v, want %+v", sig, got, want)
		}
	}
	var here byte
	if sp := uintptr(unsafe.Pointer(&here)); sp >= mainStackLo && sp < mainStackHi {
		t.Errorf("a goroutine's stack (%#x) is taken for the thread's own, %#x-%#x", sp, mainStackLo, mainStackHi)
	}
}

// JavaScriptCore's collector suspends the thread that uses it over and
// over, in Go code and in C, and neither may notice. Without the guard the
// same run ends in a crash of the Go runtime most of the time. Set
// MYGO_TEST_COLLECTOR_BARE=1 to also run, and log, the unguarded variant.
func TestCollectorLeavesGoStacksAlone(t *testing.T) {
	if mode := os.Getenv("MYGO_TEST_COLLECTOR"); mode != "" {
		collectorChild(t, mode)
		return
	}
	if testing.Short() {
		t.Skip("runs JavaScriptCore's collector continuously for seconds")
	}
	modes := []string{"guarded", "guarded-configured"}
	if os.Getenv("MYGO_TEST_COLLECTOR_BARE") != "" {
		modes = append(modes, "bare")
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestCollectorLeavesGoStacksAlone$", "-test.v", "-test.timeout=60s")
			// The collector never rests.
			cmd.Env = append(os.Environ(), "MYGO_TEST_COLLECTOR="+mode, "JSC_collectContinuously=1")
			out, err := cmd.CombinedOutput()
			text := string(out)
			if strings.Contains(text, "--- SKIP") {
				t.Skip(text)
			}
			if len(text) > 3000 {
				text = text[:3000]
			}
			switch {
			case mode == "bare":
				t.Logf("without the guard: %v\n%s", err, text)
			case err != nil:
				t.Errorf("%v\n%s", err, text)
			default:
				t.Log(text)
			}
		})
	}
}

func collectorChild(t *testing.T, mode string) {
	runtime.LockOSThread()
	jsc, err := open("libjavascriptcoregtk-6.0.so.1")
	if err != nil {
		t.Skip(err)
	}
	gobject, err := open("libgobject-2.0.so.0")
	if err != nil {
		t.Skip(err)
	}
	if mode == "guarded-configured" {
		// As loadWebKit does: the collector uses signal 34 when it is free.
		configureJSCSignal(jsc)
		if jscConfiguredSignal.Load() == 0 {
			t.Skip("signal 34 is not available for JavaScriptCore here")
		}
	}
	var newContext func() ptr
	var evaluate func(ctx ptr, code *byte, n int) ptr
	var toInt32 func(v ptr) int32
	var unref func(p ptr)
	var usleep func(us uint32) int32
	mustBind(jsc, &newContext, "jsc_context_new")
	mustBind(jsc, &evaluate, "jsc_context_evaluate")
	mustBind(jsc, &toInt32, "jsc_value_to_int32")
	mustBind(gobject, &unref, "g_object_unref")
	mustBind(purego.RTLD_DEFAULT, &usleep, "usleep")

	ctx := newContext()
	const js = `(function () { var a = []; for (var i = 0; i < 2000; i++) a.push({ i: i, s: "x" + i }); return a.length })()`
	script := cs(js)
	if mode != "bare" {
		guardSignals()
		var sa kernelSigaction
		if err := sigaction(gcSignalNumber(), nil, &sa); err != nil || sa.handler != gcSignalThunk() {
			t.Logf("the GC signal %d is not routed through gcSignal yet: %+v, %v", gcSignalNumber(), sa, err)
		}
	}

	// Goroutines whose small stacks lie beside the thread's: what is
	// written past the end of one shows in another.
	var stop, damaged atomic.Bool
	for i := range 400 {
		go func() {
			for !stop.Load() {
				if !stackHolds(uint64(i)) {
					damaged.Store(true)
				}
			}
		}()
	}
	defer stop.Store(true)

	var garbage [][]byte
	rounds := 0
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); rounds++ {
		v := evaluate(ctx, script, len(js))
		if n := toInt32(v); n != 2000 {
			t.Fatalf("round %d: the script gave %d", rounds, n)
		}
		unref(v)
		usleep(300) // in C, on the thread's own stack
		// In Go, at every depth, on a stack that has just been made.
		done := deepen(1+rounds%200, 1)
		if want := uint64(1 + rounds%200); done != want {
			t.Fatalf("round %d: the recursion came back with %d, want %d", rounds, done, want)
		}
		garbage = append(garbage, make([]byte, 100+rounds%4000))
		if len(garbage) > 500 {
			garbage = nil
			runtime.GC() // shrinks and checks the stacks
		}
		if damaged.Load() {
			t.Fatalf("round %d: another goroutine's stack was written over", rounds)
		}
	}
	t.Logf("%d rounds", rounds)
}

// stackHolds fills some stack, lets others run, and reads it back.
//
//go:noinline
func stackHolds(seed uint64) bool {
	var a [96]uint64
	for i := range a {
		a[i] = seed ^ uint64(i)
	}
	time.Sleep(time.Millisecond)
	for i := range a {
		if a[i] != seed^uint64(i) {
			return false
		}
	}
	return true
}

// deepen goes n calls down, stays a while at the bottom and counts back up.
//
//go:noinline
func deepen(n int, x uint64) uint64 {
	var pad [12]uint64
	pad[n%len(pad)] = x
	if n <= 1 {
		for until := time.Now().Add(200 * time.Microsecond); time.Now().Before(until); {
		}
		return pad[n%len(pad)]
	}
	return deepen(n-1, x) + pad[n%len(pad)]
}
