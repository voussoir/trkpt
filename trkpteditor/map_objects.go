package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	earth_circumference = 40075016.686

	home_icon_dp         = 24
	selected_point_dp    = 7
	selected_outline_dp  = 2
	area_outline_dp      = 2
	point_click_dp       = 10
	home_click_dp        = 14
	go_to_zoom           = 16.0
	max_homepoint_circle = 1 << 14
)

// meters_per_pixel changes with latitude, because Web Mercator stretches the
// world more towards the poles.
func (camera *map_camera) meters_per_pixel(lat float64) float64 {
	return earth_circumference * math.Cos(lat*math.Pi/180) / camera.world_size()
}

// screen_from_lat_lon uses whichever copy of the world is nearest to the center
// of the map.
func (camera *map_camera) screen_from_lat_lon(lat float64, lon float64) (x float64, y float64) {
	point := world_from_lat_lon(lat, lon)
	point.x += math.Round(camera.center.x - point.x)
	return camera.screen_from_world(point)
}

// go_to centers the map on a place, and zooms in if it is far out.
func (camera *map_camera) go_to(lat float64, lon float64) {
	camera.center = world_from_lat_lon(lat, lon)
	camera.zoom = math.Max(camera.zoom, go_to_zoom)
	camera.clamp()
}

// visible_area is the part of the world that the map shows.
func (camera *map_camera) visible_area() area {
	bounds := camera.visible_bounds()
	north, west := lat_lon_from_world(world_point{x: bounds.min.x, y: math.Max(0, bounds.min.y)})
	south, east := lat_lon_from_world(world_point{x: bounds.max.x, y: math.Min(1, bounds.max.y)})
	return area{north: north, south: south, east: east, west: west}
}

func fill_circle(gtx layout.Context, x float64, y float64, radius float64, value color.NRGBA) {
	bounds := image.Rect(
		int(math.Round(x-radius)), int(math.Round(y-radius)),
		int(math.Round(x+radius)), int(math.Round(y+radius)),
	)
	paint.FillShape(gtx.Ops, value, clip.Ellipse(bounds).Op(gtx.Ops))
}

func (view *map_view) layout_homepoints(gtx layout.Context) {
	if view.hide_homepoints {
		return
	}
	side := gtx.Dp(home_icon_dp)
	for index := range view.homepoints {
		home := &view.homepoints[index]
		x, y := view.camera.screen_from_lat_lon(home.lat, home.lon)
		radius := home.radius / view.camera.meters_per_pixel(home.lat)
		if x+radius < 0 || y+radius < 0 || x-radius > view.camera.width || y-radius > view.camera.height {
			continue
		}
		if radius < max_homepoint_circle {
			fill_circle(gtx, x, y, radius, color_homepoint_radius)
		}
		if view.has_home && view.selected_home == home.id {
			fill_circle(gtx, x, y, float64(side)*0.75, theme.accent)
		}
		offset := op.Offset(image.Pt(int(math.Round(x))-side/2, int(math.Round(y))-side/2)).Push(gtx.Ops)
		icon_gtx := gtx
		icon_gtx.Constraints = layout.Exact(image.Pt(side, side))
		view.home_icon.Layout(icon_gtx, color_homepoint)
		offset.Pop()
	}
}

func (view *map_view) layout_selected_point(gtx layout.Context) {
	if view.selected_point == nil {
		return
	}
	x, y := view.camera.screen_from_lat_lon(view.selected_point.lat, view.selected_point.lon)
	radius := float64(gtx.Dp(selected_point_dp))
	outline := float64(gtx.Dp(selected_outline_dp))
	fill_circle(gtx, x, y, radius+2*outline, theme.text)
	fill_circle(gtx, x, y, radius+outline, theme.background)
	fill_circle(gtx, x, y, radius, rgb(0xff00ff))
}

// layout_area outlines the area of the last "When was I here".
func (view *map_view) layout_area(gtx layout.Context) {
	if view.searched_area == nil {
		return
	}
	bounds := view.searched_area
	northwest := world_from_lat_lon(bounds.north, bounds.west)
	southeast := world_from_lat_lon(bounds.south, bounds.east)
	shift := math.Round(view.camera.center.x - (northwest.x+southeast.x)/2)
	northwest.x += shift
	southeast.x += shift
	left, top := view.camera.screen_from_world(northwest)
	right, bottom := view.camera.screen_from_world(southeast)

	// When zoomed in, the edges can be too far away for Gio to draw.
	width := float64(gtx.Dp(area_outline_dp))
	limit := func(value float64, size float64) int {
		return int(math.Round(math.Max(-2*width, math.Min(size+2*width, value))))
	}
	rectangle := image.Rect(
		limit(left, view.camera.width), limit(top, view.camera.height),
		limit(right, view.camera.width), limit(bottom, view.camera.height),
	)
	if rectangle.Empty() {
		return
	}
	fill(gtx, rectangle, theme.area_shade)
	stroke_rectangle(gtx, rectangle, int(width), theme.area_outline)
}

// find_homepoint returns the homepoint whose icon is at a position.
func (view *map_view) find_homepoint(x float64, y float64, limit float64) (homepoint, bool) {
	if view.hide_homepoints {
		return homepoint{}, false
	}
	var found homepoint
	ok := false
	for _, home := range view.homepoints {
		home_x, home_y := view.camera.screen_from_lat_lon(home.lat, home.lon)
		distance := math.Hypot(home_x-x, home_y-y)
		if distance <= limit {
			limit = distance
			found = home
			ok = true
		}
	}
	return found, ok
}
