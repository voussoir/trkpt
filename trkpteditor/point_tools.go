package main

import (
	"database/sql"
	"errors"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	// Straightening leaves out points that would move further than this, as in
	// trkpt. They are probably not part of the same straight line.
	straighten_limit = 30

	// How close the mouse must be to the edge of a homepoint's circle to resize
	// it.
	radius_grab_dp = 7

	// Gio would be slow, or could even crash, with a line for each of a very large
	// number of dragged points.
	preview_limit = 5000
)

// A pairing is waiting for a second point to be clicked.
type pairing struct {
	action menu_action
	first  trkpt
}

type dragged_object int

const (
	dragging_nothing dragged_object = iota
	dragging_points
	dragging_homepoint
	dragging_radius
)

// An object_drag moves the selected points or homepoint.
type object_drag struct {
	object dragged_object
	// Where the mouse was pressed. Nothing moves until it is far enough away that
	// this can't be a click.
	start_x   float64
	start_y   float64
	has_moved bool
	// From the mouse to the middle of a homepoint, in pixels.
	offset_x float64
	offset_y float64
	points   []point_edit
	home     homepoint
}

func (gui *editor) is_locked(device_id string) bool {
	for _, device := range gui.devices {
		if device.device_id == device_id {
			return device.is_locked
		}
	}
	return false
}

// refuse_locked explains why a point can't be edited. It returns false if it can.
func (gui *editor) refuse_locked(device_id string) bool {
	if !gui.is_locked(device_id) {
		return false
	}
	gui.problem = device_id + " is locked."
	return true
}

// begin_object_drag returns false if there is nothing to drag at this position.
// Only things that are already selected can be dragged, to prevent accidents.
func (gui *editor) begin_object_drag(x float64, y float64) bool {
	camera := &gui.view.camera
	gui.drag = object_drag{start_x: x, start_y: y}
	// While the map shows a large area, dragging a point could move it a long way
	// by accident.
	if camera.zoom >= point_zoom && gui.pairing == nil {
		_, ok := gui.find_selected_at(x, y, func(point *trkpt) bool {
			return !gui.edits.is_deleted(point) && !gui.is_locked(point.device_id)
		})
		if ok {
			gui.drag.object = dragging_points
			for _, device := range gui.selection.devices {
				if gui.is_locked(device.device_id) {
					continue
				}
				for _, point := range device.points {
					gui.drag.points = append(gui.drag.points, point_edit{before: point, after: point})
				}
			}
			return true
		}
	}
	home, ok := gui.selected_homepoint()
	if !ok || gui.view.hide_homepoints {
		return false
	}
	home_x, home_y := camera.screen_from_lat_lon(home.lat, home.lon)
	distance := math.Hypot(home_x-x, home_y-y)
	radius := home.radius / camera.meters_per_pixel(home.lat)
	switch {
	case distance <= home_click_dp*camera.density:
		gui.drag.object = dragging_homepoint
		gui.drag.offset_x, gui.drag.offset_y = home_x-x, home_y-y
	case math.Abs(distance-radius) <= radius_grab_dp*camera.density:
		gui.drag.object = dragging_radius
	default:
		return false
	}
	gui.drag.home = home
	return true
}

func (gui *editor) continue_object_drag(x float64, y float64) {
	drag, camera := &gui.drag, &gui.view.camera
	if !drag.has_moved && math.Hypot(x-drag.start_x, y-drag.start_y) <= click_distance_dp*camera.density {
		return
	}
	drag.has_moved = true
	lat, lon := lat_lon_from_world(camera.world_from_screen(x+drag.offset_x, y+drag.offset_y))
	lon = wrap_longitude(lon)
	switch drag.object {
	case dragging_points:
		gui.move_points((x-drag.start_x)/camera.world_size(), (y-drag.start_y)/camera.world_size())
	case dragging_homepoint:
		gui.drag.home.lat, gui.drag.home.lon = lat, lon
		gui.preview_homepoint(gui.drag.home)
	case dragging_radius:
		center := trkpt{lat: gui.drag.home.lat, lon: gui.drag.home.lon}
		gui.drag.home.radius = math.Max(1, math.Round(distance_between(center, trkpt{lat: lat, lon: lon})))
		gui.preview_homepoint(gui.drag.home)
	}
}

func (gui *editor) end_object_drag(is_finished bool) {
	drag := gui.drag
	gui.drag = object_drag{}
	gui.view.preview = nil
	switch drag.object {
	case dragging_points:
		if !drag.has_moved {
			if is_finished {
				gui.click_map(drag.start_x, drag.start_y, false)
			}
			return
		}
		if is_finished {
			if drag.points[0].before != drag.points[0].after {
				gui.make_edit(edit_step{points: drag.points})
			}
		}
		// Puts them back where they were, if they weren't moved.
		gui.refresh_selection()
	case dragging_homepoint, dragging_radius:
		gui.refresh_homepoints()
		if is_finished && drag.has_moved {
			gui.change_homepoint(drag.home)
		}
	}
}

// move_points shows where the dragged points would be. The distance is in world
// units, so that their shape stays the same on the map.
func (gui *editor) move_points(x float64, y float64) {
	moved := make(map[int64]trkpt, len(gui.drag.points))
	for index := range gui.drag.points {
		edit := &gui.drag.points[index]
		position := world_from_lat_lon(edit.before.lat, edit.before.lon)
		position.x += x
		position.y += y
		edit.after.lat, edit.after.lon = lat_lon_from_world(position)
		edit.after.lon = wrap_longitude(edit.after.lon)
		if x == 0 && y == 0 {
			edit.after = edit.before
		}
		moved[edit.after.id] = edit.after
	}
	var dots []dot
	for _, device := range gui.selection.devices {
		for _, points := range [][]trkpt{device.points, device.erased} {
			for _, point := range points {
				if after, ok := moved[point.id]; ok {
					point = after
				}
				dots = append(dots, dot{position: world_from_lat_lon(point.lat, point.lon), device_index: device.device_index})
			}
		}
	}
	gui.view.chosen.set(dots)
	gui.view.preview = preview_lines(gui.shown, moved)
}

// preview_lines returns the lines that would connect the moved points to each other
// and to their neighbors.
func preview_lines(tracks []device_track, moved map[int64]trkpt) [][]trkpt {
	var lines [][]trkpt
	for _, track := range tracks {
		var line []trkpt
		was_moved := false
		for index, point := range track.points {
			after, is_moved := moved[point.id]
			if is_moved {
				point = after
			}
			is_connected := index > 0 && (is_moved || was_moved) &&
				point.time-track.points[index-1].time <= stop_over_threshold
			if is_connected && len(line) == 0 {
				// Only a moved point can begin a line without its neighbor.
				line = append(line, track.points[index-1])
			}
			if !is_connected && len(line) > 1 {
				lines = append(lines, line)
			}
			if !is_connected {
				line = nil
			}
			if is_connected || is_moved {
				line = append(line, point)
			}
			was_moved = is_moved
		}
		if len(line) > 1 {
			lines = append(lines, line)
		}
	}
	return lines
}

// layout_preview shows where the lines will be while points are dragged. Lines that
// are too short to see are skipped, and so are any after the first few thousand.
func (view *map_view) layout_preview(gtx layout.Context) {
	if len(view.preview) == 0 {
		return
	}
	var path clip.Path
	path.Begin(gtx.Ops)
	count := 0
	for _, line := range view.preview {
		var last f32.Point
		for index, point := range line {
			x, y := view.camera.screen_from_lat_lon(point.lat, point.lon)
			position := f32.Pt(float32(x), float32(y))
			if index == 0 {
				path.MoveTo(position)
				last = position
				continue
			}
			step := position.Sub(last)
			if max(step.X, -step.X) < 1 && max(step.Y, -step.Y) < 1 && index+1 < len(line) {
				continue
			}
			last = position
			if count++; count <= preview_limit {
				path.LineTo(position)
			}
		}
	}
	shape := clip.Stroke{Path: path.End(), Width: float32(track_line_dp * view.camera.density)}.Op()
	paint.FillShape(gtx.Ops, theme.accent, shape)
}

func wrap_longitude(lon float64) float64 {
	if lon >= -180 && lon <= 180 {
		return lon
	}
	// This only subtracts, so that no precision is lost.
	return lon - 360*math.Floor((lon+180)/360)
}

// begin_pairing connects the selected points. If there is only one, it waits for
// another to be clicked. Choosing the same action again stops waiting.
func (gui *editor) begin_pairing(action menu_action) {
	device, ok := gui.selection.only_device()
	if !ok || gui.refuse_locked(device.device_id) {
		return
	}
	first, last := device.points[0], device.points[len(device.points)-1]
	if len(device.points) > 1 {
		if len(device.points) == 2 || (action == menu_straighten && device.runs == 1) {
			gui.connect_points(action, first, last)
		}
		return
	}
	if gui.pairing != nil && gui.pairing.action == action {
		gui.pairing = nil
		return
	}
	if gui.view.tool == tool_eraser || gui.view.tool == tool_restore {
		// Clicking with these would edit the other point instead.
		gui.set_tool(tool_select)
	}
	gui.problem = ""
	gui.notice = ""
	gui.pairing = &pairing{action: action, first: first}
}

func (gui *editor) finish_pairing(second trkpt) {
	first := gui.pairing.first
	if second.device_id != first.device_id {
		gui.problem = "Both points must be from the same device."
		return
	}
	if second.time == first.time {
		return
	}
	action := gui.pairing.action
	gui.pairing = nil
	if first.time > second.time {
		first, second = second, first
	}
	gui.connect_points(action, first, second)
}

// connect_points interpolates or straightens between two points. The first must be
// the earlier one.
func (gui *editor) connect_points(action menu_action, first trkpt, second trkpt) {
	gui.problem = ""
	if action == menu_straighten {
		gui.straighten(first, second)
		return
	}
	added, err := gui.interpolate(first, second)
	if err != nil {
		gui.problem = err.Error()
		return
	}
	if point, ok := gui.find_shown(added.device_id, added.time); ok {
		gui.select_points(map[int64]bool{point.id: false}, false)
	}
}

var err_no_time_between = errors.New("There isn't enough time between those points to add another.")

// interpolate adds a point halfway between two others, in both position and time.
func (gui *editor) interpolate(first trkpt, second trkpt) (trkpt, error) {
	if second.time-first.time < 2 {
		return trkpt{}, err_no_time_between
	}
	lon := second.lon
	// The short way around the world.
	lon -= 360 * math.Round((second.lon-first.lon)/360)
	middle := trkpt{
		device_id: first.device_id,
		time:      first.time + (second.time-first.time)/2,
		lat:       (first.lat + second.lat) / 2,
		lon:       wrap_longitude((first.lon + lon) / 2),
		// These are what trkpt uses.
		provider: sql.NullString{String: "interpolated", Valid: true},
		sat:      sql.NullInt64{Int64: 0, Valid: true},
	}
	if first.ele.Valid && second.ele.Valid {
		middle.ele = sql.NullFloat64{Float64: (first.ele.Float64 + second.ele.Float64) / 2, Valid: true}
	}

	used := gui.used_times(first.device_id, first.time, second.time)
	for distance := int64(0); ; distance++ {
		earlier, later := middle.time-distance, middle.time+distance
		if earlier <= first.time && later >= second.time {
			return trkpt{}, err_no_time_between
		}
		if earlier > first.time && !used[earlier] {
			middle.time = earlier
			break
		}
		if later < second.time && !used[later] {
			middle.time = later
			break
		}
	}
	gui.make_edit(gui.edits.new_point(middle))
	return middle, nil
}

// used_times includes erased points, because their times can't be used again.
func (gui *editor) used_times(device_id string, start int64, end int64) map[int64]bool {
	used := make(map[int64]bool)
	note := func(points []trkpt) {
		for _, point := range points {
			if point.time >= start && point.time <= end {
				used[point.time] = true
			}
		}
	}
	for _, track := range gui.current.tracks {
		if track.device_id == device_id {
			note(track.points)
		}
	}
	note(gui.edits.added_points(device_id))
	return used
}

// straighten moves the points between two others onto a line. This is the same as
// straighten_points in trkpt's TrackFragment.kt.
func (gui *editor) straighten(first trkpt, second trkpt) {
	lon_span := second.lon - first.lon
	lon_span -= 360 * math.Round(lon_span/360)
	var step edit_step
	for _, track := range gui.shown {
		if track.device_id != first.device_id {
			continue
		}
		for _, point := range filter_times(track.points, time_range{start: first.time + 1, end: second.time}) {
			from_first := distance_between(point, first)
			from_second := distance_between(point, second)
			if from_first+from_second == 0 {
				continue
			}
			along := from_first / (from_first + from_second)
			moved := point
			moved.lat = first.lat + (second.lat-first.lat)*along
			moved.lon = wrap_longitude(first.lon + lon_span*along)
			if distance_between(point, moved) > straighten_limit {
				continue
			}
			if first.ele.Valid && second.ele.Valid {
				moved.ele = sql.NullFloat64{
					Float64: first.ele.Float64 + (second.ele.Float64-first.ele.Float64)*along,
					Valid:   true,
				}
			}
			if !is_same_point(point, moved) {
				step.points = append(step.points, point_edit{before: point, after: moved})
			}
		}
	}
	if step.is_empty() {
		gui.notice = "There was nothing to straighten."
		return
	}
	gui.make_edit(step)
	gui.notice = "Straightened " + format_points(len(step.points))
}

// delete_selected erases the selected points, or removes the selected homepoint.
func (gui *editor) delete_selected() {
	if len(gui.selection.points) > 0 {
		gui.change_selected(true)
		return
	}
	if home, ok := gui.selected_homepoint(); ok {
		gui.delete_homepoint(home)
	}
}

func (gui *editor) has_deletable() bool {
	_, has_home := gui.selected_homepoint()
	return has_home || gui.selection.count(false) > 0
}

// isolate_segment shows the whole segment that the selected points belong to.
func (gui *editor) isolate_segment() {
	device, ok := gui.selection.only_device()
	if !ok || !gui.selection.is_one_segment {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	if gui.is_here() {
		gui.visits.times = gui.times
		gui.visits.camera = gui.view.camera
	}
	gui.source.open_trip(
		gui.current.path, device.device_id, device.points[0].time, device.points[len(device.points)-1].time,
		gui.edits.time_edits(device.device_id),
	)
}
