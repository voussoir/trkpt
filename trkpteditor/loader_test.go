package main

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func must_location(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return location
}

// A test_point only has the columns that matter to these tests.
type test_point struct {
	device_id string
	time      time.Time
	accuracy  any
	deleted   int
}

func database_with_points(t *testing.T, points []test_point) string {
	t.Helper()
	path := create_test_database(t, "trkpt_test.db", "3")
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	for _, point := range points {
		must_exec(t, connection,
			"INSERT INTO trkpt(device_id, time, lat, lon, accuracy, deleted) VALUES(?, ?, 10, 20, ?, ?)",
			point.device_id, point.time.UnixMilli(), point.accuracy, point.deleted,
		)
	}
	return path
}

func wait_for_result(t *testing.T, source *loader) *load_result {
	t.Helper()
	var result *load_result
	wait_until(t, "the database", func() bool {
		result = source.take_result()
		return result != nil
	})
	if source.is_loading() {
		t.Error("still loading after a result")
	}
	return result
}

func load_latest(t *testing.T, path string, now time.Time) (*day_view, error) {
	t.Helper()
	source := new_loader(now.Location(), func() {})
	source.now = func() time.Time { return now }
	source.open_latest(path)
	result := wait_for_result(t, source)
	return result.view, result.err
}

func TestOpensTodayIfItHasPoints(t *testing.T) {
	location := must_location(t, "America/Los_Angeles")
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2026, 12, 14, 9, 0, 0, 0, location), 5, 0},
		{"phone", time.Date(2026, 12, 15, 0, 0, 0, 0, location), 5, 0},
		{"tablet", time.Date(2026, 12, 15, 23, 59, 59, 0, location), 5, 0},
		{"phone", time.Date(2026, 12, 16, 0, 0, 0, 0, location), 5, 0},
	})
	view, err := load_latest(t, path, time.Date(2026, 12, 15, 12, 0, 0, 0, location))
	if err != nil {
		t.Fatal(err)
	}
	if view.day != (day{2026, time.December, 15}) {
		t.Errorf("opened %v", view.day)
	}
	if len(view.tracks) != 2 || len(view.tracks[0].points) != 1 || len(view.tracks[1].points) != 1 {
		t.Errorf("midnight was handled wrongly: %+v", view.tracks)
	}
	if !view.has_previous || view.previous_day != (day{2026, time.December, 14}) {
		t.Errorf("the previous day is %v, %v", view.previous_day, view.has_previous)
	}
	if !view.has_next || view.next_day != (day{2026, time.December, 16}) {
		t.Errorf("the next day is %v, %v", view.next_day, view.has_next)
	}
}

func TestOpensLatestVisibleDayIfTodayIsEmpty(t *testing.T) {
	location := must_location(t, "America/Los_Angeles")
	path := database_with_points(t, []test_point{
		{"a", time.Date(2026, 11, 2, 9, 0, 0, 0, location), 5, 0},
		{"b", time.Date(2026, 11, 5, 9, 0, 0, 0, location), 30, 0},
		// None of these are visible.
		{"a", time.Date(2026, 11, 6, 9, 0, 0, 0, location), 30.5, 0},
		{"a", time.Date(2026, 11, 7, 9, 0, 0, 0, location), 5, 1},
		{"a", time.Date(2026, 11, 8, 9, 0, 0, 0, location), nil, 0},
	})
	view, err := load_latest(t, path, time.Date(2026, 12, 15, 12, 0, 0, 0, location))
	if err != nil {
		t.Fatal(err)
	}
	if view.day != (day{2026, time.November, 5}) {
		t.Errorf("opened %v", view.day)
	}
	if view.has_next {
		t.Errorf("found a next day, %v, with no visible points", view.next_day)
	}
	if view.previous_day != (day{2026, time.November, 2}) {
		t.Errorf("the previous day is %v", view.previous_day)
	}
	// "b" keeps the second color even though "a" has no points that day.
	if len(view.tracks) != 1 || view.tracks[0].device_index != 1 {
		t.Errorf("the tracks are %+v", view.tracks)
	}
}

func TestOpensPointsFromTheFuture(t *testing.T) {
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2099, 1, 1, 9, 0, 0, 0, time.UTC), 5, 0},
	})
	view, err := load_latest(t, path, time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if view.day != (day{2099, time.January, 1}) {
		t.Errorf("opened %v", view.day)
	}
}

func TestOpeningAnEmptyDatabaseExplainsWhy(t *testing.T) {
	path := database_with_points(t, nil)
	_, err := load_latest(t, path, time.Now().UTC())
	if !errors.Is(err, err_no_points) {
		t.Errorf("the error was %v", err)
	}
}

func TestDaysFollowDaylightSavingTime(t *testing.T) {
	location := must_location(t, "America/Los_Angeles")
	for _, example := range []struct {
		day   day
		hours int64
	}{
		{day{2026, time.March, 8}, 23},
		{day{2026, time.June, 1}, 24},
		{day{2026, time.November, 1}, 25},
		{day{2026, time.December, 31}, 24},
	} {
		start, end := example.day.time_range(location)
		if hours := (end - start) / 3600000; hours != example.hours {
			t.Errorf("%v is %d hours long, want %d", example.day, hours, example.hours)
		}
		if day_from_milliseconds(start, location) != example.day || day_from_milliseconds(end-1, location) != example.day {
			t.Errorf("the ends of %v are on other days", example.day)
		}
	}
}

func TestDeviceIDs(t *testing.T) {
	now := time.Now()
	path := database_with_points(t, []test_point{
		{"b", now, 5, 0}, {"a", now, 5, 0}, {"b", now.Add(time.Second), 5, 0}, {"", now, 5, 0}, {"日本", now, 5, 0},
	})
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	found, err := select_device_ids(t.Context(), connection)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"", "a", "b", "日本"}; !reflect.DeepEqual(found, want) {
		t.Errorf("found %q, want %q", found, want)
	}
}

// Reading by day must not slow down as the database grows.
func TestDayQueriesUseTheIndex(t *testing.T) {
	connection := open_test_database(t)
	for _, query := range []string{
		"SELECT id FROM trkpt WHERE device_id = 'a' AND time >= 1 AND time < 2 AND accuracy <= 30 AND deleted = 0 ORDER BY time ASC",
		"SELECT time FROM trkpt WHERE device_id = 'a' AND time < 2 AND accuracy <= 30 AND deleted = 0 ORDER BY time DESC LIMIT 1",
		"SELECT device_id FROM trkpt WHERE device_id > 'a' ORDER BY device_id ASC LIMIT 1",
	} {
		var id, parent, unused int
		var detail string
		err := connection.QueryRow("EXPLAIN QUERY PLAN "+query).Scan(&id, &parent, &unused, &detail)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(detail, "SEARCH trkpt USING") {
			t.Errorf("%s\n%s", query, detail)
		}
	}
}

func TestOnlyTheNewestLoadIsReported(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	path := database_with_points(t, []test_point{{"phone", now, 5, 0}})
	source := new_loader(time.UTC, func() {})

	begun := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	source.start(path, func(context.Context, *sql.DB, []string) (day, error) {
		defer close(finished)
		close(begun)
		<-release
		return day{2000, time.January, 1}, nil
	})
	// Otherwise the first load could be abandoned before it gets this far.
	<-begun
	source.open_day(path, day{2026, time.December, 15})
	result := wait_for_result(t, source)
	if result.err != nil || result.view.day.year != 2026 {
		t.Fatalf("the result was %+v", result)
	}

	close(release)
	<-finished
	time.Sleep(50 * time.Millisecond)
	if late := source.take_result(); late != nil {
		t.Errorf("the abandoned load was reported: %+v", late)
	}
}
