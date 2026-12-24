//go:build !js

package mygo

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// Window state is what WindowOptions.StateKey remembers of a window, kept
// by the WindowStateStore, in window-state.json in PathUserData unless the
// app set its own. It is captured shortly after the window moves, resizes
// or changes state, when it settled (maximizing and full screen
// transitions resize the window on the way), and when it closes; it is
// saved when a window closes and when the app quits, until
// App.ClearWindowStates.

const windowStateFile = "window-state.json"

// How long a window's state must stay unchanged to be captured.
var windowStateDelay = 300 * time.Millisecond

// windowStates are the states of the store, loaded on first use. Main
// thread only.
var windowStates struct {
	loaded bool
	byKey  map[string]WindowState
	dirty  bool
	// cleared: App.ClearWindowStates dropped the states, and the windows
	// capture none for the rest of the run.
	cleared bool
}

func loadWindowStates() {
	if windowStates.loaded {
		return
	}
	windowStates.loaded = true
	states, err := App.windowStateStore().LoadWindowStates()
	if err != nil || states == nil { // without states, windows get their options
		states = map[string]WindowState{}
	}
	windowStates.byKey = states
}

// saveWindowStates saves the states if they changed. A save that fails
// keeps them for the next one, at the latest when the app quits.
func saveWindowStates() {
	if !windowStates.dirty {
		return
	}
	windowStates.dirty = App.windowStateStore().SaveWindowStates(maps.Clone(windowStates.byKey)) != nil
}

// clearWindowStates drops the states, in the store too, and keeps the
// windows from capturing theirs again (App.ClearWindowStates). A save
// that fails is tried again by the next one. Main thread only.
func clearWindowStates() error {
	windowStates.loaded, windowStates.cleared = true, true
	windowStates.byKey = map[string]WindowState{}
	err := App.windowStateStore().SaveWindowStates(map[string]WindowState{})
	windowStates.dirty = err != nil
	return err
}

// windowStateStore is the store of App.SetWindowStateStore, or the file.
func (a *Application) windowStateStore() WindowStateStore {
	a.mu.Lock()
	s := a.stateStore
	a.mu.Unlock()
	if s == nil {
		return stateFile{}
	}
	return s
}

// stateFile is the default WindowStateStore: window-state.json in
// PathUserData.
type stateFile struct{}

func (stateFile) path() (string, error) {
	dir, err := App.Path(PathUserData)
	return filepath.Join(dir, windowStateFile), err
}

func (f stateFile) LoadWindowStates() (map[string]WindowState, error) {
	path, err := f.path()
	if err != nil {
		return nil, err
	}
	data, err := readAppFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var states map[string]WindowState
	if err := json.Unmarshal(data, &states); err != nil {
		return nil, err // a damaged file is ignored, and replaced by the next save
	}
	return states, nil
}

func (f stateFile) SaveWindowStates(states map[string]WindowState) error {
	path, err := f.path()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return err
	}
	// An error, as Windows still reporting the file in use after
	// replaceAppFile's retries, keeps the states for the next save.
	if err := os.WriteFile(path+".tmp", data, 0o644); err != nil {
		return err
	}
	return replaceAppFile(path+".tmp", path)
}

// restoreWindowState applies the state saved under key to p, if the
// window would show on a connected display, fitted to that display's
// work area. Otherwise the window keeps its saved size, as far as the
// display allows, and is centered.
func restoreWindowState(key string, p *platform.WindowOptions) {
	loadWindowStates()
	st, ok := windowStates.byKey[key]
	if !ok || st.Width <= 0 || st.Height <= 0 {
		return
	}
	restoreWindowStateFrom(st, p, backend())
}

// restoreWindowStateFrom applies st to p, through b. A backend that
// places windows in pixels (Windows) restores the state's pixels. It
// takes X and Y only for a state without pixels while every display has
// the same scale: where scales differ, DIPs change with them, and
// earlier versions' were in the scale of the window's display. Saved
// bounds are clamped fully inside the work area of the display they
// overlap most, centered on the primary display when disconnected, and
// replaced with the default size when they fill the whole work area
// (placeRestored).
func restoreWindowStateFrom(st WindowState, p *platform.WindowOptions, b platform.Backend) {
	r := Rectangle{st.X, st.Y, st.Width, st.Height}
	def := Size{p.Width, p.Height}
	p.UseContentSize = false
	p.Maximized, p.FullScreen = st.Maximized, st.FullScreen
	p.Width, p.Height = r.Width, r.Height
	pixels := platform.Rect{X: st.PixelX, Y: st.PixelY, Width: st.PixelWidth, Height: st.PixelHeight}
	native, inPixels := b.(platform.WindowStateBackend)
	if inPixels && native.RestoreWindowState(p, pixels) {
		return
	}
	displays := b.Screen().Displays()
	if len(displays) > 0 && (!inPixels || (pixels.Width <= 0 && sameScale(displays))) {
		f, shows := placeRestoredInfo(r, def, displays)
		p.X, p.Y, p.Width, p.Height = f.X, f.Y, f.Width, f.Height
		if shows {
			p.Center = false
			return
		}
		// Off every display or corrupted full-work-area bounds: center on
		// the primary display.
		p.X, p.Y = 0, 0
		p.Center = true
		return
	}
	for _, d := range displays {
		if d.Primary {
			p.Width, p.Height = min(r.Width, d.WorkArea.Width), min(r.Height, d.WorkArea.Height)
		}
	}
	p.Center = true
}

// placeRestored returns where a window whose normal bounds were saved as r
// shows again. It keeps its place and size inside the work area of the
// display it shows on most, or is centered in the primary display's when it
// shows on none. Bounds as large as the work area are not normal bounds
// but a maximized or full-screen frame that was saved as them (by an older
// version, or Electron's, which saved the bounds of a full-screen window):
// a window given them would cover the display, be taken for a maximized
// one that cannot become smaller again, and, where the menu bar and the
// Dock hide, run under the menu bar with its edges out of reach. It gets
// def, its size of a first launch (capped at 90% of the work area),
// centered on that display instead.
func placeRestored(r Rectangle, def Size, displays []platform.Display) Rectangle {
	out, _ := placeRestoredInfo(r, def, displays)
	return out
}

func placeRestoredInfo(r Rectangle, def Size, displays []platform.Display) (Rectangle, bool) {
	if len(displays) == 0 {
		return r, true
	}
	pr := platform.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}
	wa, shows := platform.PrimaryWorkArea(displays), false
	for _, d := range displays {
		if overlapArea(d.WorkArea, pr) > 0 {
			wa, shows = platform.WorkAreaFor(pr, displays), true
			break
		}
	}
	if wa.Width <= 0 || wa.Height <= 0 {
		return r, shows
	}
	if fillsWorkArea(r, wa) {
		dw, dh := def.Width, def.Height
		if dw <= 0 {
			dw = wa.Width * 4 / 5
		} else {
			dw = min(dw, wa.Width*9/10)
		}
		if dh <= 0 {
			dh = wa.Height * 4 / 5
		} else {
			dh = min(dh, wa.Height*9/10)
		}
		c := platform.Centered(platform.Size{Width: dw, Height: dh}, wa)
		return Rectangle{c.X, c.Y, c.Width, c.Height}, false
	}
	if !shows {
		c := platform.Centered(platform.Size{Width: r.Width, Height: r.Height}, wa)
		return Rectangle{c.X, c.Y, c.Width, c.Height}, false
	}
	w, h := min(r.Width, wa.Width), min(r.Height, wa.Height)
	x := min(max(r.X, wa.X), wa.X+wa.Width-w)
	y := min(max(r.Y, wa.Y), wa.Y+wa.Height-h)
	return Rectangle{x, y, w, h}, true
}

// fillsWorkArea reports whether r is as large as the work area wa.
func fillsWorkArea(r Rectangle, wa platform.Rect) bool {
	return r.Width >= wa.Width && r.Height >= wa.Height
}

func overlapArea(a, b platform.Rect) int {
	w := min(a.X+a.Width, b.X+b.Width) - max(a.X, b.X)
	h := min(a.Y+a.Height, b.Y+b.Height) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// sameScale reports whether all the displays have the same scale.
func sameScale(displays []platform.Display) bool {
	for _, d := range displays {
		if d.ScaleFactor != displays[0].ScaleFactor {
			return false
		}
	}
	return true
}

// initState records the state of a window just created with the options
// p. A window that starts maximized or full screen has not shown its normal
// bounds yet, so they are the requested ones.
func (w *Window) initState(p *platform.WindowOptions) {
	if w.stateKey == "" {
		w.captureDevWindow()
		return
	}
	if windowStates.cleared {
		return
	}
	if _, ok := windowStates.byKey[w.stateKey]; !ok && (p.Maximized || p.FullScreen) {
		windowStates.byKey[w.stateKey] = requestedState(p)
		windowStates.dirty = true
		return
	}
	w.captureState()
}

// requestedState is the state of a window that the options p ask for,
// centered on the primary display for Center.
func requestedState(p *platform.WindowOptions) WindowState {
	st := WindowState{X: p.X, Y: p.Y, Width: p.Width, Height: p.Height, Maximized: p.Maximized, FullScreen: p.FullScreen}
	if p.Center {
		for _, d := range backend().Screen().Displays() {
			if d.Primary {
				st.X = d.WorkArea.X + (d.WorkArea.Width-st.Width)/2
				st.Y = d.WorkArea.Y + (d.WorkArea.Height-st.Height)/2
			}
		}
	}
	return st
}

// stateChanged captures the window's state once it stopped changing.
func (w *Window) stateChanged() {
	if w.stateKey == "" && w.devSlot == 0 {
		return
	}
	if w.stateTimer != nil {
		w.stateTimer.Reset(windowStateDelay)
		return
	}
	w.stateTimer = time.AfterFunc(windowStateDelay, func() { postMain(w.captureState) })
}

// captureState records the window's current state under its key.
func (w *Window) captureState() {
	if w.devSlot > 0 {
		w.captureDevWindow()
		return
	}
	n := w.native
	if w.stateKey == "" || n == nil || windowStates.cleared {
		return
	}
	loadWindowStates()
	st := captureWindowStateOn(windowStates.byKey[w.stateKey], n, backend().Screen().Displays())
	if st.Width <= 0 || st.Height <= 0 {
		return
	}
	if prev, ok := windowStates.byKey[w.stateKey]; !ok || prev != st {
		windowStates.byKey[w.stateKey] = st
		windowStates.dirty = true
	}
}

// captureWindowState takes the current state from n into st. A maximized,
// full screen or minimized window keeps st's normal bounds, and so does
// one whose bounds or pixels the system does not give.
func captureWindowState(st WindowState, n platform.Window) WindowState {
	return captureWindowStateOn(st, n, nil)
}

func captureWindowStateOn(st WindowState, n platform.Window, displays []platform.Display) WindowState {
	maximized, full, minimized := n.IsMaximized(), n.IsFullScreen(), n.IsMinimized()
	if maximized || full || minimized {
		st.Maximized, st.FullScreen = maximized, full
		return st
	}
	b := n.Bounds()
	next := nextWindowState(st, maximized, full, minimized, Rectangle(b), displays)
	if next.Maximized || next.FullScreen || b.Width <= 0 || b.Height <= 0 {
		return next
	}
	var px platform.Rect
	if w, ok := n.(platform.WindowStateWindow); ok {
		px = w.WindowStateBounds()
		if px.Width <= 0 || px.Height <= 0 {
			st.Maximized, st.FullScreen = maximized, full
			return st
		}
	}
	next.PixelX, next.PixelY, next.PixelWidth, next.PixelHeight = px.X, px.Y, px.Width, px.Height
	return next
}

// nextWindowState is the state of a window that was prev, now maximized,
// full screen or minimized as told, with the bounds b. Only bounds of the
// normal state are kept as the normal bounds. Bounds as large as the work
// area of the display the window is on are a maximized or full-screen
// frame whatever the window says: one on its way out of full screen, whose
// style may say it left before its frame shrank back, or one filling the
// display as macOS's tiling does, which AppKit need not call zoomed. The
// window is kept as maximized, with the normal bounds it had before, so
// that it gets back to them.
func nextWindowState(prev WindowState, maximized, full, minimized bool, b Rectangle, displays []platform.Display) WindowState {
	st := prev
	st.Maximized, st.FullScreen = maximized, full
	if maximized || full || minimized || b.Width <= 0 || b.Height <= 0 {
		return st
	}
	if len(displays) > 0 {
		wa := platform.WorkAreaFor(platform.Rect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, displays)
		if wa.Width > 0 && wa.Height > 0 && fillsWorkArea(b, wa) {
			st.Maximized = true
			return st
		}
	}
	st.X, st.Y, st.Width, st.Height = b.X, b.Y, b.Width, b.Height
	return st
}

// closeState captures the state of a closing window for the last time,
// and writes the states.
func (w *Window) closeState() {
	if w.stateTimer != nil {
		w.stateTimer.Stop()
		w.stateTimer = nil
	}
	w.captureState()
	saveWindowStates()
}
