package main

import (
	"image"
	"image/color"
	"maps"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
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
)

type map_tool int

const (
	tool_select map_tool = iota
	tool_eraser
	tool_restore
	tool_lasso
)

// is_brush_ready is whether pressing the mouse button would begin a stroke.
func (view *map_view) is_brush_ready() bool {
	return (view.tool == tool_eraser || view.tool == tool_restore) && !view.is_space_held
}

// is_outline_ready is whether pressing the mouse button would begin to draw around
// points, unless there's something to drag.
func (view *map_view) is_outline_ready() bool {
	return (view.tool == tool_select || view.tool == tool_lasso) && !view.is_space_held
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
	is_lasso := view.tool == tool_lasso && view.is_outline_ready()
	if is_lasso || (view.outline != nil && view.is_outline_moved) {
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
	id           int64
	position     world_point
	device_index int
}

// A dot_layer draws points as separate circles, without lines between them. They
// are hollow, or look selected.
type dot_layer struct {
	dots        []dot
	is_selected bool
	tiles       shape_tiles
	// Dots that the eraser has touched during the current stroke.
	preview_erased map[int64]bool
}

func (layer *dot_layer) set(dots []dot) {
	layer.dots = dots
	layer.preview_erased = nil
	layer.tiles.clear()
}

// redraw is for when the colors have changed.
func (layer *dot_layer) redraw() {
	layer.tiles.clear()
}

func (layer *dot_layer) add(added dot) {
	layer.dots = append(layer.dots, added)
	layer.tiles.clear()
}

// preview_erase hides points from the drawing without changing the selection.
func (layer *dot_layer) preview_erase(points map[int64]bool) {
	layer.preview_erased = points
	layer.tiles.clear()
}

// clear_preview_erase shows every point again. The selection was not changed.
func (layer *dot_layer) clear_preview_erase() {
	if layer.preview_erased != nil {
		layer.preview_erased = nil
		layer.tiles.clear()
	}
}

func (layer *dot_layer) layout(gtx layout.Context, camera *map_camera) {
	if len(layer.dots) == 0 {
		return
	}
	looks, looks_of := layer.looks(camera.density)
	layer.tiles.layout(gtx, camera, 0, 0, looks, func(bounds image.Rectangle, add func(int, line_shape)) {
		for device_index, centers := range layer.find_places(camera, bounds) {
			for _, center := range centers {
				for _, look := range looks_of[device_index] {
					add(look, line_shape{from: center, to: center})
				}
			}
		}
	})
}

// looks returns how to draw the circles, and which of those each device uses. A circle
// that is larger comes first, so that points close together share one outline instead
// of covering each other.
func (layer *dot_layer) looks(density float64) (looks []shape_look, looks_of map[int][]int) {
	looks_of = make(map[int][]int)
	for _, current := range layer.dots {
		looks_of[current.device_index] = nil
	}
	if layer.is_selected {
		radius := math.Round(selected_point_dp * density)
		ring := math.Round(selected_outline_dp * density)
		looks = []shape_look{{theme.text, radius + 2*ring}, {theme.background, radius + ring}}
		for _, device_index := range slices.Sorted(maps.Keys(looks_of)) {
			looks_of[device_index] = []int{0, 1, len(looks)}
			looks = append(looks, shape_look{device_color(device_index), radius})
		}
		return looks, looks_of
	}
	for _, device_index := range slices.Sorted(maps.Keys(looks_of)) {
		looks_of[device_index] = []int{len(looks), len(looks) + 1}
		looks = append(
			looks,
			shape_look{device_color(device_index), dot_radius_dp * density},
			shape_look{theme.background, (dot_radius_dp - dot_ring_dp) * density},
		)
	}
	return looks, looks_of
}

// find_places returns where to draw circles for each device.
func (layer *dot_layer) find_places(camera *map_camera, bounds image.Rectangle) map[int][]pixel_point {
	radius := dot_radius_dp * camera.density
	if layer.is_selected {
		radius = selected_point_dp * camera.density
	}
	// Circles that are almost on top of each other look the same as one.
	type cell struct{ x, y, device int }
	drawn := make(map[cell]bool)
	places := make(map[int][]pixel_point)
	for _, current := range layer.dots {
		if layer.preview_erased != nil && layer.preview_erased[current.id] {
			continue
		}
		point := current.position
		point.x += math.Round(layer.tiles.center.x - point.x)
		center := layer.tiles.relative(point)
		if center.x < float64(bounds.Min.X) || center.x >= float64(bounds.Max.X) ||
			center.y < float64(bounds.Min.Y) || center.y >= float64(bounds.Max.Y) {
			continue
		}
		place := cell{int(math.Round(center.x / radius * 2)), int(math.Round(center.y / radius * 2)), current.device_index}
		if drawn[place] {
			continue
		}
		drawn[place] = true
		places[current.device_index] = append(places[current.device_index], center)
	}
	return places
}
