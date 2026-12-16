package main

import (
	"fmt"
	"image"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	visit_row_dp    = 44
	visit_bar_dp    = 32
	visit_header_dp = 32
)

// A visits_panel lists the visits from the last "When was I here". They are kept
// when the map shows something else, so that it's possible to come back.
type visits_panel struct {
	// The view that the visits are in.
	here   *loaded_view
	visits []visit
	// The visits within the range of times that is showing.
	rows []int
	// A visit that is showing alone, or -1.
	alone int

	list         scroll_list
	row_buttons  []widget.Clickable
	tick_buttons []widget.Clickable
	trip_button  widget.Clickable
	all_button   widget.Clickable
	none_button  widget.Clickable
}

// when_was_i_here shows every point inside the area on the map, from any date.
func (gui *editor) when_was_i_here() {
	if gui.current == nil {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	gui.source.open_area(gui.current.path, gui.view.camera.visible_area())
}

func (gui *editor) receive_visits(view *loaded_view) {
	visits := find_visits(view.tracks)
	gui.visits = visits_panel{
		here:         view,
		visits:       visits,
		alone:        -1,
		row_buttons:  make([]widget.Clickable, len(visits)),
		tick_buttons: make([]widget.Clickable, len(visits)),
	}
	gui.count_visits()
	gui.panels.show(panel_visits)
}

// is_here is whether the map is showing the points from "When was I here".
func (gui *editor) is_here() bool {
	return gui.current != nil && gui.current.area != nil
}

// return_here goes back to the last "When was I here" after looking at something
// else.
func (gui *editor) return_here() {
	if gui.visits.here == nil || gui.current == gui.visits.here {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	gui.source.abandon()
	gui.current = gui.visits.here
	gui.times = gui.current.times
}

// visible_points returns the points of a track that belong to ticked visits.
func (panel *visits_panel) visible_points(track int, points []trkpt) []trkpt {
	if panel.alone >= 0 {
		only := &panel.visits[panel.alone]
		if only.track != track {
			return nil
		}
		return points[only.first:only.last]
	}
	hidden := 0
	for index := range panel.visits {
		if panel.visits[index].track == track && panel.visits[index].is_hidden {
			hidden++
		}
	}
	if hidden == 0 {
		return points
	}
	var visible []trkpt
	// The visits are listed from last to first.
	for index := len(panel.visits) - 1; index >= 0; index-- {
		value := &panel.visits[index]
		if value.track == track && !value.is_hidden {
			visible = append(visible, points[value.first:value.last]...)
		}
	}
	return visible
}

// is_visible_at is whether a time is during one of a device's ticked visits.
func (panel *visits_panel) is_visible_at(device_id string, moment int64) bool {
	for index := range panel.visits {
		value := &panel.visits[index]
		if value.device_id != device_id || !value.contains(moment) {
			continue
		}
		if panel.alone >= 0 {
			return panel.alone == index
		}
		return !value.is_hidden
	}
	return false
}

func (gui *editor) update_visit_rows() {
	panel := &gui.visits
	panel.rows = panel.rows[:0]
	for index := range panel.visits {
		value := &panel.visits[index]
		if gui.is_here() && (value.end_time < gui.times.start || value.start_time >= gui.times.end) {
			continue
		}
		if value.device_index < len(gui.devices) && !gui.devices[value.device_index].is_visible {
			continue
		}
		// A visit that is completely erased is only useful for restoring it.
		if value.count == 0 && gui.view.tool != tool_restore {
			continue
		}
		panel.rows = append(panel.rows, index)
	}
}

func (gui *editor) show_visit_alone(index int) {
	panel := &gui.visits
	if panel.alone == index && gui.is_here() {
		panel.alone = -1
		gui.refresh_shown()
		return
	}
	gui.return_here()
	panel.alone = index
	gui.refresh_shown()
	gui.view.fit_requested = true
}

func (gui *editor) show_whole_trip() {
	panel := &gui.visits
	if panel.alone < 0 {
		return
	}
	value := &panel.visits[panel.alone]
	gui.problem = ""
	gui.wanted = nil
	gui.source.open_trip(panel.here.path, value.device_id, value.start_time, value.end_time, gui.edits.time_edits(value.device_id))
}

func (gui *editor) set_all_visits_hidden(is_hidden bool) {
	gui.return_here()
	gui.visits.alone = -1
	for _, index := range gui.visits.rows {
		gui.visits.visits[index].is_hidden = is_hidden
	}
	gui.refresh_shown()
}

func (gui *editor) handle_visits(gtx layout.Context) {
	panel := &gui.visits
	for panel.all_button.Clicked(gtx) {
		gui.set_all_visits_hidden(false)
	}
	for panel.none_button.Clicked(gtx) {
		gui.set_all_visits_hidden(true)
	}
	for panel.trip_button.Clicked(gtx) {
		gui.show_whole_trip()
	}
	for _, index := range panel.rows {
		for panel.tick_buttons[index].Clicked(gtx) {
			gui.return_here()
			panel.alone = -1
			panel.visits[index].is_hidden = !panel.visits[index].is_hidden
			gui.refresh_shown()
		}
		for panel.row_buttons[index].Clicked(gtx) {
			gui.show_visit_alone(index)
		}
	}
}

func (gui *editor) layout_visits_panel(gtx layout.Context) layout.Dimensions {
	gui.handle_visits(gtx)
	gui.update_visit_rows()
	size := gtx.Constraints.Max
	top := gtx.Dp(pinned_row_dp)
	place(gtx, image.Rect(0, 0, size.X, top), gui.layout_here_button)
	place(gtx, image.Rect(0, top, size.X, size.Y), gui.layout_visit_list)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_here_button(gtx layout.Context) layout.Dimensions {
	for gui.here_button.Clicked(gtx) {
		gui.when_was_i_here()
	}
	size := gtx.Constraints.Max
	line := one_dp(gtx)
	place(gtx, image.Rect(0, 0, size.X, size.Y-line), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.here_button, button_look{
			icon: "when_was_i_here", label: "When was I here",
			is_centered: true, is_selected: gui.is_here(), is_disabled: gui.current == nil,
		})
	})
	fill(gtx, image.Rect(0, size.Y-line, size.X, size.Y), theme.border)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_visit_list(gtx layout.Context) layout.Dimensions {
	panel := &gui.visits
	size := gtx.Constraints.Max
	if panel.here == nil {
		layout.UniformInset(ui_padding_dp).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return gui.kit.sized_label(
				gtx,
				"Move the map to a place and press the button above to list every visit.",
				theme.text_faded, ui_text_size, 0,
			)
		})
		return layout.Dimensions{Size: size}
	}

	header := gtx.Dp(visit_header_dp)
	place(gtx, image.Rect(0, 0, size.X, header), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.row(gtx, nil, visit_header_dp, false, func(gtx layout.Context) layout.Dimensions {
			small := func(button *widget.Clickable, label string) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return gui.kit.button(gtx, button, button_look{label: label})
				})
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(
				gtx,
				layout.Flexed(1, gui.kit.label_widget(format_visits(len(panel.rows)), theme.text)),
				small(&panel.all_button, "All"),
				small(&panel.none_button, "None"),
			)
		})
	})
	fill(gtx, image.Rect(0, header-one_dp(gtx), size.X, header), theme.border)

	bottom := size.Y
	if panel.alone >= 0 && gui.is_here() {
		bottom -= gtx.Dp(visit_bar_dp)
		place(gtx, image.Rect(0, bottom, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
			fill(gtx, image.Rect(0, 0, size.X, one_dp(gtx)), theme.border)
			return gui.kit.button(gtx, &panel.trip_button, button_look{icon: "isolate_segment", label: "Show whole trip"})
		})
	}
	place(gtx, image.Rect(0, header, size.X, bottom), func(gtx layout.Context) layout.Dimensions {
		return panel.list.layout(gtx, len(panel.rows), func(gtx layout.Context, row int) layout.Dimensions {
			return gui.layout_visit_row(gtx, panel.rows[row])
		})
	})
	return layout.Dimensions{Size: size}
}

func format_visits(count int) string {
	if count == 1 {
		return "1 visit"
	}
	return format_count(count) + " visits"
}

func (gui *editor) layout_visit_row(gtx layout.Context, index int) layout.Dimensions {
	panel := &gui.visits
	value := &panel.visits[index]
	is_alone := panel.alone == index && gui.is_here()
	height := gtx.Dp(visit_row_dp)
	tick_width := gtx.Dp(34)
	size := image.Pt(gtx.Constraints.Max.X, height)

	if is_alone {
		fill(gtx, image.Rectangle{Max: size}, theme.selected)
	}
	place(gtx, image.Rect(0, 0, tick_width, height), func(gtx layout.Context) layout.Dimensions {
		look := button_look{icon: "checked", color: theme.accent}
		if value.is_hidden {
			look = button_look{icon: "unchecked", color: theme.text_faded}
		}
		return gui.kit.button(gtx, &panel.tick_buttons[index], look)
	})
	place(gtx, image.Rect(tick_width, 0, size.X, height), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.row(gtx, &panel.row_buttons[index], unit.Dp(visit_row_dp), is_alone, func(gtx layout.Context) layout.Dimensions {
			arrival := time.UnixMilli(value.start_time).In(gui.location)
			length := time.Duration(value.end_time-value.start_time) * time.Millisecond
			text_color := theme.text
			if value.is_hidden && !is_alone {
				text_color = theme.text_faded
			}
			detail := fmt.Sprintf("%s, %s", format_duration(length), format_points(value.count))
			if len(gui.devices) > 1 {
				detail += ", " + value.device_id
			}
			return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(
					gtx,
					layout.Rigid(gui.kit.label_widget(arrival.Format(date_time_format), text_color)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(
							gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return gui.kit.dot(gtx, device_color(value.device_index))
							}),
							layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
							layout.Rigid(gui.kit.small_label_widget(detail, theme.text_faded)),
						)
					}),
				)
			})
		})
	})
	return layout.Dimensions{Size: size}
}
