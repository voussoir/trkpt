package main

import (
	"image"
	"image/color"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	default_brush_radius = 24
	smallest_brush       = 3
	largest_brush        = 400
	// How much [ and ] change the size of the brush.
	brush_step = 1.25

	dot_radius_dp = 4
	dot_ring_dp   = 1.5

	// The corners of a circle that is large enough for an octagon to look wrong.
	large_circle_corners = 16
)

type map_tool int

const (
	tool_select map_tool = iota
	tool_eraser
	tool_restore
	tool_lasso
	tool_rectangle
)

// is_brush_ready is whether pressing the mouse button would begin a stroke.
func (view *map_view) is_brush_ready() bool {
	return (view.tool == tool_eraser || view.tool == tool_restore) && !view.is_space_held
}

// chooses_points is whether a tool chooses points by drawing around them.
func (tool map_tool) chooses_points() bool {
	return tool == tool_lasso || tool == tool_rectangle
}

func (view *map_view) is_lasso_ready() bool {
	return view.tool.chooses_points() && !view.is_space_held
}

func (view *map_view) resize_brush(factor float32) {
	view.brush_radius = max(smallest_brush, min(largest_brush, view.brush_radius*factor))
}

// brush_world_radius is the radius in world units.
func (view *map_view) brush_world_radius() float64 {
	return float64(view.brush_radius) * view.camera.density / view.camera.world_size()
}

// brush_meters is the width of the brush at the center of the map.
func (view *map_view) brush_meters() float64 {
	lat, _ := lat_lon_from_world(view.camera.center)
	return 2 * float64(view.brush_radius) * view.camera.density * view.camera.meters_per_pixel(lat)
}

func (view *map_view) begin_stroke(position f32.Point) {
	view.is_stroking = true
	view.stroke_from = view.camera.world_from_screen(float64(position.X), float64(position.Y))
	view.on_stroke(view.stroke_from, view.stroke_from, view.brush_world_radius())
}

func (view *map_view) continue_stroke(position f32.Point) {
	to := view.camera.world_from_screen(float64(position.X), float64(position.Y))
	view.on_stroke(view.stroke_from, to, view.brush_world_radius())
	view.stroke_from = to
}

func (view *map_view) end_stroke(is_finished bool) {
	if !view.is_stroking {
		return
	}
	view.is_stroking = false
	view.on_stroke_end(is_finished)
}

// layout_brush draws the outline of the brush around the mouse.
func (view *map_view) layout_brush(gtx layout.Context) {
	if view.is_lasso_ready() || view.outline != nil {
		pointer.CursorCrosshair.Add(gtx.Ops)
		return
	}
	if !view.is_brush_ready() && !view.is_stroking {
		return
	}
	pointer.CursorCrosshair.Add(gtx.Ops)
	if !view.has_cursor {
		return
	}
	radius := float64(view.brush_radius) * view.camera.density
	x, y := float64(view.cursor.X), float64(view.cursor.Y)
	// Two colors, so that it can be seen over anything.
	draw_circle(gtx, x, y, radius, float32(gtx.Dp(3)), rgba(0xffffff, 0xd0))
	draw_circle(gtx, x, y, radius, float32(gtx.Dp(1)), rgb(0x000000))
}

func draw_circle(gtx layout.Context, x float64, y float64, radius float64, width float32, value color.NRGBA) {
	bounds := image.Rect(
		int(math.Round(x-radius)), int(math.Round(y-radius)),
		int(math.Round(x+radius)), int(math.Round(y+radius)),
	)
	shape := clip.Stroke{Path: clip.Ellipse(bounds).Path(gtx.Ops), Width: width}.Op()
	paint.FillShape(gtx.Ops, value, shape)
}

type dot struct {
	position     world_point
	device_index int
}

// A dot_layer draws points as separate circles, without lines between them. They
// are hollow, or look like the selected point.
type dot_layer struct {
	dots        []dot
	is_selected bool

	operations      op.Ops
	prepared        op.CallOp
	is_prepared     bool
	prepared_center world_point
	prepared_bounds world_bounds
	prepared_scale  float64
}

func (layer *dot_layer) set(dots []dot) {
	layer.dots = dots
	layer.is_prepared = false
}

// redraw is for when the colors have changed.
func (layer *dot_layer) redraw() {
	layer.is_prepared = false
}

func (layer *dot_layer) add(added dot) {
	layer.dots = append(layer.dots, added)
	layer.is_prepared = false
}

func (layer *dot_layer) layout(gtx layout.Context, camera *map_camera) {
	if len(layer.dots) == 0 {
		return
	}
	screen := camera.visible_bounds()
	if !layer.is_prepared || layer.prepared_scale != camera.world_size() ||
		layer.prepared_bounds.min.x > screen.min.x || layer.prepared_bounds.max.x < screen.max.x ||
		layer.prepared_bounds.min.y > screen.min.y || layer.prepared_bounds.max.y < screen.max.y {
		layer.prepare(camera)
	}
	x, y := camera.screen_from_world(layer.prepared_center)
	defer op.Offset(image.Pt(int(math.Round(x)), int(math.Round(y)))).Push(gtx.Ops).Pop()
	layer.prepared.Add(gtx.Ops)
}

func (layer *dot_layer) prepare(camera *map_camera) {
	screen := camera.visible_bounds()
	margin_x := (screen.max.x - screen.min.x) / 2
	margin_y := (screen.max.y - screen.min.y) / 2
	layer.prepared_bounds = world_bounds{
		min: world_point{x: screen.min.x - margin_x, y: screen.min.y - margin_y},
		max: world_point{x: screen.max.x + margin_x, y: screen.max.y + margin_y},
	}
	layer.prepared_center = camera.center
	layer.prepared_scale = camera.world_size()
	layer.is_prepared = true

	places := layer.find_places(camera)
	layer.operations.Reset()
	recorder := op.Record(&layer.operations)
	if layer.is_selected {
		layer.draw_selected(places, camera.density)
	} else {
		radius := dot_radius_dp * camera.density
		outline := octagon(radius)
		inside := octagon(radius - dot_ring_dp*camera.density)
		for device_index, centers := range places {
			for batch := range slices.Chunk(centers, points_per_path) {
				draw_polygons(&layer.operations, batch, outline, device_color(device_index))
				draw_polygons(&layer.operations, batch, inside, theme.background)
			}
		}
	}
	layer.prepared = recorder.Stop()
}

// find_places returns where to draw circles for each device, from prepared_center.
func (layer *dot_layer) find_places(camera *map_camera) map[int][]f32.Point {
	radius := dot_radius_dp * camera.density
	if layer.is_selected {
		radius = selected_point_dp * camera.density
	}
	// Circles that are almost on top of each other look the same as one.
	type cell struct{ x, y, device int }
	drawn := make(map[cell]bool)
	places := make(map[int][]f32.Point)
	for _, current := range layer.dots {
		point := current.position
		point.x += math.Round(camera.center.x - point.x)
		if point.x < layer.prepared_bounds.min.x || point.x > layer.prepared_bounds.max.x ||
			point.y < layer.prepared_bounds.min.y || point.y > layer.prepared_bounds.max.y {
			continue
		}
		x := (point.x - layer.prepared_center.x) * layer.prepared_scale
		y := (point.y - layer.prepared_center.y) * layer.prepared_scale
		place := cell{int(math.Round(x / radius * 2)), int(math.Round(y / radius * 2)), current.device_index}
		if drawn[place] {
			continue
		}
		drawn[place] = true
		places[current.device_index] = append(places[current.device_index], f32.Pt(float32(x), float32(y)))
	}
	return places
}

// draw_selected matches layout_selected_point. Each ring is drawn for every point
// before the next ring, so that points close together share one outline instead
// of covering each other.
func (layer *dot_layer) draw_selected(places map[int][]f32.Point, density float64) {
	radius := math.Round(selected_point_dp * density)
	ring := math.Round(selected_outline_dp * density)
	draw := func(radius float64, color_of func(device_index int) color.NRGBA) {
		corners := polygon(radius, large_circle_corners)
		for device_index, centers := range places {
			for batch := range slices.Chunk(centers, points_per_path) {
				draw_polygons(&layer.operations, batch, corners, color_of(device_index))
			}
		}
	}
	draw(radius+2*ring, func(int) color.NRGBA { return theme.text })
	draw(radius+ring, func(int) color.NRGBA { return theme.background })
	draw(radius, device_color)
}

// octagon looks round when it's small, and needs far fewer calculations than a
// circle.
func octagon(radius float64) []f32.Point {
	return polygon(radius, 8)
}

func polygon(radius float64, count int) []f32.Point {
	corners := make([]f32.Point, count)
	for index := range corners {
		angle := (float64(index) + 0.5) * 2 * math.Pi / float64(count)
		corners[index] = f32.Pt(float32(radius*math.Cos(angle)), float32(radius*math.Sin(angle)))
	}
	return corners
}

func draw_polygons(operations *op.Ops, centers []f32.Point, corners []f32.Point, value color.NRGBA) {
	var path clip.Path
	path.Begin(operations)
	for _, center := range centers {
		path.MoveTo(center.Add(corners[0]))
		for _, corner := range corners[1:] {
			path.LineTo(center.Add(corner))
		}
		path.Close()
	}
	paint.FillShape(operations, value, clip.Outline{Path: path.End()}.Op())
}
