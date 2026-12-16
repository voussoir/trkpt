package main

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// on_map converts a place into a position in the window.
func (tester *editor_tester) on_map(lat float64, lon float64) f32.Point {
	x, y := tester.gui.view.camera.screen_from_lat_lon(lat, lon)
	left := tester.gui.panels.dock_width(&tester.gui.panels.left)
	return f32.Pt(float32(x)+float32(left), float32(y)+toolbar_height_dp)
}

func (tester *editor_tester) press_key(name key.Name) {
	tester.router.Queue(key.Event{Name: name, State: key.Press})
	tester.frame()
	tester.frame()
}

// A saved_row is what a test database has for one point.
type saved_row struct {
	device_id string
	time      string
	deleted   int
}

func read_rows(t *testing.T, path string) []saved_row {
	t.Helper()
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	rows, err := connection.Query("SELECT device_id, time, deleted FROM trkpt ORDER BY device_id, time")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var found []saved_row
	for rows.Next() {
		var row saved_row
		var milliseconds int64
		if err := rows.Scan(&row.device_id, &milliseconds, &row.deleted); err != nil {
			t.Fatal(err)
		}
		row.time = time.UnixMilli(milliseconds).UTC().Format("2 15:04")
		found = append(found, row)
	}
	return found
}

func change_database(t *testing.T, path string, query string, arguments ...any) {
	t.Helper()
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	must_exec(t, connection, query, arguments...)
}

// erasing_tester is at the place in visited_database, with the eraser.
func erasing_tester(t *testing.T) *editor_tester {
	tester := here_tester(t)
	tester.gui.set_tool(tool_eraser)
	tester.gui.view.brush_radius = 5
	tester.frame()
	return tester
}

func TestErasingAndUndoing(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	path := gui.current.path
	before := read_rows(t, path)

	// The phone's points at 9:00 and 9:04 are about 19 pixels apart. One fast
	// movement goes over both, without stopping on either of them.
	tester.drag(tester.on_map(40.0003, 10), tester.on_map(40.00007, 9.99999))
	expect_shown(t, gui, 1, 2)
	if len(gui.edits.undo_steps) != 1 || gui.edits.unsaved_count() != 2 {
		t.Errorf("there are %d steps and %d changes, want 1 and 2", len(gui.edits.undo_steps), gui.edits.unsaved_count())
	}
	if tester.title != "trkpt_test.db* - trkpteditor" {
		t.Errorf("the title is %q", tester.title)
	}
	if !reflect.DeepEqual(read_rows(t, path), before) {
		t.Error("the database changed before saving")
	}

	tester.drag(tester.on_map(40, 10.00002), tester.on_map(40, 9.99999))
	expect_shown(t, gui, 1, 0)
	gui.undo()
	expect_shown(t, gui, 1, 2)
	gui.undo()
	expect_shown(t, gui, 3, 2)
	if gui.has_unsaved() || tester.title != "trkpt_test.db - trkpteditor" {
		t.Errorf("after undoing everything, the title is %q", tester.title)
	}
	gui.redo()
	expect_shown(t, gui, 1, 2)
	gui.redo()
	expect_shown(t, gui, 1, 0)

	// A new edit replaces whatever was undone.
	gui.undo()
	tester.drag(tester.on_map(40.0001, 10.0001), tester.on_map(40.0001, 10.00012))
	if len(gui.edits.redo_steps) != 0 {
		t.Error("an edit from before can still be redone")
	}
}

func TestTheBrushOnlyTouchesWhatItShould(t *testing.T) {
	everything := func(tester *editor_tester) {
		tester.gui.view.brush_radius = largest_brush
		tester.frame()
		tester.drag(tester.on_map(40, 10), tester.on_map(40.0001, 10))
	}

	tester := erasing_tester(t)
	tester.gui.devices[0].is_locked = true
	everything(tester)
	expect_shown(t, tester.gui, 3, 0)

	tester = erasing_tester(t)
	tester.gui.devices[0].is_visible = false
	tester.gui.refresh_shown()
	everything(tester)
	tester.gui.devices[0].is_visible = true
	tester.gui.refresh_shown()
	expect_shown(t, tester.gui, 3, 0)

	// The visit at 12:00 on the 5th.
	tester = erasing_tester(t)
	tester.gui.visits.visits[1].is_hidden = true
	tester.gui.refresh_shown()
	everything(tester)
	tester.gui.set_all_visits_hidden(false)
	tester.gui.visits.visits[1].is_hidden = false
	tester.gui.refresh_shown()
	expect_shown(t, tester.gui, 1, 0)

	// Outside the range of times.
	tester = erasing_tester(t)
	tester.gui.show_times(time_range{december(5, 0, 0).UnixMilli(), december(6, 0, 0).UnixMilli()}, false)
	everything(tester)
	tester.gui.show_times(tester.gui.current.times, false)
	expect_shown(t, tester.gui, 2, 0)

	// Just outside the brush.
	tester = erasing_tester(t)
	edge := tester.on_map(40.0002, 10)
	tester.drag(edge.Add(f32.Pt(6.5, 0)), edge.Add(f32.Pt(6.5, 1)))
	expect_shown(t, tester.gui, 3, 2)
	tester.drag(edge.Add(f32.Pt(4.5, 0)), edge.Add(f32.Pt(4.5, 1)))
	expect_shown(t, tester.gui, 2, 2)
}

func TestRestoring(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	gui.view.brush_radius = largest_brush
	tester.drag(tester.on_map(40, 10), tester.on_map(40.0001, 10))
	expect_shown(t, gui, 0, 0)
	if len(gui.visits.rows) != 0 {
		t.Errorf("%d erased visits are listed", len(gui.visits.rows))
	}

	gui.set_tool(tool_restore)
	gui.view.brush_radius = 5
	tester.frame()
	if len(gui.visits.rows) != 3 || len(gui.view.erased.dots) != 5 {
		t.Errorf("%d visits and %d points can be restored", len(gui.visits.rows), len(gui.view.erased.dots))
	}
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10.00001))
	expect_shown(t, gui, 1, 0)
	if gui.edits.unsaved_count() != 4 {
		t.Errorf("there are %d changes, want 4", gui.edits.unsaved_count())
	}
	gui.undo()
	expect_shown(t, gui, 0, 0)
}

func TestRestoringPointsThatWereErasedBefore(t *testing.T) {
	path := visited_database(t)
	change_database(t, path, "UPDATE trkpt SET deleted = 1 WHERE device_id = 'phone' AND lat < 41")
	tester := new_editor_tester(t)
	tester.gui.open(path)
	tester.wait(t)
	gui := tester.gui
	gui.view.camera.center = world_from_lat_lon(40, 10)
	gui.view.camera.zoom = 17
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	expect_shown(t, gui, 0, 2)

	gui.set_tool(tool_restore)
	gui.view.brush_radius = 5
	tester.frame()
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10.00001))
	expect_shown(t, gui, 1, 2)
}

func TestEscapeCancelsAStroke(t *testing.T) {
	tester := erasing_tester(t)
	tester.hold(pointer.Press, tester.on_map(40.0002, 10))
	if len(tester.gui.view.touched.dots) != 1 {
		t.Errorf("%d points are marked, want 1", len(tester.gui.view.touched.dots))
	}
	tester.press_key(key.NameEscape)
	tester.hold(pointer.Release, tester.on_map(40.0002, 10))
	expect_shown(t, tester.gui, 3, 2)
	if tester.gui.view.tool != tool_eraser {
		t.Error("cancelling the stroke also changed the tool")
	}
	tester.press_key(key.NameEscape)
	if tester.gui.view.tool != tool_move {
		t.Error("Escape did not put the eraser away")
	}
}

func TestMovingTheMapWhileErasing(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	center := gui.view.camera.center
	tester.press_key(key.NameSpace)
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10).Add(f32.Pt(50, 0)))
	if gui.view.camera.center == center || gui.has_unsaved() {
		t.Error("holding Space did not move the map")
	}
	tester.router.Queue(key.Event{Name: key.NameSpace, State: key.Release})
	tester.frame()

	center = gui.view.camera.center
	from := tester.on_map(40.0002, 10)
	for _, step := range []struct {
		kind     pointer.Kind
		position f32.Point
	}{{pointer.Press, from}, {pointer.Move, from.Add(f32.Pt(30, 0))}, {pointer.Release, from.Add(f32.Pt(30, 0))}} {
		tester.router.Queue(pointer.Event{Kind: step.kind, Source: pointer.Mouse, Buttons: pointer.ButtonTertiary, Position: step.position})
		tester.frame()
		tester.frame()
	}
	if gui.view.camera.center == center || gui.has_unsaved() {
		t.Error("the middle button did not move the map")
	}

	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	expect_shown(t, gui, 2, 2)
}

func TestToolKeys(t *testing.T) {
	tester := here_tester(t)
	view := tester.gui.view
	for _, example := range []struct {
		name key.Name
		want map_tool
	}{{"E", tool_eraser}, {"R", tool_restore}, {"M", tool_move}} {
		tester.press_key(example.name)
		if view.tool != example.want {
			t.Errorf("%s chose tool %d, want %d", example.name, view.tool, example.want)
		}
	}
	before := view.brush_radius
	tester.press_key("]")
	if view.brush_radius != before*brush_step {
		t.Errorf("] changed the brush from %v to %v", before, view.brush_radius)
	}

	// Typing a name must not choose tools.
	tester.click(1000-60, toolbar_height_dp/2)
	tester.press_key("E")
	if view.tool != tool_move {
		t.Error("typing in a text field chose the eraser")
	}
}

func TestErasingUpdatesTheDays(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	totals := func() map[int]int {
		gui.update_days()
		found := make(map[int]int)
		for _, row := range gui.days.rows {
			found[row.day.date] = row.total
		}
		return found
	}
	if got := totals(); !reflect.DeepEqual(got, map[int]int{1: 4, 3: 1, 5: 3}) {
		t.Fatalf("the days are %v", got)
	}
	gui.view.brush_radius = largest_brush
	tester.drag(tester.on_map(40, 10), tester.on_map(40.0001, 10))
	if got := totals(); !reflect.DeepEqual(got, map[int]int{1: 2, 3: 1}) {
		t.Errorf("after erasing, the days are %v", got)
	}
	gui.undo()
	if got := totals(); !reflect.DeepEqual(got, map[int]int{1: 4, 3: 1, 5: 3}) {
		t.Errorf("after undoing, the days are %v", got)
	}
}

func TestEditsSurviveChangingTheView(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	gui.show_day(day{2026, time.December, 3})
	tester.wait(t)
	gui.show_day(day{2026, time.December, 1})
	tester.wait(t)
	expect_shown(t, gui, 3, 0)
	gui.undo()
	expect_shown(t, gui, 4, 0)
}

func TestOpeningADatabaseForgetsTheEdits(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	// The same file again, as a way to start over.
	gui.open(gui.current.path)
	tester.wait(t)
	if gui.has_unsaved() || len(gui.edits.undo_steps) != 0 {
		t.Error("the edits are still there")
	}
}

func TestMergedCounts(t *testing.T) {
	counts := []density_count{{1, 5}, {2, 1}, {4, 3}}
	got := merge_counts(counts, map[int64]int32{2: -1, 3: 2, 4: 1, 9: 0})
	if want := []density_count{{1, 5}, {3, 2}, {4, 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if fmt.Sprint(counts) != "[{1 5} {2 1} {4 3}]" {
		t.Error("the original counts were changed")
	}
}
