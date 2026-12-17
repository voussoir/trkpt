package main

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// A touchpad is what the native code knows about touchpad gestures, which Gio
// doesn't report. Its functions can be called from any thread.
type touchpad struct {
	// changed asks for a new frame.
	changed func()
	// Whether the latest scrolling was two fingers on a touchpad, and not a wheel.
	is_swiping atomic.Bool

	mutex sync.Mutex
	// How many zoom levels have been pinched since the last frame.
	levels float64
}

func (pad *touchpad) pinched(levels float64) {
	if levels == 0 || math.IsNaN(levels) || math.IsInf(levels, 0) {
		return
	}
	pad.mutex.Lock()
	pad.levels += levels
	pad.mutex.Unlock()
	pad.changed()
}

// take returns the zoom levels pinched since the last call.
func (pad *touchpad) take() float64 {
	pad.mutex.Lock()
	defer pad.mutex.Unlock()
	levels := pad.levels
	pad.levels = 0
	return levels
}

// wheel_step is how far Windows says an ordinary mouse wheel turns in one click.
const wheel_step = 120

// A wheel_watcher decides whether Windows' wheel messages are from a touchpad.
// Windows sends the same messages for both, but it also reports when fingers are on
// a touchpad. The distance doesn't help, because many mice have wheels that move by
// small amounts too. All of the times are from the messages.
type wheel_watcher struct {
	last_touch  time.Duration
	last_time   time.Duration
	is_touchpad bool
}

// touched is for each report of fingers on a touchpad.
func (watcher *wheel_watcher) touched(now time.Duration) {
	watcher.last_touch = now
}

func (watcher *wheel_watcher) is_from_touchpad(is_labeled bool, now time.Duration) bool {
	// Touchpads report many times each second, until the fingers are lifted.
	const just_touched = 200 * time.Millisecond
	// After that, the swipe can continue by itself for a while.
	const same_swipe = 400 * time.Millisecond
	is_continuing := watcher.is_touchpad && (now-watcher.last_time).Abs() < same_swipe
	watcher.is_touchpad = is_labeled || is_continuing || (now-watcher.last_touch).Abs() < just_touched
	watcher.last_time = now
	return watcher.is_touchpad
}

// pinch zooms whatever is under the mouse.
func (gui *editor) pinch(levels float64) {
	if levels == 0 {
		return
	}
	view, line := gui.view, &gui.timeline
	switch {
	case view.has_cursor:
		view.camera.zoom_at(view.camera.zoom+levels, float64(view.cursor.X), float64(view.cursor.Y))
	case line.has_cursor && gui.current != nil:
		line.zoom(line.cursor_x, math.Exp2(-levels), gui.longest_window())
	}
}
