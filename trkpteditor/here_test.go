package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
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
		t.Errorf("showing %s", gui.describe_view())
	}
	if gui.view.searched_area == nil || !gui.panels.is_visible(panel_visits) {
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

	gui.show_visit_alone(0)
	expect_shown(t, gui, 0, 2)
	gui.show_visit_alone(0)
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

func TestWholeTripAndBack(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.show_visit_alone(2)
	expect_shown(t, gui, 2, 0)
	gui.show_whole_trip()
	tester.wait(t)
	// This adds the points before and after, which are outside the area.
	expect_shown(t, gui, 4, 0)
	if gui.is_here() || gui.view.searched_area != nil {
		t.Error("the whole trip is still limited to the area")
	}
	if len(gui.visits.visits) != 3 {
		t.Error("the visits were forgotten")
	}

	gui.show_visit_alone(0)
	tester.wait(t)
	expect_shown(t, gui, 0, 2)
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
	map_left := float32(gui.panels.dock_width(&gui.panels.left))
	tester.click(map_left+float32(x), toolbar_height_dp+float32(y))
	point := gui.view.selected_point
	if point == nil || point.time != december(1, 9, 4).UnixMilli() {
		t.Fatalf("selected %+v", point)
	}
	details := point_details(*point, time.UTC)
	want := []detail{
		{"Device", "phone"}, {"Time", "Tue 1 Dec 2026 09:04:00.000"}, {"Unix time", "1796115840000"},
		{"Latitude", "40.0002000"}, {"Longitude", "10.0000000"}, {"Elevation", "120.5 m"},
		{"Accuracy", "5.0 m"}, {"Satellites", "9"}, {"Provider", "gps"},
	}
	if !reflect.DeepEqual(details, want) {
		t.Errorf("the details are %v", details)
	}

	// Hiding the point deselects it.
	gui.devices[0].is_visible = false
	gui.refresh_shown()
	if gui.view.selected_point != nil {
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
	gui.click_map(camera.width/2, camera.height/2)
	home, ok := gui.selected_homepoint()
	if !ok || home.name != "home" {
		t.Fatalf("selected %+v", home)
	}
	if details := homepoint_details(home); details[4].value != "Keep all, no sleep" {
		t.Errorf("the details are %v", details)
	}
	gui.view.hide_homepoints = true
	gui.click_map(camera.width/2, camera.height/2)
	if _, ok := gui.selected_homepoint(); ok {
		t.Error("selected a hidden homepoint")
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
	gui.source.open_trip(gui.current.path, point.device_id, start, end)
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
	stats := measure_track(points)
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

func TestParseCoordinates(t *testing.T) {
	for text, want := range map[string][2]float64{
		"34.1, -117.7": {34.1, -117.7}, "34.1/-117.7": {34.1, -117.7}, " -5 10 ": {-5, 10},
	} {
		lat, lon, ok := parse_coordinates(text)
		if !ok || lat != want[0] || lon != want[1] {
			t.Errorf("%q became %v, %v, %v", text, lat, lon, ok)
		}
	}
	for _, text := range []string{"", "34.1", "1,2,3", "91,0", "0,181", "NaN,0", "here, there"} {
		if _, _, ok := parse_coordinates(text); ok {
			t.Errorf("%q was accepted", text)
		}
	}
}

func TestGoToField(t *testing.T) {
	tester := here_tester(t)
	tester.click(1000-100, toolbar_height_dp/2)
	tester.gui.go_to_field.SetText("41/11")
	tester.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	tester.frame()
	tester.frame()
	lat, lon := lat_lon_from_world(tester.gui.view.camera.center)
	if !close_to(lat, 41, 1e-6) || !close_to(lon, 11, 1e-6) {
		t.Errorf("the map went to %v, %v", lat, lon)
	}
}

func TestDescribeHere(t *testing.T) {
	tester := here_tester(t)
	if description := tester.gui.describe_view(); !strings.HasPrefix(description, "Here, Tue 1 Dec 2026") {
		t.Errorf("the description is %q", description)
	}
}
