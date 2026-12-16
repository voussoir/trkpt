package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/widget"
)

// layout_tracks_panel lists the days, or the visits during "When was I here".
func (gui *editor) layout_tracks_panel(gtx layout.Context) layout.Dimensions {
	for gui.here_button.Clicked(gtx) {
		gui.when_was_i_here()
	}
	for gui.previous_button.Clicked(gtx) {
		gui.show_previous()
	}
	for gui.next_button.Clicked(gtx) {
		gui.show_next()
	}
	for gui.return_button.Clicked(gtx) {
		gui.return_here()
	}

	size := gtx.Constraints.Max
	top := 0
	pin := func(contents layout.Widget) {
		bottom := top + gtx.Dp(pinned_row_dp)
		place(gtx, image.Rect(0, top, size.X, bottom), contents)
		fill(gtx, image.Rect(0, bottom-one_dp(gtx), size.X, bottom), theme.border)
		top = bottom
	}
	pin(gui.layout_here_button)
	pin(gui.layout_step_buttons)
	list := gui.layout_day_list
	if gui.is_here() {
		list = gui.layout_visit_list
	} else if gui.can_return_here() {
		pin(gui.layout_return_button)
	}
	place(gtx, image.Rect(0, top, size.X, size.Y), list)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_here_button(gtx layout.Context) layout.Dimensions {
	return gui.kit.button(gtx, &gui.here_button, button_look{
		icon: "when_was_i_here", label: "When was I here", is_centered: true, is_disabled: gui.current == nil,
	})
}

func (gui *editor) layout_return_button(gtx layout.Context) layout.Dimensions {
	gui.update_visit_rows()
	return gui.kit.button(gtx, &gui.return_button, button_look{
		icon: "previous", label: "Back to " + format_visits(len(gui.visits.rows)), is_centered: true,
	})
}

// layout_step_buttons are for going to the previous and next day or visit.
func (gui *editor) layout_step_buttons(gtx layout.Context) layout.Dimensions {
	has_previous, has_next := false, false
	previous, next := "Previous day", "Next day"
	if gui.is_here() {
		gui.update_visit_rows()
		_, has_previous = gui.visits.find_next(-1)
		_, has_next = gui.visits.find_next(1)
		previous, next = "Previous visit", "Next visit"
	} else if gui.current != nil {
		has_previous, has_next = gui.has_neighbors()
	}

	size := gtx.Constraints.Max
	line := one_dp(gtx)
	middle := size.X / 2
	button := func(bounds image.Rectangle, clickable *widget.Clickable, look button_look) {
		look.is_centered = true
		place(gtx, bounds, func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, clickable, look)
		})
	}
	button(image.Rect(0, 0, middle, size.Y), &gui.previous_button, button_look{
		icon: "previous", label: previous, is_disabled: !has_previous,
	})
	button(image.Rect(middle, 0, size.X, size.Y), &gui.next_button, button_look{
		icon: "next", label: next, is_icon_last: true, is_disabled: !has_next,
	})
	fill(gtx, image.Rect(middle, 0, middle+line, size.Y), theme.border)
	return layout.Dimensions{Size: size}
}

// show_previous goes to the previous day, or the earlier visit.
func (gui *editor) show_previous() {
	if gui.is_here() {
		gui.step_visit(-1)
		return
	}
	gui.show_previous_day()
}

// show_next goes to the next day, or the later visit.
func (gui *editor) show_next() {
	if gui.is_here() {
		gui.step_visit(1)
		return
	}
	gui.show_next_day()
}
