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
)

// is_inside uses the even-odd rule. The outline closes itself. Both must be in the
// same copy of the world.
func is_inside(outline []world_point, point world_point) bool {
	inside := false
	for index := range outline {
		a := outline[index]
		b := outline[(index+1)%len(outline)]
		if (a.y > point.y) != (b.y > point.y) &&
			point.x < (b.x-a.x)*(point.y-a.y)/(b.y-a.y)+a.x {
			inside = !inside
		}
	}
	return inside
}

// extend_outline follows the mouse with the lasso, or moves the opposite corner of
// the rectangle.
func (view *map_view) extend_outline(corner world_point) {
	if view.tool == tool_rectangle {
		first := view.outline[0]
		view.outline = []world_point{first, {x: corner.x, y: first.y}, corner, {x: first.x, y: corner.y}}
		return
	}
	view.outline = append(view.outline, corner)
}

// end_lasso selects the points inside the outline. With Shift, they are added to
// the ones that were already selected.
func (gui *editor) end_lasso(outline []world_point, is_adding bool) {
	inside := make(map[int64]bool)
	bounds := empty_world_bounds()
	for _, corner := range outline {
		bounds.include(corner)
	}
	// Points use the copy of the world that is nearest to the outline.
	middle := (bounds.min.x + bounds.max.x) / 2
	find := func(layer *track_layer, is_erased bool) {
		for index := range layer.tracks {
			track := &layer.tracks[index]
			for position, point := range track.points {
				point.x += math.Round(middle - point.x)
				if point.x < bounds.min.x || point.x > bounds.max.x ||
					point.y < bounds.min.y || point.y > bounds.max.y || !is_inside(outline, point) {
					continue
				}
				inside[track.source.points[position].id] = is_erased
			}
		}
	}
	if len(outline) >= 3 {
		find(gui.view.tracks, false)
		find(gui.erased_tracks, true)
	}
	gui.select_points(inside, is_adding)
}

// layout_lasso draws the outline while the mouse is held.
func (view *map_view) layout_lasso(gtx layout.Context) {
	if len(view.outline) < 2 {
		return
	}
	draw := func(width float32, shade bool) {
		var path clip.Path
		path.Begin(gtx.Ops)
		for index, corner := range view.outline {
			x, y := view.camera.screen_from_world(corner)
			if index == 0 {
				path.MoveTo(f32.Pt(float32(x), float32(y)))
			} else {
				path.LineTo(f32.Pt(float32(x), float32(y)))
			}
		}
		path.Close()
		value := rgb(0x000000)
		if shade {
			value = rgba(0xffffff, 0xd0)
		}
		paint.FillShape(gtx.Ops, value, clip.Stroke{Path: path.End(), Width: width}.Op())
	}
	// Two colors, so that it can be seen over anything.
	draw(float32(gtx.Dp(3)), true)
	draw(float32(gtx.Dp(1)), false)
}

// layout_tool_panel is the box at the top left of the map, with a title, an
// optional message and the tool's controls.
func (gui *editor) layout_tool_panel(
	gtx layout.Context,
	title string,
	message string,
	message_color color.NRGBA,
	blocker *int,
	controls layout.Widget,
) layout.Dimensions {
	margin := gtx.Dp(map_margin_dp)
	size := image.Pt(
		min(gtx.Dp(tool_panel_width_dp), gtx.Constraints.Max.X-2*margin),
		gtx.Dp(tool_panel_height_dp),
	)
	defer op.Offset(image.Pt(margin, margin)).Push(gtx.Ops).Pop()
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	stroke_rectangle(gtx, image.Rectangle{Max: size}, one_dp(gtx), theme.border)
	block_pointer(gtx, size, blocker)
	padding := gtx.Dp(ui_padding_dp)
	half := size.Y / 2
	place(gtx, image.Rect(padding, gtx.Dp(4), size.X-padding, half), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(
			gtx,
			layout.Rigid(gui.kit.label_widget(title, theme.text)),
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
			layout.Flexed(1, gui.kit.small_label_widget(message, message_color)),
		)
	})
	border := gtx.Dp(2)
	place(gtx, image.Rect(border, half, size.X-border, size.Y-border), controls)
	return layout.Dimensions{Size: size}
}
