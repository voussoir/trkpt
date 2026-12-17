package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
)

// A map_tester sends mouse events to a map_view without opening a window.
type map_tester struct {
	view       *map_view
	router     input.Router
	operations op.Ops
	clock      time.Duration
}

func new_map_tester(t *testing.T) *map_tester {
	tiles := new_tile_store("http://127.0.0.1:0/{z}/{x}/{y}", "", func() {})
	t.Cleanup(tiles.close)
	shaper := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	tester := &map_tester{view: new_map_view(tiles, shaper)}
	tester.view.camera.center = world_from_lat_lon(34.1, -117.7)
	tester.view.camera.zoom = 12
	// Gio needs a frame to know where things are before it can send events.
	tester.frame()
	tester.frame()
	return tester
}

func (tester *map_tester) frame() {
	tester.operations.Reset()
	tester.view.layout(layout.Context{
		Ops:         &tester.operations,
		Source:      tester.router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1000, 600)),
		Now:         time.Unix(0, 0).Add(tester.clock),
	})
	tester.router.Frame(&tester.operations)
}

func (tester *map_tester) send(events ...event.Event) {
	tester.router.Queue(events...)
	tester.frame()
	tester.frame()
}

func (tester *map_tester) mouse(kind pointer.Kind, buttons pointer.Buttons, x float32, y float32) {
	tester.clock += 10 * time.Millisecond
	tester.send(pointer.Event{
		Kind:     kind,
		Source:   pointer.Mouse,
		Buttons:  buttons,
		Position: f32.Pt(x, y),
		Time:     tester.clock,
	})
}

func (tester *map_tester) click(x float32, y float32) {
	tester.mouse(pointer.Press, pointer.ButtonPrimary, x, y)
	tester.mouse(pointer.Release, 0, x, y)
}

func TestDraggingWithSpacePansTheMap(t *testing.T) {
	tester := new_map_tester(t)
	place := tester.view.camera.world_from_screen(400, 300)

	tester.view.is_space_held = true
	tester.mouse(pointer.Press, pointer.ButtonPrimary, 400, 300)
	tester.mouse(pointer.Move, pointer.ButtonPrimary, 450, 310)
	tester.mouse(pointer.Move, pointer.ButtonPrimary, 520, 340)
	tester.mouse(pointer.Release, 0, 520, 340)
	x, y := tester.view.camera.screen_from_world(place)
	if !close_to(x, 520, 0.01) || !close_to(y, 340, 0.01) {
		t.Errorf("the place under the mouse moved to %v, %v, want 520, 340", x, y)
	}

	tester.mouse(pointer.Move, 0, 700, 400)
	after_x, _ := tester.view.camera.screen_from_world(place)
	if !close_to(after_x, x, 0.01) {
		t.Error("the map kept moving after the button was released")
	}
}

func TestRightButtonPansWithAnyTool(t *testing.T) {
	for _, tool := range []map_tool{tool_select, tool_lasso, tool_eraser, tool_restore} {
		tester := new_map_tester(t)
		view := tester.view
		view.tool = tool
		view.on_stroke = func(world_point, world_point, float64) { t.Errorf("tool %d: the right button used the brush", tool) }
		view.on_click = func(float64, float64, bool) { t.Errorf("tool %d: the right button selected something", tool) }
		place := view.camera.world_from_screen(400, 300)

		tester.mouse(pointer.Press, pointer.ButtonSecondary, 400, 300)
		tester.mouse(pointer.Move, pointer.ButtonSecondary, 450, 310)
		tester.mouse(pointer.Move, pointer.ButtonSecondary, 500, 340)
		tester.mouse(pointer.Release, 0, 500, 340)
		x, y := view.camera.screen_from_world(place)
		if !close_to(x, 500, 0.01) || !close_to(y, 340, 0.01) {
			t.Errorf("tool %d: the place under the mouse moved to %v, %v, want 500, 340", tool, x, y)
		}
		if view.tool != tool {
			t.Errorf("tool %d became tool %d", tool, view.tool)
		}

		// Clicking without moving does nothing.
		zoom := view.camera.zoom
		for range 2 {
			tester.mouse(pointer.Press, pointer.ButtonSecondary, 400, 300)
			tester.mouse(pointer.Release, 0, 400, 300)
		}
		if view.camera.zoom != zoom {
			t.Errorf("tool %d: double clicking the right button zoomed", tool)
		}
	}
}

func TestScrollingZoomsAtTheCursor(t *testing.T) {
	tester := new_map_tester(t)
	place := tester.view.camera.world_from_screen(700, 200)
	tester.send(pointer.Event{
		Kind:     pointer.Scroll,
		Source:   pointer.Mouse,
		Position: f32.Pt(700, 200),
		Scroll:   f32.Pt(0, -120),
	})
	if !close_to(tester.view.camera.zoom, 12.5, 1e-6) {
		t.Errorf("the zoom is %v, want 12.5", tester.view.camera.zoom)
	}
	x, y := tester.view.camera.screen_from_world(place)
	if !close_to(x, 700, 0.01) || !close_to(y, 200, 0.01) {
		t.Errorf("the place under the cursor moved to %v, %v", x, y)
	}
}

func TestDoubleClickZoomsIn(t *testing.T) {
	tester := new_map_tester(t)
	tester.click(300, 300)
	if tester.view.camera.zoom != 12 {
		t.Fatal("a single click changed the zoom")
	}
	tester.click(300, 300)
	if tester.view.camera.zoom != 13 {
		t.Fatalf("after a double click the zoom is %v, want 13", tester.view.camera.zoom)
	}
	tester.click(300, 300)
	if tester.view.camera.zoom != 13 {
		t.Error("a third click was counted as another double click")
	}
}

func TestSeparateClicksAreNotADoubleClick(t *testing.T) {
	tester := new_map_tester(t)
	tester.click(300, 300)
	tester.click(350, 300)
	tester.clock += time.Second
	tester.click(350, 300)
	if tester.view.camera.zoom != 12 {
		t.Errorf("the zoom is %v, want 12", tester.view.camera.zoom)
	}
}

func TestZoomButtons(t *testing.T) {
	tester := new_map_tester(t)
	center := tester.view.camera.center
	const button_x = 1000 - map_margin_dp - map_button_dp/2
	const zoom_in_y = map_margin_dp + map_button_dp/2
	const zoom_out_y = zoom_in_y + map_button_dp + map_button_gap_dp

	// Quick clicks on a button must not also double click the map beneath it.
	tester.click(button_x, zoom_in_y)
	tester.click(button_x, zoom_in_y)
	if tester.view.camera.zoom != 14 {
		t.Errorf("after zooming in twice the zoom is %v, want 14", tester.view.camera.zoom)
	}
	tester.click(button_x, zoom_out_y)
	if tester.view.camera.zoom != 13 {
		t.Errorf("after zooming out the zoom is %v, want 13", tester.view.camera.zoom)
	}
	if !close_to(tester.view.camera.center.x, center.x, 1e-12) || !close_to(tester.view.camera.center.y, center.y, 1e-12) {
		t.Error("the zoom buttons moved the center of the map")
	}
}
