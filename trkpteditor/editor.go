package main

import (
	"errors"
	"image"
	"path/filepath"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"
)

const (
	toolbar_height_dp = 36
	ui_wide_gap_dp    = 14
	// Buttons that stay at the top of a panel while its list scrolls.
	pinned_row_dp        = 32
	toolbar_separator_dp = 22
	// How much of the left side the days have, with the tracks below them.
	days_weight = 0.4
)

// A device_layer is how one device is shown, like a layer in a drawing program.
type device_layer struct {
	device_id  string
	is_visible bool
	is_locked  bool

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
	// set_recent changes what is in the Open Recent menu.
	set_recent func([]menu_item)
	// set_unsaved says whether quitting would lose anything.
	set_unsaved func(bool)
	// show_popup shows a menu at the mouse.
	show_popup       func([]menu_item)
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

	// The files that were opened most recently, with the latest first.
	recent []string

	devices []*device_layer
	// The tracks on the map, after leaving out everything that is hidden.
	shown []device_track
	// The statistics of each of those tracks.
	stats []track_stats
	// The points that would be showing if they weren't erased.
	erased_tracks *track_layer

	// Points that are less accurate than this are hidden.
	max_accuracy float64
	// How many more points would be showing without that.
	inaccurate_count int
	accuracy         accuracy_panel
	// Whether the limit has changed, but the slider hasn't been let go yet.
	is_accuracy_changing bool
	// The tracks that were unticked before that.
	accuracy_hidden []track_span

	edits            *edit_log
	stroke           *stroke
	drag             object_drag
	selection        selection
	home_form        home_form
	was_in_home_form bool
	// The place that was right-clicked.
	context_lat float64
	context_lon float64
	controls    editing_controls
	// The text field that was being typed in during the last frame, or nil.
	typing_field *widget.Editor
	// What the file was like when it was last read or saved.
	fingerprint file_fingerprint
	is_saving   bool
	// What to do once saving is finished.
	after_save func()
	// The window can close without asking.
	can_close bool
	// A database was opened on purpose, so unsaved changes have been dealt with.
	is_opening bool

	previous_day_button   widget.Clickable
	next_day_button       widget.Clickable
	previous_track_button widget.Clickable
	next_track_button     widget.Clickable

	days       days_panel
	found      tracks_panel
	homepoints homepoints_panel
	details    details_panel
	timeline   timeline

	// The range from before "When was I here", and the one from before a search that
	// hasn't finished.
	before_search time_range
	searched_from time_range
	// What can be gone back to, with the latest at the end.
	history   []shown_state
	restoring *restored_state
	// Tracks that should be selected completely once they have loaded.
	growing *growing_tracks
	// Whether the loader is reading a range of times, which clears the area.
	is_loading_times bool
	// Whether it is looking for the previous or next day.
	is_stepping_days bool

	zones       zones_panel
	zone_button widget.Clickable
}

type wanted_times struct {
	times    time_range
	map_move map_move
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
		set_recent:        func([]menu_item) {},
		show_popup:        func([]menu_item) {},
		ask:               func(prompt, func(prompt_answer)) {},
		run_in_background: func(job func() func()) { job()() },
		set_menu_enabled:  func(menu_action, bool) {},
		set_menu_checked:  func(menu_action, bool) {},
		location:          time.Local,
		max_accuracy:      default_max_accuracy,
	}
	gui.edits = new_edit_log()
	gui.erased_tracks = new_track_layer()
	view.on_stroke = gui.continue_stroke
	view.on_stroke_end = gui.end_stroke
	view.begin_drag = gui.begin_object_drag
	view.continue_drag = gui.continue_object_drag
	view.end_drag = gui.end_object_drag
	view.on_lasso = gui.end_lasso
	view.on_right_click = gui.right_click_map
	view.on_clear_area = gui.clear_area
	view.on_search = gui.when_was_i_here
	view.layout_controls = gui.layout_tool_controls
	gui.add_panels()
	gui.panels.changed = gui.settings_changed
	view.on_click = gui.click_map
	return gui
}

func (gui *editor) add_panels() {
	gui.panels.add(panel_days, "Days", 240, 320, gui.layout_days_panel)
	gui.panels.add(panel_tracks, "Tracks", 260, 360, gui.layout_tracks_panel)
	gui.panels.add(panel_homepoints, "Homepoints", 260, 260, gui.layout_homepoints_panel)
	gui.panels.add(panel_details, "Details", 260, 320, gui.layout_details_panel)
	gui.panels.add(panel_timeline, "Timeline", 760, 200, gui.layout_timeline_panel)
	timeline := gui.panels.panels[panel_timeline]
	timeline.header = gui.layout_timeline_header
	timeline.header_width = timeline_header_dp
	gui.panels.add(panel_time_zone, "Time zone", 320, 360, gui.layout_zones_panel)
	gui.panels.add(panel_accuracy, "Accuracy filter", 300, 120, gui.layout_accuracy_panel)
	gui.reset_panels()
}

// reset_panels puts the panels in their original places.
func (gui *editor) reset_panels() {
	gui.panels.floating = nil
	gui.panels.left = dock{Size: 250, Groups: []*dock_group{
		{Panels: []panel_id{panel_days, panel_homepoints}, Active: panel_days, Weight: days_weight},
		{Panels: []panel_id{panel_tracks}, Active: panel_tracks, Weight: 1 - days_weight},
	}}
	gui.panels.right = dock{Size: 250, Groups: []*dock_group{
		{Panels: []panel_id{panel_details}, Active: panel_details, Weight: 1},
	}}
	gui.panels.bottom = dock{Size: 110, Groups: []*dock_group{
		{Panels: []panel_id{panel_timeline}, Active: panel_timeline, Weight: 1},
	}}
	for _, id := range popup_panels {
		gui.panels.panels[id].state.IsOpen = false
	}
}

// show_time_zones opens the list at the right, above the timeline if that is at
// the bottom.
func (gui *editor) show_time_zones() {
	panels := gui.panels
	state := &panels.panels[panel_time_zone].state
	bottom := float32(panels.size.Y-panels.dock_size(&panels.bottom)) / panels.density
	state.X = float32(panels.size.X)/panels.density - state.Width
	state.Y = bottom - state.Height
	panels.show(panel_time_zone)
}

// open replaces the open database. Call confirm_unsaved first.
func (gui *editor) open(path string) {
	gui.begin_loading()
	gui.is_opening = true
	gui.source.open_latest(path, gui.location)
}

// show_times changes the range of times that is showing. For "When was I here", it
// narrows down the points that were found. This can be called for every movement
// of the mouse.
func (gui *editor) show_times(times time_range, move map_move) {
	if !gui.is_here() {
		gui.load_times(times, move)
		return
	}
	if times.end <= times.start {
		return
	}
	gui.problem = ""
	gui.times = times
	gui.refresh_shown()
	gui.move_map(move)
}

// move_map must be called after refresh_shown.
func (gui *editor) move_map(move map_move) {
	if move == map_fits || (move == map_fits_if_empty && !gui.view.tracks.has_point_in_view(&gui.view.camera)) {
		gui.view.fit_requested = true
	}
}

// load_times shows every point in a range of times, wherever they are. Only the
// latest range is loaded.
func (gui *editor) load_times(times time_range, move map_move) {
	if gui.current == nil || times.end <= times.start {
		return
	}
	gui.problem = ""
	gui.times = times
	gui.restoring = nil
	gui.growing = nil
	gui.wanted = &wanted_times{times: times, map_move: move}
	gui.refresh_shown()
}

func (gui *editor) show_day(chosen day) {
	gui.choose_times(chosen.times(gui.location))
}

// choose_times is for choosing a whole range at once. During "When was I here", this
// narrows or widens it without leaving the area, and only moves the map if that's
// needed to see what was found.
func (gui *editor) choose_times(times time_range) {
	gui.remember()
	if !gui.is_here() {
		gui.load_times(times, map_fits)
		return
	}
	before := gui.times
	gui.show_times(times, map_stays)
	gui.show_on_timeline(times, before)
	if camera := &gui.view.camera; !gui.view.tracks.is_empty() {
		camera.bring_into_view(gui.view.tracks.bounds, fit_margin_dp*camera.density)
	}
}

// show_on_timeline moves the timeline to show a new range. It stays where it is if the
// range is already in view, and is as long as the one before it.
func (gui *editor) show_on_timeline(times time_range, before time_range) {
	window := gui.timeline.window
	is_inside := times.start >= window.start && times.end <= window.end
	if !is_inside || times.end-times.start != before.end-before.start {
		gui.timeline.show(times)
	}
}

func (gui *editor) show_previous_day() {
	if gui.current == nil {
		return
	}
	if gui.is_here() {
		if found, ok := gui.find_day_here(-1); ok {
			gui.show_day(found)
			gui.days.should_scroll = true
		}
		return
	}
	gui.remember()
	gui.begin_loading()
	gui.is_stepping_days = true
	gui.source.open_previous_day(gui.current.path, gui.times.start, gui.hidden_devices(), gui.location)
}

func (gui *editor) show_next_day() {
	if gui.current == nil {
		return
	}
	if gui.is_here() {
		if found, ok := gui.find_day_here(1); ok {
			gui.show_day(found)
			gui.days.should_scroll = true
		}
		return
	}
	gui.remember()
	gui.begin_loading()
	gui.is_stepping_days = true
	gui.source.open_next_day(gui.current.path, gui.times.end, gui.hidden_devices(), gui.location)
}

// has_neighbors is whether there are other days to go to in each direction.
func (gui *editor) has_neighbors() (has_previous bool, has_next bool) {
	if gui.is_here() {
		_, has_previous = gui.find_day_here(-1)
		_, has_next = gui.find_day_here(1)
		return has_previous, has_next
	}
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
		gui.is_loading_times = true
		gui.source.open_times(gui.current.path, wanted.times, wanted.map_move)
	}
}

func (gui *editor) handle_result(result *load_result) {
	is_opening := gui.is_opening
	gui.is_opening = false
	restoring := gui.restoring
	gui.restoring = nil
	gui.is_loading_times = false
	is_stepping_days := gui.is_stepping_days
	gui.is_stepping_days = false
	if result.err != nil {
		gui.growing = nil
		if restoring != nil && restoring.is_going_back {
			// So that it can be tried again.
			gui.history = append(gui.history, restoring.shown_state)
		}
		// Whatever was open before stays open.
		gui.problem = result.err.Error()
		if !errors.Is(result.err, err_no_more_days) && gui.current != nil {
			// The range may have been ahead of what was loaded. It can also be a
			// part of what was found in an area.
			is_part := gui.times.start >= gui.current.times.start && gui.times.end <= gui.current.times.end
			if !gui.is_here() || !is_part {
				gui.times = gui.current.times
			}
			gui.refresh_shown()
		}
		var unfinished *unfinished_save
		if errors.As(result.err, &unfinished) {
			gui.offer_repair(unfinished, func() {
				if is_opening {
					gui.open(unfinished.path)
				} else {
					gui.reload()
				}
			})
		}
		return
	}

	if result.view.max_accuracy != gui.max_accuracy {
		// It was changed in the meantime.
		result.view.filter_accuracy(gui.max_accuracy)
	}
	gui.view.cancel()
	was_shown := gui.times
	if result.view.area != nil && len(result.view.tracks) == 0 {
		// Nothing was found, so there is no range to change to.
		result.view.times = gui.times
		if restoring != nil {
			result.view.times = restoring.times
		}
	}
	is_new := is_opening || gui.current == nil || gui.current.path != result.view.path
	was_changed := !is_new && result.view.fingerprint != gui.fingerprint
	gui.fingerprint = result.view.fingerprint
	// The same search, or another range of times, keeps what was unticked.
	var hidden []track_span
	if !is_new && is_same_area(gui.current.area, result.view.area) {
		hidden = gui.found.hidden_spans()
	}
	gui.current = result.view
	if is_new {
		gui.edits = new_edit_log()
		gui.devices = nil
		gui.history = nil
		gui.deselect()
		gui.density.start(result.view.path, gui.max_accuracy)
		gui.update_title()
		gui.add_recent(result.view.path)
	} else if was_changed {
		// Another program has written to the file. What was just read is up to
		// date, but nothing from before is.
		gui.edits.forget_saved()
		gui.count_density()
	}
	gui.update_devices(result.view.device_ids)
	if gui.wanted == nil {
		gui.times = result.view.times
	}
	gui.refresh_homepoints()
	gui.list_tracks(hidden)
	if restoring != nil {
		gui.times = was_shown
		gui.finish_restoring(&restoring.shown_state)
	} else if result.view.area != nil {
		gui.before_search = gui.searched_from
		gui.panels.show(panel_tracks)
		if len(result.view.tracks) > 0 {
			gui.timeline.show(gui.times)
		}
	}
	gui.days.should_scroll = is_stepping_days
	gui.refresh_shown()
	if growing := gui.growing; growing != nil && gui.wanted == nil {
		gui.growing = nil
		gui.grow_selection(growing)
	}
	gui.move_map(result.view.map_move)
	if result.view.is_new_range {
		if is_new {
			gui.timeline.show(gui.times)
		} else {
			gui.show_on_timeline(gui.times, was_shown)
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
	gui.inaccurate_count = 0
	gui.view.searched_area = nil
	if gui.current != nil {
		gui.view.searched_area = gui.current.area
		gui.inaccurate_count = gui.count_inaccurate()
		for device_index, device := range gui.devices {
			if !device.is_visible {
				continue
			}
			track := device_track{device_id: device.device_id, device_index: device_index}
			for index, loaded := range gui.current.tracks {
				if loaded.device_index != device_index {
					continue
				}
				track.points = gui.found.visible_points(index, loaded.points)
			}
			track.points = filter_times(track.points, gui.times)
			track.points = with_added(track.points, gui.visible_added(device.device_id))
			remaining, erased_points := gui.edits.split(track.points)
			if len(erased_points) > 0 {
				track.points = erased_points
				erased = append(erased, track)
			}
			track.points = remaining
			if len(track.points) > 0 {
				gui.shown = append(gui.shown, track)
				gui.stats = append(gui.stats, measure_track(track.points, gui.absences(track.device_id)))
			}
		}
	}
	gui.notice = ""
	gui.view.tracks.set_tracks(gui.shown)
	gui.set_erased(erased)
	gui.refresh_selection()
}

// absences is empty unless the map is showing "When was I here".
func (gui *editor) absences(device_id string) []int64 {
	if gui.current == nil {
		return nil
	}
	return gui.current.absences[device_id]
}

// visible_added returns the added points that should be showing, including ones
// that have been erased again.
func (gui *editor) visible_added(device_id string) []trkpt {
	var visible []trkpt
	for _, point := range gui.edits.added_points(device_id) {
		if gui.is_added_visible(&point) {
			visible = append(visible, point)
		}
	}
	return visible
}

// find_shown returns a point as it is now, if it is on the map.
func (gui *editor) find_shown(device_id string, moment int64) (trkpt, bool) {
	for _, track := range gui.shown {
		if track.device_id != device_id {
			continue
		}
		found := filter_times(track.points, time_range{start: moment, end: moment + 1})
		if len(found) > 0 {
			return found[0], true
		}
	}
	return trkpt{}, false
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

// find_point_at only finds points while they can be seen one by one.
func (gui *editor) find_point_at(x float64, y float64) (trkpt, bool) {
	camera := &gui.view.camera
	if camera.zoom < point_zoom {
		return trkpt{}, false
	}
	return gui.view.tracks.find_point(camera, x, y, point_click_dp*camera.density)
}

// right_click_map selects whatever is under the mouse, and shows what can be done
// with it. If that is already selected, the rest of the selection is kept.
func (gui *editor) right_click_map(x float64, y float64) {
	if gui.current == nil {
		return
	}
	if _, ok := gui.find_selected_at(x, y, func(*trkpt) bool { return true }); !ok {
		gui.click_map(x, y, false)
	}
	lat, lon := lat_lon_from_world(gui.view.camera.world_from_screen(x, y))
	gui.context_lat, gui.context_lon = lat, wrap_longitude(lon)
	gui.show_popup(gui.context_menu())
}

// click_map selects whatever is under the mouse. When adding, it selects or
// unselects one more point.
func (gui *editor) click_map(x float64, y float64, is_adding bool) {
	point, has_point := gui.find_point_at(x, y)
	if is_adding {
		if has_point {
			gui.toggle_points(map[int64]bool{point.id: false})
		}
		return
	}
	gui.deselect()
	// Homepoints come first, because they often have many points around them.
	if home, ok := gui.view.find_homepoint(x, y, home_click_dp*gui.view.camera.density); ok {
		gui.select_homepoint(home)
	} else if has_point {
		gui.select_points(map[int64]bool{point.id: false}, false)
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
	gui.typing_field = gui.find_typing_field(gtx)
	gui.handle_loading()
	gui.handle_keys(gtx)
	gui.handle_editing(gtx)
	gui.handle_accuracy(gtx)
	gui.update_menu()
	gui.view.can_search = gui.current != nil

	size := gtx.Constraints.Max
	// Everything is inside this area, so it receives every click as well.
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, gui)
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	toolbar_height := gtx.Dp(toolbar_height_dp)
	place(gtx, image.Rect(0, 0, size.X, toolbar_height), gui.layout_toolbar)
	place(gtx, image.Rect(0, toolbar_height, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		return gui.panels.layout(gtx, gui.view.layout)
	})
	if gui.was_clicked(gtx) || (gui.wanted != nil && gui.current != nil && !gui.source.is_loading()) {
		gtx.Execute(op.InvalidateCmd{})
	}
	return layout.Dimensions{Size: size}
}

// was_clicked is whether a mouse button was pressed or released anywhere. Each part
// of the window handles its own clicks as it is drawn, which can change parts that
// were already drawn, or choose something to load. Without drawing another frame,
// that wouldn't be noticed until the mouse moved.
func (gui *editor) was_clicked(gtx layout.Context) bool {
	clicked := false
	for {
		_, ok := gtx.Event(pointer.Filter{Target: gui, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			return clicked
		}
		clicked = true
	}
}

func (gui *editor) update_menu() {
	gui.set_menu_enabled(menu_fit_track, len(gui.shown) > 0)
	gui.set_menu_enabled(menu_export, len(gui.shown) > 0)
	gui.set_menu_enabled(menu_save, gui.has_unsaved() && !gui.is_saving)
	gui.set_unsaved(gui.has_unsaved() || gui.is_saving)
	gui.set_menu_enabled(menu_undo, len(gui.edits.undo_steps) > 0)
	gui.set_menu_enabled(menu_redo, len(gui.edits.redo_steps) > 0)
	gui.set_menu_enabled(menu_select_all, len(gui.shown) > 0 || gui.typing_field != nil)
	_, has_home := gui.selected_homepoint()
	gui.set_menu_enabled(menu_deselect, has_home || len(gui.selection.points) > 0)
	gui.set_menu_enabled(menu_delete, gui.has_deletable())
	device, is_one_device := gui.selection.only_device()
	gui.set_menu_enabled(menu_restore_points, gui.selection.count(true) > 0)
	gui.set_menu_enabled(menu_straighten, is_one_device && device.can_straighten())
	gui.set_menu_enabled(menu_isolate, is_one_device && gui.selection.is_one_segment)
	gui.set_menu_checked(menu_lasso, gui.view.tool == tool_lasso)
	gui.set_menu_checked(menu_select, gui.view.tool == tool_select)
	gui.set_menu_checked(menu_eraser, gui.view.tool == tool_eraser)
	gui.set_menu_checked(menu_restore, gui.view.tool == tool_restore)
	gui.set_menu_enabled(menu_previous_day, gui.current != nil)
	gui.set_menu_enabled(menu_next_day, gui.current != nil)
	gui.set_menu_enabled(menu_back, gui.can_go_back())
	gui.set_menu_enabled(menu_previous_track, gui.current != nil)
	gui.set_menu_enabled(menu_next_track, gui.current != nil)
	gui.set_menu_enabled(menu_when_was_i_here, gui.current != nil)
	for action, id := range menu_panels {
		gui.set_menu_checked(action, gui.panels.is_open(id))
	}
	gui.set_menu_enabled(menu_accuracy, gui.current != nil)
	gui.set_menu_checked(menu_accuracy, gui.panels.is_visible(panel_accuracy))
	gui.set_menu_checked(menu_dark_mode, theme.is_dark)
	gui.set_menu_checked(menu_hide_panels, gui.panels.is_hidden)
}

func (gui *editor) handle_menu(action menu_action) {
	camera := &gui.view.camera
	if action == menu_accuracy {
		gui.toggle_accuracy_panel()
		return
	}
	if id, ok := menu_panels[action]; ok {
		if gui.panels.is_open(id) && !gui.panels.is_hidden {
			gui.panels.hide(id)
		} else {
			gui.panels.show(id)
		}
		return
	}
	if action >= menu_recent_first {
		gui.open_recent(int(action - menu_recent_first))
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
	case menu_select:
		gui.set_tool(tool_select)
	case menu_eraser:
		gui.set_tool(tool_eraser)
	case menu_restore:
		gui.set_tool(tool_restore)
	case menu_lasso:
		gui.set_tool(tool_lasso)
	case menu_select_all:
		gui.select_all()
	case menu_deselect:
		gui.view.cancel()
		gui.deselect()
	case menu_delete:
		gui.delete_selected()
	case menu_add_homepoint:
		gui.add_homepoint(gui.context_lat, gui.context_lon)
	case menu_interpolate, menu_straighten:
		gui.connect_selected(action)
	case menu_use_start:
		if first, _ := gui.selection.times(); len(gui.selection.points) > 0 {
			gui.remember()
			gui.show_times(time_range{start: first, end: max(gui.times.end, first+1)}, map_stays)
		}
	case menu_use_end:
		if _, last := gui.selection.times(); len(gui.selection.points) > 0 {
			gui.remember()
			gui.show_times(time_range{start: min(gui.times.start, last), end: last + 1}, map_stays)
		}
	case menu_restore_points:
		gui.change_selected(false)
	case menu_isolate:
		gui.isolate_segment()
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
	case menu_back:
		gui.go_back()
	case menu_previous_track:
		gui.step_track(-1)
	case menu_next_track:
		gui.step_track(1)
	case menu_when_was_i_here:
		gui.when_was_i_here()
	case menu_dark_mode:
		gui.set_dark_mode(!theme.is_dark)
		gui.settings_changed()
	case menu_reset_panels:
		for _, current := range gui.panels.panels {
			current.state.IsOpen = true
		}
		gui.panels.is_hidden = false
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

func (gui *editor) layout_toolbar(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	fill(gtx, image.Rect(0, size.Y-one_dp(gtx), size.X, size.Y), theme.border)

	children := []layout.FlexChild{
		layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
		layout.Rigid(gui.layout_back_button),
		layout.Rigid(gui.layout_separator),
		layout.Rigid(gui.layout_save_buttons),
		layout.Rigid(gui.layout_separator),
		layout.Rigid(gui.layout_tool_buttons),
		layout.Rigid(layout.Spacer{Width: ui_wide_gap_dp}.Layout),
		layout.Flexed(1, gui.layout_status),
		layout.Rigid(layout.Spacer{Width: ui_wide_gap_dp}.Layout),
		layout.Rigid(gui.kit.label_widget("v"+VERSION, theme.text_faded)),
		layout.Rigid(layout.Spacer{Width: ui_wide_gap_dp}.Layout),
	}
	gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-one_dp(gtx)))
	layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	return layout.Dimensions{Size: size}
}

// layout_separator is a vertical line between groups of buttons.
func (gui *editor) layout_separator(gtx layout.Context) layout.Dimensions {
	gap := gtx.Dp(ui_gap_dp)
	width := one_dp(gtx)
	height := gtx.Dp(toolbar_separator_dp)
	fill(gtx, image.Rect(gap, 0, gap+width, height), theme.border)
	return layout.Dimensions{Size: image.Pt(2*gap+width, height)}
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
	case len(gui.shown) == 0 && gui.inaccurate_count > 0 && !gui.has_accurate():
		message = "Every point here is hidden by the accuracy filter."
	case len(gui.shown) == 0 && len(gui.current.tracks) > 0:
		message = "Every point in this range is hidden or erased."
	case gui.is_here() && len(gui.current.tracks) == 0:
		message = "There are no points in this area."
	case len(gui.shown) == 0:
		message = "There are no points in this range."
	case gui.has_unsaved():
		message = format_changes(gui.edits.unsaved_count()) + " not saved"
	}
	return gui.kit.label(gtx, message, value)
}
