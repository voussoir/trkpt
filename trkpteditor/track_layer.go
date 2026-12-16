package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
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

	// Gio redraws many short paths much faster than one long one.
	points_per_path = 50

	// Points closer together than this many pixels look the same when joined by
	// a line, so only the first is drawn.
	line_detail = 0.75

	// Gio crashes if it is given too many new shapes at once, so large drawings
	// are spread over several frames. This is the number of corners in each
	// batch, and how many new batches to add per frame.
	corners_per_batch = 50000
	batches_per_frame = 4

	// Tracks are prepared for an area this many times larger than the map, so
	// that panning doesn't need them to be prepared again right away.
	prepared_margin = 1.0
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

	// The drawing operations are kept between frames, and only moved when the
	// map is panned. They are relative to prepared_center, which also keeps the
	// 32-bit coordinates that Gio uses small enough to be exact.
	operations op.Ops
	batches    []op.CallOp
	// How many of the batches have been given to Gio so far.
	revealed          int
	recorder          op.MacroOp
	corners           int
	is_prepared       bool
	prepared_center   world_point
	prepared_bounds   world_bounds
	prepared_scale    float64
	prepared_density  float64
	preparation_count int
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
	layer.is_prepared = false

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
	layer.is_prepared = false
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

	// Only one copy can be prepared at a time, but when there are several, the
	// zoom is so low that a single preparation covers all of them.
	primary := (first + last) / 2
	layer.prepare(gtx, camera, primary)
	if layer.revealed < len(layer.batches) {
		layer.revealed = min(len(layer.batches), layer.revealed+batches_per_frame)
		gtx.Execute(op.InvalidateCmd{})
	}
	for copy := first; copy <= last; copy++ {
		x, y := camera.screen_from_world(world_point{
			x: layer.prepared_center.x + float64(copy),
			y: layer.prepared_center.y,
		})
		// Whole pixels let Gio reuse the shapes it has already drawn.
		offset := op.Offset(image.Pt(int(math.Round(x)), int(math.Round(y)))).Push(gtx.Ops)
		for _, batch := range layer.batches[:layer.revealed] {
			batch.Add(gtx.Ops)
		}
		offset.Pop()
	}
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

// prepare records the drawing operations, unless the existing ones will do.
func (layer *track_layer) prepare(gtx layout.Context, camera *map_camera, copy int) {
	screen := camera.visible_bounds()
	screen.min.x -= float64(copy)
	screen.max.x -= float64(copy)

	scale := camera.world_size()
	if layer.is_prepared &&
		layer.prepared_scale == scale &&
		layer.prepared_density == camera.density &&
		layer.prepared_bounds.min.x <= screen.min.x && layer.prepared_bounds.max.x >= screen.max.x &&
		layer.prepared_bounds.min.y <= screen.min.y && layer.prepared_bounds.max.y >= screen.max.y {
		return
	}

	margin_x := (screen.max.x - screen.min.x) * prepared_margin
	margin_y := (screen.max.y - screen.min.y) * prepared_margin
	layer.prepared_bounds = world_bounds{
		min: world_point{x: screen.min.x - margin_x, y: screen.min.y - margin_y},
		max: world_point{x: screen.max.x + margin_x, y: screen.max.y + margin_y},
	}
	layer.prepared_center = world_point{x: camera.center.x - float64(copy), y: camera.center.y}
	layer.prepared_scale = scale
	layer.prepared_density = camera.density
	layer.is_prepared = true
	layer.preparation_count++

	layer.operations.Reset()
	layer.batches = nil
	layer.revealed = 0
	layer.corners = 0
	layer.recorder = op.Record(&layer.operations)
	for index := range layer.tracks {
		layer.draw_lines(&layer.tracks[index], float32(track_line_dp*camera.density))
	}
	if camera.zoom >= point_zoom {
		for index := range layer.tracks {
			layer.draw_points(&layer.tracks[index], float32(track_point_dp*camera.density))
		}
	}
	layer.batches = append(layer.batches, layer.recorder.Stop())
}

// count_corners begins a new batch once the current one is large enough.
func (layer *track_layer) count_corners(count int) {
	layer.corners += count
	if layer.corners >= corners_per_batch {
		layer.batches = append(layer.batches, layer.recorder.Stop())
		layer.recorder = op.Record(&layer.operations)
		layer.corners = 0
	}
}

// relative converts a position into pixels from prepared_center.
func (layer *track_layer) relative(point world_point) f32.Point {
	return f32.Point{
		X: float32((point.x - layer.prepared_center.x) * layer.prepared_scale),
		Y: float32((point.y - layer.prepared_center.y) * layer.prepared_scale),
	}
}

func (layer *track_layer) draw_lines(track *drawn_track, width float32) {
	var piece []f32.Point
	bounds := empty_world_bounds()
	finish := func() {
		if len(piece) > 1 && bounds.overlaps(layer.prepared_bounds) {
			var path clip.Path
			path.Begin(&layer.operations)
			path.MoveTo(piece[0])
			for _, corner := range piece[1:] {
				path.LineTo(corner)
			}
			shape := clip.Stroke{Path: path.End(), Width: width}.Op()
			paint.FillShape(&layer.operations, device_color(track.source.device_index), shape)
			layer.count_corners(len(piece))
		}
	}

	for segment, first := range track.segments {
		last := track.segment_end(segment) - 1
		piece = append(piece[:0], layer.relative(track.points[first]))
		bounds = empty_world_bounds()
		bounds.include(track.points[first])
		for index := first + 1; index <= last; index++ {
			point := track.points[index]
			corner := layer.relative(point)
			previous := piece[len(piece)-1]
			is_close := math.Abs(float64(corner.X-previous.X)) < line_detail &&
				math.Abs(float64(corner.Y-previous.Y)) < line_detail
			if is_close && index < last {
				continue
			}
			piece = append(piece, corner)
			bounds.include(point)
			if len(piece) > points_per_path {
				finish()
				// Each piece begins where the one before it ended.
				piece = append(piece[:0], corner)
				bounds = empty_world_bounds()
				bounds.include(point)
			}
		}
		finish()
	}
}

func (layer *track_layer) draw_points(track *drawn_track, radius float32) {
	corners := octagon(float64(radius))

	drawn := make(map[image.Point]bool)
	var path clip.Path
	count := 0
	finish := func() {
		if count > 0 {
			paint.FillShape(&layer.operations, device_color(track.source.device_index), clip.Outline{Path: path.End()}.Op())
			layer.count_corners(count * len(corners))
			count = 0
		}
	}
	for _, point := range track.points {
		if point.x < layer.prepared_bounds.min.x || point.x > layer.prepared_bounds.max.x ||
			point.y < layer.prepared_bounds.min.y || point.y > layer.prepared_bounds.max.y {
			continue
		}
		center := layer.relative(point)
		// A cloud can have many points on the same pixel.
		pixel := image.Pt(int(math.Round(float64(center.X))), int(math.Round(float64(center.Y))))
		if drawn[pixel] {
			continue
		}
		drawn[pixel] = true
		if count == 0 {
			path = clip.Path{}
			path.Begin(&layer.operations)
		}
		path.MoveTo(center.Add(corners[0]))
		for _, corner := range corners[1:] {
			path.LineTo(center.Add(corner))
		}
		path.Close()
		count++
		if count == points_per_path {
			finish()
		}
	}
	finish()
}

func (layer *track_layer) layout_copy_markers(gtx layout.Context, camera *map_camera, copy float64) {
	for index := range layer.tracks {
		track := &layer.tracks[index]
		for segment, start := range track.segments {
			end := track.segment_end(segment) - 1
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
