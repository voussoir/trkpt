package main

import (
	"math"

	"gioui.org/f32"
)

const (
	min_zoom = 2.0

	// Tiles only go up to max_tile_zoom and are enlarged beyond that, but points
	// that are close together are easier to tell apart. At this zoom, one dp is
	// about a centimeter at the equator.
	max_zoom = 24.0

	// Fitting a single point, or a few close together, shouldn't zoom in all
	// the way.
	max_fit_zoom = 17.0
)

// A map_camera decides which part of the world is visible, and converts between
// positions in the world and pixels on the screen.
type map_camera struct {
	center world_point
	zoom   float64

	// The size of the map on screen, in pixels.
	width  float64
	height float64

	// Pixels per dp. High resolution screens draw each tile at a larger size,
	// so that street names stay readable.
	density float64
}

// world_size is the width of the whole world in pixels at the current zoom.
func (camera *map_camera) world_size() float64 {
	return tile_size_dp * camera.density * math.Exp2(camera.zoom)
}

func (camera *map_camera) screen_from_world(point world_point) (x float64, y float64) {
	size := camera.world_size()
	x = (point.x-camera.center.x)*size + camera.width/2
	y = (point.y-camera.center.y)*size + camera.height/2
	return x, y
}

func (camera *map_camera) world_from_screen(x float64, y float64) world_point {
	size := camera.world_size()
	return world_point{
		x: camera.center.x + (x-camera.width/2)/size,
		y: camera.center.y + (y-camera.height/2)/size,
	}
}

func (camera *map_camera) resize(width int, height int, density float32) {
	camera.width = float64(width)
	camera.height = float64(height)
	camera.density = float64(density)
	camera.clamp()
}

func (camera *map_camera) pan(delta f32.Point) {
	size := camera.world_size()
	camera.center.x -= float64(delta.X) / size
	camera.center.y -= float64(delta.Y) / size
	camera.clamp()
}

// zoom_at changes the zoom while keeping the place under the given pixel still.
func (camera *map_camera) zoom_at(zoom float64, x float64, y float64) {
	anchor := camera.world_from_screen(x, y)
	camera.zoom = math.Max(min_zoom, math.Min(max_zoom, zoom))
	size := camera.world_size()
	camera.center.x = anchor.x - (x-camera.width/2)/size
	camera.center.y = anchor.y - (y-camera.height/2)/size
	camera.clamp()
}

// step_zoom moves to the next whole zoom level, where tiles are sharpest.
func (camera *map_camera) step_zoom(direction int, x float64, y float64) {
	// The tolerance keeps a zoom of 12.999 from stepping to 13.
	const tolerance = 0.01
	if direction > 0 {
		camera.zoom_at(math.Floor(camera.zoom+tolerance)+1, x, y)
	} else {
		camera.zoom_at(math.Ceil(camera.zoom-tolerance)-1, x, y)
	}
}

// clamp keeps the map from being dragged past the poles. East and west wrap.
func (camera *map_camera) clamp() {
	camera.center.x = wrap_unit(camera.center.x)

	half_height := camera.height / 2 / camera.world_size()
	if half_height >= 0.5 {
		camera.center.y = 0.5
		return
	}
	camera.center.y = math.Max(half_height, math.Min(1-half_height, camera.center.y))
}

func (camera *map_camera) visible_bounds() world_bounds {
	return world_bounds{
		min: camera.world_from_screen(0, 0),
		max: camera.world_from_screen(camera.width, camera.height),
	}
}

// fit shows the whole of the given area, with at least the given number of
// pixels around it.
func (camera *map_camera) fit(bounds world_bounds, margin float64) {
	available_width := math.Max(1, camera.width-2*margin)
	available_height := math.Max(1, camera.height-2*margin)
	tile := tile_size_dp * camera.density

	// Dividing by zero is fine here. The result is infinity, which is limited.
	zoom_x := math.Log2(available_width / (bounds.max.x - bounds.min.x) / tile)
	zoom_y := math.Log2(available_height / (bounds.max.y - bounds.min.y) / tile)

	camera.zoom = math.Max(min_zoom, math.Min(max_fit_zoom, math.Min(zoom_x, zoom_y)))
	camera.center = world_point{
		x: (bounds.min.x + bounds.max.x) / 2,
		y: (bounds.min.y + bounds.max.y) / 2,
	}
	camera.clamp()
}

// bring_into_view moves the map to show the whole of the given area, unless it
// already does. It only zooms out if the area wouldn't fit.
func (camera *map_camera) bring_into_view(bounds world_bounds, margin float64) {
	shift := math.Round(camera.center.x - (bounds.min.x+bounds.max.x)/2)
	bounds.min.x += shift
	bounds.max.x += shift
	screen := camera.visible_bounds()
	if bounds.min.x >= screen.min.x && bounds.max.x <= screen.max.x &&
		bounds.min.y >= screen.min.y && bounds.max.y <= screen.max.y {
		return
	}
	size := camera.world_size()
	if (bounds.max.x-bounds.min.x)*size > camera.width-2*margin ||
		(bounds.max.y-bounds.min.y)*size > camera.height-2*margin {
		camera.fit(bounds, margin)
		return
	}
	camera.center = world_point{
		x: (bounds.min.x + bounds.max.x) / 2,
		y: (bounds.min.y + bounds.max.y) / 2,
	}
	camera.clamp()
}
