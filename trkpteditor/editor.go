package main

import (
	"errors"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	toolbar_height_dp = 36
	ui_wide_gap_dp    = 14
	go_to_width_dp    = 180
)

// A device_layer is how one device is shown, like a layer in a drawing program.
type device_layer struct {
	device_id  string
	is_visible bool
	is_locked  bool

	row_button     widget.Clickable
	visible_button widget.Clickable
	locked_button  widget.Clickable
}

// An editor is the whole contents of the window.
type editor struct {
	view    *map_view
	source  *loader
	density *density_index
	kit     *ui_kit
	panels  *panel_area

	// The window provides these, so that tests can run without one.
	choose_file   func()
	save_settings func(settings)
	save_gpx      func(name string, tracks []device_track)
	set_title     func(string)
	quit          func()
	// ask shows a question, and calls the function with the answer.
	ask func(question prompt, answered func(prompt_answer))
	// run_in_background runs a job away from the window. The job returns what to
	// do afterwards, which runs between frames.
	run_in_background func(job func() func())
	set_menu_enabled  func(menu_action, bool)
	// set_unsaved says whether quitting would lose anything.
	set_unsaved      func(bool)
	set_menu_checked func(menu_action, bool)
	// Some platforms leave the menu's shortcuts for the program to handle.
	handle_shortcuts bool

	location *time.Location
	current  *loaded_view
	problem  string
	// Something that went well, which is worth mentioning.
	notice string
	// The range that should be showing. It can be ahead of what has loaded.
	times time_range
	// The next range to load, once the loader is free.
	wanted *wanted_times

	devices []*device_layer
	// The tracks on the map, after leaving out everything that is hidden.
	shown []device_track
	// The statistics of each of those tracks.
	stats []track_stats
	// The points that would be showing if they weren't erased.
	erased_tracks *track_layer

	edits    *edit_log
	stroke   *stroke
	controls editing_controls
	// What the file was like when it was last read or saved.
	fingerprint file_fingerprint
	is_saving   bool
	// What to do once saving is finished.
	after_save func()
	// The window can close without asking.
	can_close bool
	// A database was opened on purpose, so unsaved changes have been dealt with.
	is_opening bool

	previous_button widget.Clickable
	next_button     widget.Clickable

	device_list scroll_list
	days        days_panel
	visits      visits_panel
	homepoints  homepoints_panel
	details     details_panel
	timeline    timeline

	here_button widget.Clickable
	go_to_field widget.Editor
	// Text that couldn't be read as coordinates.
	go_to_problem bool
	zones         zones_panel
	zone_button   widget.Clickable
}

type wanted_times struct {
	times      time_range
	should_fit bool
}

func new_editor(view *map_view, source *loader, density *density_index, shaper *text.Shaper) *editor {
	kit := new_ui_kit(shaper)
	gui := &editor{
		view:              view,
		source:            source,
		density:           density,
		kit:               kit,
		panels:            new_panel_area(kit),
		choose_file:       func() {},
		save_settings:     func(settings) {},
		save_gpx:          func(string, []device_track) {},
		set_title:         func(string) {},
		quit:              func() {},
		set_unsaved:       func(bool) {},
		ask:               func(prompt, func(prompt_answer)) {},
		run_in_background: func(job func() func()) { job()() },
		set_menu_enabled:  func(menu_action, bool) {},
		set_menu_checked:  func(menu_action, bool) {},
		location:          time.Local,
	}
	gui.edits = new_edit_log()
	gui.erased_tracks = new_track_layer()
	view.on_stroke = gui.continue_stroke
	view.on_stroke_end = gui.end_stroke
	view.layout_controls = gui.layout_brush_panel
	gui.visits.alone = -1
	gui.go_to_field.SingleLine = true
	gui.go_to_field.Submit = true
	gui.add_panels()
	gui.panels.changed = gui.settings_changed
	view.on_click = gui.click_map
	return gui
}

func (gui *editor) add_panels() {
	gui.panels.add(panel_devices, "Devices", 240, 200, gui.layout_devices_panel)
	gui.panels.add(panel_days, "Days", 240, 320, gui.layout_days_panel)
	gui.panels.add(panel_visits, "Visits", 260, 360, gui.layout_visits_panel)
	gui.panels.add(panel_homepoints, "Homepoints", 260, 260, gui.layout_homepoints_panel)
	gui.panels.add(panel_details, "Details", 260, 320, gui.layout_details_panel)
	gui.panels.add(panel_time_zone, "Time zone", 320, 360, gui.layout_zones_panel)
	gui.reset_panels()
}

// reset_panels puts the panels in their original places.
func (gui *editor) reset_panels() {
	gui.panels.floating = nil
	gui.panels.left = dock{Width: 250, Groups: []*dock_group{
		{Panels: []panel_id{panel_devices}, Active: panel_devices, Weight: 0.3},
		{Panels: []panel_id{panel_days, panel_visits, panel_homepoints}, Active: panel_days, Weight: 0.7},
	}}
	gui.panels.right = dock{Width: 250, Groups: []*dock_group{
		{Panels: []panel_id{panel_details}, Active: panel_details, Weight: 1},
	}}
	// This only opens from the button on the timeline.
	zone_state := &gui.panels.panels[panel_time_zone].state
	zone_state.IsOpen = false
	// The bottom right corner, since floating panels are kept inside.
	zone_state.X, zone_state.Y = 1<<16, 1<<16
}

// open replaces the open database. Call confirm_unsaved first.
func (gui *editor) open(path string) {
	gui.problem = ""
	gui.wanted = nil
	gui.is_opening = true
	gui.source.open_latest(path, gui.location)
}

// show_times changes the range of times that is showing. For "When was I here", it
// narrows down the points that were found. This can be called for every movement
// of the mouse.
func (gui *editor) show_times(times time_range, should_fit bool) {
	if !gui.is_here() {
		gui.load_times(times, should_fit)
		return
	}
	if times.end <= times.start {
		return
	}
	gui.problem = ""
	gui.times = times
	gui.refresh_shown()
	gui.view.fit_requested = should_fit
}

// load_times shows every point in a range of times, wherever they are. Only the
// latest range is loaded.
func (gui *editor) load_times(times time_range, should_fit bool) {
	if gui.current == nil || times.end <= times.start {
		return
	}
	gui.problem = ""
	gui.times = times
	gui.wanted = &wanted_times{times: times, should_fit: should_fit}
	gui.refresh_shown()
}

func (gui *editor) show_day(chosen day) {
	gui.load_times(chosen.times(gui.location), true)
}

func (gui *editor) show_previous_day() {
	if gui.current == nil {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	gui.source.open_previous_day(gui.current.path, gui.times.start, gui.hidden_devices(), gui.location)
}

func (gui *editor) show_next_day() {
	if gui.current == nil {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	gui.source.open_next_day(gui.current.path, gui.times.end, gui.hidden_devices(), gui.location)
}

// has_neighbors is whether there are other days to go to in each direction.
func (gui *editor) has_neighbors() (has_previous bool, has_next bool) {
	snapshot := gui.density.snapshot()
	if snapshot.loading {
		// This doesn't know about hidden devices, but it's available right away.
		return gui.current.has_previous, gui.current.has_next
	}
	times, found := snapshot.times(gui.hidden_devices())
	return found && times.start < gui.times.start, found && times.end > gui.times.end
}

func (gui *editor) handle_loading() {
	if result := gui.source.take_result(); result != nil {
		gui.handle_result(result)
	}
	if gui.wanted != nil && gui.current != nil && !gui.source.is_loading() {
		wanted := gui.wanted
		gui.wanted = nil
		gui.source.open_times(gui.current.path, wanted.times, wanted.should_fit)
	}
}

func (gui *editor) handle_result(result *load_result) {
	is_opening := gui.is_opening
	gui.is_opening = false
	if result.err != nil {
		// Whatever was open before stays open.
		gui.problem = result.err.Error()
		if !errors.Is(result.err, err_no_more_days) && gui.current != nil {
			gui.times = gui.current.times
			gui.refresh_shown()
		}
		return
	}

	gui.view.end_stroke(false)
	if result.view.area != nil && gui.view.tool != tool_restore && !gui.has_remaining(result.view.tracks) {
		gui.problem = "There are no points in this area."
		return
	}

	was_shown := gui.times
	is_new := is_opening || gui.current == nil || gui.current.path != result.view.path
	was_changed := !is_new && result.view.fingerprint != gui.fingerprint
	gui.fingerprint = result.view.fingerprint
	gui.current = result.view
	if is_new {
		gui.edits = new_edit_log()
		gui.devices = nil
		gui.visits = visits_panel{alone: -1}
		gui.deselect()
		gui.density.start(result.view.path)
		gui.update_title()
	} else if was_changed {
		// Another program has written to the file. What was just read is up to
		// date, but nothing from before is.
		clear(gui.edits.saved)
		gui.visits = visits_panel{alone: -1}
		gui.density.start(result.view.path)
		for _, change := range gui.edits.unsaved() {
			gui.adjust_density(change)
		}
	}
	gui.update_devices(result.view.device_ids)
	if gui.wanted == nil {
		gui.times = result.view.times
	}
	gui.view.homepoints = result.view.homepoints
	if result.view.area != nil {
		gui.receive_visits(result.view)
		gui.timeline.show(gui.times)
	}
	gui.refresh_shown()
	if result.view.should_fit {
		gui.view.fit_requested = true
		// Keep the timeline where it is if the new range is already in view.
		window := gui.timeline.window
		is_inside := gui.times.start >= window.start && gui.times.end <= window.end
		if is_new || !is_inside || gui.times.end-gui.times.start != was_shown.end-was_shown.start {
			gui.timeline.show(gui.times)
		}
	}
}

// update_devices keeps the settings of devices that were already listed.
func (gui *editor) update_devices(device_ids []string) {
	existing := make(map[string]*device_layer)
	for _, device := range gui.devices {
		existing[device.device_id] = device
	}
	gui.devices = make([]*device_layer, len(device_ids))
	for index, device_id := range device_ids {
		device := existing[device_id]
		if device == nil {
			device = &device_layer{device_id: device_id, is_visible: true}
		}
		gui.devices[index] = device
	}
}

// refresh_shown must be called after anything that changes which points are
// visible.
func (gui *editor) refresh_shown() {
	var erased []device_track
	gui.shown = nil
	gui.stats = nil
	gui.view.searched_area = nil
	if gui.current != nil {
		gui.view.searched_area = gui.current.area
		for index, track := range gui.current.tracks {
			if !gui.devices[track.device_index].is_visible {
				continue
			}
			if gui.is_here() {
				track.points = gui.visits.visible_points(index, track.points)
			}
			remaining, erased_points := gui.edits.split(filter_times(track.points, gui.times))
			if len(erased_points) > 0 {
				track.points = erased_points
				erased = append(erased, track)
			}
			track.points = remaining
			if len(track.points) > 0 {
				gui.shown = append(gui.shown, track)
				gui.stats = append(gui.stats, measure_track(track.points))
			}
		}
	}
	gui.notice = ""
	gui.view.tracks.set_tracks(gui.shown)
	gui.set_erased(erased)
	if selected := gui.view.selected_point; selected != nil && !gui.is_shown(*selected) {
		gui.view.selected_point = nil
	}
}

func (gui *editor) set_erased(tracks []device_track) {
	gui.erased_tracks.set_tracks(tracks)
	var dots []dot
	for _, track := range gui.erased_tracks.tracks {
		for _, position := range track.points {
			dots = append(dots, dot{position: position, device_index: track.source.device_index})
		}
	}
	gui.view.erased.set(dots)
}

// has_remaining is whether any of the points haven't been erased.
func (gui *editor) has_remaining(tracks []device_track) bool {
	for _, track := range tracks {
		for index := range track.points {
			if !gui.edits.is_deleted(&track.points[index]) {
				return true
			}
		}
	}
	return false
}

func (gui *editor) is_shown(point trkpt) bool {
	for _, track := range gui.shown {
		if track.device_id == point.device_id {
			found := filter_times(track.points, time_range{start: point.time, end: point.time + 1})
			return len(found) > 0
		}
	}
	return false
}

// click_map selects whatever is under the mouse.
func (gui *editor) click_map(x float64, y float64) {
	camera := &gui.view.camera
	gui.deselect()
	if camera.zoom >= point_zoom {
		if point, ok := gui.view.tracks.find_point(camera, x, y, point_click_dp*camera.density); ok {
			gui.view.selected_point = &point
			return
		}
	}
	if home, ok := gui.view.find_homepoint(x, y, home_click_dp*camera.density); ok {
		gui.select_homepoint(home)
	}
}

// finish_export reports the result of exporting.
func (gui *editor) finish_export(path string, err error) {
	gui.notice = ""
	gui.problem = ""
	if err != nil {
		gui.problem = err.Error()
		return
	}
	gui.notice = "Exported " + filepath.Base(path)
}

// settings_changed is called when there is something new to remember.
func (gui *editor) settings_changed() {
	gui.save_settings(gui.current_settings())
}

func (gui *editor) layout(gtx layout.Context) layout.Dimensions {
	gui.handle_loading()
	gui.handle_keys(gtx)
	gui.handle_toolbar(gtx)
	gui.handle_editing(gtx)
	gui.update_menu()

	size := gtx.Constraints.Max
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	toolbar_height := gtx.Dp(toolbar_height_dp)
	place(gtx, image.Rect(0, 0, size.X, toolbar_height), gui.layout_toolbar)
	timeline_top := size.Y - gui.timeline_height(gtx)
	place(gtx, image.Rect(0, timeline_top, size.X, size.Y), gui.layout_timeline)
	place(gtx, image.Rect(0, toolbar_height, size.X, timeline_top), func(gtx layout.Context) layout.Dimensions {
		return gui.panels.layout(gtx, gui.view.layout)
	})
	return layout.Dimensions{Size: size}
}

func (gui *editor) update_menu() {
	gui.set_menu_enabled(menu_fit_track, len(gui.shown) > 0)
	gui.set_menu_enabled(menu_export, len(gui.shown) > 0)
	gui.set_menu_enabled(menu_save, gui.has_unsaved() && !gui.is_saving)
	gui.set_unsaved(gui.has_unsaved() || gui.is_saving)
	gui.set_menu_enabled(menu_undo, len(gui.edits.undo_steps) > 0)
	gui.set_menu_enabled(menu_redo, len(gui.edits.redo_steps) > 0)
	gui.set_menu_checked(menu_move, gui.view.tool == tool_move)
	gui.set_menu_checked(menu_eraser, gui.view.tool == tool_eraser)
	gui.set_menu_checked(menu_restore, gui.view.tool == tool_restore)
	gui.set_menu_enabled(menu_previous_day, gui.current != nil)
	gui.set_menu_enabled(menu_next_day, gui.current != nil)
	gui.set_menu_enabled(menu_when_was_i_here, gui.current != nil)
	for action, id := range menu_panels {
		gui.set_menu_checked(action, gui.panels.is_open(id))
	}
	gui.set_menu_checked(menu_dark_mode, theme.is_dark)
	gui.set_menu_checked(menu_timeline, !gui.timeline.is_closed)
	gui.set_menu_checked(menu_hide_panels, gui.panels.is_hidden)
}

func (gui *editor) handle_menu(action menu_action) {
	camera := &gui.view.camera
	if id, ok := menu_panels[action]; ok {
		if gui.panels.is_open(id) && !gui.panels.is_hidden {
			gui.panels.hide(id)
		} else {
			gui.panels.show(id)
		}
		return
	}
	switch action {
	case menu_open:
		gui.confirm_unsaved(gui.choose_file)
	case menu_save:
		gui.save(false, func() {})
	case menu_undo:
		gui.undo()
	case menu_redo:
		gui.redo()
	case menu_move:
		gui.set_tool(tool_move)
	case menu_eraser:
		gui.set_tool(tool_eraser)
	case menu_restore:
		gui.set_tool(tool_restore)
	case menu_export:
		// These tracks are never changed, only replaced, so they can be written
		// while the map moves on to something else.
		if len(gui.shown) > 0 {
			gui.save_gpx(suggest_gpx_name(gui.shown, gui.location), gui.shown)
		}
	case menu_quit:
		gui.request_quit()
	case menu_zoom_in:
		camera.step_zoom(1, camera.width/2, camera.height/2)
	case menu_zoom_out:
		camera.step_zoom(-1, camera.width/2, camera.height/2)
	case menu_fit_track:
		gui.view.fit_requested = true
	case menu_previous_day:
		gui.show_previous_day()
	case menu_next_day:
		gui.show_next_day()
	case menu_when_was_i_here:
		gui.when_was_i_here()
	case menu_timeline:
		if gui.panels.is_hidden {
			gui.panels.is_hidden = false
			gui.timeline.is_closed = false
		} else {
			gui.timeline.is_closed = !gui.timeline.is_closed
		}
		gui.settings_changed()
	case menu_dark_mode:
		gui.set_dark_mode(!theme.is_dark)
		gui.settings_changed()
	case menu_reset_panels:
		for _, current := range gui.panels.panels {
			current.state.IsOpen = true
		}
		gui.panels.is_hidden = false
		gui.timeline.is_closed = false
		gui.reset_panels()
		gui.settings_changed()
	case menu_hide_panels:
		gui.panels.is_hidden = !gui.panels.is_hidden
	}
}

func (gui *editor) handle_keys(gtx layout.Context) {
	if !gui.handle_shortcuts {
		return
	}
	for _, contents := range application_menus(true) {
		for _, item := range contents.items {
			if item.shortcut == "" {
				continue
			}
			filter := key.Filter{Name: item.shortcut, Required: key.ModShortcut}
			if item.has_shift {
				filter.Required |= key.ModShift
			}
			if item.shortcut == "+" {
				// Plus needs Shift on some keyboards.
				filter.Optional = key.ModShift
			}
			for {
				received, ok := gtx.Event(filter)
				if !ok {
					break
				}
				if pressed, ok := received.(key.Event); ok && pressed.State == key.Press {
					gui.handle_menu(item.action)
				}
			}
		}
	}
}

func (gui *editor) handle_toolbar(gtx layout.Context) {
	for gui.previous_button.Clicked(gtx) {
		gui.show_previous_day()
	}
	for gui.next_button.Clicked(gtx) {
		gui.show_next_day()
	}
	for gui.here_button.Clicked(gtx) {
		gui.when_was_i_here()
	}
	for {
		received, ok := gui.go_to_field.Update(gtx)
		if !ok {
			break
		}
		switch received.(type) {
		case widget.ChangeEvent:
			gui.go_to_problem = false
		case widget.SubmitEvent:
			gui.submit_go_to()
		}
	}
	for gui.zone_button.Clicked(gtx) {
		if gui.panels.is_visible(panel_time_zone) {
			gui.panels.hide(panel_time_zone)
		} else {
			gui.panels.show(panel_time_zone)
		}
	}
}

func (gui *editor) layout_toolbar(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	fill(gtx, image.Rect(0, size.Y-one_dp(gtx), size.X, size.Y), theme.border)

	var children []layout.FlexChild
	add := func(widget layout.Widget) {
		children = append(children, layout.Rigid(widget))
	}
	add_gap := func(width unit.Dp) {
		add(layout.Spacer{Width: width}.Layout)
	}
	if gui.current != nil {
		has_previous, has_next := gui.has_neighbors()
		add(func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &gui.previous_button, button_look{icon: "previous", is_disabled: !has_previous})
		})
		add(func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &gui.next_button, button_look{icon: "next", is_disabled: !has_next})
		})
		add_gap(ui_gap_dp)
		add(func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &gui.here_button, button_look{
				icon: "when_was_i_here", label: "When was I here", is_selected: gui.is_here(),
			})
		})
		add_gap(ui_gap_dp)
		add(gui.layout_tool_buttons)
		add_gap(ui_wide_gap_dp)
		add(gui.kit.label_widget(gui.describe_view(), theme.text))
		add_gap(ui_wide_gap_dp)
	} else {
		add_gap(ui_padding_dp)
	}
	children = append(children, layout.Flexed(1, gui.layout_status))
	if gui.current != nil {
		add(gui.layout_save_buttons)
		add_gap(ui_gap_dp)
	}
	add(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(go_to_width_dp), size.Y-2*gtx.Dp(5)))
		return gui.kit.text_field(gtx, &gui.go_to_field, "Go to latitude, longitude", gui.go_to_problem)
	})
	add_gap(ui_padding_dp)

	gtx.Constraints.Min = image.Pt(size.X, size.Y-one_dp(gtx))
	gtx.Constraints.Max = gtx.Constraints.Min
	layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	return layout.Dimensions{Size: size}
}

// describe_view says what is showing, such as a day or a range of times.
func (gui *editor) describe_view() string {
	description := describe_times(gui.times, gui.location)
	if gui.is_here() {
		return "Here, " + description
	}
	return description
}

func (gui *editor) layout_status(gtx layout.Context) layout.Dimensions {
	message, value := "", theme.text_faded
	switch {
	case gui.problem != "":
		message, value = gui.problem, theme.problem
	case gui.is_saving:
		message = "Saving..."
	case gui.source.is_loading():
		message = "Loading..."
	case gui.notice != "":
		message = gui.notice
	case gui.current == nil:
		message = "Open a trkpt database to begin."
	case len(gui.shown) == 0 && len(gui.current.tracks) > 0:
		message = "Every point in this range is hidden or erased."
	case len(gui.shown) == 0:
		message = "There are no points in this range."
	}
	return gui.kit.label(gtx, message, value)
}

func (gui *editor) submit_go_to() {
	lat, lon, ok := parse_coordinates(gui.go_to_field.Text())
	gui.go_to_problem = !ok
	if ok {
		gui.view.camera.go_to(lat, lon)
	}
}

// parse_coordinates accepts a latitude and longitude separated by a comma, a
// slash or a space.
func parse_coordinates(text string) (lat float64, lon float64, ok bool) {
	parts := strings.FieldsFunc(text, func(character rune) bool {
		return character == ',' || character == '/' || unicode.IsSpace(character)
	})
	if len(parts) != 2 {
		return 0, 0, false
	}
	lat, lat_error := strconv.ParseFloat(parts[0], 64)
	lon, lon_error := strconv.ParseFloat(parts[1], 64)
	// This is written so that NaN is refused too.
	if lat_error != nil || lon_error != nil || !(math.Abs(lat) <= 90) || !(math.Abs(lon) <= 180) {
		return 0, 0, false
	}
	return lat, lon, true
}
