package ui

import "time"

type pointerWatcher struct {
	gen uint32
	fps float32
}

// Pointer returns where the pointer is in the window, in DIPs of the
// window's content, whether it is over the window, and whether its
// primary button is down, wherever it was pressed. x and y are the
// window's, as the root element's box is, not the painter's own. Where
// the pointer left the window, x and y stay where it was last. Reading
// it asks for no frame: a drawing that follows the pointer asks for its
// moves with WatchPointer. A finger on a touch screen moves none of it.
func (p *Painter) Pointer() (x, y float32, over, primary bool) {
	e := p.e
	return e.pointer.X, e.pointer.Y, e.pointerIn, e.pointerButtons&1 != 0
}

// WatchPointer asks for the element being painted to be painted again
// when the pointer moves in the window, leaves it, or presses or lets
// go of its primary button, at most fps frames a second, for a drawing
// that follows the pointer (Pointer), as a light under it. Call it in
// every paint while the drawing follows the pointer; a paint that does
// not call it stops the watch. fps counts from 1 to 240.
func (p *Painter) WatchPointer(fps float32) {
	if p.id == 0 || p.copying || !(fps > 0) {
		return
	}
	fps = min(max(fps, 1), 240)
	e := p.e
	if e.pointerWatch == nil {
		e.pointerWatch = map[nodeID]pointerWatcher{}
	}
	w := e.pointerWatch[p.id]
	w.gen = e.n(p.id).gen
	w.fps = max(w.fps, fps)
	e.pointerWatch[p.id] = w
}

// pointerWatched marks watched elements for repaint after a pointer
// change, paced to the highest requested fps.
func (e *engine) pointerWatched() {
	if len(e.pointerWatch) == 0 {
		return
	}
	var rate float32
	for id, w := range e.pointerWatch {
		if !e.alive(id, w.gen) {
			delete(e.pointerWatch, id)
			continue
		}
		rate = max(rate, w.fps)
	}
	if rate == 0 {
		return
	}
	now := e.ctx.Now()
	due := e.pointerWatchFrom.Add(time.Duration(float64(time.Second) / float64(rate)))
	if e.pointerWatchFrom.IsZero() || !now.Before(due) {
		e.flushPointerWatch(now)
		return
	}
	if e.pointerWatchTimer != nil {
		return
	}
	e.pointerWatchTimer = e.ctx.After(due.Sub(now), func() {
		e.pointerWatchTimer = nil
		e.flushPointerWatch(e.ctx.Now())
	})
}

func (e *engine) flushPointerWatch(now time.Time) {
	e.pointerWatchFrom = now
	if e.pointerWatchTimer != nil {
		e.pointerWatchTimer()
		e.pointerWatchTimer = nil
	}
	for id, w := range e.pointerWatch {
		if e.alive(id, w.gen) {
			e.mark(id, dirtyRedraw)
		} else {
			delete(e.pointerWatch, id)
		}
	}
}
