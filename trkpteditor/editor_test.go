package main

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
)

// An editor_tester runs the whole window's contents without a window.
type editor_tester struct {
	gui        *editor
	router     input.Router
	operations op.Ops
	clock      time.Duration
	title      string
	choices    int
	quits      int
	enabled    map[menu_action]bool
}

func new_editor_tester(t *testing.T) *editor_tester {
	tiles := new_tile_store("http://127.0.0.1:0/{z}/{x}/{y}", "", func() {})
	t.Cleanup(tiles.close)
	source := new_loader(time.UTC, func() {})
	source.now = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(source.close)
	shaper := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))

	tester := &editor_tester{gui: new_editor(new_map_view(tiles, shaper), source, shaper)}
	tester.gui.set_title = func(title string) { tester.title = title }
	tester.gui.choose_file = func() { tester.choices++ }
	tester.gui.quit = func() { tester.quits++ }
	tester.enabled = make(map[menu_action]bool)
	tester.gui.set_menu_enabled = func(action menu_action, enabled bool) { tester.enabled[action] = enabled }
	tester.frame()
	tester.frame()
	return tester
}

func (tester *editor_tester) frame() {
	tester.operations.Reset()
	tester.gui.layout(layout.Context{
		Ops:         &tester.operations,
		Source:      tester.router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1000, 600)),
		Now:         time.Unix(0, 0).Add(tester.clock),
	})
	tester.router.Frame(&tester.operations)
}

func (tester *editor_tester) click(x float32, y float32) {
	for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		tester.clock += time.Second
		pressed := pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(x, y), Time: tester.clock}
		if kind == pointer.Press {
			pressed.Buttons = pointer.ButtonPrimary
		}
		tester.router.Queue(pressed)
		tester.frame()
		tester.frame()
	}
}

func (tester *editor_tester) wait(t *testing.T) {
	t.Helper()
	wait_until(t, "the database", func() bool { return !tester.gui.source.is_loading() })
	tester.frame()
	tester.frame()
}

const (
	test_status_y   = 600 - bar_height_dp/2
	test_previous_x = 30
	test_next_x     = 140
)

func TestMenuActions(t *testing.T) {
	tester := new_editor_tester(t)
	camera := &tester.gui.view.camera
	tester.gui.handle_menu(menu_open)
	tester.gui.handle_menu(menu_quit)
	if tester.choices != 1 || tester.quits != 1 {
		t.Errorf("Open ran %d times and Quit ran %d times", tester.choices, tester.quits)
	}
	tester.gui.handle_menu(menu_zoom_in)
	tester.gui.handle_menu(menu_zoom_in)
	tester.gui.handle_menu(menu_zoom_out)
	if camera.zoom != 4 {
		t.Errorf("the zoom is %v, want 4", camera.zoom)
	}
}

func TestFitTrackIsOnlyEnabledWithATrack(t *testing.T) {
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 5, 0},
	})
	tester := new_editor_tester(t)
	if tester.enabled[menu_fit_track] {
		t.Error("Fit track is enabled without a track")
	}
	tester.gui.open(path)
	tester.wait(t)
	if !tester.enabled[menu_fit_track] {
		t.Error("Fit track is disabled with a track")
	}

	camera := &tester.gui.view.camera
	fitted := *camera
	camera.pan(f32.Pt(5000, 5000))
	tester.gui.handle_menu(menu_fit_track)
	tester.frame()
	if *camera != fitted {
		t.Errorf("the camera is %+v, want %+v", *camera, fitted)
	}
}

func TestShortcuts(t *testing.T) {
	tester := new_editor_tester(t)
	press := func(name key.Name, modifiers key.Modifiers) {
		tester.router.Queue(key.Event{Name: name, Modifiers: modifiers, State: key.Press})
		tester.frame()
	}

	press("O", key.ModShortcut)
	if tester.choices != 0 {
		t.Error("a shortcut was handled twice, by the menu bar and the program")
	}

	tester.gui.handle_shortcuts = true
	tester.frame()
	press("O", key.ModShortcut)
	press("O", 0)
	if tester.choices != 1 {
		t.Errorf("the dialog was shown %d times, want 1", tester.choices)
	}
	press("+", key.ModShortcut)
	press("+", key.ModShortcut|key.ModShift)
	press("-", key.ModShortcut)
	if zoom := tester.gui.view.camera.zoom; zoom != 4 {
		t.Errorf("the zoom is %v, want 4", zoom)
	}
}

func TestChangingDays(t *testing.T) {
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), 5, 0},
	})
	tester := new_editor_tester(t)
	tester.gui.open(path)
	tester.wait(t)

	expect := func(date int) {
		t.Helper()
		if tester.gui.current == nil || tester.gui.current.day.date != date {
			t.Fatalf("showing %v, want December %d", tester.gui.current, date)
		}
	}
	expect(9)
	if tester.title != "trkpt_test.db - trkpteditor" {
		t.Errorf("the title is %q", tester.title)
	}
	tester.click(test_next_x, test_status_y)
	tester.wait(t)
	expect(9)
	tester.click(test_previous_x, test_status_y)
	tester.wait(t)
	expect(4)
	tester.click(test_previous_x, test_status_y)
	tester.wait(t)
	expect(1)
	tester.click(test_previous_x, test_status_y)
	tester.wait(t)
	expect(1)
	tester.click(test_next_x, test_status_y)
	tester.wait(t)
	expect(4)
}

func TestAFailedOpenKeepsWhatWasOpen(t *testing.T) {
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 5, 0},
	})
	tester := new_editor_tester(t)
	tester.gui.open(path)
	tester.wait(t)
	opened := tester.gui.current

	tester.gui.open(filepath.Join(t.TempDir(), "missing.db"))
	tester.wait(t)
	if tester.gui.current != opened {
		t.Error("the open database was closed")
	}
	if message, _ := tester.gui.status_message(); !strings.Contains(message, "missing.db") {
		t.Errorf("the message is %q", message)
	}
}

func TestFormatPoints(t *testing.T) {
	for count, want := range map[int]string{
		0: "0 points", 1: "1 point", 999: "999 points", 1000: "1,000 points", 1234567: "1,234,567 points",
	} {
		if got := format_points(count); got != want {
			t.Errorf("%d became %q, want %q", count, got, want)
		}
	}
}
