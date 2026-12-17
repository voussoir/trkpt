package main

import (
	"database/sql"
	"reflect"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// select_point clicks on a point.
func (tester *editor_tester) select_point(t *testing.T, lat float64, lon float64) trkpt {
	t.Helper()
	position := tester.on_map(lat, lon)
	tester.click(position.X, position.Y)
	point, ok := tester.gui.selection.only_point()
	if !ok {
		t.Fatalf("there is no point at %v, %v", lat, lon)
	}
	return point
}

type full_row struct {
	lat, lon float64
	ele      sql.NullFloat64
	deleted  int
	provider string
	accuracy float64
	sat      int
}

func read_row(t *testing.T, path string, device_id string, moment time.Time) (full_row, bool) {
	t.Helper()
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	var row full_row
	err = connection.QueryRow(
		"SELECT lat, lon, ele, deleted, coalesce(provider, ''), accuracy, coalesce(sat, 0) FROM trkpt WHERE device_id = ? AND time = ?",
		device_id, moment.UnixMilli(),
	).Scan(&row.lat, &row.lon, &row.ele, &row.deleted, &row.provider, &row.accuracy, &row.sat)
	if err == sql.ErrNoRows {
		return row, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return row, true
}

func expect_rtree(t *testing.T, path string) {
	t.Helper()
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	var points, matching int
	err = connection.QueryRow(`
		SELECT count(*), coalesce(sum(lat BETWEEN min_lat AND max_lat AND lon BETWEEN min_lon AND max_lon), 0)
		FROM trkpt LEFT JOIN trkpt_rtree ON trkpt.id = trkpt_rtree.id
	`).Scan(&points, &matching)
	if err != nil || points != matching {
		t.Errorf("%d of %d points match the R-tree, %v", matching, points, err)
	}
}

func TestDraggingAPoint(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	path := gui.current.path
	center := gui.view.camera.center

	// Dragging a point that isn't selected draws a rectangle, as a safety measure.
	from := tester.on_map(40.0002, 10)
	tester.drag(from, from.Add(f32.Pt(40, 0)))
	if gui.view.camera.center != center || gui.has_unsaved() {
		t.Fatal("a point that wasn't selected was dragged")
	}

	tester.select_point(t, 40.0002, 10)
	center = gui.view.camera.center
	from = tester.on_map(40.0002, 10)
	// Grab it slightly off center, which must not make it jump.
	tester.drag(from.Add(f32.Pt(3, 2)), from.Add(f32.Pt(20, 10)), from.Add(f32.Pt(43, 22)))
	if gui.view.camera.center != center {
		t.Error("the map moved along with the point")
	}
	point, ok := gui.selection.only_point()
	if !ok {
		t.Fatal("the point is not selected any more")
	}
	x, y := gui.view.camera.screen_from_lat_lon(point.lat, point.lon)
	want_x, want_y := gui.view.camera.screen_from_lat_lon(40.0002, 10)
	if !close_to(x, want_x+40, 0.1) || !close_to(y, want_y+20, 0.1) {
		t.Errorf("the point moved by %v, %v, want 40, 20", x-want_x, y-want_y)
	}

	moved := point
	gui.save(false, func() {})
	row, _ := read_row(t, path, "phone", december(1, 9, 4))
	if row.lat != moved.lat || row.lon != moved.lon || row.ele.Float64 != 120.5 || row.deleted != 0 {
		t.Errorf("the database has %+v", row)
	}
	expect_rtree(t, path)

	gui.undo()
	gui.save(false, func() {})
	if row, _ := read_row(t, path, "phone", december(1, 9, 4)); row.lat != 40.0002 || row.lon != 10 {
		t.Errorf("after undoing, the database has %+v", row)
	}
}

func TestDraggingCanBeCancelledAndRespectsLocks(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_point(t, 40.0002, 10)
	from := tester.on_map(40.0002, 10)
	tester.hold(pointer.Press, from)
	tester.hold(pointer.Move, from.Add(f32.Pt(50, 0)))
	if len(gui.view.preview) != 1 || len(gui.view.preview[0]) != 2 {
		t.Errorf("the preview is %v, want one line", gui.view.preview)
	}
	tester.press_key(key.NameEscape)
	tester.hold(pointer.Release, from.Add(f32.Pt(50, 0)))
	if point, ok := gui.selection.only_point(); gui.has_unsaved() || !ok || point.lon != 10 || len(gui.view.preview) != 0 {
		t.Errorf("after cancelling, the point is %+v", point)
	}

	gui.devices[0].is_locked = true
	tester.drag(from, from.Add(f32.Pt(50, 0)))
	tester.press_key(key.NameDeleteForward)
	if gui.has_unsaved() {
		t.Error("a point on a locked device was changed")
	}
}

func TestDeletingASelectedPoint(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_point(t, 40.0002, 10)
	tester.press_key(key.NameDeleteForward)
	expect_shown(t, gui, 2, 2)
	if len(gui.selection.points) != 0 {
		t.Error("the deleted point is still selected")
	}
	gui.undo()
	expect_shown(t, gui, 3, 2)
}

func TestInterpolating(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	path := gui.current.path
	tester.select_point(t, 40.0002, 10)
	tester.shift_click(tester.on_map(40.0001, 10))
	gui.handle_menu(menu_interpolate)
	expect_shown(t, gui, 4, 2)
	added, ok := gui.selection.only_point()
	if !ok || added.time != december(1, 9, 2).UnixMilli() || !close_to(added.lat, 40.00015, 1e-9) || added.id >= 0 {
		t.Fatalf("the new point is %+v", added)
	}
	if count := gui.found.tracks[2].count; count != 3 {
		t.Errorf("the visit has %d points, want 3", count)
	}

	gui.save(false, func() {})
	if gui.problem != "" || gui.has_unsaved() {
		t.Fatalf("the problem is %q", gui.problem)
	}
	row, ok := read_row(t, path, "phone", december(1, 9, 2))
	// These are the values that trkpt writes.
	want := full_row{
		lat: added.lat, lon: 10, ele: sql.NullFloat64{Float64: 120.5, Valid: true},
		provider: "interpolated", accuracy: 0, sat: 0,
	}
	if !ok || row != want {
		t.Errorf("the database has %+v, want %+v", row, want)
	}
	expect_rtree(t, path)

	// It can still be edited and undone now that it has a real ID.
	if point, ok := gui.selection.only_point(); !ok || point.id <= 0 {
		t.Errorf("the saved point still has the ID %d", point.id)
	}
	gui.undo()
	expect_shown(t, gui, 3, 2)
	gui.save(false, func() {})
	if row, ok := read_row(t, path, "phone", december(1, 9, 2)); !ok || row.deleted != 1 {
		t.Errorf("after undoing, the database has %+v", row)
	}
	gui.redo()
	gui.save(false, func() {})
	if row, _ := read_row(t, path, "phone", december(1, 9, 2)); row.deleted != 0 {
		t.Error("redoing did not bring it back")
	}

	// And it isn't there twice after being loaded again.
	gui.when_was_i_here()
	tester.wait(t)
	expect_shown(t, gui, 4, 2)
}

func TestUndoingAnUnsavedPointLeavesNothingToSave(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	if _, err := gui.interpolate(gui.shown[0].points[0], gui.shown[0].points[1]); err != nil {
		t.Fatal(err)
	}
	if gui.edits.unsaved_count() != 1 {
		t.Errorf("there are %d changes, want 1", gui.edits.unsaved_count())
	}
	gui.undo()
	if gui.has_unsaved() {
		t.Error("a point that was never saved has to be saved as deleted")
	}
	gui.redo()
	expect_shown(t, gui, 4, 2)
}

func TestInterpolatingAvoidsUsedTimes(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	path := gui.current.path
	// This point isn't accurate enough to show, so the editor doesn't know that
	// its time is used.
	change_database(t, path,
		"INSERT INTO trkpt(device_id, time, lat, lon, accuracy) VALUES('phone', ?, 1, 2, 500)", december(1, 9, 2).UnixMilli(),
	)
	added, err := gui.interpolate(gui.shown[0].points[0], gui.shown[0].points[1])
	if err != nil {
		t.Fatal(err)
	}
	gui.save(false, func() {})
	if gui.problem != "" {
		t.Fatal(gui.problem)
	}
	if row, _ := read_row(t, path, "phone", december(1, 9, 2)); row.lat != 1 {
		t.Error("the hidden point was replaced")
	}
	nearby := december(1, 9, 2).Add(time.Millisecond)
	if row, ok := read_row(t, path, "phone", nearby); !ok || row.lat != added.lat {
		t.Errorf("the new point was not saved a millisecond later")
	}
	if _, ok := gui.find_shown("phone", nearby.UnixMilli()); !ok {
		t.Error("the map still has the old time")
	}

	first := trkpt{device_id: "phone", time: 1000}
	if _, err := gui.interpolate(first, trkpt{device_id: "phone", time: 1001}); err == nil {
		t.Error("found a time between two neighboring milliseconds")
	}
}

func TestConnectingNeedsSeveralPointsFromOneDevice(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	expect_neither := func(when string) {
		t.Helper()
		for _, action := range []menu_action{menu_interpolate, menu_straighten} {
			if gui.has_action(action) {
				t.Errorf("%s: the actions are %v", when, gui.selection_actions())
			}
			gui.handle_menu(action)
		}
		if gui.has_unsaved() {
			t.Errorf("%s: something was changed", when)
		}
	}
	tester.select_point(t, 40.0002, 10)
	expect_neither("with one point")
	tablet, _ := gui.find_shown("tablet", december(5, 12, 2).UnixMilli())
	gui.select_points(map[int64]bool{tablet.id: false}, true)
	expect_neither("with two devices")
}

func TestStraightening(t *testing.T) {
	// A line to the east with points slightly off it, and one that is far away.
	path := database_with_places(t, []placed_point{
		{"phone", december(1, 9, 0), 40, 10},
		{"phone", december(1, 9, 1), 40.0001, 10.001},
		{"phone", december(1, 9, 2), 40.0009, 10.002},
		{"phone", december(1, 9, 3), 39.9999, 10.003},
		{"phone", december(1, 9, 4), 40, 10.004},
		{"phone", december(1, 9, 5), 40.0001, 10.005},
	})
	change_database(t, path, "UPDATE trkpt SET ele = 100 + (time - ?) / 6000", december(1, 9, 0).UnixMilli())
	tester := new_editor_tester(t)
	gui := tester.gui
	gui.open(path)
	tester.wait(t)
	points := gui.shown[0].points
	gui.straighten(points[0], points[4])
	if gui.edits.unsaved_count() != 2 || len(gui.edits.undo_steps) != 1 {
		t.Fatalf("there are %d changes in %d steps, want 2 in 1", gui.edits.unsaved_count(), len(gui.edits.undo_steps))
	}
	gui.save(false, func() {})
	for _, example := range []struct {
		minute   int
		lat, lon float64
	}{
		{1, 40, 10.001}, {2, 40.0009, 10.002}, {3, 40, 10.003}, {5, 40.0001, 10.005},
	} {
		row, _ := read_row(t, path, "phone", december(1, 9, example.minute))
		if !close_to(row.lat, example.lat, 1e-9) || !close_to(row.lon, example.lon, 1e-5) {
			t.Errorf("the point at minute %d is at %v, %v", example.minute, row.lat, row.lon)
		}
	}
	if row, _ := read_row(t, path, "phone", december(1, 9, 1)); !close_to(row.ele.Float64, 110, 0.1) {
		t.Errorf("the elevation is %v, want about 110", row.ele.Float64)
	}
	expect_rtree(t, path)
}

func TestLasso(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.set_tool(tool_lasso)
	tester.frame()
	around := func(lat float64, lon float64, size float32) []f32.Point {
		middle := tester.on_map(lat, lon)
		return []f32.Point{
			middle.Add(f32.Pt(-size, -size)), middle.Add(f32.Pt(size, -size)),
			middle.Add(f32.Pt(size, size)), middle.Add(f32.Pt(-size, size)),
		}
	}
	outline := around(40.0002, 10, 5)
	tester.drag(outline[0], outline[1:]...)
	if gui.selection.count(false) != 1 {
		t.Errorf("%d points are selected, want 1", gui.selection.count(false))
	}
	outline = around(40.0001, 10, 60)
	tester.drag(outline[0], outline[1:]...)
	if gui.selection.count(false) != 5 || len(gui.view.chosen.dots) != 5 {
		t.Errorf("%d points are selected, want 5", gui.selection.count(false))
	}

	gui.devices[1].is_locked = true
	tester.press_key(key.NameDeleteForward)
	expect_shown(t, gui, 0, 2)
	if len(gui.edits.undo_steps) != 1 {
		t.Errorf("there are %d steps, want 1", len(gui.edits.undo_steps))
	}
	if len(gui.selection.points) != 0 || len(gui.view.chosen.dots) != 0 {
		t.Error("the points are still selected after deleting them")
	}

	// Erased points can't be seen with this tool, so it doesn't select them.
	tester.drag(outline[0], outline[1:]...)
	if gui.selection.count(true) != 0 || gui.selection.count(false) != 2 {
		t.Errorf("%d erased and %d other points are selected", gui.selection.count(true), gui.selection.count(false))
	}
	// The rest are on a locked device.
	gui.change_selected(true)
	if len(gui.selection.points) != 2 || gui.problem == "" {
		t.Errorf("%d points are selected, and the problem is %q", len(gui.selection.points), gui.problem)
	}
	// The restore brush shows them.
	gui.set_tool(tool_restore)
	gui.select_all()
	if gui.selection.count(true) != 3 || gui.selection.count(false) != 0 {
		t.Errorf("%d erased and %d other points are selected", gui.selection.count(true), gui.selection.count(false))
	}
	// Everything that can be deleted already is, so nothing changes.
	gui.change_selected(true)
	if len(gui.selection.points) != 3 {
		t.Errorf("%d points are selected, want 3", len(gui.selection.points))
	}
	gui.change_selected(false)
	expect_shown(t, gui, 3, 2)
	if len(gui.selection.points) != 0 || len(gui.view.chosen.dots) != 0 {
		t.Error("the points are still selected after restoring them")
	}

	gui.set_tool(tool_lasso)
	tester.drag(outline[0], outline[1:]...)
	for _, tool := range []map_tool{tool_select, tool_eraser, tool_restore, tool_lasso} {
		gui.set_tool(tool)
		tester.frame()
		if len(gui.selection.points) != 5 || len(gui.view.chosen.dots) != 5 {
			t.Errorf("%d points are selected after changing to tool %d, want 5", len(gui.selection.points), tool)
		}
	}
}

func TestRectangle(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	first := tester.on_map(40.0001, 10)
	corner := func(x float32, y float32) f32.Point { return first.Add(f32.Pt(x, y)) }

	// Both of these only leave out the points at 40, 10, from opposite corners. The
	// wandering on the way doesn't matter.
	tester.drag(corner(-30, 6), corner(-60, 90), corner(40, -40))
	if gui.selection.count(false) != 3 {
		t.Errorf("%d points are selected, want 3", gui.selection.count(false))
	}
	tester.drag(corner(40, -40), corner(90, 60), corner(-30, 6))
	if gui.selection.count(false) != 3 {
		t.Errorf("%d points are selected from the other corner, want 3", gui.selection.count(false))
	}

	// The lasso can continue with the same points.
	gui.set_tool(tool_lasso)
	if gui.selection.count(false) != 3 {
		t.Error("changing to the lasso forgot the points")
	}
	gui.set_tool(tool_select)
	tester.press_key(key.NameDeleteForward)
	expect_shown(t, gui, 0, 2)

	tester.drag(corner(-30, 6), corner(40, -40))
	if len(gui.selection.points) != 0 {
		t.Errorf("%d erased points are selected, want 0", len(gui.selection.points))
	}
	gui.undo()

	// Clicking without dragging chooses nothing.
	tester.drag(corner(-30, 6), corner(40, -40))
	if len(gui.selection.points) != 3 {
		t.Errorf("%d points are selected after undoing, want 3", len(gui.selection.points))
	}
	tester.drag(corner(-30, 6))
	if len(gui.selection.points) != 0 {
		t.Errorf("%d points are selected after clicking", len(gui.selection.points))
	}
}

// Both tools can choose points and then move them, without changing tools between.
func TestDrawingAroundPointsAndMovingThem(t *testing.T) {
	for _, tool := range []map_tool{tool_select, tool_lasso} {
		tester := here_tester(t)
		gui := tester.gui
		gui.set_tool(tool)
		tester.frame()
		before := gui.view.camera
		point := tester.on_map(40.0002, 10)
		around := func(size float32) []f32.Point {
			return []f32.Point{
				point.Add(f32.Pt(-size, -size)), point.Add(f32.Pt(size, -size)),
				point.Add(f32.Pt(size, size)), point.Add(f32.Pt(-size, size)), point.Add(f32.Pt(-size, size)),
			}
		}
		// Finishing at the opposite corner makes the same square with either tool.
		outline := around(5)
		if tool == tool_select {
			outline = []f32.Point{outline[0], outline[2]}
		}
		tester.drag(outline[0], outline[1:]...)
		if selected, ok := gui.selection.only_point(); !ok || !close_to(selected.lat, 40.0002, 1e-9) {
			t.Fatalf("tool %d selected %v", tool, gui.selection.points)
		}

		// Holding Shift adds to the selection, even from on top of a selected point.
		tester.modifiers = key.ModShift
		tester.drag(point, point.Add(f32.Pt(50, 50)))
		tester.modifiers = 0
		if gui.has_unsaved() || len(gui.selection.points) == 0 {
			t.Errorf("tool %d: Shift moved a point, or unselected it", tool)
		}

		tester.drag(point, point.Add(f32.Pt(50, 0)))
		moved, ok := gui.find_shown("phone", december(1, 9, 4).UnixMilli())
		if !ok || moved.lon <= 10 || len(gui.edits.undo_steps) != 1 {
			t.Errorf("tool %d: dragging left the point at %v", tool, moved.lon)
		}
		// The same movement from anywhere else only draws.
		tester.drag(point.Add(f32.Pt(0, 100)), point.Add(f32.Pt(50, 150)))
		if len(gui.edits.undo_steps) != 1 || len(gui.selection.points) != 0 {
			t.Errorf("tool %d: dragging from nothing changed a point, or kept the selection", tool)
		}
		if gui.view.camera != before {
			t.Errorf("tool %d moved the map", tool)
		}
	}
}

func TestChoosingAcrossTheWholeWorld(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	everything := len(gui.shown[0].points) + len(gui.shown[1].points)
	// The points are more than half of the world away from the first corner.
	gui.end_lasso([]world_point{{0.995, 0}, {0.995, 1}, {0.005, 1}, {0.005, 0}}, false)
	if gui.selection.count(false) != everything {
		t.Errorf("%d points are selected, want %d", gui.selection.count(false), everything)
	}
	gui.end_lasso([]world_point{{0.005, 0}, {0.005, 1}, {0.995, 1}, {0.995, 0}}, false)
	if gui.selection.count(false) != everything {
		t.Errorf("%d points are selected from the left, want %d", gui.selection.count(false), everything)
	}
}

func TestLassoShape(t *testing.T) {
	// A C shape, which is open to the right.
	outline := []world_point{{0, 0}, {3, 0}, {3, 1}, {1, 1}, {1, 2}, {3, 2}, {3, 3}, {0, 3}}
	for _, example := range []struct {
		point world_point
		want  bool
	}{{world_point{0.5, 1.5}, true}, {world_point{2, 0.5}, true}, {world_point{2, 1.5}, false}, {world_point{4, 0.5}, false}} {
		if is_inside(outline, example.point) != example.want {
			t.Errorf("%v is inside is %v", example.point, !example.want)
		}
	}
}

func TestContextMenus(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	var shown []menu_action
	gui.show_popup = func(items []menu_item) {
		shown = nil
		for _, item := range items {
			if !item.is_separator() {
				shown = append(shown, item.action)
			}
		}
	}
	right_click := func(position f32.Point) {
		tester.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: position})
		tester.frame()
		tester.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
		tester.frame()
		tester.frame()
	}

	right_click(tester.on_map(40.0002, 10))
	if len(shown) != 5 || shown[0] != menu_delete || len(gui.selection.points) != 1 {
		t.Errorf("a point's menu has %v", shown)
	}
	right_click(tester.on_map(40.001, 10.001))
	if !reflect.DeepEqual(shown, []menu_action{menu_add_homepoint}) {
		t.Errorf("the map's menu has %v", shown)
	}
	gui.handle_menu(menu_add_homepoint)
	home, ok := gui.selected_homepoint()
	if !ok || !close_to(home.lat, 40.001, 1e-5) || !close_to(home.lon, 10.001, 1e-5) {
		t.Errorf("the new homepoint is %+v", home)
	}
	gui.deselect()
	right_click(tester.on_map(40.001, 10.001))
	if !reflect.DeepEqual(shown, []menu_action{menu_delete}) {
		t.Errorf("a homepoint's menu has %v", shown)
	}
}

func TestAddedPointsFollowTheView(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	if _, err := gui.interpolate(gui.shown[0].points[0], gui.shown[0].points[1]); err != nil {
		t.Fatal(err)
	}
	gui.found.tracks[2].is_hidden = true
	gui.refresh_shown()
	expect_shown(t, gui, 1, 2)
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	expect_shown(t, gui, 5, 0)
	gui.load_day(day{2026, time.December, 3})
	tester.wait(t)
	expect_shown(t, gui, 1, 0)
	// Only the new point is in this range.
	gui.show_times(time_range{december(1, 9, 1).UnixMilli(), december(1, 9, 3).UnixMilli()}, map_stays)
	tester.wait(t)
	expect_shown(t, gui, 1, 0)
}
