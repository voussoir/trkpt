package main

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// send_as_gio only draws when Gio would: after an event, and then for as long as
// another frame is asked for. The other tests draw extra frames, which hides
// anything that waits for the mouse to move.
func (tester *editor_tester) send_as_gio(t *testing.T, sent event.Event) {
	t.Helper()
	tester.router.Queue(sent)
	tester.draw_as_gio(t)
}

func (tester *editor_tester) draw_as_gio(t *testing.T) {
	t.Helper()
	for range 20 {
		tester.frame()
		// A text field asks for a later frame, when its cursor should blink.
		next, again := tester.router.WakeupTime()
		if !again || next.After(time.Unix(0, 0).Add(tester.clock)) {
			return
		}
	}
	t.Error("the window never stops drawing")
}

func (tester *editor_tester) click_as_gio(t *testing.T, x float32, y float32) {
	t.Helper()
	tester.clock += time.Second
	position := f32.Pt(x, y)
	tester.send_as_gio(t, pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: position, Time: tester.clock})
	tester.send_as_gio(t, pointer.Event{
		Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: position, Time: tester.clock,
	})
	tester.send_as_gio(t, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position, Time: tester.clock})
}

func TestLoadingDoesNotWaitForTheMouse(t *testing.T) {
	tester := opened_tester(t)
	gui := tester.gui
	finish := func(want day) {
		t.Helper()
		if gui.wanted != nil {
			t.Error("nothing has begun to load")
		}
		wait_until(t, "the day", func() bool { return !gui.source.is_loading() })
		// The loader asks for this one.
		tester.draw_as_gio(t)
		if gui.current.times != want.times(time.UTC) || !gui.view.tracks.is_prepared {
			t.Errorf("loaded %s", describe_times(gui.current.times, time.UTC))
		}
	}

	// The days are listed with the latest first.
	if len(gui.days.rows) < 2 {
		t.Fatalf("there are %d days", len(gui.days.rows))
	}
	second := gui.days.rows[1].day
	tester.click_as_gio(t, 100, toolbar_height_dp+panel_title_dp+2*pinned_row_dp+day_row_dp*1.5)
	finish(second)

	// Typing a time also loads something.
	tester.gui.timeline.start_field.editor.SetText("2026-12-09 00:00:00")
	tester.gui.timeline.end_field.editor.SetText("2026-12-10 00:00:00")
	top := float32(600 - gui.panels.dock_size(&gui.panels.bottom))
	tester.click_as_gio(t, 120, top+panel_title_dp/2)
	tester.send_as_gio(t, key.Event{Name: key.NameReturn, State: key.Press})
	finish(day{2026, time.December, 9})
}

func TestTheMapDoesNotWaitForTheMouse(t *testing.T) {
	tester := opened_tester(t)
	gui := tester.gui
	gui.load_times(time_range{start: at_hour(1, 0), end: at_hour(10, 0)}, true)
	tester.wait(t)
	if len(gui.shown) != 2 {
		t.Fatalf("%d devices are showing, want 2", len(gui.shown))
	}

	// The eye beside the first device is in a panel that is drawn after the map.
	top := float32(600 - gui.panels.dock_size(&gui.panels.bottom))
	y := top + panel_title_dp + float32(gui.timeline.row_height)/2
	for x := float32(120); x < 200 && gui.devices[0].is_visible; x += 10 {
		tester.click_as_gio(t, x, y)
	}
	if gui.devices[0].is_visible || len(gui.shown) != 1 {
		t.Fatalf("the device wasn't hidden")
	}
	if !gui.view.tracks.is_prepared {
		t.Error("the map still shows the hidden device")
	}
}
