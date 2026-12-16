package main

import (
	"image"
	"image/color"
	"math"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	earth_circumference = 40075016.686

	home_icon_dp        = 24
	selected_point_dp   = 7
	selected_outline_dp = 2
	area_outline_dp     = 2
	area_button_dp      = 24
	area_button_icon_dp = 16
	// Between the button and the edges of the map or the zoom buttons.
	area_button_margin_dp = 8
	point_click_dp        = 10
	home_click_dp         = 14
	go_to_zoom            = 16.0
	max_homepoint_circle  = 1 << 14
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
			view.layout_home_handles(gtx, home)
		}
		offset := op.Offset(image.Pt(int(math.Round(x))-side/2, int(math.Round(y))-side/2)).Push(gtx.Ops)
		icon_gtx := gtx
		icon_gtx.Constraints = layout.Exact(image.Pt(side, side))
		view.home_icon.Layout(icon_gtx, color_homepoint)
		offset.Pop()
	}
}

// area_edges is where the area of the last "When was I here" is on the screen.
func (view *map_view) area_edges() (left float64, top float64, right float64, bottom float64) {
	bounds := view.searched_area
	northwest := world_from_lat_lon(bounds.north, bounds.west)
	southeast := world_from_lat_lon(bounds.south, bounds.east)
	shift := math.Round(view.camera.center.x - (northwest.x+southeast.x)/2)
	northwest.x += shift
	southeast.x += shift
	left, top = view.camera.screen_from_world(northwest)
	right, bottom = view.camera.screen_from_world(southeast)
	return left, top, right, bottom
}

// layout_area outlines the area of the last "When was I here".
func (view *map_view) layout_area(gtx layout.Context) {
	if view.searched_area == nil {
		return
	}
	left, top, right, bottom := view.area_edges()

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
	stroke_rectangle(gtx, rectangle, int(width), theme.area_outline)
}

// area_button_bounds is where the X for clearing the area goes. That is at the top
// right corner of the outline, or as close as it can be without leaving the map or
// covering the zoom buttons. It returns false if none of the outline can be seen.
func (view *map_view) area_button_bounds(gtx layout.Context) (image.Rectangle, bool) {
	if view.searched_area == nil {
		return image.Rectangle{}, false
	}
	left, top, right, bottom := view.area_edges()
	width, height := view.camera.width, view.camera.height
	// Just after searching, the outline is exactly at the edges of the map.
	const tolerance = 1
	is_across := left < width && right > 0
	is_down := top < height && bottom > 0
	can_see := func(edge float64, size float64) bool { return edge >= -tolerance && edge <= size+tolerance }
	if !is_across || !is_down ||
		(!can_see(left, width) && !can_see(right, width) && !can_see(top, height) && !can_see(bottom, height)) {
		return image.Rectangle{}, false
	}

	side := gtx.Dp(area_button_dp)
	margin := gtx.Dp(area_button_margin_dp)
	if min(right-left, bottom-top) < float64(2*side) {
		// On the corner, it would cover what is inside. This is just outside.
		right += float64(side) / 2
		top -= float64(side) / 2
	}
	place := func(edge float64, size float64) int {
		return max(margin, min(int(size)-margin-side, int(math.Round(math.Max(-size, math.Min(2*size, edge))))-side/2))
	}
	x, y := place(right, width), place(top, height)
	zoom := view.zoom_buttons_bounds(gtx)
	if y < zoom.Max.Y+margin {
		x = min(x, zoom.Min.X-margin-side)
	}
	return image.Rect(x, y, x+side, y+side), true
}

// layout_area_button is a round X. It does the same as the one in the Tracks panel.
func (view *map_view) layout_area_button(gtx layout.Context) {
	for view.area_button.Clicked(gtx) {
		view.on_clear_area()
	}
	bounds, ok := view.area_button_bounds(gtx)
	if !ok {
		return
	}
	defer op.Offset(bounds.Min).Push(gtx.Ops).Pop()
	circle := image.Rectangle{Max: bounds.Size()}
	defer clip.Ellipse(circle).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(circle.Max)
	view.area_button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		background, icon_color := theme.area_outline, theme.background
		if view.area_button.Hovered() {
			background, icon_color = theme.text, theme.background
		}
		paint.Fill(gtx.Ops, background)
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			side := gtx.Dp(area_button_icon_dp)
			gtx.Constraints = layout.Exact(image.Pt(side, side))
			return view.close_icon.Layout(gtx, icon_color)
		})
	})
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
