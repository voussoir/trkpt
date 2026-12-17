package main

import (
	"bytes"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
)

// accuracy_tester has a phone with points from 9:00 to 9:12. With only the most accurate
// ones, there is a gap in the middle. There are points on two other days too.
func accuracy_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.open(database_with_points(t, []test_point{
		{"phone", december(1, 9, 0), 50, 0},
		{"phone", december(3, 9, 0), 5, 0},
		{"phone", december(3, 9, 3), 20, 0},
		{"phone", december(3, 9, 6), 20, 0},
		{"phone", december(3, 9, 8), 20, 1},
		{"phone", december(3, 9, 9), nil, 0},
		{"phone", december(3, 9, 10), 99, 0},
		{"phone", december(3, 9, 12), 5, 0},
		{"tablet", december(3, 9, 1), 25, 0},
	}))
	tester.wait(t)
	return tester
}

func (tester *editor_tester) choose_accuracy(t *testing.T, limit float64) {
	tester.gui.set_accuracy(limit)
	tester.gui.finish_accuracy()
	tester.wait(t)
}

func TestChoosingTheAccuracy(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	for _, example := range []struct {
		limit  float64
		phone  int
		tablet int
		hidden int
		tracks int
		days   int
	}{
		{30, 4, 1, 2, 2, 1},
		{20, 4, 0, 3, 1, 1},
		{5, 2, 0, 5, 2, 1},
		{1, 0, 0, 7, 0, 0},
		{50, 4, 1, 2, 2, 2},
		{99, 5, 1, 1, 2, 2},
		{any_accuracy, 6, 1, 0, 2, 2},
		{30, 4, 1, 2, 2, 1},
	} {
		tester.choose_accuracy(t, example.limit)
		expect_shown(t, gui, example.phone, example.tablet)
		if gui.inaccurate_count != example.hidden {
			t.Errorf("with %v, %d points are hidden, want %d", example.limit, gui.inaccurate_count, example.hidden)
		}
		if len(gui.found.rows) != example.tracks {
			t.Errorf("with %v, there are %d tracks, want %d", example.limit, len(gui.found.rows), example.tracks)
		}
		gui.update_days()
		if len(gui.days.rows) != example.days {
			t.Errorf("with %v, there are %d days, want %d", example.limit, len(gui.days.rows), example.days)
		}
	}

	// Only the devices and times that are showing count.
	gui.devices[0].is_visible = false
	gui.refresh_shown()
	if gui.inaccurate_count != 0 {
		t.Errorf("%d points are hidden from the tablet", gui.inaccurate_count)
	}
	gui.devices[0].is_visible = true
	gui.show_times(time_range{december(3, 9, 0).UnixMilli(), december(3, 9, 10).UnixMilli()}, map_stays)
	tester.wait(t)
	if gui.inaccurate_count != 1 {
		t.Errorf("%d points are hidden in a shorter range, want 1", gui.inaccurate_count)
	}
}

func TestInaccuratePointsAreLeftAlone(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	tester.choose_accuracy(t, any_accuracy)
	gui.select_all()
	if len(gui.selection.points) != 7 {
		t.Fatalf("%d points are selected, want 7", len(gui.selection.points))
	}
	tester.choose_accuracy(t, 20)
	if len(gui.selection.points) != 4 {
		t.Errorf("%d points are still selected, want 4", len(gui.selection.points))
	}
	tester.press_key("⌦")
	expect_deleted(t, gui.current.path, "phone 3 09:08")
	gui.save(false, func() {})
	expect_deleted(t, gui.current.path,
		"phone 3 09:00", "phone 3 09:03", "phone 3 09:06", "phone 3 09:08", "phone 3 09:12")
	tester.choose_accuracy(t, any_accuracy)
	expect_shown(t, gui, 2, 1)
	gui.undo()
	expect_shown(t, gui, 6, 1)
}

// The counts are from the database, so unsaved edits are added to them separately.
func TestTheCountsFollowTheAccuracyAndEdits(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	total := func() int {
		gui.update_days()
		total := 0
		for _, row := range gui.days.rows {
			total += row.total
		}
		return total
	}
	tester.choose_accuracy(t, any_accuracy)
	if total() != 8 {
		t.Fatalf("%d points are counted, want 8", total())
	}
	point, _ := gui.find_shown("phone", december(3, 9, 9).UnixMilli())
	gui.select_points(map[int64]bool{point.id: false}, false)
	gui.change_selected(true)
	if total() != 7 {
		t.Errorf("after erasing one, %d points are counted, want 7", total())
	}
	tester.choose_accuracy(t, 30)
	if total() != 5 {
		t.Errorf("with 30, %d points are counted, want 5", total())
	}
	// This brings back a point that can't be seen.
	gui.undo()
	if total() != 5 {
		t.Errorf("after undoing, %d points are counted, want 5", total())
	}
	tester.choose_accuracy(t, any_accuracy)
	if total() != 8 {
		t.Errorf("after undoing and showing everything, %d points are counted, want 8", total())
	}
}

func TestCountingAgainMatchesCountingOnce(t *testing.T) {
	var points []test_point
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for index := range 400 {
		// There are long periods with only inaccurate points, and some without any.
		accuracy := float64(index/40%5) * 10
		points = append(points, test_point{"phone", start.AddDate(0, 0, index*3), accuracy, 0})
	}
	path := database_with_points(t, points)
	index := new_density_index(func() {})
	t.Cleanup(index.close)
	for _, limit := range []float64{30, 5, 100, 15, 0, 20, -1, 30} {
		index.start(path, limit)
		wait_until(t, "the count", func() bool { return !index.snapshot().loading })
		fresh := new_density_index(func() {})
		fresh.start(path, limit)
		wait_until(t, "the other count", func() bool { return !fresh.snapshot().loading })
		got, want := index.snapshot().counts, fresh.snapshot().counts
		if len(got[0]) != len(want[0]) || (len(want[0]) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("with %v there are %d buckets, want %d", limit, len(got[0]), len(want[0]))
		}
		fresh.close()
	}
}

func TestPointsWithoutAnAccuracy(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	tester.choose_accuracy(t, any_accuracy)
	point, ok := gui.find_shown("phone", december(3, 9, 9).UnixMilli())
	if !ok {
		t.Fatal("the point isn't showing")
	}
	found := false
	for _, value := range point_details(point, time.UTC) {
		found = found || value == detail{"Accuracy", "Unknown"}
	}
	if !found {
		t.Errorf("the details are %+v", point_details(point, time.UTC))
	}
	var written bytes.Buffer
	if err := write_gpx(&written, "test", gui.shown); err != nil {
		t.Fatal(err)
	}
	if text := written.String(); strings.Contains(text, "Inf") || strings.Count(text, "<accuracy>") != 6 {
		t.Errorf("the GPX file has %d accuracies", strings.Count(text, "<accuracy>"))
	}

	// It can still be edited and saved.
	gui.select_points(map[int64]bool{point.id: false}, false)
	gui.change_selected(true)
	gui.save(false, func() {})
	if gui.problem != "" || gui.has_unsaved() {
		t.Errorf("the problem is %q", gui.problem)
	}
}

func TestOpeningADatabaseWithOnlyInaccuratePoints(t *testing.T) {
	tester := new_editor_tester(t)
	gui := tester.gui
	gui.open(database_with_points(t, []test_point{{"phone", december(3, 9, 0), 80, 0}}))
	tester.wait(t)
	if gui.current == nil || gui.problem != "" || gui.inaccurate_count != 1 {
		t.Fatalf("the problem is %q", gui.problem)
	}
	tester.choose_accuracy(t, 100)
	expect_shown(t, gui, 1, 0)
}

func TestAccuracyDuringWhenWasIHere(t *testing.T) {
	tester := leaving_tester(t)
	gui := tester.gui
	path := gui.current.path
	// The earliest point inside the area, and the only ones that show that the phone
	// went somewhere else for 4 minutes.
	change_database(t, path, "UPDATE trkpt SET accuracy = 40 WHERE time = ?", december(1, 9, 0).UnixMilli())
	change_database(t, path, "UPDATE trkpt SET accuracy = 50 WHERE lat > 40.01")
	gui.when_was_i_here()
	tester.wait(t)
	gui.set_accuracy(any_accuracy)
	everything := gui.times
	stats := gui.stats[0]
	if everything.start != december(1, 9, 0).UnixMilli() || len(gui.absences("phone")) == 0 {
		t.Fatalf("the range begins at %v", time.UnixMilli(everything.start).UTC())
	}

	gui.set_accuracy(30)
	if gui.times.start <= everything.start || !gui.is_every_day_here() || len(gui.absences("phone")) != 0 {
		t.Errorf("with 30, the range is %+v and there are %d absences", gui.times, len(gui.absences("phone")))
	}
	gui.set_accuracy(any_accuracy)
	if gui.times != everything || gui.stats[0] != stats {
		t.Errorf("showing everything again gives %+v, want %+v", gui.times, everything)
	}

	// A range that was chosen on purpose stays the same.
	narrow := time_range{december(1, 9, 1).UnixMilli(), december(2, 0, 0).UnixMilli()}
	gui.show_times(narrow, map_stays)
	gui.set_accuracy(30)
	gui.set_accuracy(any_accuracy)
	if gui.times != narrow {
		t.Errorf("the range changed to %+v", gui.times)
	}
}

func TestUntickedTracksSurviveTheSlider(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	for index := range gui.found.tracks {
		gui.found.tracks[index].is_hidden = gui.found.tracks[index].device_id == "tablet"
	}
	gui.refresh_shown()
	expect_shown(t, gui, 4, 0)
	// The tablet's only point isn't accurate enough in the middle of this.
	for _, limit := range []float64{25, 10, 5, 25} {
		gui.set_accuracy(limit)
	}
	gui.finish_accuracy()
	tester.wait(t)
	expect_shown(t, gui, 4, 0)
}

func TestTheAccuracyIsRemembered(t *testing.T) {
	for _, limit := range []float64{12, any_accuracy, default_max_accuracy} {
		path := filepath.Join(t.TempDir(), "settings.json")
		before := new_editor_tester(t)
		before.gui.set_accuracy(limit)
		if err := save_settings(path, before.gui.current_settings()); err != nil {
			t.Fatal(err)
		}
		after := new_editor_tester(t)
		after.gui.apply_settings(load_settings(path))
		if after.gui.max_accuracy != limit || after.gui.source.max_accuracy != limit {
			t.Errorf("remembered %v as %v", limit, after.gui.max_accuracy)
		}
	}
	// Files from before this was added don't have it.
	tester := new_editor_tester(t)
	tester.gui.apply_settings(&settings{})
	if tester.gui.max_accuracy != default_max_accuracy {
		t.Errorf("the accuracy is %v", tester.gui.max_accuracy)
	}
}

func TestDescribingTheAccuracy(t *testing.T) {
	for limit, want := range map[float64]string{30: "30 m or better", 7.5: "7.5 m or better", math.Inf(1): "Any accuracy"} {
		if got := describe_accuracy(limit); got != want {
			t.Errorf("%v is %q, want %q", limit, got, want)
		}
	}
	for limit, want := range map[float64]float64{30: 30, 31: 30, 0: 1, 5000: 100, math.Inf(1): any_accuracy} {
		if got := accuracy_steps[nearest_accuracy_step(limit)]; got != want {
			t.Errorf("the step for %v is %v, want %v", limit, got, want)
		}
	}
}

func TestTheAccuracySlider(t *testing.T) {
	tester := accuracy_tester(t)
	gui := tester.gui
	saved := 0
	gui.save_settings = func(settings) { saved++ }
	gui.handle_menu(menu_accuracy)
	tester.frame()
	tester.frame()
	if !gui.panels.is_visible(panel_accuracy) {
		t.Fatal("the slider isn't showing")
	}
	saved = 0
	state := gui.panels.panels[panel_accuracy].state
	// The middle of the slider, from the right end to the left.
	y := toolbar_height_dp + state.Y + panel_title_dp + 1.5*accuracy_row_dp
	right, left := f32.Pt(state.X+state.Width-12, y), f32.Pt(state.X+12, y)
	tester.drag(right, left)
	tester.wait(t)
	if gui.max_accuracy != accuracy_steps[0] || gui.is_accuracy_changing || saved != 1 {
		t.Errorf("the accuracy is %v, and it was saved %d times", gui.max_accuracy, saved)
	}
	expect_shown(t, gui, 0, 0)
	tester.drag(left, right)
	tester.wait(t)
	if gui.max_accuracy != any_accuracy || saved != 2 {
		t.Errorf("the accuracy is %v, and it was saved %d times", gui.max_accuracy, saved)
	}
	expect_shown(t, gui, 6, 1)
	gui.handle_menu(menu_accuracy)
	if gui.panels.is_visible(panel_accuracy) {
		t.Error("the slider is still showing")
	}
}
