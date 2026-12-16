package main

import (
	"reflect"
	"testing"
	"time"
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
		t.Error("the area or the list of visits is not showing")
	}

	var visits []string
	for _, value := range gui.visits.visits {
		visits = append(visits, value.device_id+time.UnixMilli(value.start_time).UTC().Format(" 2 15:04"))
	}
	if want := []string{"tablet 5 12:02", "phone 5 12:00", "phone 1 09:00"}; !reflect.DeepEqual(visits, want) {
		t.Errorf("the visits are %v, want %v", visits, want)
	}
}

func TestHidingVisits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.visits.visits[1].is_hidden = true
	gui.refresh_shown()
	expect_shown(t, gui, 2, 2)

	gui.set_all_visits_hidden(true)
	expect_shown(t, gui, 0, 0)
	gui.set_all_visits_hidden(false)
	expect_shown(t, gui, 3, 2)
}

func TestNarrowingTheTimesNarrowsTheVisits(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.show_times(time_range{december(4, 0, 0).UnixMilli(), december(6, 0, 0).UnixMilli()}, true)
	tester.wait(t)
	expect_shown(t, gui, 1, 2)
	if len(gui.visits.rows) != 2 {
		t.Errorf("%d visits are listed, want 2", len(gui.visits.rows))
	}
	if !gui.is_here() {
		t.Error("changing the times left When was I here")
	}
}

// click_visit clicks a row of the list of visits.
func (tester *editor_tester) click_visit(row int) {
	top := toolbar_height_dp + panel_title_dp + 2*pinned_row_dp + visit_header_dp
	tester.click(120, float32(top)+(float32(row)+0.5)*visit_row_dp)
}

func (gui *editor) selected_visits() []int {
	var selected []int
	for index, value := range gui.visits.visits {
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
		if got := gui.selected_visits(); !reflect.DeepEqual(got, visits) || len(gui.selection.points) != points {
			t.Errorf("%s: the visits %v and %d points are selected", name, got, len(gui.selection.points))
		}
		// Nothing is ever hidden by this.
		expect_shown(t, gui, 3, 2)
	}
	camera := gui.view.camera
	tester.click_visit(2)
	expect("the last row", 2, 2)
	tester.click_visit(0)
	expect("another", 2, 0)
	tester.click_visit(0)
	expect("the same again", 2, 0)
	if gui.view.camera != camera {
		t.Error("the map moved, but the visit was already in view")
	}

	// Previous is earlier, and the list has the latest first.
	gui.handle_menu(menu_previous_day)
	expect("previous", 1, 1)
	tester.click(test_previous_x, test_day_buttons_y)
	expect("previous again", 2, 2)
	gui.show_previous()
	expect("before the first", 2, 2)
	tester.click(test_next_x, test_day_buttons_y)
	expect("next", 1, 1)
	gui.deselect()
	gui.show_next()
	expect("continuing after unselecting", 2, 0)

	// Selecting part of a visit doesn't select the visit.
	tester.select_times(t, "phone", december(1, 9, 0))
	expect("one point", 1)
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 4))
	expect("every point", 2, 2)

	// Unticked ones are skipped, and can't be clicked.
	gui.visits.visits[1].is_hidden = true
	gui.refresh_shown()
	tester.frame()
	tester.frame()
	tester.click_visit(1)
	if got := gui.selected_visits(); !reflect.DeepEqual(got, []int{2}) {
		t.Errorf("clicking an unticked visit selected %v", got)
	}
	gui.show_next()
	if got := gui.selected_visits(); !reflect.DeepEqual(got, []int{0}) {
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
	gui.select_visit(2, false)
	expect_visible("panned away")
	if camera.zoom != 17 {
		t.Errorf("the zoom changed to %v", camera.zoom)
	}
	// It doesn't fit, so the map zooms out.
	camera.zoom = 24
	gui.select_visit(2, false)
	expect_visible("zoomed in")
	if camera.zoom > 23 {
		t.Errorf("the zoom is still %v", camera.zoom)
	}
}

func TestIsolatingAVisitAndComingBack(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	camera := gui.view.camera
	gui.visits.visits[1].is_hidden = true
	gui.refresh_shown()
	gui.select_visit(2, false)
	gui.isolate_segment()
	tester.wait(t)
	// This adds the points before and after, which are outside the area.
	expect_shown(t, gui, 4, 0)
	if gui.is_here() || gui.view.searched_area != nil || !gui.can_return_here() {
		t.Error("the segment is still limited to the area, or the visits were forgotten")
	}
	// Looking around doesn't forget the visits.
	gui.show_times(time_range{december(1, 8, 0).UnixMilli(), december(1, 9, 2).UnixMilli()}, true)
	tester.wait(t)
	expect_shown(t, gui, 2, 0)

	// The button is above the list of days.
	tester.click(120, test_day_buttons_y+pinned_row_dp)
	if !gui.is_here() || gui.view.searched_area == nil || gui.view.camera != camera || !gui.visits.visits[1].is_hidden {
		t.Error("the visits are not as they were")
	}
	expect_shown(t, gui, 2, 2)

	// Going on to a day does.
	gui.select_visit(2, false)
	gui.isolate_segment()
	tester.wait(t)
	gui.show_next_day()
	tester.wait(t)
	if gui.can_return_here() || gui.is_here() {
		t.Error("the visits were not forgotten")
	}
}

func TestLeavingWhenWasIHere(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	// Searching again still goes back to what was there at first.
	gui.handle_menu(menu_when_was_i_here)
	tester.wait(t)
	camera := gui.view.camera
	// The X is at the right of the line above the visits.
	tester.click(234, toolbar_height_dp+panel_title_dp+2*pinned_row_dp+visit_header_dp/2)
	tester.wait(t)
	if want := (day{2026, time.December, 5}).times(time.UTC); gui.times != want || gui.is_here() || gui.can_return_here() {
		t.Errorf("showing %s", describe_shown(gui))
	}
	if gui.view.searched_area != nil || gui.view.camera != camera {
		t.Error("the outline is still there, or the map moved")
	}
	expect_shown(t, gui, 1, 2)
}

func TestChoosingADayLeavesWhenWasIHere(t *testing.T) {
	tester := here_tester(t)
	tester.gui.show_day(day{2026, time.December, 3})
	tester.wait(t)
	expect_shown(t, tester.gui, 1, 0)
	if tester.gui.is_here() {
		t.Error("still limited to the area")
	}
}

func TestNoPointsHereKeepsTheView(t *testing.T) {
	tester := here_tester(t)
	before := tester.gui.current
	tester.gui.view.camera.center = world_from_lat_lon(-30, 100)
	tester.frame()
	tester.gui.when_was_i_here()
	tester.wait(t)
	if tester.gui.current != before || tester.gui.problem == "" {
		t.Errorf("the problem is %q", tester.gui.problem)
	}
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
	if len(tester.gui.visits.visits) != 1 {
		t.Errorf("there are %d visits, want 1", len(tester.gui.visits.visits))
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
	gui.show_times(time_range{december(1, 9, 0).UnixMilli(), december(1, 9, 1).UnixMilli()}, false)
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
	list := &gui.visits.list
	expect_visible := func(row int) {
		t.Helper()
		tester.frame()
		tester.frame()
		top := row*visit_row_dp - (list.Position.First*visit_row_dp + list.Position.Offset)
		if top < 0 || top+visit_row_dp > list.view_height {
			t.Errorf("row %d is at %d, in a list %d high", row, top, list.view_height)
		}
	}
	for row := range 30 {
		gui.show_previous()
		if got := gui.selected_visits(); !reflect.DeepEqual(got, []int{row}) {
			t.Fatalf("%v are selected, want %d", got, row)
		}
		expect_visible(row)
	}
	for row := 28; row >= 0; row-- {
		gui.show_next()
		expect_visible(row)
	}
}
