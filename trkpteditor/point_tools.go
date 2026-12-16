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
)

// A pairing is waiting for a second point to be clicked.
type pairing struct {
	action menu_action
	first  trkpt
}

type dragged_object int

const (
	dragging_nothing dragged_object = iota
	dragging_point
	dragging_homepoint
	dragging_radius
)

// An object_drag moves the selected point or homepoint.
type object_drag struct {
	object dragged_object
	// From the mouse to the middle of the object, in pixels.
	offset_x float64
	offset_y float64
	point    trkpt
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
	if point := gui.view.selected_point; point != nil && gui.pairing == nil {
		point_x, point_y := camera.screen_from_lat_lon(point.lat, point.lon)
		if math.Hypot(point_x-x, point_y-y) <= point_click_dp*camera.density && !gui.is_locked(point.device_id) {
			gui.drag = object_drag{object: dragging_point, offset_x: point_x - x, offset_y: point_y - y, point: *point}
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
		gui.drag = object_drag{object: dragging_homepoint, offset_x: home_x - x, offset_y: home_y - y, home: home}
	case math.Abs(distance-radius) <= radius_grab_dp*camera.density:
		gui.drag = object_drag{object: dragging_radius, home: home}
	default:
		return false
	}
	return true
}

func (gui *editor) continue_object_drag(x float64, y float64) {
	lat, lon := lat_lon_from_world(gui.view.camera.world_from_screen(x+gui.drag.offset_x, y+gui.drag.offset_y))
	lon = wrap_longitude(lon)
	switch gui.drag.object {
	case dragging_point:
		gui.drag.point.lat, gui.drag.point.lon = lat, lon
		moved := gui.drag.point
		gui.view.selected_point = &moved
		gui.view.preview = gui.neighbors(moved)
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
	case dragging_point:
		before, ok := gui.find_shown(drag.point.device_id, drag.point.time)
		if !ok {
			return
		}
		gui.view.selected_point = &before
		if is_finished && (before.lat != drag.point.lat || before.lon != drag.point.lon) {
			gui.make_edit(edit_step{points: []point_edit{{before: before, after: drag.point}}})
		}
	case dragging_homepoint, dragging_radius:
		gui.refresh_homepoints()
		if is_finished {
			gui.change_homepoint(drag.home)
		}
	}
}

// neighbors returns the positions on either side of a point, and the point itself
// in the middle, for showing where the lines will be.
func (gui *editor) neighbors(point trkpt) []trkpt {
	line := []trkpt{point}
	for _, track := range gui.shown {
		if track.device_id != point.device_id {
			continue
		}
		for index, other := range track.points {
			if other.time != point.time {
				continue
			}
			if index > 0 && other.time-track.points[index-1].time <= stop_over_threshold {
				line = append([]trkpt{track.points[index-1]}, line...)
			}
			if index+1 < len(track.points) && track.points[index+1].time-other.time <= stop_over_threshold {
				line = append(line, track.points[index+1])
			}
		}
	}
	return line
}

// layout_preview shows where the lines will be while a point is dragged.
func (view *map_view) layout_preview(gtx layout.Context) {
	if len(view.preview) < 2 {
		return
	}
	var path clip.Path
	path.Begin(gtx.Ops)
	for index, point := range view.preview {
		x, y := view.camera.screen_from_lat_lon(point.lat, point.lon)
		if index == 0 {
			path.MoveTo(f32.Pt(float32(x), float32(y)))
		} else {
			path.LineTo(f32.Pt(float32(x), float32(y)))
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

// begin_pairing waits for another point to be clicked. Choosing the same action
// again stops waiting.
func (gui *editor) begin_pairing(action menu_action) {
	point := gui.view.selected_point
	if point == nil || gui.refuse_locked(point.device_id) {
		return
	}
	if gui.pairing != nil && gui.pairing.action == action {
		gui.pairing = nil
		return
	}
	gui.problem = ""
	gui.notice = ""
	gui.pairing = &pairing{action: action, first: *point}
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
		gui.view.selected_point = &point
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

// delete_selected erases the selected point, or everything in the lasso or
// rectangle, or removes the selected homepoint.
func (gui *editor) delete_selected() {
	if len(gui.lassoed) > 0 {
		gui.change_lassoed(true)
		return
	}
	if point := gui.view.selected_point; point != nil {
		if !gui.refuse_locked(point.device_id) {
			gui.make_edit(set_deleted([]trkpt{*point}, true))
		}
		return
	}
	if home, ok := gui.selected_homepoint(); ok {
		gui.delete_homepoint(home)
	}
}

func (gui *editor) has_deletable() bool {
	if gui.count_lassoed(false) > 0 || gui.view.selected_point != nil {
		return true
	}
	_, has_home := gui.selected_homepoint()
	return has_home
}

func (gui *editor) isolate_segment() {
	point := gui.view.selected_point
	if point == nil {
		return
	}
	start, end, ok := gui.view.tracks.find_segment(*point)
	if ok {
		gui.problem = ""
		gui.wanted = nil
		gui.source.open_trip(gui.current.path, point.device_id, start, end)
	}
}
