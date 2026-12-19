package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

const (
	// The same as STOP_OVER_THRESHOLD in trkpt's Keys.kt, in milliseconds.
	// Lines are broken at longer gaps than this.
	stop_over_threshold = 5 * 60 * 1000

	// Individual points are shown from this zoom, as in trkpt.
	point_zoom = 16

	track_line_dp   = 2.5
	track_point_dp  = 3.5
	track_marker_dp = 48

	// Points closer together than this many pixels look the same when joined by
	// a line, so only the first is drawn.
	line_detail = 0.75
)

type world_bounds struct {
	min world_point
	max world_point
}

func (bounds *world_bounds) include(point world_point) {
	bounds.min.x = math.Min(bounds.min.x, point.x)
	bounds.min.y = math.Min(bounds.min.y, point.y)
	bounds.max.x = math.Max(bounds.max.x, point.x)
	bounds.max.y = math.Max(bounds.max.y, point.y)
}

func (bounds world_bounds) overlaps(other world_bounds) bool {
	return bounds.min.x <= other.max.x && bounds.max.x >= other.min.x &&
		bounds.min.y <= other.max.y && bounds.max.y >= other.min.y
}

func empty_world_bounds() world_bounds {
	infinity := math.Inf(1)
	return world_bounds{
		min: world_point{x: infinity, y: infinity},
		max: world_point{x: -infinity, y: -infinity},
	}
}

// A drawn_track is a device's points in world coordinates.
type drawn_track struct {
	source device_track
	points []world_point
	// The index of the first point of each segment.
	segments []int
}

// A track_layer draws tracks over the map.
type track_layer struct {
	tracks     []drawn_track
	bounds     world_bounds
	start_icon *widget.Icon
	end_icon   *widget.Icon

	tiles shape_tiles
	// Points that the eraser has touched during the current stroke. They stay
	// in the committed tracks until the mouse button is released.
	preview_erased map[int64]bool
}

func new_track_layer() *track_layer {
	return &track_layer{
		bounds:     empty_world_bounds(),
		start_icon: must_load_icon("track_start"),
		end_icon:   must_load_icon("track_end"),
	}
}

func (layer *track_layer) set_tracks(tracks []device_track) {
	layer.tracks = nil
	layer.bounds = empty_world_bounds()
	layer.preview_erased = nil
	layer.tiles.clear()

	var previous world_point
	started := false
	for _, track := range tracks {
		drawn := drawn_track{
			source: track,
			points: make([]world_point, len(track.points)),
		}
		for index, point := range track.points {
			position := world_from_lat_lon(point.lat, point.lon)
			if started {
				// Crossing the 180th meridian should be a short step rather
				// than a line all the way around the world.
				position.x += math.Round(previous.x - position.x)
			}
			if index == 0 || point.time-track.points[index-1].time > stop_over_threshold {
				drawn.segments = append(drawn.segments, index)
			}
			drawn.points[index] = position
			layer.bounds.include(position)
			previous = position
			started = true
		}
		layer.tracks = append(layer.tracks, drawn)
	}
}

// redraw is needed when only the colors have changed.
func (layer *track_layer) redraw() {
	layer.tiles.clear()
}

// preview_erase hides points from the drawing without changing the tracks.
func (layer *track_layer) preview_erase(points map[int64]bool) {
	layer.preview_erased = points
	layer.tiles.clear()
}

// clear_preview_erase shows every point again. The tracks were not changed.
func (layer *track_layer) clear_preview_erase() {
	if layer.preview_erased != nil {
		layer.preview_erased = nil
		layer.tiles.clear()
	}
}

// find_point returns the nearest point within a distance in pixels.
func (layer *track_layer) find_point(camera *map_camera, x float64, y float64, limit float64) (trkpt, bool) {
	target := camera.world_from_screen(x, y)
	nearest := limit / camera.world_size()
	var found trkpt
	ok := false
	for index := range layer.tracks {
		track := &layer.tracks[index]
		for position, point := range track.points {
			distance_x := point.x - target.x
			distance_x -= math.Round(distance_x)
			distance := math.Hypot(distance_x, point.y-target.y)
			if distance <= nearest {
				nearest = distance
				found = track.source.points[position]
				ok = true
			}
		}
	}
	return found, ok
}

func (layer *track_layer) has_point_in_view(camera *map_camera) bool {
	screen := camera.visible_bounds()
	for index := range layer.tracks {
		for _, point := range layer.tracks[index].points {
			point.x += math.Round(camera.center.x - point.x)
			if point.x >= screen.min.x && point.x <= screen.max.x && point.y >= screen.min.y && point.y <= screen.max.y {
				return true
			}
		}
	}
	return false
}

// visit_brush finds every point that a round brush touches while moving in a
// straight line. The radius is in world units.
func (layer *track_layer) visit_brush(
	from world_point,
	to world_point,
	radius float64,
	visit func(source *device_track, index int, position world_point),
) {
	top := math.Min(from.y, to.y) - radius
	bottom := math.Max(from.y, to.y) + radius
	move_x := to.x - from.x
	move_y := to.y - from.y
	length_squared := move_x*move_x + move_y*move_y
	for track_index := range layer.tracks {
		track := &layer.tracks[track_index]
		for index, point := range track.points {
			if point.y < top || point.y > bottom {
				continue
			}
			x := point.x - from.x
			x -= math.Round(x)
			y := point.y - from.y
			// How far along the line the brush is when it is nearest.
			along := 0.0
			if length_squared > 0 {
				along = math.Max(0, math.Min(1, (x*move_x+y*move_y)/length_squared))
			}
			x -= along * move_x
			y -= along * move_y
			if x*x+y*y <= radius*radius {
				visit(&track.source, index, point)
			}
		}
	}
}

// find_segment returns the times of the first and last points of the segment
// that contains a point.
func (layer *track_layer) find_segment(point trkpt) (start int64, end int64, ok bool) {
	for index := range layer.tracks {
		track := &layer.tracks[index]
		if track.source.device_id != point.device_id {
			continue
		}
		for segment, first := range track.segments {
			start = track.source.points[first].time
			end = track.source.points[track.segment_end(segment)-1].time
			if point.time >= start && point.time <= end {
				return start, end, true
			}
		}
	}
	return 0, 0, false
}

// color_of is the color that a device's track is drawn in.
func (layer *track_layer) color_of(device_id string) color.NRGBA {
	for index := range layer.tracks {
		if source := &layer.tracks[index].source; source.device_id == device_id {
			return device_color(source.device_index)
		}
	}
	return device_color(0)
}

func (layer *track_layer) is_empty() bool {
	return layer.bounds.min.x > layer.bounds.max.x
}

func (track *drawn_track) segment_end(segment int) int {
	if segment+1 < len(track.segments) {
		return track.segments[segment+1]
	}
	return len(track.points)
}

// visible_copies is for when the map is zoomed far out. The world repeats, and so
// do the tracks.
func (layer *track_layer) visible_copies(camera *map_camera) (first int, last int) {
	screen := camera.visible_bounds()
	first = int(math.Ceil(screen.min.x - layer.bounds.max.x))
	last = int(math.Floor(screen.max.x - layer.bounds.min.x))
	if first > last {
		// Off to one side. The lines may still be wide enough to see, so use
		// the nearest copy.
		middle := (layer.bounds.min.x + layer.bounds.max.x) / 2
		first = int(math.Round(camera.center.x - middle))
		last = first
	}
	return first, last
}

func (layer *track_layer) layout_lines(gtx layout.Context, camera *map_camera) {
	if layer.is_empty() {
		return
	}
	first, last := layer.visible_copies(camera)
	// Every line is below every point.
	count := len(layer.tracks)
	looks := make([]shape_look, 2*count)
	for index := range layer.tracks {
		value := device_color(layer.tracks[index].source.device_index)
		looks[index] = shape_look{color: value, radius: track_line_dp * camera.density / 2}
		looks[count+index] = shape_look{color: value, radius: track_point_dp * camera.density}
	}
	layer.tiles.layout(gtx, camera, first, last, looks, func(bounds image.Rectangle, add func(int, line_shape)) {
		for index := range layer.tracks {
			track := &layer.tracks[index]
			layer.add_lines(track, bounds, func(shape line_shape) { add(index, shape) })
			if camera.zoom >= point_zoom {
				layer.add_points(track, bounds, func(shape line_shape) { add(count+index, shape) })
			}
		}
	})
}

func (layer *track_layer) layout_markers(gtx layout.Context, camera *map_camera) {
	if layer.is_empty() {
		return
	}
	first, last := layer.visible_copies(camera)
	for copy := first; copy <= last; copy++ {
		layer.layout_copy_markers(gtx, camera, float64(copy))
	}
}

func (layer *track_layer) add_lines(track *drawn_track, bounds image.Rectangle, add func(line_shape)) {
	if layer.preview_erased != nil {
		layer.add_preview_lines(track, bounds, add)
		return
	}
	for segment, first := range track.segments {
		last := track.segment_end(segment) - 1
		previous := layer.tiles.relative(track.points[first])
		for index := first + 1; index <= last; index++ {
			corner := layer.tiles.relative(track.points[index])
			is_close := math.Abs(corner.x-previous.x) < line_detail && math.Abs(corner.y-previous.y) < line_detail
			if is_close && index < last {
				continue
			}
			if max(corner.x, previous.x) >= float64(bounds.Min.X) && min(corner.x, previous.x) <= float64(bounds.Max.X) &&
				max(corner.y, previous.y) >= float64(bounds.Min.Y) && min(corner.y, previous.y) <= float64(bounds.Max.Y) {
				add(line_shape{from: previous, to: corner})
			}
			previous = corner
		}
	}
}

func (layer *track_layer) add_preview_lines(track *drawn_track, bounds image.Rectangle, add func(line_shape)) {
	for segment, segment_first := range track.segments {
		first, last := -1, -1
		for index := segment_first; index < track.segment_end(segment); index++ {
			if layer.preview_erased[track.source.points[index].id] {
				continue
			}
			if first < 0 {
				first = index
			}
			last = index
		}
		if first < 0 || first == last {
			continue
		}
		previous := layer.tiles.relative(track.points[first])
		for index := first + 1; index <= last; index++ {
			if layer.preview_erased[track.source.points[index].id] {
				continue
			}
			corner := layer.tiles.relative(track.points[index])
			is_close := math.Abs(corner.x-previous.x) < line_detail && math.Abs(corner.y-previous.y) < line_detail
			if is_close && index < last {
				continue
			}
			if max(corner.x, previous.x) >= float64(bounds.Min.X) && min(corner.x, previous.x) <= float64(bounds.Max.X) &&
				max(corner.y, previous.y) >= float64(bounds.Min.Y) && min(corner.y, previous.y) <= float64(bounds.Max.Y) {
				add(line_shape{from: previous, to: corner})
			}
			previous = corner
		}
	}
}

func (layer *track_layer) add_points(track *drawn_track, bounds image.Rectangle, add func(line_shape)) {
	// A cloud can have many points on the same pixel.
	width := bounds.Dx()
	drawn := make([]bool, width*bounds.Dy())
	for index, point := range track.points {
		if layer.preview_erased != nil && layer.preview_erased[track.source.points[index].id] {
			continue
		}
		center := layer.tiles.relative(point)
		if center.x < float64(bounds.Min.X) || center.x >= float64(bounds.Max.X) ||
			center.y < float64(bounds.Min.Y) || center.y >= float64(bounds.Max.Y) {
			continue
		}
		pixel := int(center.y-float64(bounds.Min.Y))*width + int(center.x-float64(bounds.Min.X))
		if !drawn[pixel] {
			drawn[pixel] = true
			add(line_shape{from: center, to: center})
		}
	}
}

func (layer *track_layer) layout_copy_markers(gtx layout.Context, camera *map_camera, copy float64) {
	for index := range layer.tracks {
		track := &layer.tracks[index]
		for segment, segment_start := range track.segments {
			start, end := segment_start, track.segment_end(segment)-1
			if layer.preview_erased != nil {
				for start <= end && layer.preview_erased[track.source.points[start].id] {
					start++
				}
				for end >= start && layer.preview_erased[track.source.points[end].id] {
					end--
				}
			}
			if start > end {
				continue
			}
			// When they overlap, the start is easier to miss, so it goes on top.
			if end != start {
				layout_marker(gtx, camera, layer.end_icon, color_track_end, track.points[end], copy)
			}
			layout_marker(gtx, camera, layer.start_icon, color_track_start, track.points[start], copy)
		}
	}
}

// layout_marker draws a pin. Its tip is at the center of the icon.
func layout_marker(
	gtx layout.Context,
	camera *map_camera,
	icon *widget.Icon,
	value color.NRGBA,
	point world_point,
	copy float64,
) {
	side := gtx.Dp(track_marker_dp)
	x, y := camera.screen_from_world(world_point{x: point.x + copy, y: point.y})
	left := int(math.Round(x)) - side/2
	top := int(math.Round(y)) - side/2
	if left+side < 0 || top+side < 0 || left > gtx.Constraints.Max.X || top > gtx.Constraints.Max.Y {
		return
	}

	defer op.Offset(image.Pt(left, top)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(side, side))
	icon.Layout(gtx, value)
}
