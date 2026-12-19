package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// on_map converts a place into a position in the window.
func (tester *editor_tester) on_map(lat float64, lon float64) f32.Point {
	x, y := tester.gui.view.camera.screen_from_lat_lon(lat, lon)
	left := tester.gui.panels.dock_size(&tester.gui.panels.left)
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

func deleted_rows(t *testing.T, path string) []string {
	t.Helper()
	var deleted []string
	for _, row := range read_rows(t, path) {
		if row.deleted != 0 {
			deleted = append(deleted, row.device_id+" "+row.time)
		}
	}
	return deleted
}

func expect_deleted(t *testing.T, path string, want ...string) {
	t.Helper()
	if got := deleted_rows(t, path); !reflect.DeepEqual(got, want) {
		t.Errorf("the database has %v deleted, want %v", got, want)
	}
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
	tester.gui.found.tracks[1].is_hidden = true
	tester.gui.refresh_shown()
	everything(tester)
	tester.gui.set_all_tracks_hidden(false)
	tester.gui.found.tracks[1].is_hidden = false
	tester.gui.refresh_shown()
	expect_shown(t, tester.gui, 1, 0)

	// Outside the range of times.
	tester = erasing_tester(t)
	tester.gui.show_times(time_range{december(5, 0, 0).UnixMilli(), december(6, 0, 0).UnixMilli()}, map_stays)
	everything(tester)
	tester.gui.show_times(tester.gui.current.times, map_stays)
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
	if len(gui.found.rows) != 0 {
		t.Errorf("%d erased tracks are listed", len(gui.found.rows))
	}

	gui.set_tool(tool_restore)
	gui.view.brush_radius = 5
	tester.frame()
	if len(gui.found.rows) != 3 || len(gui.view.erased.dots) != 5 {
		t.Errorf("%d tracks and %d points can be restored", len(gui.found.rows), len(gui.view.erased.dots))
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
	gui.save(false, func() {})
	expect_deleted(t, path, "phone 1 08:56", "phone 1 09:00", "phone 1 09:08", "phone 5 12:00")
}

func TestEscapeCancelsAStroke(t *testing.T) {
	tester := erasing_tester(t)
	tester.hold(pointer.Press, tester.on_map(40.0002, 10))
	if len(tester.gui.view.tracks.preview_erased) != 1 {
		t.Errorf("%d points are hidden, want 1", len(tester.gui.view.tracks.preview_erased))
	}
	tester.press_key(key.NameEscape)
	tester.hold(pointer.Release, tester.on_map(40.0002, 10))
	if tester.gui.view.tracks.preview_erased != nil {
		t.Error("the points are still hidden after cancelling")
	}
	expect_shown(t, tester.gui, 3, 2)
	if tester.gui.view.tool != tool_eraser {
		t.Error("cancelling the stroke also changed the tool")
	}
	tester.press_key(key.NameEscape)
	if tester.gui.view.tool != tool_select {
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
	}{{"E", tool_eraser}, {"R", tool_restore}, {"L", tool_lasso}, {"S", tool_select}} {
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
	left, _, y := tester.time_boxes()
	tester.click(left+50, y)
	if !tester.router.Source().Focused(&tester.gui.timeline.start_field.editor) {
		t.Fatal("the text field does not have the focus")
	}
	tester.press_key("E")
	if view.tool != tool_select {
		t.Error("typing in a text field chose the eraser")
	}
}

func TestErasingUpdatesTheDays(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	gui.load_times(time_range{december(1, 0, 0).UnixMilli(), december(6, 0, 0).UnixMilli()}, map_stays)
	tester.wait(t)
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
	gui.load_day(day{2026, time.December, 3})
	tester.wait(t)
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	expect_shown(t, gui, 3, 0)
	gui.undo()
	expect_shown(t, gui, 4, 0)
}

func TestSaving(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	path := gui.current.path
	tester.drag(tester.on_map(40.0003, 10), tester.on_map(40.00007, 9.99999))
	gui.save(false, func() {})
	if gui.problem != "" || gui.has_unsaved() || gui.notice != "Saved 2 changes" {
		t.Fatalf("the problem is %q, and the notice is %q", gui.problem, gui.notice)
	}
	expect_deleted(t, path, "phone 1 09:00", "phone 1 09:04")
	if _, err := os.Stat(path + "-journal"); err == nil {
		t.Error("a journal was left behind")
	}

	// Undoing after saving is another change to save.
	gui.undo()
	expect_shown(t, gui, 3, 2)
	if gui.edits.unsaved_count() != 2 {
		t.Errorf("there are %d changes, want 2", gui.edits.unsaved_count())
	}
	gui.save(false, func() {})
	expect_deleted(t, path)

	// Nothing else was touched, and the R-tree still matches.
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	var check, count int
	var integrity string
	if err := connection.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Errorf("the integrity check says %q, %v", integrity, err)
	}
	err = connection.QueryRow(`
		SELECT count(*), sum(lat BETWEEN min_lat AND max_lat AND lon BETWEEN min_lon AND max_lon)
		FROM trkpt JOIN trkpt_rtree ON trkpt.id = trkpt_rtree.id
	`).Scan(&count, &check)
	if err != nil || count != 8 || check != 8 {
		t.Errorf("%d of %d points match the R-tree, %v", check, count, err)
	}
}

func TestSavedPointsStaySavedAfterReloading(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	tester.drag(tester.on_map(40.0003, 10), tester.on_map(40.00007, 9.99999))
	gui.save(false, func() {})
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	expect_shown(t, gui, 2, 0)
	if gui.has_unsaved() {
		t.Error("the saved points have changes again")
	}
	gui.undo()
	expect_shown(t, gui, 4, 0)
}

func TestSavingAfterAMerge(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	path := gui.current.path
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	// Another program adds points, which doesn't affect this edit.
	change_database(t, path,
		"INSERT INTO trkpt(device_id, time, lat, lon, accuracy) VALUES('new phone', ?, 1, 2, 5)", december(6, 0, 0).UnixMilli(),
	)
	gui.save(false, func() {})
	if gui.problem != "" {
		t.Fatal(gui.problem)
	}
	expect_deleted(t, path, "phone 1 09:04")
	if count := len(read_rows(t, path)); count != 9 {
		t.Errorf("there are %d points, want 9", count)
	}
}

func TestPointsThatChangedAreNotOverwritten(t *testing.T) {
	for _, change := range []string{
		"UPDATE trkpt SET lat = 40.00011 WHERE time = ?",
		"DELETE FROM trkpt WHERE time = ?",
		"UPDATE trkpt SET device_id = 'other' WHERE time = ?",
	} {
		tester := erasing_tester(t)
		gui := tester.gui
		path := gui.current.path
		tester.drag(tester.on_map(40.0003, 10), tester.on_map(40.00007, 9.99999))
		change_database(t, path, change, december(1, 9, 0).UnixMilli())

		var question prompt
		var answer func(prompt_answer)
		gui.ask = func(asked prompt, answered func(prompt_answer)) { question, answer = asked, answered }
		gui.save(false, func() {})
		expect_deleted(t, path)
		if !strings.Contains(question.message, "1 point was changed") || !strings.Contains(question.message, "save the other 1 change?") {
			t.Errorf("the question is %q", question.message)
		}

		answer(answer_cancel)
		expect_deleted(t, path)
		if gui.edits.unsaved_count() != 2 {
			t.Errorf("cancelling left %d changes, want 2", gui.edits.unsaved_count())
		}
		answer(answer_yes)
		tester.wait(t)
		expect_deleted(t, path, "phone 1 09:04")
		if gui.has_unsaved() {
			t.Error("there are still unsaved changes")
		}
	}
}

func TestTheSameChangeByAnotherProgramIsFine(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	change_database(t, gui.current.path, "UPDATE trkpt SET deleted = 1 WHERE time = ?", december(1, 9, 4).UnixMilli())
	gui.save(false, func() {})
	if gui.problem != "" || gui.has_unsaved() {
		t.Errorf("the problem is %q", gui.problem)
	}
	expect_deleted(t, gui.current.path, "phone 1 09:04")
}

func TestFailedSavesKeepTheEdits(t *testing.T) {
	break_database := map[string]func(t *testing.T, path string){
		"journal": func(t *testing.T, path string) {
			if err := os.WriteFile(path+"-journal", []byte("unfinished"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"read-only": func(t *testing.T, path string) {
			if err := os.Chmod(path, 0o444); err != nil {
				t.Fatal(err)
			}
		},
		"missing": func(t *testing.T, path string) {
			if err := os.Rename(path, path+".moved"); err != nil {
				t.Fatal(err)
			}
		},
		"older schema": func(t *testing.T, path string) {
			change_database(t, path, "PRAGMA user_version = 2")
		},
	}
	for name, break_it := range break_database {
		tester := erasing_tester(t)
		gui := tester.gui
		tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
		break_it(t, gui.current.path)
		finished := false
		gui.save(false, func() { finished = true })
		if gui.problem == "" || finished || gui.edits.unsaved_count() != 1 || gui.is_saving {
			t.Errorf("%s: the problem is %q, with %d changes left", name, gui.problem, gui.edits.unsaved_count())
		}
	}
}

func TestALockedDatabaseIsReported(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	other, err := open_database(gui.current.path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	must_exec(t, other, "BEGIN EXCLUSIVE")
	gui.save(false, func() {})
	if !strings.Contains(gui.problem, "could not save trkpt_test.db") || !gui.has_unsaved() {
		t.Errorf("the problem is %q", gui.problem)
	}
	must_exec(t, other, "ROLLBACK")
	gui.save(false, func() {})
	expect_deleted(t, gui.current.path, "phone 1 09:04")
}

func TestEditingWhileSaving(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	path := gui.current.path
	var finish func()
	gui.run_in_background = func(job func() func()) { finish = job() }
	tester.drag(tester.on_map(40.0003, 10), tester.on_map(40.00007, 9.99999))
	gui.save(false, func() {})
	if !gui.is_saving {
		t.Fatal("not saving")
	}
	// Change both of the points' minds, and erase another one.
	gui.undo()
	tester.drag(tester.on_map(40.0001, 10.0001), tester.on_map(40.0001, 10.0001))
	finish()
	expect_deleted(t, path, "phone 1 09:00", "phone 1 09:04")
	expect_shown(t, gui, 2, 2)
	if gui.edits.unsaved_count() != 3 {
		t.Errorf("there are %d changes, want 3", gui.edits.unsaved_count())
	}

	gui.run_in_background = func(job func() func()) { job()() }
	gui.save(false, func() {})
	expect_deleted(t, path, "phone 5 12:00")
}

func TestQuittingAsksAboutUnsavedChanges(t *testing.T) {
	for _, example := range []struct {
		answer  prompt_answer
		quits   int
		deleted []string
	}{
		{answer_cancel, 0, nil},
		{answer_no, 1, nil},
		{answer_yes, 1, []string{"phone 1 09:04"}},
	} {
		tester := erasing_tester(t)
		gui := tester.gui
		path := gui.current.path
		tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
		asked := 0
		gui.ask = func(question prompt, answered func(prompt_answer)) {
			asked++
			answered(example.answer)
		}
		gui.handle_menu(menu_quit)
		if asked != 1 || tester.quits != example.quits || gui.can_close != (example.quits > 0) {
			t.Errorf("answer %d: asked %d times and quit %d times", example.answer, asked, tester.quits)
		}
		expect_deleted(t, path, example.deleted...)
	}

	tester := here_tester(t)
	tester.gui.ask = func(prompt, func(prompt_answer)) { t.Error("asked with nothing to save") }
	tester.gui.handle_menu(menu_quit)
	if tester.quits != 1 {
		t.Error("did not quit")
	}
}

func TestQuittingWaitsForSaving(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	var finish func()
	gui.run_in_background = func(job func() func()) { finish = job() }
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	gui.save(false, func() {})
	gui.request_quit()
	if tester.quits != 0 {
		t.Fatal("quit before saving finished")
	}
	finish()
	if tester.quits != 1 {
		t.Error("did not quit after saving")
	}
}

func TestOpeningAnotherDatabaseForgetsTheEdits(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	first := gui.current.path
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	gui.ask = func(question prompt, answered func(prompt_answer)) { answered(answer_no) }
	gui.handle_menu(menu_open)
	if tester.choices != 1 || !gui.has_unsaved() {
		t.Error("the edits were forgotten before another database was chosen")
	}
	// The same file again, as a way to start over.
	gui.open(first)
	tester.wait(t)
	if gui.has_unsaved() || len(gui.edits.undo_steps) != 0 {
		t.Error("the edits are still there")
	}
	expect_deleted(t, first)
}

func TestSavingManyPointsIsFast(t *testing.T) {
	path := create_test_database(t, "trkpt_test.db", "3")
	change_database(t, path, `
		WITH RECURSIVE numbers(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM numbers WHERE n + 1 < 20000)
		INSERT INTO trkpt(device_id, time, lat, lon, accuracy) SELECT 'phone', n * 1000, 10, 20, 5 FROM numbers
	`)
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	points, err := select_trkpts_between(t.Context(), connection, "phone", 0, 1<<40)
	connection.Close()
	if err != nil {
		t.Fatal(err)
	}
	log := new_edit_log()
	log.add(set_deleted(points, true))
	began := time.Now()
	result := save_changes(path, log.unsaved(), false)
	if result.err != nil || result.written.count() != 20000 {
		t.Fatalf("wrote %d points, %v", result.written.count(), result.err)
	}
	if taken := time.Since(began); taken > 20*time.Second {
		t.Errorf("saving 20,000 points took %v", taken)
	}
	if count := len(deleted_rows(t, path)); count != 20000 {
		t.Errorf("%d points are deleted", count)
	}
}

func TestFingerprints(t *testing.T) {
	path := visited_database(t)
	first, err := fingerprint_file(path)
	if err != nil {
		t.Fatal(err)
	}
	change_database(t, path, "UPDATE trkpt SET deleted = 1 WHERE id = 1")
	second, err := fingerprint_file(path)
	if err != nil || first.change_counter == second.change_counter {
		t.Errorf("the counter went from %d to %d, %v", first.change_counter, second.change_counter, err)
	}
	if _, err := fingerprint_file(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing file has a fingerprint")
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
