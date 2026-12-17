package main

import (
	"math"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

func TestSwipingPansAndWheelsZoom(t *testing.T) {
	for _, example := range []struct {
		name      string
		is_swipe  bool
		modifiers key.Modifiers
		is_pan    bool
	}{
		{"a swipe", true, 0, true},
		{"a wheel", false, 0, false},
		{"a swipe with Ctrl", true, key.ModCtrl, false},
		{"a swipe with the shortcut key", true, key.ModShortcut, false},
		{"a wheel with Ctrl", false, key.ModCtrl, false},
	} {
		tester := new_map_tester(t)
		view := tester.view
		view.is_swiping = func() bool { return example.is_swipe }
		view.camera.zoom = 10
		place := view.camera.world_from_screen(400, 300)
		tester.send(pointer.Event{
			Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(400, 300),
			Scroll: f32.Pt(0, 60), Modifiers: example.modifiers,
		})
		x, y := view.camera.screen_from_world(place)
		has_panned := !close_to(x, 400, 0.01) || !close_to(y, 300, 0.01)
		if has_panned != example.is_pan || (view.camera.zoom == 10) != example.is_pan {
			t.Errorf("%s left the place at %v, %v with zoom %v", example.name, x, y, view.camera.zoom)
		}
	}
}

func TestSwipingGoesInTheRightDirection(t *testing.T) {
	tester := new_map_tester(t)
	view := tester.view
	view.is_swiping = func() bool { return true }
	view.camera.zoom = 10
	place := view.camera.world_from_screen(400, 300)
	tester.send(pointer.Event{
		Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(400, 300), Scroll: f32.Pt(30, -60),
	})
	// Scrolling right shows what is further right, so the map moves left.
	moved := swipe_pixels(view.camera.density)
	x, y := view.camera.screen_from_world(place)
	if !close_to(x, 400-30*moved, 0.01) || !close_to(y, 300+60*moved, 0.01) {
		t.Errorf("the place moved to %v, %v", x, y)
	}
}

func TestSwipingTheTimelineOnlyPans(t *testing.T) {
	for _, example := range []struct {
		name      string
		is_swipe  bool
		modifiers key.Modifiers
		scroll    f32.Point
		is_pan    bool
		is_zoom   bool
	}{
		{"swiping down", true, 0, f32.Pt(0, -60), false, false},
		{"swiping sideways", true, 0, f32.Pt(60, 0), true, false},
		{"swiping diagonally", true, 0, f32.Pt(60, -60), true, false},
		{"a wheel", false, 0, f32.Pt(0, -60), false, true},
		{"a wheel pushed sideways", false, 0, f32.Pt(60, 0), true, false},
		{"swiping with Ctrl", true, key.ModCtrl, f32.Pt(0, -60), false, true},
	} {
		tester := opened_tester(t)
		gui := tester.gui
		gui.view.is_swiping = func() bool { return example.is_swipe }
		line := &gui.timeline
		before := line.window
		moment := at_hour(9, 6)
		x := line.graph_x(moment)
		tester.router.Queue(pointer.Event{
			Kind: pointer.Scroll, Source: pointer.Mouse, Position: tester.timeline_position(moment),
			Scroll: example.scroll, Modifiers: example.modifiers,
		})
		tester.frame()
		tester.frame()
		has_panned := !close_to(line.graph_x(moment), x, 0.5)
		has_zoomed := line.window.end-line.window.start != before.end-before.start
		if has_panned != example.is_pan || has_zoomed != example.is_zoom {
			t.Errorf("%s: panned is %v and zoomed is %v", example.name, has_panned, has_zoomed)
		}
	}
}

func TestPinching(t *testing.T) {
	tester := opened_tester(t)
	gui := tester.gui
	camera := &gui.view.camera
	hover := func(position f32.Point) {
		tester.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: position})
		tester.frame()
		tester.frame()
	}

	camera.zoom = 10
	hover(f32.Pt(500, 200))
	if !gui.view.has_cursor {
		t.Fatal("the mouse is not over the map")
	}
	place := camera.world_from_screen(float64(gui.view.cursor.X), float64(gui.view.cursor.Y))
	window := gui.timeline.window
	gui.pinch(1.5)
	if !close_to(camera.zoom, 11.5, 1e-9) {
		t.Errorf("the zoom is %v, want 11.5", camera.zoom)
	}
	if x, y := camera.screen_from_world(place); !close_to(x, float64(gui.view.cursor.X), 0.01) || !close_to(y, float64(gui.view.cursor.Y), 0.01) {
		t.Errorf("the place under the mouse moved to %v, %v", x, y)
	}
	if gui.timeline.window != window {
		t.Error("pinching the map changed the timeline")
	}

	hover(tester.timeline_position(at_hour(9, 6)))
	before := *camera
	gui.pinch(1)
	after := gui.timeline.window
	if ratio := float64(after.end-after.start) / float64(window.end-window.start); !close_to(ratio, 0.5, 0.001) {
		t.Errorf("the timeline is %v times as long, want half", ratio)
	}

	// The list of days doesn't zoom.
	hover(f32.Pt(100, 200))
	gui.pinch(1)
	if *camera != before || gui.timeline.window != after {
		t.Error("pinching over a list zoomed something")
	}
}

func TestPinchesAddUp(t *testing.T) {
	changes := 0
	pad := &touchpad{changed: func() { changes++ }}
	for _, levels := range []float64{0.25, 0.5, 0, math.NaN(), math.Inf(-1)} {
		pad.pinched(levels)
	}
	if levels := pad.take(); levels != 0.75 || changes != 2 {
		t.Errorf("pinched %v levels with %d changes", levels, changes)
	}
	if levels := pad.take(); levels != 0 {
		t.Errorf("pinched %v levels again", levels)
	}
}

func TestTellingTouchpadsFromWheels(t *testing.T) {
	var watcher wheel_watcher
	for _, example := range []struct {
		milliseconds int
		is_touch     bool
		is_labeled   bool
		want         bool
	}{
		{10_000, false, false, false},
		{10_010, false, false, false},
		// Fingers begin to swipe.
		{20_000, true, false, false},
		{20_030, false, false, true},
		{20_040, true, false, false},
		{20_050, false, false, true},
		// They were lifted, but the swipe continues.
		{20_400, false, false, true},
		{20_700, false, false, true},
		// Later, it's a wheel again.
		{22_000, false, false, false},
		{22_010, false, false, false},
		// Moving the mouse with a touchpad doesn't affect a wheel that's used later.
		{30_000, true, false, false},
		{30_500, false, false, false},
		{40_000, false, true, true},
		// Windows' clock starts again after 49 days.
		{0, false, false, false},
	} {
		now := time.Duration(example.milliseconds) * time.Millisecond
		if example.is_touch {
			watcher.touched(now)
			continue
		}
		if got := watcher.is_from_touchpad(example.is_labeled, now); got != example.want {
			t.Errorf("scrolling at %d ms is from a touchpad is %v", example.milliseconds, got)
		}
	}
}
