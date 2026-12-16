package main

import (
	"database/sql"
	"reflect"
	"testing"
)

// load_everything returns all of the phone's points and the homepoints.
func load_everything(t *testing.T, path string) ([]trkpt, []homepoint) {
	t.Helper()
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	points, err := select_trkpts_between(t.Context(), connection, "phone", 0, 1<<42, default_max_accuracy)
	if err != nil {
		t.Fatal(err)
	}
	homes, err := select_homepoints(t.Context(), connection)
	if err != nil {
		t.Fatal(err)
	}
	return points, homes
}

func save_log(t *testing.T, log *edit_log, path string) {
	t.Helper()
	result := save_changes(path, log.unsaved(), false)
	if result.err != nil || result.conflicts.count() > 0 {
		t.Fatalf("the error is %v, with %d conflicts", result.err, result.conflicts.count())
	}
	log.mark_saved(result.written, result.new_points)
	if log.unsaved_count() != 0 {
		t.Fatalf("%d changes are left", log.unsaved_count())
	}
}

func TestEveryKindOfEditCanBeSavedAndUndone(t *testing.T) {
	path := visited_database(t)
	before_points, before_homes := load_everything(t, path)
	log := new_edit_log()

	moved := before_points[0]
	moved.lat, moved.lon, moved.ele = 12.5, -30.25, sql.NullFloat64{Float64: 7.5, Valid: true}
	log.add(edit_step{points: []point_edit{{before: before_points[0], after: moved}}})
	log.add(set_deleted(before_points[1:2], true))
	added := trkpt{
		device_id: "phone", time: before_points[0].time + 1000, lat: 1, lon: 2, accuracy: 3,
		provider: sql.NullString{String: "interpolated", Valid: true}, sat: sql.NullInt64{Int64: 0, Valid: true},
	}
	log.add(log.new_point(added))
	renamed := before_homes[0]
	renamed.name = "renamed"
	created := homepoint{id: 99, lat: 1, lon: 2, radius: 3, name: "created", prune_level: 2}
	log.add(edit_step{homes: []home_edit{
		{before: &before_homes[0], after: &renamed}, {before: &before_homes[1]}, {after: &created},
	}})
	if log.unsaved_count() != 6 {
		t.Errorf("there are %d changes, want 6", log.unsaved_count())
	}

	save_log(t, log, path)
	points, homes := load_everything(t, path)
	if len(points) != len(before_points)+1 || points[0] != moved || points[2].deleted != 1 {
		t.Errorf("the points are %+v", points)
	}
	added.id = points[1].id
	if points[1] != added {
		t.Errorf("the new point is %+v, want %+v", points[1], added)
	}
	if !reflect.DeepEqual(homes, []homepoint{created, renamed}) {
		t.Errorf("the homepoints are %+v", homes)
	}

	for {
		if _, ok := log.undo(); !ok {
			break
		}
	}
	save_log(t, log, path)
	points, homes = load_everything(t, path)
	// The new point stays in the database, but is erased.
	added.deleted = 1
	if points[1] != added {
		t.Errorf("after undoing, the new point is %+v", points[1])
	}
	remaining := append([]trkpt{points[0]}, points[2:]...)
	if !reflect.DeepEqual(remaining, before_points) || !reflect.DeepEqual(homes, before_homes) {
		t.Errorf("after undoing, the points are %+v\nand the homepoints are %+v", remaining, homes)
	}
}

func TestAddedPointsAreMergedOnce(t *testing.T) {
	log := new_edit_log()
	points := []trkpt{{id: 1, device_id: "phone", time: 10}, {id: 2, device_id: "phone", time: 20}}
	log.add(log.new_point(trkpt{device_id: "phone", time: 15}))
	log.add(log.new_point(trkpt{device_id: "phone", time: 25}))
	log.add(log.new_point(trkpt{device_id: "tablet", time: 16}))

	times := func(points []trkpt) []int64 {
		var found []int64
		for _, point := range points {
			found = append(found, point.time)
		}
		return found
	}
	merged := with_added(points, log.added_points("phone"))
	if got := times(merged); !reflect.DeepEqual(got, []int64{10, 15, 20, 25}) {
		t.Errorf("the times are %v", got)
	}
	// After saving and loading again, the point is in both places.
	loaded := []trkpt{points[0], {id: 3, device_id: "phone", time: 15}, points[1]}
	if got := times(with_added(loaded, log.added_points("phone"))); !reflect.DeepEqual(got, []int64{10, 15, 20, 25}) {
		t.Errorf("after loading again, the times are %v", got)
	}
	log.undo()
	log.undo()
	remaining, erased := log.split(merged)
	if !reflect.DeepEqual(times(remaining), []int64{10, 15, 20}) || !reflect.DeepEqual(times(erased), []int64{25}) {
		t.Errorf("after undoing, %v remain and %v are erased", times(remaining), times(erased))
	}
}

func TestForgettingWhatWasSaved(t *testing.T) {
	log := new_edit_log()
	saved, unsaved := trkpt{id: 1, time: 1}, trkpt{id: 2, time: 2}
	log.add(set_deleted([]trkpt{saved}, true))
	log.mark_saved(log.unsaved(), nil)
	log.add(set_deleted([]trkpt{unsaved}, true))
	log.forget_saved()
	if log.is_deleted(&saved) || !log.is_deleted(&unsaved) || log.unsaved_count() != 1 {
		t.Errorf("there are %d changes", log.unsaved_count())
	}
}
