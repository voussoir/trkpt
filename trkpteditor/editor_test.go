package main

import (
	"fmt"
	"image"
	"path/filepath"
	"reflect"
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
	// These are held while dragging.
	modifiers  key.Modifiers
	gui        *editor
	router     input.Router
	operations op.Ops
	clock      time.Duration
	title      string
	choices    int
	quits      int
	enabled    map[menu_action]bool
	checked    map[menu_action]bool
}

func new_editor_tester(t *testing.T) *editor_tester {
	tiles := new_tile_store("http://127.0.0.1:0/{z}/{x}/{y}", "", func() {})
	t.Cleanup(tiles.close)
	source := new_loader(func() {})
	source.now = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(source.close)
	density := new_density_index(func() {})
	t.Cleanup(density.close)
	shaper := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))

	tester := &editor_tester{gui: new_editor(new_map_view(tiles, shaper), source, density, shaper)}
	tester.gui.location = time.UTC
	tester.checked = make(map[menu_action]bool)
	tester.gui.set_menu_checked = func(action menu_action, checked bool) { tester.checked[action] = checked }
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

// wait draws frames until everything has loaded.
func (tester *editor_tester) wait(t *testing.T) {
	t.Helper()
	wait_until(t, "the database", func() bool {
		tester.frame()
		source := tester.gui.source
		source.mutex.Lock()
		// It can finish after the frame, and then the result hasn't been used yet.
		is_busy := source.loading || source.result != nil
		source.mutex.Unlock()
		return !is_busy && tester.gui.wanted == nil && !tester.gui.density.snapshot().loading
	})
	tester.frame()
	tester.frame()
}

func (tester *editor_tester) drag(from f32.Point, steps ...f32.Point) {
	tester.drag_with(pointer.ButtonPrimary, from, steps...)
}

func (tester *editor_tester) drag_with(button pointer.Buttons, from f32.Point, steps ...f32.Point) {
	send := func(kind pointer.Kind, buttons pointer.Buttons, position f32.Point) {
		tester.clock += 10 * time.Millisecond
		tester.router.Queue(pointer.Event{
			Kind: kind, Source: pointer.Mouse, Buttons: buttons, Position: position, Time: tester.clock,
			Modifiers: tester.modifiers,
		})
		tester.frame()
		tester.frame()
	}
	send(pointer.Press, button, from)
	last := from
	for _, step := range steps {
		send(pointer.Move, button, step)
		last = step
	}
	send(pointer.Release, 0, last)
	tester.clock += time.Second
}

const (
	// The buttons at the top of the Days panel, which is 250 wide.
	test_day_buttons_y = toolbar_height_dp + panel_title_dp + pinned_row_dp/2
	test_previous_x    = 60
	test_next_x        = 190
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
		if want := (day{2026, time.December, date}).times(time.UTC); tester.gui.times != want {
			t.Fatalf("showing %s, want December %d", describe_shown(tester.gui), date)
		}
	}
	expect(9)
	if tester.title != "trkpt_test.db - trkpteditor" {
		t.Errorf("the title is %q", tester.title)
	}
	tester.click(test_next_x, test_day_buttons_y)
	tester.wait(t)
	expect(9)
	tester.click(test_previous_x, test_day_buttons_y)
	tester.wait(t)
	expect(4)
	tester.click(test_previous_x, test_day_buttons_y)
	tester.wait(t)
	expect(1)
	tester.click(test_previous_x, test_day_buttons_y)
	tester.wait(t)
	expect(1)
	tester.click(test_next_x, test_day_buttons_y)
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
	if !strings.Contains(tester.gui.problem, "missing.db") {
		t.Errorf("the message is %q", tester.gui.problem)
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

func two_device_database(t *testing.T) string {
	return database_with_points(t, []test_point{
		{"phone", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 5, 0},
		{"tablet", time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), 5, 0},
		{"tablet", time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC), 5, 0},
	})
}

// click_device_button clicks the eye or the lock beside a device's timeline.
func (tester *editor_tester) click_device_button(index int, is_eye bool) {
	panels := tester.gui.panels
	line := &tester.gui.timeline
	x := timeline_name_dp - scroll_bar_dp - device_button_dp/2
	if is_eye {
		x -= device_button_dp
	}
	top := 600 - panels.dock_size(&panels.bottom) + panel_title_dp
	y := top + line.row_height*index + line.row_height/2 - line.rows.Position.First*line.row_height - line.rows.Position.Offset
	tester.click(float32(x), float32(y))
}

func TestLockingADevice(t *testing.T) {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)
	tester.click_device_button(1, false)
	if tester.gui.devices[0].is_locked || !tester.gui.devices[1].is_locked {
		t.Fatal("the lock did not lock the second device")
	}
	if len(tester.gui.shown) != 2 {
		t.Error("locking a device hid it")
	}
	tester.click_device_button(1, false)
	if tester.gui.devices[1].is_locked {
		t.Error("the lock did not unlock the device")
	}
}

func TestManyDevicesCanBeScrolled(t *testing.T) {
	var points []test_point
	for index := range 20 {
		points = append(points, test_point{fmt.Sprintf("device %02d", index), time.Date(2026, 12, 9, index, 0, 0, 0, time.UTC), 5, 0})
	}
	tester := new_editor_tester(t)
	tester.gui.open(database_with_points(t, points))
	tester.wait(t)
	line := &tester.gui.timeline
	if line.row_height != timeline_row_dp {
		t.Errorf("the rows are %d high, want %d", line.row_height, timeline_row_dp)
	}

	// Every device can be reached, even though only a few fit.
	line.rows.ScrollTo(19)
	tester.frame()
	tester.frame()
	tester.click_device_button(19, true)
	if tester.gui.devices[19].is_visible || len(tester.gui.shown) != 19 {
		t.Error("the last device could not be hidden")
	}
}

func TestHidingADevice(t *testing.T) {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)
	if len(tester.gui.shown) != 2 {
		t.Fatalf("%d devices are showing, want 2", len(tester.gui.shown))
	}
	for _, device := range tester.gui.devices {
		if !device.is_visible || device.is_locked {
			t.Errorf("%s should start visible and unlocked", device.device_id)
		}
	}

	tester.click_device_button(0, true)
	if len(tester.gui.shown) != 1 || tester.gui.shown[0].device_id != "tablet" {
		t.Fatalf("after hiding the phone, %+v is showing", tester.gui.shown)
	}

	// The setting is kept when moving to another day.
	tester.gui.show_day(day{2026, time.December, 1})
	tester.wait(t)
	if len(tester.gui.shown) != 0 || len(tester.gui.current.tracks) != 1 {
		t.Error("the hidden device came back on another day")
	}
}

func TestDaysPanel(t *testing.T) {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)

	var listed []day
	for _, row := range tester.gui.days.rows {
		listed = append(listed, row.day)
	}
	want := []day{{2026, time.December, 9}, {2026, time.December, 4}, {2026, time.December, 1}}
	if !reflect.DeepEqual(listed, want) {
		t.Fatalf("listed %v, want %v", listed, want)
	}

	tester.gui.click_day(want[2], false)
	tester.wait(t)
	if describe_shown(tester.gui) != "2026-12-01 00:00:00 to 2026-12-02 00:00:00" {
		t.Errorf("showing %s", describe_shown(tester.gui))
	}
	tester.gui.click_day(want[1], true)
	tester.wait(t)
	if describe_shown(tester.gui) != "2026-12-01 00:00:00 to 2026-12-05 00:00:00" || len(tester.gui.shown) != 2 {
		t.Errorf("showing %s with %d devices", describe_shown(tester.gui), len(tester.gui.shown))
	}
}

func TestOnlyTheLatestRangeIsLoaded(t *testing.T) {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)
	for date := 1; date <= 9; date++ {
		tester.gui.show_day(day{2026, time.December, date})
	}
	tester.gui.show_day(day{2026, time.December, 4})
	tester.wait(t)
	if want := (day{2026, time.December, 4}).times(time.UTC); tester.gui.current.times != want || tester.gui.times != want {
		t.Errorf("showing %s", describe_shown(tester.gui))
	}
	if len(tester.gui.shown) != 1 {
		t.Errorf("%d devices are showing, want 1", len(tester.gui.shown))
	}
}

func TestHiddenDevicesAreLeftOutOfTheDays(t *testing.T) {
	tester := new_editor_tester(t)
	gui := tester.gui
	// The phone has the 1st and 9th, and the tablet has the 4th and 9th.
	gui.open(two_device_database(t))
	tester.wait(t)
	listed := func() map[int]int {
		tester.frame()
		totals := make(map[int]int)
		for _, row := range gui.days.rows {
			totals[row.day.date] = row.total
		}
		return totals
	}
	height := gui.view.camera.height
	if got := listed(); !reflect.DeepEqual(got, map[int]int{1: 1, 4: 1, 9: 2}) {
		t.Errorf("the days are %v", got)
	}

	gui.devices[1].is_visible = false
	gui.refresh_shown()
	if got := listed(); !reflect.DeepEqual(got, map[int]int{1: 1, 9: 1}) {
		t.Errorf("without the tablet, the days are %v", got)
	}
	// Its row stays in the timeline, but is empty.
	tester.frame()
	if rows := gui.timeline.rows.row_count; rows != 2 || gui.view.camera.height != height {
		t.Errorf("the timeline has %d rows, and the map went from %v to %v high", rows, height, gui.view.camera.height)
	}
	snapshot := gui.density.snapshot()
	phone := gui.timeline_counts(snapshot, gui.devices[0])
	if tablet := gui.timeline_counts(snapshot, gui.devices[1]); len(phone) != 2 || len(tablet) != 0 {
		t.Errorf("the timeline shows %v for the phone and %v for the tablet", phone, tablet)
	}

	// The 4th is skipped in both directions.
	gui.show_previous_day()
	tester.wait(t)
	if describe_shown(gui) != "2026-12-01 00:00:00 to 2026-12-02 00:00:00" {
		t.Errorf("the previous day is %s", describe_shown(gui))
	}
	if has_previous, has_next := gui.has_neighbors(); has_previous || !has_next {
		t.Errorf("has previous is %v, and has next is %v", has_previous, has_next)
	}
	gui.show_next_day()
	tester.wait(t)
	if describe_shown(gui) != "2026-12-09 00:00:00 to 2026-12-10 00:00:00" {
		t.Errorf("the next day is %s", describe_shown(gui))
	}

	gui.devices[0].is_visible = false
	gui.refresh_shown()
	if got := listed(); len(got) != 0 {
		t.Errorf("with everything hidden, the days are %v", got)
	}
	if has_previous, has_next := gui.has_neighbors(); has_previous || has_next {
		t.Error("there are days to go to with everything hidden")
	}

	gui.devices[0].is_visible = true
	gui.devices[1].is_visible = true
	gui.refresh_shown()
	if got := listed(); !reflect.DeepEqual(got, map[int]int{1: 1, 4: 1, 9: 2}) {
		t.Errorf("with everything back, the days are %v", got)
	}
}

// describe_times is only for reading the results of tests.
func describe_times(times time_range, location *time.Location) string {
	format := func(moment int64) string {
		return time.UnixMilli(moment).In(location).Format(time_field_format)
	}
	return format(times.start) + " to " + format(times.end)
}

func describe_shown(gui *editor) string {
	return describe_times(gui.times, gui.location)
}
