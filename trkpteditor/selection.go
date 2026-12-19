package main

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// A selected_device is the part of the selection that is from one device. Both
// lists are in order of time.
type selected_device struct {
	device_id    string
	device_index int
	points       []trkpt
	erased       []trkpt
	// These are added up over each run, and leave out the erased points. A run is
	// several points in a row, with nothing missing between them.
	stats track_stats
	runs  int
}

func (device *selected_device) can_interpolate() bool {
	return len(device.points) == 2
}

// can_straighten is for two points, or for more if none between them were left out.
func (device *selected_device) can_straighten() bool {
	return len(device.points) == 2 || (len(device.points) > 2 && device.runs == 1)
}

// A selection is the points that are selected, however that was done. Homepoints
// are selected separately, and never at the same time.
type selection struct {
	// Whether each point was erased when it was selected, by ID.
	points map[int64]bool
	// The same points as they are now, from refresh_selection.
	devices []selected_device

	is_one_segment bool
	// The last time the database was asked about that.
	check *segment_check
}

// A segment_check finds out whether two points are in the same segment, when the
// points between them might not be loaded.
type segment_check struct {
	view      *loaded_view
	version   int
	device_id string
	first     int64
	last      int64
	accuracy  float64
}

func (selected *selection) count(is_erased bool) int {
	count := 0
	for _, device := range selected.devices {
		if is_erased {
			count += len(device.erased)
		} else {
			count += len(device.points)
		}
	}
	return count
}

// only_point returns the selected point if there is exactly one.
func (selected *selection) only_point() (trkpt, bool) {
	if len(selected.points) != 1 || len(selected.devices) != 1 {
		return trkpt{}, false
	}
	device := &selected.devices[0]
	if len(device.points) == 1 {
		return device.points[0], true
	}
	return device.erased[0], true
}

// only_device returns the device that all of the points are from. Erased points
// don't count.
func (selected *selection) only_device() (*selected_device, bool) {
	var only *selected_device
	for index := range selected.devices {
		if len(selected.devices[index].points) == 0 {
			continue
		}
		if only != nil {
			return nil, false
		}
		only = &selected.devices[index]
	}
	return only, only != nil
}

// times returns the times of the earliest and latest points.
func (selected *selection) times() (first int64, last int64) {
	first, last = math.MaxInt64, math.MinInt64
	for _, device := range selected.devices {
		for _, points := range [][]trkpt{device.points, device.erased} {
			if len(points) > 0 {
				first = min(first, points[0].time)
				last = max(last, points[len(points)-1].time)
			}
		}
	}
	return first, last
}

// select_points replaces the selection, or adds to it. The map says whether each
// point is erased, by ID.
func (gui *editor) select_points(points map[int64]bool, is_adding bool) {
	gui.deselect_homepoint()
	if gui.selection.points == nil || !is_adding {
		gui.selection.points = make(map[int64]bool)
	}
	for id, is_erased := range points {
		gui.selection.points[id] = is_erased
	}
	gui.refresh_selection()
}

// toggle_points selects more points, or unselects them if they all were already.
func (gui *editor) toggle_points(points map[int64]bool) {
	for id := range points {
		if _, ok := gui.selection.points[id]; !ok {
			gui.select_points(points, true)
			return
		}
	}
	for id := range points {
		delete(gui.selection.points, id)
	}
	gui.refresh_selection()
}

// select_all selects every point that is showing, except on locked devices. They don't
// have to be within the part of the map that's in view.
func (gui *editor) select_all() {
	if field := gui.typing_field; field != nil {
		// On a Mac, the menu takes this shortcut before the text field can.
		field.SetCaret(field.Len(), 0)
		return
	}
	gui.view.cancel()
	chosen := make(map[int64]bool)
	find := func(layer *track_layer, is_erased bool) {
		for index := range layer.tracks {
			source := &layer.tracks[index].source
			if gui.is_locked(source.device_id) {
				continue
			}
			for position := range source.points {
				chosen[source.points[position].id] = is_erased
			}
		}
	}
	find(gui.view.tracks, false)
	if gui.view.shows_erased() {
		find(gui.erased_tracks, true)
	}
	gui.select_points(chosen, false)
}

// deselect unselects everything, including a homepoint.
func (gui *editor) deselect() {
	gui.select_points(nil, false)
}

// refresh_selection forgets selected points that can't be seen, or that were erased
// or restored since they were selected, and updates everything about the rest.
func (gui *editor) refresh_selection() {
	selected := &gui.selection
	remaining := make(map[int64]bool, len(selected.points))
	devices := make(map[string]*selected_device)
	var dots []dot
	collect := func(layer *track_layer, is_erased bool) {
		if len(selected.points) == 0 {
			return
		}
		for track_index := range layer.tracks {
			track := &layer.tracks[track_index]
			source := &track.source
			absences := gui.absences(source.device_id)
			previous := -1
			for index := range source.points {
				point := &source.points[index]
				if was_erased, ok := selected.points[point.id]; !ok || was_erased != is_erased {
					continue
				}
				remaining[point.id] = is_erased
				dots = append(dots, dot{id: point.id, position: track.points[index], device_index: source.device_index})
				device := devices[source.device_id]
				if device == nil {
					device = &selected_device{device_id: source.device_id, device_index: source.device_index}
					devices[source.device_id] = device
				}
				if is_erased {
					device.erased = append(device.erased, *point)
					continue
				}
				device.points = append(device.points, *point)
				device.stats.count++
				if previous >= 0 && previous == index-1 && is_continuous(absences, source.points[previous].time, point.time) {
					device.stats.add(&source.points[previous], point)
				} else {
					device.runs++
				}
				previous = index
			}
		}
	}
	collect(gui.view.tracks, false)
	if gui.view.shows_erased() {
		collect(gui.erased_tracks, true)
	}

	selected.points = remaining
	selected.devices = nil
	for _, device := range devices {
		selected.devices = append(selected.devices, *device)
	}
	slices.SortFunc(selected.devices, func(a selected_device, b selected_device) int {
		return cmp.Compare(a.device_index, b.device_index)
	})
	gui.view.chosen.set(dots)
	gui.find_selected_tracks()
	gui.check_segment()
}

// check_segment finds out whether everything that is selected belongs to one
// segment. If the earliest and latest points do, so does everything between them.
func (gui *editor) check_segment() {
	selected := &gui.selection
	device, ok := selected.only_device()
	if !ok {
		selected.is_one_segment = false
		selected.check = nil
		return
	}
	first, last := device.points[0], device.points[len(device.points)-1]
	_, end, ok := gui.view.tracks.find_segment(first)
	if (ok && last.time <= end) || !gui.is_here() {
		selected.is_one_segment = ok && last.time <= end
		selected.check = nil
		return
	}

	// "When was I here" only has the points inside the area, so what looks like a
	// gap could be a part of the trip that was somewhere else.
	check := segment_check{
		view: gui.current, version: gui.edits.version,
		device_id: device.device_id, first: first.time, last: last.time,
		accuracy: gui.max_accuracy,
	}
	if selected.check != nil && *selected.check == check {
		return
	}
	selected.is_one_segment = false
	selected.check = &check
	path, edits := gui.current.path, gui.edits.time_edits(device.device_id, gui.max_accuracy)
	gui.run_in_background(func() func() {
		is_one, err := is_same_segment(path, check.device_id, check.first, check.last, check.accuracy, edits)
		return func() {
			if selected.check == &check {
				selected.is_one_segment = is_one && err == nil
			}
		}
	})
}

// find_selected_at returns the nearest selected point that the function accepts.
func (gui *editor) find_selected_at(x float64, y float64, is_wanted func(*trkpt) bool) (trkpt, bool) {
	camera := &gui.view.camera
	nearest := point_click_dp * camera.density
	var found trkpt
	ok := false
	for _, device := range gui.selection.devices {
		for _, points := range [][]trkpt{device.points, device.erased} {
			for index := range points {
				point_x, point_y := camera.screen_from_lat_lon(points[index].lat, points[index].lon)
				distance := math.Hypot(point_x-x, point_y-y)
				if distance <= nearest && is_wanted(&points[index]) {
					nearest, found, ok = distance, points[index], true
				}
			}
		}
	}
	return found, ok
}

// change_selected erases or restores the selected points, except on locked
// devices. They are unselected afterwards, unless there was nothing to change.
func (gui *editor) change_selected(deleted bool) {
	var points []trkpt
	locked := ""
	for _, device := range gui.selection.devices {
		changing := device.points
		if !deleted {
			changing = device.erased
		}
		if len(changing) > 0 && gui.is_locked(device.device_id) {
			locked = device.device_id
			continue
		}
		points = append(points, changing...)
	}
	if len(points) == 0 {
		if locked != "" {
			gui.problem = locked + " is locked."
		}
		return
	}
	gui.deselect()
	gui.make_edit(set_deleted(points, deleted))
}

// A point_action is something that can be done with the selected points.
type point_action struct {
	action menu_action
	icon   string
	label  string
	// The label in the right-click menu.
	menu_label string
}

// selection_actions lists what can be done with the selected points.
func (gui *editor) selection_actions() []point_action {
	selected := &gui.selection
	if len(selected.points) == 0 {
		return nil
	}
	points := " points"
	if len(selected.points) == 1 {
		points = " point"
	}
	var actions []point_action
	if selected.count(false) > 0 {
		actions = append(actions, point_action{menu_delete, "delete", "Delete" + points, "&Delete" + points})
	}
	if selected.count(true) > 0 {
		actions = append(actions, point_action{menu_restore_points, "restore", "Restore" + points, "&Restore" + points})
	}
	if device, ok := selected.only_device(); ok {
		if device.can_interpolate() {
			actions = append(actions, point_action{menu_interpolate, "interpolate", "Interpolate", "&Interpolate"})
		}
		if device.can_straighten() {
			actions = append(actions, point_action{menu_straighten, "straighten", "Straighten", "&Straighten"})
		}
	}
	actions = append(
		actions,
		point_action{menu_use_start, "start_here", "Use as start", "Use as s&tart"},
		point_action{menu_use_end, "end_here", "Use as end", "Use as &end"},
	)
	if selected.is_one_segment {
		actions = append(actions, point_action{menu_isolate, "isolate_segment", "Isolate segment", "Is&olate segment"})
	}
	return actions
}

// selection_details describes several selected points from one device.
func selection_details(device *selected_device, location *time.Location) []detail {
	details := []detail{{"Device", device.device_id}}
	points := device.points
	if len(points) > 0 {
		details = append(details, detail{"Points", format_count(len(points))})
	} else {
		points = device.erased
	}
	if len(device.erased) > 0 {
		details = append(details, detail{"Deleted", format_count(len(device.erased))})
	}
	format := func(point trkpt) string { return time.UnixMilli(point.time).In(location).Format(time_format) }
	details = append(details, detail{"First", format(points[0])}, detail{"Last", format(points[len(points)-1])})
	if len(device.points) > 0 {
		details = append(
			details,
			detail{"Distance", format_distance(device.stats.distance)},
			detail{"Duration", format_duration(device.stats.moving)},
			detail{"Speed", format_speed(device.stats.speed())},
		)
	}
	return details
}
