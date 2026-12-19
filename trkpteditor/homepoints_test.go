package main

import (
	"reflect"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
)

func read_homes(t *testing.T, path string) []homepoint {
	t.Helper()
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	homes, err := select_homepoints(t.Context(), connection)
	if err != nil {
		t.Fatal(err)
	}
	return homes
}

// home_tester has the homepoint called Work selected, in the middle of the map.
func home_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.open(visited_database(t))
	tester.wait(t)
	tester.gui.view.camera.go_to(40, 10)
	tester.gui.view.camera.zoom = 17
	for _, home := range tester.gui.view.homepoints {
		if home.name == "Work" {
			tester.gui.select_homepoint(home)
		}
	}
	tester.frame()
	tester.frame()
	return tester
}

func expect_home(t *testing.T, tester *editor_tester, want homepoint) {
	t.Helper()
	for _, home := range tester.gui.view.homepoints {
		if home.id == want.id {
			if home != want {
				t.Errorf("the homepoint is %+v, want %+v", home, want)
			}
			return
		}
	}
	t.Errorf("there is no homepoint with the ID %d", want.id)
}

func TestCreatingAHomepoint(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	path := gui.current.path
	gui.add_homepoint(40.5, 190)
	tester.frame()
	tester.frame()
	home, ok := gui.selected_homepoint()
	if !ok {
		t.Fatal("the new homepoint is not selected")
	}
	if home.id <= 0 || home.lon != -170 || home.radius != 25 || home.prune_level != 1 {
		t.Errorf("the new homepoint is %+v", home)
	}
	// The name is ready to be replaced by typing.
	if !tester.router.Source().Focused(&gui.home_form.name) || gui.home_form.name.SelectedText() != default_home_name {
		t.Errorf("the selected text is %q", gui.home_form.name.SelectedText())
	}
	tester.router.Queue(key.EditEvent{Range: key.Range{Start: 0, End: len(default_home_name)}, Text: "Café"})
	tester.frame()
	tester.router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	tester.frame()
	tester.frame()
	home.name = "Café"
	expect_home(t, tester, home)

	gui.save(false, func() {})
	if homes := read_homes(t, path); len(homes) != 3 || homes[0] != home {
		t.Errorf("the database has %+v", homes)
	}
	// Undoing the name and then the homepoint removes it completely.
	gui.undo()
	gui.undo()
	gui.save(false, func() {})
	if homes := read_homes(t, path); len(homes) != 2 {
		t.Errorf("after undoing, the database has %+v", homes)
	}
	if _, ok := gui.selected_homepoint(); ok {
		t.Error("a homepoint that doesn't exist is selected")
	}
}

func TestFocusingAHomepointWithAUnicodeName(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	gui.home_form.name.SetText("Café")
	gui.home_form.radius.SetText(format_radius(50))
	gui.submit_home_form()
	tester.frame()

	gui.home_form.name.SetCaret(0, 0)
	gui.home_form.wants_focus = true
	tester.frame()

	caret, _ := gui.home_form.name.Selection()
	if caret != 4 || gui.home_form.name.SelectedText() != "Café" {
		t.Errorf("the caret is at rune %d with %q selected, want rune 4 and the whole name", caret, gui.home_form.name.SelectedText())
	}
}

func TestEditingAHomepoint(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	path := gui.current.path
	work := homepoint{id: 7, lat: 40, lon: 10, radius: 50, name: "Work", prune_level: 1}
	expect_home(t, tester, work)

	gui.home_form.name.SetText("  Office ")
	gui.home_form.radius.SetText("62.5 m")
	gui.submit_home_form()
	work.name, work.radius = "Office", 62.5
	expect_home(t, tester, work)
	if len(gui.edits.undo_steps) != 1 {
		t.Errorf("there are %d steps, want 1", len(gui.edits.undo_steps))
	}
	gui.save(false, func() {})
	if homes := read_homes(t, path); homes[1] != work {
		t.Errorf("the database has %+v", homes)
	}
	gui.undo()
	gui.save(false, func() {})
	if homes := read_homes(t, path); homes[1].name != "Work" || homes[1].radius != 50 {
		t.Errorf("after undoing, the database has %+v", homes)
	}
}

func TestBadHomepointValuesAreRefused(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	for _, example := range []struct {
		name, radius string
		is_name      bool
	}{{"   ", "50", true}, {"Work", "0", false}, {"Work", "-5", false}, {"Work", "wide", false}, {"Work", "NaN", false}, {"Work", "", false}} {
		gui.home_form.name.SetText(example.name)
		gui.home_form.radius.SetText(example.radius)
		gui.submit_home_form()
		if gui.has_unsaved() || gui.home_form.name_problem != example.is_name || gui.home_form.radius_problem == example.is_name {
			t.Errorf("%q and %q: name problem is %v, and radius problem is %v",
				example.name, example.radius, gui.home_form.name_problem, gui.home_form.radius_problem)
		}
	}
}

func TestTypingIsKeptWhenSelectingSomethingElse(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	gui.home_form.name.SetText("Office")
	gui.deselect()
	if gui.view.homepoints[1].name != "Office" {
		t.Errorf("the homepoints are %+v", gui.view.homepoints)
	}
}

func TestMovingAHomepoint(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	path := gui.current.path
	from := tester.on_map(40, 10)
	center := gui.view.camera.center
	tester.drag(from.Add(f32.Pt(2, 2)), from.Add(f32.Pt(30, 10)), from.Add(f32.Pt(52, -18)))
	if gui.view.camera.center != center {
		t.Error("the map moved")
	}
	home, ok := gui.selected_homepoint()
	x, y := gui.view.camera.screen_from_lat_lon(home.lat, home.lon)
	start_x, start_y := gui.view.camera.screen_from_lat_lon(40, 10)
	if !ok || !close_to(x-start_x, 50, 0.1) || !close_to(y-start_y, -20, 0.1) || home.radius != 50 {
		t.Errorf("the homepoint moved by %v, %v: %+v", x-start_x, y-start_y, home)
	}
	gui.save(false, func() {})
	if homes := read_homes(t, path); homes[1] != home {
		t.Errorf("the database has %+v", homes)
	}
}

func TestResizingAHomepoint(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	meters := gui.view.camera.meters_per_pixel(40)
	middle := tester.on_map(40, 10)
	edge := middle.Add(f32.Pt(float32(50/meters), 0))
	tester.drag(edge, middle.Add(f32.Pt(float32(80/meters), 0)))
	home, _ := gui.selected_homepoint()
	if !close_to(home.radius, 80, 1) || home.lat != 40 || home.lon != 10 {
		t.Errorf("the homepoint is %+v", home)
	}
	if gui.home_form.radius.Text() != format_radius(home.radius) {
		t.Errorf("the radius field says %q", gui.home_form.radius.Text())
	}

	// One that isn't selected can't be changed by accident.
	gui.deselect()
	steps := len(gui.edits.undo_steps)
	tester.drag(middle, middle.Add(f32.Pt(50, 0)))
	if len(gui.edits.undo_steps) != steps {
		t.Error("a homepoint that wasn't selected was moved")
	}
}

func TestDeletingAHomepoint(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	path := gui.current.path
	tester.press_key(key.NameDeleteForward)
	if len(gui.view.homepoints) != 1 || gui.view.has_home {
		t.Errorf("the homepoints are %+v", gui.view.homepoints)
	}
	gui.save(false, func() {})
	if homes := read_homes(t, path); len(homes) != 1 || homes[0].name != "home" {
		t.Errorf("the database has %+v", homes)
	}
	// Undo can bring it back even after that, with the same ID.
	gui.undo()
	gui.save(false, func() {})
	if homes := read_homes(t, path); len(homes) != 2 || homes[1] != (homepoint{id: 7, lat: 40, lon: 10, radius: 50, name: "Work", prune_level: 1}) {
		t.Errorf("after undoing, the database has %+v", homes)
	}
}

func TestTypingInAHomepointDoesNotDeleteIt(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	gui.home_form.wants_focus = true
	tester.frame()
	tester.frame()
	tester.press_key(key.NameDeleteBackward)
	tester.press_key("E")
	if len(gui.view.homepoints) != 2 || gui.view.tool != tool_select {
		t.Error("typing deleted the homepoint, or chose a tool")
	}
}

func TestHomepointConflicts(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	path := gui.current.path
	gui.home_form.name.SetText("Office")
	gui.submit_home_form()
	gui.add_homepoint(1, 2)
	change_database(t, path, "UPDATE homepoints SET radius = 99 WHERE id = 7")
	var question prompt
	var answer func(prompt_answer)
	gui.ask = func(asked prompt, answered func(prompt_answer)) { question, answer = asked, answered }
	gui.save(false, func() {})
	if !strings.HasPrefix(question.message, "1 homepoint was changed") {
		t.Errorf("the question is %q", question.message)
	}
	if homes := read_homes(t, path); len(homes) != 2 {
		t.Error("something was written before asking")
	}
	answer(answer_yes)
	tester.wait(t)
	homes := read_homes(t, path)
	if len(homes) != 3 || homes[2].name != "Work" || homes[2].radius != 99 {
		t.Errorf("the database has %+v", homes)
	}
	if !reflect.DeepEqual(gui.view.homepoints, homes) {
		t.Errorf("showing %+v, want %+v", gui.view.homepoints, homes)
	}
}

func TestPruningLevels(t *testing.T) {
	tester := home_tester(t)
	gui := tester.gui
	home, _ := gui.selected_homepoint()
	home.prune_level = 2
	gui.change_homepoint(home)
	gui.save(false, func() {})
	if homes := read_homes(t, gui.current.path); homes[1].prune_level != 2 {
		t.Errorf("the database has %+v", homes)
	}
}
