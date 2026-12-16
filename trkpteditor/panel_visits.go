package main

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	visit_row_dp    = 44
	visit_header_dp = 32
)

// A visits_panel lists the visits from the last "When was I here". They are kept
// while the map shows one of their segments, so that it's possible to come back.
type visits_panel struct {
	// The view that the visits are in.
	here   *loaded_view
	visits []visit
	// The visits within the range of times that is showing, with the latest first.
	rows []int
	// The last visit that was clicked, or -1. This is where Previous and Next
	// continue from if no whole visit is selected.
	latest int

	// The range that was showing before the search.
	before time_range
	// What was showing when the map moved on to a segment.
	times  time_range
	camera map_camera

	list         scroll_list
	row_buttons  []widget.Clickable
	tick_buttons []widget.Clickable
	all_button   widget.Clickable
	none_button  widget.Clickable
	exit_button  widget.Clickable
}

// when_was_i_here shows every point inside the area on the map, from any date.
func (gui *editor) when_was_i_here() {
	if gui.current == nil {
		return
	}
	gui.problem = ""
	gui.wanted = nil
	gui.searched_from = gui.times
	if gui.is_here() {
		gui.searched_from = gui.visits.before
	}
	gui.source.open_area(gui.current.path, gui.view.camera.visible_area())
}

func (gui *editor) receive_visits(view *loaded_view) {
	visits := find_visits(view.tracks)
	gui.visits = visits_panel{
		here:         view,
		visits:       visits,
		latest:       -1,
		before:       gui.searched_from,
		row_buttons:  make([]widget.Clickable, len(visits)),
		tick_buttons: make([]widget.Clickable, len(visits)),
	}
	gui.count_visits()
	gui.update_visit_rows()
	gui.panels.show(panel_tracks)
}

func (gui *editor) forget_visits() {
	gui.visits = visits_panel{latest: -1}
}

// is_here is whether the map is showing the points from "When was I here".
func (gui *editor) is_here() bool {
	return gui.current != nil && gui.current.area != nil
}

// leave_here goes back to what was showing before "When was I here". The map stays
// where it is.
func (gui *editor) leave_here() {
	if !gui.is_here() {
		return
	}
	before := gui.visits.before
	gui.load_times(before, false)
	gui.timeline.show(before)
}

// can_return_here is whether the map is showing a segment that was found with "When
// was I here".
func (gui *editor) can_return_here() bool {
	return gui.visits.here != nil && !gui.is_here()
}

// return_here goes back to the visits after isolating a segment.
func (gui *editor) return_here() {
	if !gui.can_return_here() {
		return
	}
	gui.view.cancel()
	gui.problem = ""
	gui.wanted = nil
	gui.source.abandon()
	gui.current = gui.visits.here
	gui.times = gui.visits.times
	gui.view.camera.center = gui.visits.camera.center
	gui.view.camera.zoom = gui.visits.camera.zoom
	gui.timeline.show(gui.times)
	gui.refresh_shown()
}

// visible_points returns the points of a track that belong to ticked visits.
func (panel *visits_panel) visible_points(track int, points []trkpt) []trkpt {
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
		if value.device_id == device_id && value.contains(moment) {
			return !value.is_hidden
		}
	}
	return false
}

func (gui *editor) update_visit_rows() {
	panel := &gui.visits
	panel.rows = panel.rows[:0]
	times := gui.times
	if !gui.is_here() {
		times = panel.times
	}
	for index := range panel.visits {
		value := &panel.visits[index]
		if value.end_time < times.start || value.start_time >= times.end {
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

// visit_points returns the points of a visit that are on the map, or else the ones
// that could be restored.
func (gui *editor) visit_points(value *visit) (points []trkpt, is_erased bool) {
	times := time_range{start: value.start_time, end: value.end_time + 1}
	for _, track := range gui.shown {
		if track.device_id == value.device_id {
			points = filter_times(track.points, times)
		}
	}
	if len(points) > 0 {
		return points, false
	}
	for index := range gui.erased_tracks.tracks {
		if track := &gui.erased_tracks.tracks[index].source; track.device_id == value.device_id {
			points = filter_times(track.points, times)
		}
	}
	return points, true
}

// find_selected_visits notes which visits have all of their points selected.
func (gui *editor) find_selected_visits() {
	if !gui.is_here() {
		return
	}
	for index := range gui.visits.visits {
		value := &gui.visits.visits[index]
		value.is_selected = false
		if len(gui.selection.points) == 0 || value.is_hidden {
			continue
		}
		points, _ := gui.visit_points(value)
		value.is_selected = len(points) > 0
		for position := range points {
			if _, ok := gui.selection.points[points[position].id]; !ok {
				value.is_selected = false
				break
			}
		}
	}
}

// select_visit selects the points of a visit, and makes sure that they can be seen.
// The map doesn't move if they already can.
func (gui *editor) select_visit(index int, is_adding bool) {
	value := &gui.visits.visits[index]
	if value.is_hidden {
		return
	}
	points, is_erased := gui.visit_points(value)
	if len(points) == 0 {
		return
	}
	chosen := make(map[int64]bool, len(points))
	bounds := empty_world_bounds()
	var previous world_point
	for position, point := range points {
		chosen[point.id] = is_erased
		place := world_from_lat_lon(point.lat, point.lon)
		if position > 0 {
			place.x += math.Round(previous.x - place.x)
		}
		bounds.include(place)
		previous = place
	}
	gui.problem = ""
	gui.visits.latest = index
	if is_adding {
		gui.toggle_points(chosen)
	} else {
		gui.select_points(chosen, false)
	}
	camera := &gui.view.camera
	camera.bring_into_view(bounds, fit_margin_dp*camera.density)
}

// find_next returns the next visit that is later, or earlier if the direction is
// negative, than the ones that are selected.
func (panel *visits_panel) find_next(direction int) (int, bool) {
	from := -1
	for row, index := range panel.rows {
		if panel.visits[index].is_selected {
			from = row
			if direction > 0 {
				break
			}
		}
	}
	if from < 0 {
		from = slices.Index(panel.rows, panel.latest)
	}
	if from < 0 && direction > 0 {
		return 0, false
	}
	// The latest visit is first.
	for row := from - direction; row >= 0 && row < len(panel.rows); row -= direction {
		if index := panel.rows[row]; !panel.visits[index].is_hidden {
			return index, true
		}
	}
	return 0, false
}

func (gui *editor) step_visit(direction int) {
	panel := &gui.visits
	gui.update_visit_rows()
	if index, ok := panel.find_next(direction); ok {
		gui.select_visit(index, false)
		panel.list.show_row(slices.Index(panel.rows, index))
	}
}

func (gui *editor) set_all_visits_hidden(is_hidden bool) {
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
	for _, index := range panel.rows {
		for panel.tick_buttons[index].Clicked(gtx) {
			panel.visits[index].is_hidden = !panel.visits[index].is_hidden
			gui.refresh_shown()
		}
		for {
			click, ok := panel.row_buttons[index].Update(gtx)
			if !ok {
				break
			}
			gui.select_visit(index, click.Modifiers.Contain(key.ModShift))
		}
	}
	for panel.exit_button.Clicked(gtx) {
		gui.leave_here()
	}
}

func (gui *editor) layout_visit_list(gtx layout.Context) layout.Dimensions {
	gui.handle_visits(gtx)
	gui.update_visit_rows()
	panel := &gui.visits
	size := gtx.Constraints.Max
	header := gtx.Dp(visit_header_dp)
	place(gtx, image.Rect(0, 0, size.X, header), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.row(gtx, nil, visit_header_dp, false, func(gtx layout.Context) layout.Dimensions {
			small := func(button *widget.Clickable, look button_look) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return gui.kit.button(gtx, button, look)
				})
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(
				gtx,
				layout.Flexed(1, gui.kit.label_widget(format_visits(len(panel.rows)), theme.text)),
				small(&panel.all_button, button_look{label: "All"}),
				small(&panel.none_button, button_look{label: "None"}),
				small(&panel.exit_button, button_look{icon: "close"}),
			)
		})
	})
	fill(gtx, image.Rect(0, header-one_dp(gtx), size.X, header), theme.border)

	place(gtx, image.Rect(0, header, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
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
	height := gtx.Dp(visit_row_dp)
	tick_width := gtx.Dp(34)
	size := image.Pt(gtx.Constraints.Max.X, height)

	row_button := &panel.row_buttons[index]
	if value.is_hidden {
		row_button = nil
	}
	if value.is_selected {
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
		return gui.kit.row(gtx, row_button, unit.Dp(visit_row_dp), value.is_selected, func(gtx layout.Context) layout.Dimensions {
			arrival := time.UnixMilli(value.start_time).In(gui.location)
			length := time.Duration(value.end_time-value.start_time) * time.Millisecond
			text_color := theme.text
			if value.is_hidden {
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
