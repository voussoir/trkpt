package main

import (
	"image"
	"reflect"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
)

type placed_point struct {
	device_id string
	time      time.Time
	lat       float64
	lon       float64
}

func database_with_places(t *testing.T, points []placed_point) string {
	t.Helper()
	path := create_test_database(t, "trkpt_test.db", "3")
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	for _, point := range points {
		must_exec(t, connection,
			"INSERT INTO trkpt(device_id, time, lat, lon, accuracy, ele, sat, provider) VALUES(?, ?, ?, ?, 5, 120.5, 9, 'gps')",
			point.device_id, point.time.UnixMilli(), point.lat, point.lon,
		)
	}
	must_exec(t, connection, "INSERT INTO homepoints VALUES(7, 40, 10, 50, 'Work', 1), (8, 41, 11, 25.5, 'home', 0)")
	return path
}

func december(date int, hour int, minute int) time.Time {
	return time.Date(2026, 12, date, hour, minute, 0, 0, time.UTC)
}

// The phone is near 40, 10 twice and passes 41, 11 in between. The tablet is at
// the first place once.
func visited_database(t *testing.T) string {
	return database_with_places(t, []placed_point{
		{"phone", december(1, 8, 56), 40.02, 10.0},
		{"phone", december(1, 9, 0), 40.0001, 10.0},
		{"phone", december(1, 9, 4), 40.0002, 10.0},
		{"phone", december(1, 9, 8), 40.02, 10.0},
		{"phone", december(3, 9, 0), 41.0, 11.0},
		{"phone", december(5, 12, 0), 40.0001, 10.0001},
		{"tablet", december(5, 12, 2), 40.0, 10.0},
		{"tablet", december(5, 12, 3), 40.0, 10.0},
	})
}

func here_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.open(visited_database(t))
	tester.wait(t)
	tester.gui.view.camera.center = world_from_lat_lon(40, 10)
	tester.gui.view.camera.zoom = 17
	tester.frame()
	tester.gui.handle_menu(menu_when_was_i_here)
	tester.wait(t)
	return tester
}

func shown_counts(gui *editor) map[string]int {
	counts := make(map[string]int)
	for _, track := range gui.shown {
		counts[track.device_id] = len(track.points)
	}
	return counts
}

func expect_shown(t *testing.T, gui *editor, phone int, tablet int) {
	t.Helper()
	counts := shown_counts(gui)
	if counts["phone"] != phone || counts["tablet"] != tablet {
		t.Errorf("showing %v, want %d from the phone and %d from the tablet", counts, phone, tablet)
	}
}

func TestWhenWasIHere(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	expect_shown(t, gui, 3, 2)
	if want := (time_range{december(1, 9, 0).UnixMilli(), december(5, 12, 3).UnixMilli() + 1}); gui.times != want {
		t.Errorf("showing %s", describe_shown(gui))
	}
	if gui.view.searched_area == nil || !gui.panels.is_visible(panel_tracks) {
		t.Error("the area or the list of tracks is not showing")
	}

	var visits []string
	for _, value := range gui.found.tracks {
		visits = append(visits, value.device_id+time.UnixMilli(value.start_time).UTC().Format(" 2 15:04"))
	}
	if want := []string{"tablet 5 12:02", "phone 5 12:00", "phone 1 09:00"}; !reflect.DeepEqual(visits, want) {
		t.Errorf("the visits are %v, want %v", visits, want)
	}
}

func TestHidingVisits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.found.tracks[1].is_hidden = true
	gui.refresh_shown()
	expect_shown(t, gui, 2, 2)

	gui.set_all_tracks_hidden(true)
	expect_shown(t, gui, 0, 0)
	gui.set_all_tracks_hidden(false)
	expect_shown(t, gui, 3, 2)
}

func TestNarrowingTheTimesNarrowsTheVisits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.show_times(time_range{december(4, 0, 0).UnixMilli(), december(6, 0, 0).UnixMilli()}, map_fits)
	tester.wait(t)
	expect_shown(t, gui, 1, 2)
	if len(gui.found.rows) != 2 {
		t.Errorf("%d visits are listed, want 2", len(gui.found.rows))
	}
	if !gui.is_here() {
		t.Error("changing the times left When was I here")
	}
}

// tracks_top is where the Tracks panel begins, below the Days panel.
func (tester *editor_tester) tracks_top() float32 {
	_, group := tester.gui.panels.find_group(panel_tracks)
	return float32(toolbar_height_dp + tester.gui.panels.group_bounds[group].Min.Y)
}

// click_track clicks a row of the list of tracks.
func (tester *editor_tester) click_track(row int) {
	top := tester.tracks_top() + panel_title_dp + pinned_row_dp + track_header_dp
	tester.click(120, top+(float32(row)+0.5)*track_row_dp)
}

func (gui *editor) selected_tracks() []int {
	var selected []int
	for index, value := range gui.found.tracks {
		if value.is_selected {
			selected = append(selected, index)
		}
	}
	return selected
}

func TestClickingVisits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	expect := func(name string, points int, visits ...int) {
		t.Helper()
		if got := gui.selected_tracks(); !reflect.DeepEqual(got, visits) || len(gui.selection.points) != points {
			t.Errorf("%s: the visits %v and %d points are selected", name, got, len(gui.selection.points))
		}
		// Nothing is ever hidden by this.
		expect_shown(t, gui, 3, 2)
	}
	camera := gui.view.camera
	tester.click_track(2)
	expect("the last row", 2, 2)
	tester.click_track(0)
	expect("another", 2, 0)
	tester.click_track(0)
	expect("the same again", 2, 0)
	if gui.view.camera != camera {
		t.Error("the map moved, but the visit was already in view")
	}

	// Previous is earlier, and the list has the latest first.
	buttons_y := tester.tracks_top() + panel_title_dp + pinned_row_dp/2
	gui.handle_menu(menu_previous_track)
	expect("previous", 1, 1)
	tester.click(test_previous_x, buttons_y)
	expect("previous again", 2, 2)
	gui.step_track(-1)
	expect("before the first", 2, 2)
	tester.click(test_next_x, buttons_y)
	expect("next", 1, 1)
	gui.deselect()
	gui.handle_menu(menu_next_track)
	expect("continuing after unselecting", 2, 0)

	// Selecting part of a visit doesn't select the visit.
	tester.select_times(t, "phone", december(1, 9, 0))
	expect("one point", 1)
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 4))
	expect("every point", 2, 2)

	// Unticked ones are skipped, and can't be clicked.
	gui.found.tracks[1].is_hidden = true
	gui.refresh_shown()
	tester.frame()
	tester.frame()
	tester.click_track(1)
	if got := gui.selected_tracks(); !reflect.DeepEqual(got, []int{2}) {
		t.Errorf("clicking an unticked visit selected %v", got)
	}
	gui.step_track(1)
	if got := gui.selected_tracks(); !reflect.DeepEqual(got, []int{0}) {
		t.Errorf("after skipping an unticked visit, %v are selected", got)
	}
}

func TestSelectingAVisitShowsIt(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	camera := &gui.view.camera
	expect_visible := func(name string) {
		t.Helper()
		for _, point := range gui.selection.devices[0].points {
			x, y := camera.screen_from_lat_lon(point.lat, point.lon)
			if x < 0 || y < 0 || x > camera.width || y > camera.height {
				t.Errorf("%s: a point is at %v, %v", name, x, y)
			}
		}
	}
	// It's off to the side, so the map only pans.
	camera.center = world_from_lat_lon(40, 10.1)
	gui.select_track(2, false)
	expect_visible("panned away")
	if camera.zoom != 17 {
		t.Errorf("the zoom changed to %v", camera.zoom)
	}
	// It doesn't fit, so the map zooms out.
	camera.zoom = 24
	gui.select_track(2, false)
	expect_visible("zoomed in")
	if camera.zoom > 23 {
		t.Errorf("the zoom is still %v", camera.zoom)
	}
}

// These are about which actions move the map, so that it feels the same everywhere.
func TestWhatMovesTheMap(t *testing.T) {
	second := day{2026, time.December, 2}
	type_times := func(gui *editor, start string, end string) {
		gui.timeline.start_field.editor.SetText(start)
		gui.timeline.end_field.editor.SetText(end)
		gui.submit_time_fields()
	}
	for _, example := range []struct {
		name     string
		is_here  bool
		act      func(tester *editor_tester, gui *editor)
		is_moved bool
	}{
		{"isolating", false, func(tester *editor_tester, gui *editor) {
			tester.select_times(t, "phone", december(1, 9, 1))
			gui.isolate_segment()
		}, false},
		{"isolating during When was I here", true, func(tester *editor_tester, gui *editor) {
			tester.select_times(t, "phone", december(1, 9, 1))
			gui.isolate_segment()
		}, false},
		{"typing a time with points in view", false, func(tester *editor_tester, gui *editor) {
			type_times(gui, "2026-12-01 09:00", "2026-12-01 09:10")
		}, false},
		{"typing a time without any in view", false, func(tester *editor_tester, gui *editor) {
			type_times(gui, "2026-12-01 09:04", "2026-12-01 09:10")
		}, true},
		{"typing a time with nothing in it", false, func(tester *editor_tester, gui *editor) {
			type_times(gui, "2026-11-01", "2026-11-02")
		}, false},
		{"typing a time during When was I here", true, func(tester *editor_tester, gui *editor) {
			type_times(gui, "2026-12-01", "2026-12-02")
		}, false},
		{"choosing a day", false, func(tester *editor_tester, gui *editor) { gui.show_day(second) }, true},
		{"clearing the area", true, func(tester *editor_tester, gui *editor) { gui.clear_area() }, false},
		{"fitting", false, func(tester *editor_tester, gui *editor) { gui.handle_menu(menu_fit_track) }, true},
	} {
		tester := leaving_tester(t)
		gui := tester.gui
		if !example.is_here {
			gui.load_day(day{2026, time.December, 1})
			tester.wait(t)
		}
		// Only some of the track is in view.
		gui.view.camera.center = world_from_lat_lon(40.0003, 10.0002)
		gui.view.camera.zoom = 17.5
		tester.frame()
		before := gui.view.camera
		example.act(tester, gui)
		tester.wait(t)
		if is_moved := gui.view.camera != before; is_moved != example.is_moved {
			t.Errorf("%s: the map moved is %v", example.name, is_moved)
		}
		if window := gui.timeline.window; window.start > gui.times.start || window.end < gui.times.end {
			t.Errorf("%s: the timeline doesn't show the range", example.name)
		}
	}
}

func TestIsolatingLeavesTheArea(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.select_track(2, false)
	gui.isolate_segment()
	tester.wait(t)
	// This adds the points before and after, which are outside the area.
	expect_shown(t, gui, 4, 0)
	if gui.is_here() || gui.view.searched_area != nil || len(gui.found.rows) != 1 {
		t.Errorf("the segment is still limited to the area, or %d tracks are listed", len(gui.found.rows))
	}
}

// click_clear_area clicks the X on the map.
func (tester *editor_tester) click_clear_area() {
	position, _ := tester.area_button()
	tester.click(position.X, position.Y)
}

// click_search clicks the last of the buttons at the top right of the map.
func (tester *editor_tester) click_search() {
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	bounds := tester.gui.view.map_buttons_bounds(gtx)
	left := tester.gui.panels.dock_size(&tester.gui.panels.left)
	tester.click(float32(left+bounds.Min.X+map_button_dp/2), float32(toolbar_height_dp+bounds.Max.Y-map_button_dp/2))
}

func TestTheSearchButtonNeedsADatabase(t *testing.T) {
	tester := new_editor_tester(t)
	tester.click_search()
	if tester.gui.source.is_loading() || tester.gui.problem != "" {
		t.Errorf("it did something, and the problem is %q", tester.gui.problem)
	}
}

func TestClearingTheArea(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	// Searching again still goes back to what was there at first.
	gui.handle_menu(menu_when_was_i_here)
	tester.wait(t)
	camera := gui.view.camera
	tester.click_clear_area()
	tester.wait(t)
	if want := (day{2026, time.December, 5}).times(time.UTC); gui.times != want || gui.is_here() {
		t.Errorf("showing %s", describe_shown(gui))
	}
	if gui.view.searched_area != nil || gui.view.camera != camera {
		t.Error("the outline is still there, or the map moved")
	}
	expect_shown(t, gui, 1, 2)

	// Clicking the button doesn't reach the map.
	gui.set_tool(tool_eraser)
	tester.click_search()
	tester.wait(t)
	if !gui.is_here() {
		t.Fatal("the button didn't search")
	}
	if gui.has_unsaved() || gui.view.camera != camera {
		t.Error("the click reached the map")
	}
	// A range that was chosen since the search is kept.
	gui.show_day(day{2026, time.December, 1})
	tester.frame()
	expect_shown(t, gui, 2, 0)
	tester.click_clear_area()
	tester.wait(t)
	if want := (day{2026, time.December, 1}).times(time.UTC); gui.times != want || gui.is_here() {
		t.Errorf("after choosing a day, showing %s", describe_shown(gui))
	}
	expect_shown(t, gui, 4, 0)
}

// area_button is the middle of the X on the map.
func (tester *editor_tester) area_button() (f32.Point, bool) {
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	bounds, ok := tester.gui.view.area_button_bounds(gtx)
	middle := bounds.Min.Add(bounds.Max).Div(2)
	left := tester.gui.panels.dock_size(&tester.gui.panels.left)
	return f32.Pt(float32(left+middle.X), float32(toolbar_height_dp+middle.Y)), ok
}

func TestClearingTheAreaFromTheMap(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	camera := &gui.view.camera
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	whole := image.Rect(0, 0, int(camera.width), int(camera.height))

	// Just after searching, the outline is at the edges of the map.
	bounds, ok := gui.view.area_button_bounds(gtx)
	if !ok || !bounds.In(whole) || bounds.Overlaps(gui.view.map_buttons_bounds(gtx)) {
		t.Errorf("the button is at %v", bounds)
	}
	// With room for it, it's on the corner.
	camera.zoom = 16
	bounds, ok = gui.view.area_button_bounds(gtx)
	_, top, right, _ := gui.view.area_edges()
	middle := bounds.Min.Add(bounds.Max).Div(2)
	if !ok || !close_to(float64(middle.X), right, 1) || !close_to(float64(middle.Y), top, 1) {
		t.Errorf("the button is at %v, but the corner is at %v, %v", middle, right, top)
	}
	// A small outline isn't covered by it.
	camera.zoom = 12
	bounds, ok = gui.view.area_button_bounds(gtx)
	left, top, right, bottom := gui.view.area_edges()
	outline := image.Rect(int(left)+1, int(top)+1, int(right), int(bottom))
	if !ok || bounds.Overlaps(outline) || bounds.Min.X > outline.Max.X+2 {
		t.Errorf("the button is at %v, and the outline is at %v", bounds, outline)
	}
	// There is no other button for it, so it stays inside the map wherever that is.
	for _, example := range []struct{ lat, lon, zoom float64 }{
		{40, 10, 19}, {40, 12, 16}, {40, 8, 16}, {42, 10, 16}, {38, 10, 16}, {38, 8, 24},
	} {
		camera.center = world_from_lat_lon(example.lat, example.lon)
		camera.zoom = example.zoom
		bounds, ok := gui.view.area_button_bounds(gtx)
		if !ok || !bounds.In(whole) || bounds.Overlaps(gui.view.map_buttons_bounds(gtx)) {
			t.Errorf("from %+v, the button is at %v", example, bounds)
		}
	}
	camera.zoom = 16

	// It works with any tool, and the map underneath doesn't notice.
	camera.center = world_from_lat_lon(40, 10)
	gui.set_tool(tool_select)
	tester.frame()
	tester.frame()
	before := gui.view.camera
	position, _ := tester.area_button()
	tester.click(position.X, position.Y)
	tester.wait(t)
	if want := (day{2026, time.December, 5}).times(time.UTC); gui.is_here() || gui.times != want || gui.view.camera != before {
		t.Errorf("showing %s", describe_shown(gui))
	}
	if _, ok := tester.area_button(); ok {
		t.Error("the button is still there")
	}
	tester.press_back(t)
	if !gui.is_every_day_here() {
		t.Error("it can't be gone back from")
	}
}

func TestClearingTheAreaKeepsTheSelection(t *testing.T) {
	first := (day{2026, time.December, 1}).times(time.UTC)
	tester := here_tester(t)
	gui := tester.gui
	camera := gui.view.camera
	tester.click_track(2)
	if gui.selection.count(false) != 2 {
		t.Fatalf("%d points are selected", gui.selection.count(false))
	}
	tester.click_clear_area()
	tester.wait(t)
	expect_shown(t, gui, 4, 0)
	if gui.times != first || gui.is_here() || gui.view.camera != camera {
		t.Errorf("showing %s, or the map moved", describe_shown(gui))
	}
	// The whole track is selected, including the parts outside the area.
	if got := gui.selected_tracks(); gui.selection.count(false) != 4 || !reflect.DeepEqual(got, []int{0}) || gui.found.latest != 0 {
		t.Errorf("%d points and the tracks %v are selected", gui.selection.count(false), got)
	}
	tester.press_back(t)
	if got := gui.selected_tracks(); !gui.is_every_day_here() || !reflect.DeepEqual(got, []int{2}) {
		t.Errorf("after going back, the tracks %v are selected", got)
	}

	// Single points stay as they are.
	tester.select_times(t, "phone", december(1, 9, 4))
	gui.clear_area()
	tester.wait(t)
	if point, ok := gui.selection.only_point(); gui.times != first || !ok || point.time != december(1, 9, 4).UnixMilli() {
		t.Errorf("showing %s, with %v selected", describe_shown(gui), gui.selection.points)
	}
	tester.press_back(t)

	// Growing also happens after choosing a day.
	gui.show_day(day{2026, time.December, 1})
	gui.select_track(2, false)
	gui.clear_area()
	tester.wait(t)
	if gui.times != first || gui.selection.count(false) != 4 {
		t.Errorf("showing %s, with %d points selected", describe_shown(gui), gui.selection.count(false))
	}
	tester.press_back(t)

	// Selecting something else while it loads is respected.
	gui.select_track(2, false)
	gui.clear_area()
	gui.deselect()
	tester.wait(t)
	if len(gui.selection.points) != 0 {
		t.Errorf("%v are selected again", gui.selection.points)
	}
}

func TestClearingTheAreaWithSeveralDaysSelected(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	first, last := day{2026, time.December, 1}.times(time.UTC), day{2026, time.December, 5}.times(time.UTC)
	gui.select_track(1, false)
	gui.select_track(2, true)
	for _, example := range []struct {
		limit  int
		latest int
		want   time_range
	}{
		// There are 8 points from the first day until the last.
		{8, 2, time_range{first.start, last.end}},
		{7, 2, first},
		{7, 1, last},
		// Without a track that was clicked, the latest selected point decides.
		{7, -1, last},
	} {
		gui.found.latest = example.latest
		if got := gui.days_of_selection(example.limit); got != example.want {
			t.Errorf("a limit of %d with track %d shows %s", example.limit, example.latest, describe_times(got, time.UTC))
		}
	}
	gui.clear_area()
	tester.wait(t)
	// One point of the 5th, and everything from the 1st.
	expect_shown(t, gui, 6, 2)
	if gui.selection.count(false) != 5 || len(gui.selected_tracks()) != 2 {
		t.Errorf("%d points and the tracks %v are selected", gui.selection.count(false), gui.selected_tracks())
	}
}

func TestDaysDuringWhenWasIHere(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	listed := func() map[int]int {
		tester.frame()
		totals := make(map[int]int)
		for _, row := range gui.days.rows {
			totals[row.day.date] = row.total
		}
		return totals
	}
	// The 3rd was somewhere else, and only half of the 1st was here.
	if got := listed(); !reflect.DeepEqual(got, map[int]int{1: 2, 5: 3}) {
		t.Errorf("the days are %v", got)
	}
	expect := func(name string, date int, phone int, tablet int) {
		t.Helper()
		tester.frame()
		if want := (day{2026, time.December, date}).times(time.UTC); gui.times != want || !gui.is_here() {
			t.Errorf("%s: showing %s", name, describe_shown(gui))
		}
		expect_shown(t, gui, phone, tablet)
	}
	everything := gui.times
	camera := gui.view.camera
	// The first row is for every day.
	first_row := float32(test_day_buttons_y + pinned_row_dp/2 + day_row_dp/2)
	tester.click(100, first_row+2*day_row_dp)
	expect("the last row", 1, 2, 0)
	if len(gui.found.rows) != 1 || gui.view.camera != camera {
		t.Errorf("%d tracks are listed, or the map moved", len(gui.found.rows))
	}
	if got := listed(); len(got) != 2 {
		t.Errorf("after choosing one, the days are %v", got)
	}
	tester.click(test_next_x, test_day_buttons_y)
	expect("next", 5, 1, 2)
	tester.click(test_next_x, test_day_buttons_y)
	expect("after the last", 5, 1, 2)
	gui.show_previous_day()
	expect("previous", 1, 2, 0)
	tester.click(100, first_row)
	if gui.times != everything {
		t.Errorf("every day is %s", describe_shown(gui))
	}
	gui.show_previous_day()
	expect("previous from every day", 5, 1, 2)

	// Erasing everything from a day removes it.
	gui.choose_times(everything)
	gui.select_track(2, false)
	gui.change_selected(true)
	if got := listed(); !reflect.DeepEqual(got, map[int]int{5: 3}) {
		t.Errorf("after erasing, the days are %v", got)
	}
	gui.undo()
	gui.devices[0].is_visible = false
	gui.refresh_shown()
	if got := listed(); !reflect.DeepEqual(got, map[int]int{5: 2}) {
		t.Errorf("with the phone hidden, the days are %v", got)
	}
}

func TestEveryRangeHasTracks(t *testing.T) {
	tester := leaving_tester(t)
	gui := tester.gui
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	// The phone never stopped, and the tablet was only there for a moment.
	if len(gui.found.rows) != 2 {
		t.Fatalf("%d tracks are listed, want 2", len(gui.found.rows))
	}
	phone := slices.IndexFunc(gui.found.tracks, func(value found_track) bool { return value.device_id == "phone" })
	gui.select_track(phone, false)
	if gui.selection.count(false) != 8 || !gui.selection.is_one_segment {
		t.Errorf("%d points are selected", gui.selection.count(false))
	}

	// Unticking works for days too, and lasts while the track is in the range.
	gui.found.tracks[phone].is_hidden = true
	gui.refresh_shown()
	expect_shown(t, gui, 0, 1)
	gui.show_times(time_range{december(1, 9, 0).UnixMilli(), december(3, 0, 0).UnixMilli()}, map_stays)
	tester.wait(t)
	expect_shown(t, gui, 1, 1)
	gui.load_day(day{2026, time.December, 2})
	tester.wait(t)
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	expect_shown(t, gui, 8, 1)
}

func TestNothingHereIsAnEmptyResult(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.clear_area()
	tester.wait(t)
	before := gui.times
	window := gui.timeline.window
	gui.view.camera.center = world_from_lat_lon(-30, 100)
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	expect_shown(t, gui, 0, 0)
	if gui.problem != "" || !gui.is_here() || gui.view.searched_area == nil {
		t.Errorf("the problem is %q, or there is no outline", gui.problem)
	}
	if len(gui.found.rows) != 0 || len(gui.days.rows) != 0 {
		t.Errorf("%d tracks and %d days are listed", len(gui.found.rows), len(gui.days.rows))
	}
	if gui.times != before || gui.timeline.window != window {
		t.Errorf("the range changed to %s", describe_shown(gui))
	}
	// None of these have anywhere to go.
	gui.show_previous_day()
	gui.show_next_day()
	gui.step_track(-1)
	gui.step_track(1)
	tester.frame()

	// Searching somewhere else works as usual, and so do the X and Back.
	gui.view.camera.center = world_from_lat_lon(40, 10)
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	expect_shown(t, gui, 3, 2)
	tester.press_back(t)
	expect_shown(t, gui, 0, 0)
	if !gui.is_every_day_here() {
		t.Error("going back to an empty area changed its range")
	}
	gui.clear_area()
	tester.wait(t)
	if gui.times != before || gui.is_here() {
		t.Errorf("after clearing the area, showing %s", describe_shown(gui))
	}
	expect_shown(t, gui, 1, 2)
}

func TestAreasAcrossThe180thMeridian(t *testing.T) {
	for _, example := range []struct {
		west, east float64
		want       [][2]float64
	}{
		{-10, 10, [][2]float64{{-10, 10}}},
		{170, 190, [][2]float64{{170, 180}, {-180, -170}}},
		{-190, -170, [][2]float64{{170, 180}, {-180, -170}}},
		{185, 190, [][2]float64{{-175, -170}}},
		{-400, 400, [][2]float64{{-180, 180}}},
	} {
		var got [][2]float64
		for _, part := range (area{west: example.west, east: example.east}).split() {
			got = append(got, [2]float64{part.west, part.east})
		}
		if !reflect.DeepEqual(got, example.want) {
			t.Errorf("%v to %v became %v", example.west, example.east, got)
		}
	}

	tester := new_editor_tester(t)
	tester.gui.open(database_with_places(t, []placed_point{
		{"phone", december(1, 9, 0), 0, 179.9999},
		{"phone", december(1, 9, 1), 0, -179.9999},
		{"phone", december(1, 9, 2), 0, 179.9998},
	}))
	tester.wait(t)
	tester.gui.view.camera.center = world_from_lat_lon(0, 180)
	tester.gui.view.camera.zoom = 17
	tester.frame()
	tester.gui.when_was_i_here()
	tester.wait(t)
	expect_shown(t, tester.gui, 3, 0)
	if len(tester.gui.found.tracks) != 1 {
		t.Errorf("there are %d visits, want 1", len(tester.gui.found.tracks))
	}
}

func TestSelectingAPoint(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	x, y := gui.view.camera.screen_from_lat_lon(40.0002, 10)
	map_left := float32(gui.panels.dock_size(&gui.panels.left))
	tester.click(map_left+float32(x), toolbar_height_dp+float32(y))
	point, ok := gui.selection.only_point()
	if !ok || point.time != december(1, 9, 4).UnixMilli() {
		t.Fatalf("selected %+v", point)
	}
	details := point_details(point, time.UTC)
	want := []detail{
		{"Device", "phone"}, {"Time", "2026-12-01 Tue 09:04:00.000"}, {"Unix time", "1796115840000"},
		{"Latitude", "40.0002000"}, {"Longitude", "10.0000000"}, {"Elevation", "120.5 m"},
		{"Accuracy", "5.0 m"}, {"Satellites", "9"}, {"Provider", "gps"},
	}
	if !reflect.DeepEqual(details, want) {
		t.Errorf("the details are %v", details)
	}

	// Hiding the point deselects it.
	gui.devices[0].is_visible = false
	gui.refresh_shown()
	if len(gui.selection.points) != 0 {
		t.Error("a hidden point is still selected")
	}
}

func TestSelectingAHomepoint(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	if len(gui.view.homepoints) != 2 || gui.view.homepoints[0].name != "home" {
		t.Fatalf("the homepoints are %+v", gui.view.homepoints)
	}
	gui.view.camera.go_to(41, 11)
	tester.frame()
	camera := &gui.view.camera
	gui.click_map(camera.width/2, camera.height/2, false)
	home, ok := gui.selected_homepoint()
	if !ok || home.name != "home" {
		t.Fatalf("selected %+v", home)
	}
	if details := homepoint_details(home); details[0].value != "41.0000000" || prune_level_names[home.prune_level] != "Keep all, no sleep" {
		t.Errorf("the details are %v", details)
	}
	gui.view.hide_homepoints = true
	gui.click_map(camera.width/2, camera.height/2, false)
	if _, ok := gui.selected_homepoint(); ok {
		t.Error("selected a hidden homepoint")
	}
}

func TestHomepointsAreSelectedBeforePoints(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	// There are points in both of these places. The second is at the edge of the
	// homepoint's icon.
	for _, lat := range []float64{40, 40.0001} {
		x, y := gui.view.camera.screen_from_lat_lon(lat, 10)
		gui.view.hide_homepoints = false
		gui.click_map(x, y, false)
		if home, ok := gui.selected_homepoint(); !ok || home.name != "Work" || len(gui.selection.points) != 0 {
			t.Errorf("clicking %v selected %+v and %v", lat, home, gui.selection.points)
		}
		gui.view.hide_homepoints = true
		gui.click_map(x, y, false)
		if _, ok := gui.selected_homepoint(); ok || len(gui.selection.points) != 1 {
			t.Errorf("clicking %v with homepoints hidden didn't select the point", lat)
		}
	}
}

func TestIsolateSegment(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.show_times(time_range{december(1, 9, 0).UnixMilli(), december(1, 9, 1).UnixMilli()}, map_stays)
	point := gui.shown[0].points[0]
	start, end, ok := gui.view.tracks.find_segment(point)
	if !ok || start != point.time || end != point.time {
		t.Fatalf("the segment is %d to %d", start, end)
	}
	gui.source.open_trip(gui.current.path, point.device_id, start, end, time_edits{})
	tester.wait(t)
	expect_shown(t, gui, 4, 0)
}

func TestHomepointCircleIsTheRightSize(t *testing.T) {
	camera := test_camera()
	for _, lat := range []float64{0, 34, 60, -45} {
		camera.center = world_from_lat_lon(lat, 10)
		// 100 meters north of the center.
		_, y := camera.screen_from_lat_lon(lat+100/(earth_circumference/360), 10)
		_, middle := camera.screen_from_lat_lon(lat, 10)
		if pixels := 100 / camera.meters_per_pixel(lat); !close_to(middle-y, pixels, pixels/100) {
			t.Errorf("at latitude %v, 100 m is %v pixels, but measures %v", lat, pixels, middle-y)
		}
	}
}

func TestTrackStats(t *testing.T) {
	points := []trkpt{
		{time: 0, lat: 0, lon: 0},
		{time: 60_000, lat: 0, lon: 0.01},
		// A pause of ten minutes, while moving a long way.
		{time: 660_000, lat: 0, lon: 5},
		{time: 720_000, lat: 0, lon: 5.01},
	}
	stats := measure_track(points, nil)
	if !close_to(stats.distance, 2*1111.95, 1) {
		t.Errorf("the distance is %v", stats.distance)
	}
	if stats.moving != 2*time.Minute || stats.paused != 10*time.Minute {
		t.Errorf("moving for %v and paused for %v", stats.moving, stats.paused)
	}
	if !close_to(stats.speed(), 2*1111.95/120, 0.1) {
		t.Errorf("the speed is %v", stats.speed())
	}
}

func TestSteppingScrollsTheVisits(t *testing.T) {
	var points []placed_point
	for date := 1; date <= 15; date++ {
		points = append(points, placed_point{"phone", december(date, 9, 0), 40.0001, 10}, placed_point{"phone", december(date, 12, 0), 40.0001, 10})
	}
	tester := new_editor_tester(t)
	gui := tester.gui
	gui.open(database_with_places(t, points))
	tester.wait(t)
	gui.view.camera.center = world_from_lat_lon(40, 10)
	gui.view.camera.zoom = 17
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	list := &gui.found.list
	expect_visible := func(row int) {
		t.Helper()
		tester.frame()
		tester.frame()
		top := row*track_row_dp - (list.Position.First*track_row_dp + list.Position.Offset)
		if top < 0 || top+track_row_dp > list.view_height {
			t.Errorf("row %d is at %d, in a list %d high", row, top, list.view_height)
		}
	}
	for row := range 30 {
		gui.step_track(-1)
		if got := gui.selected_tracks(); !reflect.DeepEqual(got, []int{row}) {
			t.Fatalf("%v are selected, want %d", got, row)
		}
		expect_visible(row)
	}
	for row := 28; row >= 0; row-- {
		gui.step_track(1)
		expect_visible(row)
	}
}

func TestTheTrackShortcutsFollowTheList(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.handle_shortcuts = true
	tester.frame()
	gui.select_track(1, false)
	for _, example := range []struct {
		name key.Name
		want int
	}{{"[", 0}, {"]", 1}, {"]", 2}, {"[", 1}} {
		tester.router.Queue(key.Event{Name: example.name, Modifiers: key.ModShortcut, State: key.Press})
		tester.frame()
		if got := gui.selected_tracks(); !reflect.DeepEqual(got, []int{example.want}) {
			t.Errorf("%s selected %v, want %d", example.name, got, example.want)
		}
	}
}

func TestTheDayShortcutsFollowTheList(t *testing.T) {
	tester := new_editor_tester(t)
	gui := tester.gui
	gui.open(database_with_places(t, []placed_point{
		{"phone", december(1, 9, 0), 40, 10}, {"phone", december(3, 9, 0), 40, 10}, {"phone", december(5, 9, 0), 40, 10},
	}))
	tester.wait(t)
	gui.handle_shortcuts = true
	tester.frame()
	gui.load_day(day{2026, time.December, 3})
	tester.wait(t)
	for _, example := range []struct {
		name key.Name
		want int
	}{{"[", 5}, {"]", 3}, {"]", 1}} {
		tester.router.Queue(key.Event{Name: example.name, Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
		tester.frame()
		tester.wait(t)
		if want := (day{2026, time.December, example.want}).times(time.UTC); gui.times != want {
			t.Errorf("%s showed %s, want the %dth", example.name, describe_shown(gui), example.want)
		}
	}
}

func TestSteppingScrollsTheDays(t *testing.T) {
	var points []placed_point
	for date := 1; date <= 30; date++ {
		points = append(points, placed_point{"phone", december(date, 9, 0), 40.0001, 10})
	}
	for _, is_here := range []bool{false, true} {
		tester := new_editor_tester(t)
		gui := tester.gui
		gui.open(database_with_places(t, points))
		tester.wait(t)
		// The first row is for every day, during "When was I here".
		first := 0
		if is_here {
			first = 1
			gui.view.camera.center = world_from_lat_lon(40, 10)
			gui.view.camera.zoom = 17
			tester.frame()
			gui.when_was_i_here()
			tester.wait(t)
		}
		gui.show_day(day{2026, time.December, 30})
		tester.wait(t)
		list := &gui.days.list
		step := func(x float32, date int) {
			t.Helper()
			tester.click(x, test_day_buttons_y)
			tester.wait(t)
			if want := (day{2026, time.December, date}).times(time.UTC); gui.times != want {
				t.Fatalf("showing %s, want December %d", describe_shown(gui), date)
			}
			row := 30 - date + first
			top := row*day_row_dp - (list.Position.First*day_row_dp + list.Position.Offset)
			if top < 0 || top+day_row_dp > list.view_height {
				t.Errorf("here is %v: December %d is at %d, in a list %d high", is_here, date, top, list.view_height)
			}
		}
		for date := 29; date >= 1; date-- {
			step(test_previous_x, date)
		}
		for date := 2; date <= 30; date++ {
			step(test_next_x, date)
		}
		// Choosing from the list leaves it where it is.
		list.Position.First, list.Position.Offset = 5, 3
		gui.click_day(day{2026, time.December, 24}, false)
		tester.wait(t)
		if list.Position.First != 5 || list.Position.Offset != 3 {
			t.Errorf("clicking a day scrolled to %d", list.Position.First)
		}
	}
}
