package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// The phone leaves the area around 40, 10 for 14 minutes without stopping, and later
// for 4 minutes. It is also there on the next day.
func leaving_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.open(database_with_places(t, []placed_point{
		{"phone", december(1, 9, 0), 40.0001, 10},
		{"phone", december(1, 9, 1), 40.0002, 10},
		{"phone", december(1, 9, 5), 40.02, 10},
		{"phone", december(1, 9, 9), 40.03, 10},
		{"phone", december(1, 9, 12), 40.02, 10},
		{"phone", december(1, 9, 15), 40.0003, 10},
		{"phone", december(1, 9, 17), 40.02, 10},
		{"phone", december(1, 9, 19), 40.0004, 10},
		{"phone", december(2, 9, 0), 40.0005, 10},
		{"tablet", december(1, 9, 0), 40.0001, 10.0005},
	}))
	tester.wait(t)
	tester.gui.view.camera.center = world_from_lat_lon(40, 10)
	tester.gui.view.camera.zoom = 17
	tester.frame()
	tester.gui.when_was_i_here()
	tester.wait(t)
	return tester
}

// select_times selects a device's points at some times on December 1st.
func (tester *editor_tester) select_times(t *testing.T, device_id string, moments ...time.Time) {
	t.Helper()
	chosen := make(map[int64]bool)
	for _, moment := range moments {
		point, ok := tester.gui.find_shown(device_id, moment.UnixMilli())
		if !ok {
			t.Fatalf("there is no point at %v", moment)
		}
		chosen[point.id] = false
	}
	tester.gui.select_points(chosen, false)
}

// load_day shows a whole day, even during "When was I here".
func (gui *editor) load_day(date day) {
	gui.load_times(date.times(gui.location), map_fits)
}

func (gui *editor) has_action(action menu_action) bool {
	for _, current := range gui.selection_actions() {
		if current.action == action {
			return true
		}
	}
	return false
}

func (tester *editor_tester) shift_click(position f32.Point) {
	for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		tester.clock += time.Second
		sent := pointer.Event{
			Kind: kind, Source: pointer.Mouse, Position: position, Time: tester.clock, Modifiers: key.ModShift,
		}
		if kind == pointer.Press {
			sent.Buttons = pointer.ButtonPrimary
		}
		tester.router.Queue(sent)
		tester.frame()
		tester.frame()
	}
}

func TestClickingIsTheSameWithEveryPointTool(t *testing.T) {
	for _, tool := range []map_tool{tool_select, tool_lasso} {
		tester := here_tester(t)
		gui := tester.gui
		gui.set_tool(tool)
		first := tester.select_point(t, 40.0002, 10)
		if first.time != december(1, 9, 4).UnixMilli() {
			t.Errorf("tool %d selected %+v", tool, first)
		}
		second := tester.on_map(40.0001, 10)
		tester.shift_click(second)
		if len(gui.selection.points) != 2 {
			t.Errorf("tool %d: %d points are selected after adding one, want 2", tool, len(gui.selection.points))
		}
		tester.shift_click(tester.on_map(40.0008, 10.0008))
		if len(gui.selection.points) != 2 {
			t.Errorf("tool %d: Shift-clicking nothing changed the selection", tool)
		}
		tester.shift_click(second)
		if point, ok := gui.selection.only_point(); !ok || point.id != first.id {
			t.Errorf("tool %d: Shift-clicking again left %v", tool, gui.selection.points)
		}

		home := tester.on_map(40, 10)
		tester.click(home.X, home.Y)
		if _, ok := gui.selected_homepoint(); !ok || len(gui.selection.points) != 0 {
			t.Errorf("tool %d didn't select the homepoint", tool)
		}
		nothing := tester.on_map(40.0008, 10.0008)
		tester.click(nothing.X, nothing.Y)
		if _, ok := gui.selected_homepoint(); ok {
			t.Errorf("tool %d: clicking nothing kept the homepoint", tool)
		}
	}
}

func TestTheStatsLeaveOutGaps(t *testing.T) {
	tester := leaving_tester(t)
	gui := tester.gui
	minute := func(value int) time.Time { return december(1, 9, value) }
	for _, example := range []struct {
		name    string
		moments []time.Time
		runs    int
		moving  time.Duration
	}{
		{"one run", []time.Time{minute(0), minute(1)}, 1, time.Minute},
		{"a long gap", []time.Time{minute(0), minute(1), minute(15)}, 2, time.Minute},
		// It went somewhere else in between, which isn't loaded.
		{"left for a moment", []time.Time{minute(15), minute(19)}, 2, 0},
	} {
		tester.select_times(t, "phone", example.moments...)
		device := gui.selection.devices[0]
		if device.runs != example.runs || device.stats.moving != example.moving || device.stats.count != len(example.moments) {
			t.Errorf("%s: %d runs and %+v", example.name, device.runs, device.stats)
		}
		if example.moving > 0 && !close_to(device.stats.distance, 11.1, 0.1) {
			t.Errorf("%s: the distance is %v", example.name, device.stats.distance)
		}
	}
	// The statistics of the whole track leave it out too.
	if stats := gui.stats[0]; stats.moving != time.Minute {
		t.Errorf("the track has %+v", stats)
	}

	// A point in the middle that isn't selected.
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	tester.select_times(t, "phone", minute(0), minute(1), minute(9), minute(12))
	if device := gui.selection.devices[0]; device.runs != 2 || device.stats.moving != 4*time.Minute {
		t.Errorf("%d runs and %+v", device.runs, device.stats)
	}
	want := []string{"Device", "Points", "First", "Last", "Distance", "Duration", "Speed"}
	var names []string
	for _, current := range selection_details(&gui.selection.devices[0], time.UTC) {
		names = append(names, current.name)
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("the details are %v", names)
	}
}

func TestFindingWhetherPointsShareASegment(t *testing.T) {
	tester := leaving_tester(t)
	gui := tester.gui
	first, returned := december(1, 9, 0), december(1, 9, 15)
	expect := func(name string, want bool, moments ...time.Time) {
		t.Helper()
		tester.select_times(t, "phone", moments...)
		if gui.has_action(menu_isolate) != want {
			t.Errorf("%s: isolating is available is %v", name, !want)
		}
	}
	expect("one point", true, first)
	expect("leaving and coming back", true, first, returned)
	expect("two days", false, first, december(2, 9, 0))
	expect("three points on two days", false, first, returned, december(2, 9, 0))

	// Points from another device can't be in the same segment.
	phone, _ := gui.find_shown("phone", first.UnixMilli())
	tablet, _ := gui.find_shown("tablet", first.UnixMilli())
	gui.select_points(map[int64]bool{phone.id: false, tablet.id: false}, false)
	if gui.has_action(menu_isolate) || gui.has_action(menu_interpolate) || len(gui.selection.devices) != 2 {
		t.Error("two devices were treated as one segment")
	}

	// Erasing the middle, without saving, makes it two segments.
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	expect("the whole day", true, first, returned)
	tester.select_times(t, "phone", december(1, 9, 5), december(1, 9, 9))
	gui.change_selected(true)
	expect("after erasing, by time", false, first, returned)
	gui.when_was_i_here()
	tester.wait(t)
	gui.view.camera.center = world_from_lat_lon(40, 10)
	gui.view.camera.zoom = 17
	tester.frame()
	gui.when_was_i_here()
	tester.wait(t)
	expect("after erasing, by place", false, first, returned)
	gui.undo()
	expect("after undoing", true, first, returned)

	gui.isolate_segment()
	tester.wait(t)
	expect_shown(t, gui, 8, 1)
	if len(gui.selection.points) != 2 {
		t.Errorf("%d points are selected after isolating, want 2", len(gui.selection.points))
	}
}

func TestIsolatingRespectsUnsavedEdits(t *testing.T) {
	tester := leaving_tester(t)
	gui := tester.gui
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	tester.select_times(t, "phone", december(1, 9, 5), december(1, 9, 9))
	gui.change_selected(true)
	tester.select_times(t, "phone", december(1, 9, 0))
	gui.isolate_segment()
	tester.wait(t)
	expect_shown(t, gui, 2, 1)

	// A new point can also join two segments.
	gui.undo()
	tester.select_times(t, "phone", december(1, 9, 1))
	gui.load_day(day{2026, time.December, 1})
	tester.wait(t)
	early, _ := gui.find_shown("phone", december(1, 9, 1).UnixMilli())
	late, _ := gui.find_shown("phone", december(1, 9, 9).UnixMilli())
	tester.select_times(t, "phone", december(1, 9, 5))
	gui.change_selected(true)
	if _, err := gui.interpolate(early, late); err != nil {
		t.Fatal(err)
	}
	tester.select_times(t, "phone", december(1, 9, 0))
	gui.isolate_segment()
	tester.wait(t)
	expect_shown(t, gui, 8, 1)
}

func TestConnectingSelectedPoints(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 4))
	gui.handle_menu(menu_interpolate)
	expect_shown(t, gui, 4, 2)
	point, ok := gui.selection.only_point()
	if !ok || point.time != december(1, 9, 2).UnixMilli() {
		t.Errorf("the new point is %+v", point)
	}

	// Three in a row can be straightened, but there is no middle of them.
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 2), december(1, 9, 4))
	if gui.has_action(menu_interpolate) || !gui.has_action(menu_straighten) {
		t.Errorf("a run of three has %v", gui.selection_actions())
	}
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 2), december(5, 12, 0))
	if gui.has_action(menu_straighten) {
		t.Error("two runs can be straightened")
	}
}

func TestDraggingSeveralPoints(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	moments := []time.Time{december(1, 9, 0), december(1, 9, 4)}
	tester.select_times(t, "phone", moments...)
	tablet, _ := gui.find_shown("tablet", december(5, 12, 2).UnixMilli())
	gui.select_points(map[int64]bool{tablet.id: false}, true)
	gui.devices[1].is_locked = true

	from := tester.on_map(40.0002, 10)
	var before [][2]float64
	position := func(moment time.Time) [2]float64 {
		point, _ := gui.find_shown("phone", moment.UnixMilli())
		x, y := gui.view.camera.screen_from_lat_lon(point.lat, point.lon)
		return [2]float64{x, y}
	}
	for _, moment := range moments {
		before = append(before, position(moment))
	}
	tester.drag(from, from.Add(f32.Pt(10, 0)), from.Add(f32.Pt(50, -30)))
	for index, moment := range moments {
		after := position(moment)
		if !close_to(after[0], before[index][0]+50, 0.1) || !close_to(after[1], before[index][1]-30, 0.1) {
			t.Errorf("a point moved from %v to %v", before[index], after)
		}
	}
	if point, _ := gui.find_shown("tablet", tablet.time); point.lat != tablet.lat || point.lon != tablet.lon {
		t.Error("a point on a locked device moved")
	}
	if len(gui.edits.undo_steps) != 1 || gui.edits.unsaved_count() != 2 || len(gui.selection.points) != 3 {
		t.Errorf("%d steps, %d changes and %d selected", len(gui.edits.undo_steps), gui.edits.unsaved_count(), len(gui.selection.points))
	}
	gui.undo()
	if position(moments[0]) != before[0] {
		t.Error("undoing didn't move them back")
	}

	// Escape puts them back, and a small movement is only a click.
	tester.frame()
	tester.hold(pointer.Press, from)
	tester.hold(pointer.Move, from.Add(f32.Pt(50, 0)))
	if len(gui.view.preview) != 1 || len(gui.view.preview[0]) != 2 {
		t.Errorf("the preview is %v", gui.view.preview)
	}
	tester.press_key(key.NameEscape)
	tester.hold(pointer.Release, from.Add(f32.Pt(50, 0)))
	if gui.has_unsaved() || len(gui.selection.points) != 3 {
		t.Error("Escape didn't put the points back")
	}
	tester.drag(from, from.Add(f32.Pt(1, 1)))
	if point, ok := gui.selection.only_point(); gui.has_unsaved() || !ok || point.time != moments[1].UnixMilli() {
		t.Errorf("clicking a selected point left %v", gui.selection.points)
	}

	// Dragging while zoomed out draws a rectangle, even from a selected point.
	gui.view.camera.zoom = 12
	tester.frame()
	from = tester.on_map(40.0002, 10)
	tester.drag(from, from.Add(f32.Pt(50, 0)))
	if gui.has_unsaved() {
		t.Error("a point was dragged while zoomed out")
	}
}

func TestPreviewLines(t *testing.T) {
	minute := int64(60_000)
	var points []trkpt
	for index, moment := range []int64{0, 1, 2, 3, 20, 21} {
		points = append(points, trkpt{id: int64(index + 1), time: moment * minute})
	}
	times := func(ids ...int64) [][]int64 {
		moved := make(map[int64]trkpt)
		for _, id := range ids {
			moved[id] = points[id-1]
		}
		var lines [][]int64
		for _, line := range preview_lines([]device_track{{points: points}}, moved) {
			var found []int64
			for _, point := range line {
				found = append(found, point.id)
			}
			lines = append(lines, found)
		}
		return lines
	}
	for _, example := range []struct {
		moved []int64
		want  [][]int64
	}{
		{[]int64{1}, [][]int64{{1, 2}}},
		{[]int64{2}, [][]int64{{1, 2, 3}}},
		{[]int64{2, 3}, [][]int64{{1, 2, 3, 4}}},
		{[]int64{1, 4}, [][]int64{{1, 2}, {3, 4}}},
		{[]int64{4, 5}, [][]int64{{3, 4}, {5, 6}}},
		{nil, nil},
	} {
		if got := times(example.moved...); !reflect.DeepEqual(got, example.want) {
			t.Errorf("moving %v draws %v, want %v", example.moved, got, example.want)
		}
	}
}

func TestErasedPointsInTheSelection(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_times(t, "phone", december(1, 9, 0))
	tester.press_key(key.NameDeleteForward)
	gui.set_tool(tool_restore)
	gui.select_all()
	if gui.selection.count(false) != 4 || gui.selection.count(true) != 1 {
		t.Fatalf("%v are selected", gui.selection.points)
	}
	if !gui.has_action(menu_delete) || !gui.has_action(menu_restore_points) {
		t.Errorf("the actions are %v", gui.selection_actions())
	}

	gui.handle_menu(menu_restore_points)
	expect_shown(t, gui, 3, 2)
	if len(gui.selection.points) != 0 {
		t.Error("the points are still selected after restoring them")
	}
	gui.undo()

	// Erased points are unselected when they can't be seen any more. After that, the
	// eraser removes what it touches from the selection.
	gui.select_all()
	gui.set_tool(tool_eraser)
	if gui.selection.count(false) != 4 || gui.selection.count(true) != 0 || len(gui.view.chosen.dots) != 4 {
		t.Errorf("with the eraser, %v are selected", gui.selection.points)
	}
	gui.view.brush_radius = 4
	tester.frame()
	touched := tester.on_map(40.0002, 10)
	tester.click(touched.X, touched.Y)
	if gui.selection.count(false) != 3 || gui.selection.count(true) != 0 {
		t.Errorf("after erasing one, %v are selected", gui.selection.points)
	}
}

func TestSelectedPointsDisappearWhileErasing(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.select_all()
	gui.set_tool(tool_eraser)
	gui.view.brush_radius = 4
	tester.frame()
	selected_before := len(gui.selection.points)
	count_before := gui.selection.count(false)
	touched := tester.on_map(40.0002, 10)

	tester.hold(pointer.Press, touched)
	if len(gui.view.chosen.preview_erased) != 1 {
		t.Errorf("%d selected points are hidden, want 1", len(gui.view.chosen.preview_erased))
	}
	if len(gui.selection.points) != selected_before || gui.selection.count(false) != count_before {
		t.Error("the selection changed before the mouse button was released")
	}

	tester.hold(pointer.Release, touched)
	if gui.view.chosen.preview_erased != nil {
		t.Error("the selected points are still hidden after the stroke")
	}
	if gui.selection.count(false) != count_before-1 {
		t.Errorf("%d points are selected, want %d", gui.selection.count(false), count_before-1)
	}
}

func TestSelectingEverything(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.handle_shortcuts = true
	tester.frame()
	press := func(name key.Name) {
		tester.router.Queue(key.Event{Name: name, Modifiers: key.ModShortcut, State: key.Press})
		tester.frame()
		tester.frame()
	}
	expect := func(name string, remaining int, erased int) {
		t.Helper()
		if gui.selection.count(false) != remaining || gui.selection.count(true) != erased {
			t.Errorf("%s: %d points and %d erased are selected, want %d and %d",
				name, gui.selection.count(false), gui.selection.count(true), remaining, erased)
		}
	}
	// Nothing has to be in view.
	gui.view.camera.center = world_from_lat_lon(-30, 100)
	press("A")
	expect("everything", 5, 0)
	if theme.is_dark || !tester.enabled[menu_deselect] {
		t.Error("the menu is wrong")
	}
	press("D")
	expect("after unselecting", 0, 0)
	if theme.is_dark || tester.enabled[menu_deselect] {
		t.Error("Ctrl+D did something else")
	}

	gui.devices[1].is_locked = true
	press("A")
	expect("with the tablet locked", 3, 0)
	gui.found.tracks[1].is_hidden = true
	gui.refresh_shown()
	press("A")
	expect("with a track unticked", 2, 0)

	// Deleted points are only included while they can be seen.
	tester.select_times(t, "phone", december(1, 9, 0))
	gui.change_selected(true)
	press("A")
	expect("after deleting one", 1, 0)
	gui.set_tool(tool_restore)
	press("A")
	expect("with the restore brush", 1, 1)
	gui.set_tool(tool_select)
	expect("after changing tools", 1, 0)

	home := gui.view.homepoints[0]
	gui.select_homepoint(home)
	press("D")
	if _, ok := gui.selected_homepoint(); ok {
		t.Error("the homepoint is still selected")
	}
}

func TestSelectingAllOfATextField(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.handle_shortcuts = true
	left, _, y := tester.time_boxes()
	field := &gui.timeline.start_field.editor
	for name, choose := range map[string]func(){
		"the field's own shortcut": func() {
			tester.router.Queue(key.Event{Name: "A", Modifiers: key.ModShortcut, State: key.Press})
		},
		"the menu": func() { gui.handle_menu(menu_select_all) },
	} {
		tester.click(left+50, y)
		field.SetCaret(3, 3)
		tester.frame()
		choose()
		tester.frame()
		tester.frame()
		if start, end := field.Selection(); max(start, end)-min(start, end) != field.Len() || len(gui.selection.points) != 0 {
			t.Errorf("%s: %d to %d is selected, and %d points", name, start, end, len(gui.selection.points))
		}
	}
}

// The program uses these keys too, but a text field comes first.
func TestEditingKeysInATextField(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	left, _, y := tester.time_boxes()
	tester.click(left+50, y)
	field := &gui.timeline.start_field.editor
	for _, example := range []struct {
		name      key.Name
		modifiers key.Modifiers
		want      string
		caret     int
	}{
		{key.NameDeleteBackward, 0, "abc de", 6},
		{key.NameDeleteForward, 0, "abc def", 7},
		{key.NameLeftArrow, key.ModShortcutAlt, "abc def", 4},
	} {
		field.SetText("abc def")
		field.SetCaret(7, 7)
		tester.frame()
		tester.router.Queue(key.Event{Name: example.name, Modifiers: example.modifiers, State: key.Press})
		tester.frame()
		tester.frame()
		if caret, _ := field.Selection(); field.Text() != example.want || caret != example.caret {
			t.Errorf("after %s the text is %q with the caret at %d", example.name, field.Text(), caret)
		}
	}
}

func TestActionKeys(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	press := func(name key.Name, modifiers key.Modifiers) {
		tester.router.Queue(key.Event{Name: name, Modifiers: modifiers, State: key.Press})
		tester.frame()
		tester.frame()
	}
	expect_enabled := func(when string, want ...menu_action) {
		t.Helper()
		tester.frame()
		for _, action := range []menu_action{menu_delete, menu_restore_points, menu_straighten, menu_isolate} {
			if tester.enabled[action] != slices.Contains(want, action) {
				t.Errorf("%s: menu item %d is enabled is %v", when, action, tester.enabled[action])
			}
		}
	}
	expect_enabled("with nothing selected")
	for _, name := range []key.Name{"I", "T", key.NameDeleteForward} {
		press(name, key.ModShift)
		press(name, 0)
	}
	if gui.has_unsaved() || !gui.is_here() {
		t.Error("a key did something with nothing selected")
	}

	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 4))
	expect_enabled("with one segment", menu_delete, menu_straighten, menu_isolate)
	press("T", 0)
	// There's nothing between them, but it still says so.
	if gui.notice != "There was nothing to straighten." {
		t.Errorf("after T, the message is %q", gui.notice)
	}

	tester.select_times(t, "phone", december(1, 9, 0))
	press(key.NameDeleteForward, 0)
	expect_shown(t, gui, 2, 2)
	gui.set_tool(tool_restore)
	gui.select_all()
	expect_enabled("with an erased point", menu_delete, menu_restore_points)
	press(key.NameDeleteForward, key.ModShift)
	expect_shown(t, gui, 3, 2)

	// These are only letters while typing.
	tester.select_times(t, "phone", december(1, 9, 0))
	left, _, y := tester.time_boxes()
	tester.click(left+50, y)
	press("I", 0)
	if !gui.is_here() || gui.source.is_loading() {
		t.Error("typing isolated the segment")
	}
	tester.router.Source().Execute(key.FocusCmd{})
	tester.frame()
	press("I", 0)
	tester.wait(t)
	if gui.is_here() {
		t.Error("I didn't isolate the segment")
	}
}

// Dropping the points must not bring them back.
func TestDeletingWhileDragging(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_point(t, 40.0002, 10)
	from := tester.on_map(40.0002, 10)
	tester.hold(pointer.Press, from)
	tester.hold(pointer.Move, from.Add(f32.Pt(50, 0)))
	tester.press_key(key.NameDeleteForward)
	tester.hold(pointer.Release, from.Add(f32.Pt(50, 0)))
	expect_shown(t, gui, 2, 2)
	if len(gui.edits.undo_steps) != 1 {
		t.Errorf("there are %d steps, want 1", len(gui.edits.undo_steps))
	}
}

func TestTheRightClickMenuHasTheSameShortcuts(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	tester.select_times(t, "phone", december(1, 9, 0), december(1, 9, 4))
	found := make(map[menu_action]string)
	for _, item := range gui.context_menu() {
		found[item.action] = item.windows_label()
	}
	if found[menu_delete] != "&Delete points\tDel" || found[menu_interpolate] != "&Interpolate" ||
		!strings.HasSuffix(found[menu_straighten], "\tT") || !strings.HasSuffix(found[menu_isolate], "\tI") {
		t.Errorf("the menu has %v", found)
	}
}
