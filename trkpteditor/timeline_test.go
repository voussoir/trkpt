package main

import (
	"math"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// timeline_position is where a time is in the test window.
func (tester *editor_tester) timeline_position(moment int64) f32.Point {
	return f32.Pt(
		float32(float64(tester.gui.timeline.graph_left)+tester.gui.timeline.graph_x(moment)),
		600-timeline_axis_dp-10,
	)
}

func opened_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)
	return tester
}

func at_hour(date int, hour int) int64 {
	return time.Date(2026, 12, date, hour, 0, 0, 0, time.UTC).UnixMilli()
}

func expect_times(t *testing.T, tester *editor_tester, want time_range) {
	t.Helper()
	// One pixel is about a minute and a half here.
	const tolerance = 3 * minute_milliseconds
	got := tester.gui.times
	if math.Abs(float64(got.start-want.start)) > tolerance || math.Abs(float64(got.end-want.end)) > tolerance {
		t.Errorf("showing %s, want %s", describe_times(got, time.UTC), describe_times(want, time.UTC))
	}
	if tester.gui.current.times != got {
		t.Errorf("loaded %s, but showing %s", describe_times(tester.gui.current.times, time.UTC), describe_times(got, time.UTC))
	}
}

func TestDraggingTheEndsOfTheRange(t *testing.T) {
	tester := opened_tester(t)
	tester.drag(tester.timeline_position(at_hour(9, 0)), tester.timeline_position(at_hour(9, 5)), tester.timeline_position(at_hour(9, 8)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 8), at_hour(10, 0)})

	tester.drag(tester.timeline_position(at_hour(10, 0)), tester.timeline_position(at_hour(9, 9)+30*minute_milliseconds))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 8), at_hour(9, 9) + 30*minute_milliseconds})
	if len(tester.gui.shown) != 1 || tester.gui.shown[0].device_id != "phone" {
		t.Errorf("the points outside the range are still showing: %+v", tester.gui.shown)
	}
	if tester.gui.times.start%minute_milliseconds != 0 || tester.gui.times.end%minute_milliseconds != 0 {
		t.Error("the ends are not on whole minutes")
	}
}

func TestTheEndsCannotCross(t *testing.T) {
	tester := opened_tester(t)
	tester.drag(tester.timeline_position(at_hour(10, 0)), tester.timeline_position(at_hour(9, 12)), tester.timeline_position(at_hour(9, 0)-hour_milliseconds))
	tester.wait(t)
	if tester.gui.times.end <= tester.gui.times.start {
		t.Errorf("the range is %+v", tester.gui.times)
	}
}

func TestDraggingTheMiddleMovesTheRange(t *testing.T) {
	tester := opened_tester(t)
	camera := tester.gui.view.camera
	tester.drag(tester.timeline_position(at_hour(9, 12)), tester.timeline_position(at_hour(9, 11)), tester.timeline_position(at_hour(9, 6)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(8, 18), at_hour(9, 18)})
	if length := tester.gui.times.end - tester.gui.times.start; length != day_milliseconds {
		t.Errorf("the range changed length to %d", length)
	}
	if tester.gui.view.camera != camera {
		t.Error("dragging the timeline moved the map")
	}
}

func TestDraggingOutsideTheRangeSelectsANewOne(t *testing.T) {
	tester := opened_tester(t)
	tester.gui.show_times(time_range{at_hour(9, 2), at_hour(9, 6)}, map_stays)
	tester.wait(t)
	window := tester.gui.timeline.window

	// Clicking keeps the range, even if the mouse isn't perfectly still.
	place := tester.timeline_position(at_hour(9, 12))
	tester.drag(place, place.Add(f32.Pt(2, 0)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 2), at_hour(9, 6)})

	tester.drag(place, tester.timeline_position(at_hour(9, 14)), tester.timeline_position(at_hour(9, 18)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 12), at_hour(9, 18)})

	// To the left, and over the old range.
	tester.drag(tester.timeline_position(at_hour(9, 22)), tester.timeline_position(at_hour(9, 20)), tester.timeline_position(at_hour(9, 8)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 8), at_hour(9, 22)})

	// Crossing to the other side of where it began.
	tester.drag(tester.timeline_position(at_hour(9, 4)), tester.timeline_position(at_hour(9, 6)), tester.timeline_position(at_hour(9, 1)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 1), at_hour(9, 4)})
	if tester.gui.times.start%minute_milliseconds != 0 || tester.gui.times.end%minute_milliseconds != 0 {
		t.Error("the ends are not on whole minutes")
	}
	if tester.gui.timeline.window != window {
		t.Error("the timeline moved")
	}
}

func TestTheRightButtonMovesTheTimeline(t *testing.T) {
	for _, button := range []pointer.Buttons{pointer.ButtonSecondary, pointer.ButtonTertiary} {
		// From the middle of the range, and from one of its ends.
		for _, hour := range []int{12, 0} {
			tester := opened_tester(t)
			line := &tester.gui.timeline
			times, window := tester.gui.times, line.window
			from, to := tester.timeline_position(at_hour(9, hour)), tester.timeline_position(at_hour(9, hour+6))
			tester.drag_with(button, from, tester.timeline_position(at_hour(9, hour+2)), to)
			if tester.gui.times != times {
				t.Errorf("%v from %d:00 changed the range to %+v", button, hour, tester.gui.times)
			}
			if x := tester.timeline_position(at_hour(9, hour)).X; math.Abs(float64(x-to.X)) > 1 {
				t.Errorf("%v from %d:00 moved the time under the mouse to %v, want %v", button, hour, x, to.X)
			}
			if line.window.end-line.window.start != window.end-window.start {
				t.Errorf("%v from %d:00 zoomed the timeline", button, hour)
			}
		}
	}
}

func TestScrollingZoomsTheTimeline(t *testing.T) {
	tester := opened_tester(t)
	place := tester.timeline_position(at_hour(9, 6))
	before := tester.gui.timeline.window
	times := tester.gui.times
	scroll := func(amount float32) {
		tester.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: place, Scroll: f32.Pt(0, amount)})
		tester.frame()
		tester.frame()
	}
	scroll(-scroll_per_zoom_level)
	after := tester.gui.timeline.window
	if ratio := float64(after.end-after.start) / float64(before.end-before.start); !close_to(ratio, 0.5, 0.001) {
		t.Errorf("the window is %v times as long, want half", ratio)
	}
	if moved := tester.timeline_position(at_hour(9, 6)); math.Abs(float64(moved.X-place.X)) > 1 {
		t.Errorf("the time under the mouse moved from %v to %v", place.X, moved.X)
	}
	if tester.gui.times != times {
		t.Error("zooming the timeline changed the range")
	}

	for range 40 {
		scroll(1000)
	}
	window := tester.gui.timeline.window
	if length := window.end - window.start; length != tester.gui.longest_window() {
		t.Errorf("the window can be %d days long", length/day_milliseconds)
	}
}

func TestTypingTimes(t *testing.T) {
	tester := opened_tester(t)
	line := &tester.gui.timeline
	if text := line.start_field.editor.Text(); text != "2026-12-09 00:00:00" {
		t.Fatalf("the start field says %q", text)
	}

	line.start_field.editor.SetText("2026-12-01")
	line.end_field.editor.SetText("2026-12-04 9:30")
	tester.gui.submit_time_fields()
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(1, 0), at_hour(4, 9) + 30*minute_milliseconds})
	if text := line.end_field.editor.Text(); text != "2026-12-04 09:30:00" {
		t.Errorf("the end field says %q", text)
	}

	times := tester.gui.times
	line.end_field.editor.SetText("2026-11-01")
	tester.gui.submit_time_fields()
	if !line.start_field.has_problem || tester.gui.times != times {
		t.Error("a range that ends before it starts was accepted")
	}
	line.end_field.editor.SetText("tomorrow")
	tester.gui.submit_time_fields()
	if !line.end_field.has_problem || tester.gui.times != times {
		t.Error("a time that can't be read was accepted")
	}
}

// time_boxes is where the boxes for typing times are, while the timeline is docked.
func (tester *editor_tester) time_boxes() (left float32, right float32, y float32) {
	panels := tester.gui.panels
	header_left := panels.size.X/2 - panels.panels[panel_timeline].header_middle
	boxes := tester.gui.timeline.boxes
	top := 600 - panels.dock_size(&panels.bottom)
	return float32(header_left + boxes.Min.X), float32(header_left + boxes.Max.X), float32(top + panel_title_dp/2)
}

func TestTheTimeBoxesAreInTheMiddle(t *testing.T) {
	tester := opened_tester(t)
	left, right, _ := tester.time_boxes()
	if middle := (left + right) / 2; !close_to(float64(middle), 500, 1) || right-left < 2*timeline_field_dp {
		t.Errorf("the boxes go from %v to %v, in a window 1000 wide", left, right)
	}
}

func TestTimeProblems(t *testing.T) {
	tester := opened_tester(t)
	gui := tester.gui
	line := &gui.timeline
	for _, example := range []struct{ start, end, want string }{
		{"2026-12-01", "2026-12-02", ""},
		{"2026-12-02", "2026-12-01", "The start must be before the end."},
		{"yesterday", "2026-12-01", "Use a time like 2026-12-31 14:30."},
	} {
		line.start_field.has_problem, line.end_field.has_problem = false, false
		line.start_field.editor.SetText(example.start)
		line.end_field.editor.SetText(example.end)
		gui.submit_time_fields()
		if got := gui.time_field_problem(); got != example.want {
			t.Errorf("%s to %s: the problem is %q", example.start, example.end, got)
		}
	}
}

func TestEnterSubmitsATypedTime(t *testing.T) {
	tester := opened_tester(t)
	left, _, y := tester.time_boxes()
	tester.click(left+50, y)
	tester.gui.timeline.start_field.editor.SetText("2026-12-09 08:00")
	tester.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	tester.frame()
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 8), at_hour(10, 0)})
}

func TestChangingTheTimeZoneKeepsTheDate(t *testing.T) {
	tester := opened_tester(t)
	tester.gui.set_location(must_location(t, "Asia/Tokyo"))
	tester.wait(t)
	if describe_shown(tester.gui) != "2026-12-09 00:00:00 to 2026-12-10 00:00:00" {
		t.Errorf("showing %s", describe_shown(tester.gui))
	}
	if want := at_hour(8, 15); tester.gui.times.start != want {
		t.Errorf("the day begins at %d, want %d", tester.gui.times.start, want)
	}

	// A range that isn't whole days stays at the same moments.
	times := time_range{at_hour(9, 8), at_hour(9, 10)}
	tester.gui.show_times(times, map_stays)
	tester.gui.set_location(time.UTC)
	tester.wait(t)
	if tester.gui.times != times {
		t.Errorf("showing %s", describe_shown(tester.gui))
	}
}

func TestMatchingZones(t *testing.T) {
	for text, want := range map[string]string{
		"new york": "America/New_York", "TOKYO": "Asia/Tokyo", "America/Boise": "America/Boise",
	} {
		if found := matching_zones(text); len(found) != 1 || found[0] != want {
			t.Errorf("%q found %v", text, found)
		}
	}
	if found := matching_zones("nowhere"); len(found) != 0 {
		t.Errorf("found %v", found)
	}
	for _, name := range zone_names {
		if _, err := time.LoadLocation(name); err != nil {
			t.Error(err)
		}
	}
}

func TestTimelineTicks(t *testing.T) {
	location := must_location(t, "America/Los_Angeles")
	for _, example := range []struct {
		name     string
		window   time_range
		shortest int64
		first    string
		count    int
	}{
		{"hours", day{2026, time.June, 1}.times(location), 2 * hour_milliseconds, "1 Jun 03:00", 7},
		{"clocks go forward", day{2026, time.March, 8}.times(location), 2 * hour_milliseconds, "8 Mar 03:00", 7},
		{"clocks go back", day{2026, time.November, 1}.times(location), hour_milliseconds, "1 Nov 01:00", 24},
		{"months", time_range{day{2026, time.January, 15}.times(location).start, day{2026, time.December, 15}.times(location).start}, 20 * day_milliseconds, "1 Feb 00:00", 11},
	} {
		ticks, _ := timeline_ticks(example.window, example.shortest, location)
		if len(ticks) == 0 || ticks[0].Format("2 Jan 15:04") != example.first {
			t.Errorf("%s: the ticks are %v", example.name, ticks)
			continue
		}
		if len(ticks) < example.count-1 || len(ticks) > example.count+1 {
			t.Errorf("%s: there are %d ticks, want about %d", example.name, len(ticks), example.count)
		}
		for index := 1; index < len(ticks); index++ {
			if !ticks[index].After(ticks[index-1]) {
				t.Errorf("%s: the ticks are out of order: %v", example.name, ticks)
			}
		}
	}
}

func TestBarsShowShortTripsWhenZoomedOut(t *testing.T) {
	line := timeline{graph_width: 100, window: time_range{0, 100 * day_milliseconds}}
	counts := []density_count{{number: 50 * day_milliseconds / density_bucket, count: timeline_full_count}}
	heights := line.bar_heights(counts, 20)
	for column, height := range heights {
		want := 0
		if column == 50 {
			want = 20
		}
		if height != want {
			t.Errorf("column %d is %d tall, want %d", column, height, want)
		}
	}
}
