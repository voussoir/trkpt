package main

import (
	"fmt"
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

// A lassoed_point remembers whether a point was erased when it was chosen.
type lassoed_point struct {
	is_erased bool
}

type lasso_controls struct {
	delete_button  widget.Clickable
	restore_button widget.Clickable
	blocker        int
}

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

// end_lasso chooses the points inside the outline. With Shift, they are added to
// the ones that were already chosen.
func (gui *editor) end_lasso(outline []world_point, is_adding bool) {
	if !is_adding || gui.lassoed == nil {
		gui.lassoed = make(map[int64]lassoed_point)
	}
	if len(outline) >= 3 {
		bounds := empty_world_bounds()
		for _, corner := range outline {
			bounds.include(corner)
		}
		// Points use the copy of the world that is nearest to the outline.
		middle := (bounds.min.x + bounds.max.x) / 2
		choose := func(layer *track_layer, is_erased bool) {
			for index := range layer.tracks {
				track := &layer.tracks[index]
				for position, point := range track.points {
					point.x += math.Round(middle - point.x)
					if point.x < bounds.min.x || point.x > bounds.max.x ||
						point.y < bounds.min.y || point.y > bounds.max.y || !is_inside(outline, point) {
						continue
					}
					gui.lassoed[track.source.points[position].id] = lassoed_point{is_erased: is_erased}
				}
			}
		}
		choose(gui.view.tracks, false)
		choose(gui.erased_tracks, true)
	}
	gui.refresh_lassoed()
}

// visit_lassoed calls a function for every chosen point that is still there.
func (gui *editor) visit_lassoed(visit func(track *drawn_track, index int, is_erased bool)) {
	if len(gui.lassoed) == 0 {
		return
	}
	look := func(layer *track_layer, is_erased bool) {
		for track_index := range layer.tracks {
			track := &layer.tracks[track_index]
			for index := range track.source.points {
				if _, ok := gui.lassoed[track.source.points[index].id]; ok {
					visit(track, index, is_erased)
				}
			}
		}
	}
	look(gui.view.tracks, false)
	look(gui.erased_tracks, true)
}

// refresh_lassoed forgets chosen points that aren't showing any more, and marks
// the rest on the map.
func (gui *editor) refresh_lassoed() {
	remaining := make(map[int64]lassoed_point)
	var dots []dot
	gui.visit_lassoed(func(track *drawn_track, index int, is_erased bool) {
		remaining[track.source.points[index].id] = lassoed_point{is_erased: is_erased}
		dots = append(dots, dot{position: track.points[index], device_index: track.source.device_index})
	})
	gui.lassoed = remaining
	gui.view.chosen.set(dots)
}

func (gui *editor) count_lassoed(is_erased bool) int {
	count := 0
	for _, chosen := range gui.lassoed {
		if chosen.is_erased == is_erased {
			count++
		}
	}
	return count
}

// change_lassoed erases or restores the chosen points, except on locked devices.
// They are no longer chosen afterwards, unless there was nothing to change.
func (gui *editor) change_lassoed(deleted bool) {
	var points []trkpt
	locked := ""
	gui.visit_lassoed(func(track *drawn_track, index int, is_erased bool) {
		if is_erased == deleted {
			return
		}
		if gui.devices[track.source.device_index].is_locked {
			locked = track.source.device_id
			return
		}
		points = append(points, track.source.points[index])
	})
	if len(points) == 0 {
		if locked != "" {
			gui.problem = locked + " is locked."
		}
		return
	}
	gui.lassoed = nil
	gui.make_edit(set_deleted(points, deleted))
}

func (gui *editor) layout_lasso_panel(gtx layout.Context) layout.Dimensions {
	controls := &gui.lasso
	for controls.delete_button.Clicked(gtx) {
		gui.change_lassoed(true)
	}
	for controls.restore_button.Clicked(gtx) {
		gui.change_lassoed(false)
	}
	remaining, erased := gui.count_lassoed(false), gui.count_lassoed(true)
	name, message := "Lasso", "Draw around some points"
	if gui.view.tool == tool_rectangle {
		name, message = "Rectangle", "Drag across some points"
	}
	switch {
	case remaining > 0 && erased > 0:
		message = fmt.Sprintf("%s, and %s erased", format_points(remaining), format_count(erased))
	case remaining > 0:
		message = format_points(remaining)
	case erased > 0:
		message = format_count(erased) + " erased"
	}
	return gui.layout_tool_panel(gtx, name, message, theme.text_faded, &controls.blocker, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Max
		middle := size.X / 2
		place(gtx, image.Rect(0, 0, middle, size.Y), func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &controls.delete_button, button_look{
				icon: "eraser", label: "Delete", is_centered: true, is_disabled: remaining == 0,
			})
		})
		place(gtx, image.Rect(middle, 0, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &controls.restore_button, button_look{
				icon: "restore", label: "Restore", is_centered: true, is_disabled: erased == 0,
			})
		})
		return layout.Dimensions{Size: size}
	})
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

// layout_tool_panel is the box at the top left of the map, with the name of the
// tool and its controls.
func (gui *editor) layout_tool_panel(
	gtx layout.Context,
	name string,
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
			layout.Rigid(gui.kit.label_widget(name, theme.text)),
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
			layout.Flexed(1, gui.kit.small_label_widget(message, message_color)),
		)
	})
	border := gtx.Dp(2)
	place(gtx, image.Rect(border, half, size.X-border, size.Y-border), controls)
	return layout.Dimensions{Size: size}
}
