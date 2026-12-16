package main

import (
	"os"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
)

// press_back uses the shortcut.
func (tester *editor_tester) press_back(t *testing.T) {
	t.Helper()
	tester.router.Queue(key.Event{Name: key.NameLeftArrow, Modifiers: key.ModAlt, State: key.Press})
	tester.frame()
	tester.wait(t)
}

func TestGoingBack(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	start_camera := gui.view.camera
	everything := gui.times
	gui.found.tracks[1].is_hidden = true
	gui.refresh_shown()
	expect_shown(t, gui, 2, 2)

	// A day, then everything from that day, then the whole trip.
	first := day{2026, time.December, 1}
	gui.show_day(first)
	gui.clear_area()
	tester.wait(t)
	expect_shown(t, gui, 4, 0)
	gui.view.camera.zoom = 5
	gui.select_track(0, false)
	gui.isolate_segment()
	tester.wait(t)
	if gui.times == first.times(time.UTC) {
		t.Fatal("isolating didn't change the range")
	}

	tester.press_back(t)
	if gui.times != first.times(time.UTC) || gui.is_here() || gui.view.camera.zoom != 5 {
		t.Errorf("after one step, showing %s at zoom %v", describe_shown(gui), gui.view.camera.zoom)
	}
	tester.press_back(t)
	if gui.times != first.times(time.UTC) || !gui.is_here() || gui.view.camera != start_camera {
		t.Errorf("after two steps, showing %s", describe_shown(gui))
	}
	expect_shown(t, gui, 2, 0)
	// The area is loaded already, so this doesn't wait.
	gui.go_back()
	if gui.times != everything || gui.source.is_loading() || !gui.is_every_day_here() {
		t.Errorf("after three steps, showing %s", describe_shown(gui))
	}
	expect_shown(t, gui, 2, 2)

	// Clearing the area still goes back to the day from before the search.
	gui.deselect()
	gui.clear_area()
	tester.wait(t)
	if want := (day{2026, time.December, 5}).times(time.UTC); gui.times != want {
		t.Errorf("clearing the area shows %s", describe_shown(gui))
	}
	tester.press_back(t)
	expect_shown(t, gui, 2, 2)
	tester.press_back(t)
	if gui.is_here() || gui.can_go_back() || tester.enabled[menu_back] {
		t.Errorf("at the beginning, showing %s", describe_shown(gui))
	}
	tester.press_back(t)
}

func TestWhatCountsAsAStep(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	count := len(gui.history)
	expect := func(name string, steps int) {
		t.Helper()
		if added := len(gui.history) - count; added != steps {
			t.Errorf("%s added %d steps, want %d", name, added, steps)
		}
		count = len(gui.history)
	}

	gui.found.tracks[0].is_hidden = true
	gui.devices[0].is_visible = false
	gui.refresh_shown()
	gui.view.camera.zoom = 12
	expect("hiding things and moving the map", 0)
	gui.devices[0].is_visible = true
	gui.refresh_shown()

	// A drag changes the range many times.
	line := &gui.timeline
	y := float32(600 - gui.panels.dock_size(&gui.panels.bottom) + panel_title_dp + 10)
	from := f32.Pt(float32(line.graph_left)+float32(line.graph_x(gui.times.end)), y)
	before := gui.times
	tester.drag(from, from.Add(f32.Pt(-50, 0)), from.Add(f32.Pt(-100, 0)), from.Add(f32.Pt(-150, 0)))
	if gui.times == before {
		t.Fatal("the timeline wasn't dragged")
	}
	expect("dragging the timeline", 1)
	gui.go_back()
	if gui.times != before {
		t.Errorf("going back shows %s", describe_shown(gui))
	}
	count = len(gui.history)

	gui.show_day(day{2026, time.December, 1})
	expect("a day", 1)
	gui.show_day(day{2026, time.December, 1})
	gui.show_day(day{2026, time.December, 5})
	expect("the same day, and then another", 1)

	// Searching where nothing is found is a step too.
	gui.view.camera.center = world_from_lat_lon(-30, 100)
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	expect("an empty search", 1)
	tester.press_back(t)
	if gui.times != (day{2026, time.December, 5}).times(time.UTC) || gui.view.camera.zoom != 12 {
		t.Errorf("after an empty search, going back shows %s", describe_shown(gui))
	}

	for date := range 200 {
		gui.show_day(day{2026, time.December, 1 + date%2*4})
	}
	if len(gui.history) != history_limit {
		t.Errorf("there are %d steps", len(gui.history))
	}
}

func TestGoingBackDoesNotUndoEdits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.show_day(day{2026, time.December, 1})
	tester.select_times(t, "phone", december(1, 9, 0))
	gui.change_selected(true)
	tester.press_back(t)
	expect_shown(t, gui, 2, 2)
	gui.undo()
	expect_shown(t, gui, 3, 2)
}

func TestGoingBackAfterAProblem(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	path := gui.current.path
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	tester.press_back(t)
	if gui.problem == "" || !gui.is_here() || !gui.can_go_back() {
		t.Errorf("the problem is %q", gui.problem)
	}
	expect_shown(t, gui, 3, 2)
	if err := os.Rename(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	tester.press_back(t)
	if gui.is_here() || gui.problem != "" {
		t.Errorf("trying again shows %s", describe_shown(gui))
	}
}

func TestReloadingKeepsTheArea(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.found.tracks[0].is_hidden = true
	gui.show_day(day{2026, time.December, 5})
	tester.frame()
	gui.reload()
	tester.wait(t)
	expect_shown(t, gui, 1, 0)
	if !gui.is_here() || gui.times != (day{2026, time.December, 5}).times(time.UTC) {
		t.Errorf("showing %s", describe_shown(gui))
	}
}
