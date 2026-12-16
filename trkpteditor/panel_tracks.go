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
	track_row_dp    = 44
	track_header_dp = 32

	// Clearing the area won't show more points than this only because tracks that are
	// far apart were selected.
	selected_days_limit = 1_000_000
)

// A tracks_panel lists the tracks that match the time, the area and the devices that
// were chosen.
type tracks_panel struct {
	// These are from gui.current, with the latest first.
	tracks []found_track
	// The ones within the range of times that is showing.
	rows []int
	// The last track that was clicked, or -1. This is where Previous and Next
	// continue from if no whole track is selected.
	latest int

	list         scroll_list
	row_buttons  []widget.Clickable
	tick_buttons []widget.Clickable
	all_button   widget.Clickable
	none_button  widget.Clickable
}

// A track_span is how a track is recognized after loading again.
type track_span struct {
	device_id string
	times     time_range
}

func (value *found_track) span() track_span {
	return track_span{value.device_id, value.times()}
}

func (span track_span) overlaps(other track_span) bool {
	return span.device_id == other.device_id &&
		span.times.start < other.times.end && other.times.start < span.times.end
}

func (panel *tracks_panel) hidden_spans() []track_span {
	var hidden []track_span
	for index := range panel.tracks {
		if value := &panel.tracks[index]; value.is_hidden {
			hidden = append(hidden, value.span())
		}
	}
	return hidden
}

// hide unticks the tracks that overlap with ones that were unticked before.
func (panel *tracks_panel) hide(hidden []track_span) {
	for index := range panel.tracks {
		value := &panel.tracks[index]
		value.is_hidden = slices.ContainsFunc(hidden, value.span().overlaps)
	}
}

// list_tracks must be called whenever gui.current changes.
func (gui *editor) list_tracks(hidden []track_span) {
	list := gui.found.list
	if gui.current.should_fit || gui.is_here() {
		list.Position = layout.Position{}
	}
	tracks := find_tracks(gui.current.tracks)
	gui.found = tracks_panel{
		tracks:       tracks,
		latest:       -1,
		list:         list,
		row_buttons:  make([]widget.Clickable, len(tracks)),
		tick_buttons: make([]widget.Clickable, len(tracks)),
	}
	gui.found.hide(hidden)
	gui.count_tracks()
	gui.update_track_rows()
}

// when_was_i_here shows every point inside the area on the map, from any date.
func (gui *editor) when_was_i_here() {
	if gui.current == nil {
		return
	}
	gui.remember()
	gui.begin_loading()
	gui.searched_from = gui.times
	if gui.is_every_day_here() {
		gui.searched_from = gui.before_search
	}
	gui.source.open_area(gui.current.path, gui.view.camera.visible_area())
}

// is_here is whether the map is showing the points from "When was I here".
func (gui *editor) is_here() bool {
	return gui.current != nil && gui.current.area != nil
}

// is_every_day_here is whether the range of times is still the one that was found by
// "When was I here".
func (gui *editor) is_every_day_here() bool {
	return gui.is_here() && gui.times == gui.current.times
}

// clear_area shows everything within the range of times again, wherever it is. The map
// stays where it is.
//
// If the range is still the one from the search, it could be almost the whole database.
// Instead, this shows the whole days of whatever is selected, or else goes back to the
// range from before the search.
func (gui *editor) clear_area() {
	if !gui.is_here() {
		return
	}
	times := gui.times
	if gui.is_every_day_here() {
		times = gui.before_search
		if len(gui.selection.points) > 0 {
			times = gui.days_of_selection(selected_days_limit)
		}
	}
	// Only the parts inside the area are selected so far.
	growing := &growing_tracks{latest: -1}
	for index := range gui.found.tracks {
		if value := &gui.found.tracks[index]; value.is_selected {
			if index == gui.found.latest {
				growing.latest = len(growing.spans)
			}
			growing.spans = append(growing.spans, value.span())
		}
	}

	gui.remember()
	before := gui.times
	gui.load_times(times, false)
	gui.show_on_timeline(times, before)
	gui.growing = growing
}

// days_of_selection is from the first day that has something selected until the last.
// If that has more points than the limit, it is only the day of the track that was clicked last.
func (gui *editor) days_of_selection(limit int) time_range {
	days := func(first int64, last int64) time_range {
		return time_range{
			start: day_from_milliseconds(first, gui.location).times(gui.location).start,
			end:   day_from_milliseconds(last, gui.location).times(gui.location).end,
		}
	}
	first, last := gui.selection.times()
	times := days(first, last)
	if times == days(last, last) {
		return times
	}
	snapshot := gui.density.snapshot()
	if !snapshot.loading && snapshot.count_between(times, gui.hidden_devices()) <= limit {
		return times
	}
	if latest := gui.found.latest; latest >= 0 && gui.found.tracks[latest].is_selected {
		return days(gui.found.tracks[latest].start_time, gui.found.tracks[latest].end_time)
	}
	return days(last, last)
}

// growing_tracks are the ones that were selected when the area was cleared. Once
// everything around them has loaded, the rest of each is selected too.
type growing_tracks struct {
	spans []track_span
	// The position of the one that was clicked last, or -1.
	latest int
}

func (gui *editor) grow_selection(growing *growing_tracks) {
	chosen := make(map[int64]bool)
	show := -1
	for index := range gui.found.tracks {
		value := &gui.found.tracks[index]
		span := slices.IndexFunc(growing.spans, value.span().overlaps)
		if span < 0 || value.is_hidden {
			continue
		}
		points, is_erased := gui.found_points(value)
		is_still_selected := slices.ContainsFunc(points, func(point trkpt) bool {
			_, ok := gui.selection.points[point.id]
			return ok
		})
		if !is_still_selected {
			// Something else was selected while this was loading.
			continue
		}
		for _, point := range points {
			chosen[point.id] = is_erased
		}
		if show < 0 || span == growing.latest {
			show = index
		}
	}
	if len(chosen) == 0 {
		return
	}
	gui.select_points(chosen, true)
	gui.found.latest = show
	if row := slices.Index(gui.found.rows, show); row >= 0 {
		gui.found.list.show_row(row)
	}
}

// visible_points returns the points of one of gui.current's tracks that belong to
// ticked tracks.
func (panel *tracks_panel) visible_points(track int, points []trkpt) []trkpt {
	hidden := 0
	for index := range panel.tracks {
		if panel.tracks[index].track == track && panel.tracks[index].is_hidden {
			hidden++
		}
	}
	if hidden == 0 {
		return points
	}
	var visible []trkpt
	// They are listed from last to first.
	for index := len(panel.tracks) - 1; index >= 0; index-- {
		value := &panel.tracks[index]
		if value.track == track && !value.is_hidden {
			visible = append(visible, points[value.first:value.last]...)
		}
	}
	return visible
}

// is_added_visible is whether a point that was added should be showing. It might not
// belong to any of the tracks, because they only have what was loaded.
func (gui *editor) is_added_visible(point *trkpt) bool {
	if !gui.times.contains(point.time) {
		return false
	}
	for index := range gui.found.tracks {
		value := &gui.found.tracks[index]
		if value.device_id == point.device_id && value.contains(point.time) {
			return !value.is_hidden
		}
	}
	return !gui.is_here() || gui.current.area.contains(point.lat, point.lon)
}

func (gui *editor) update_track_rows() {
	panel := &gui.found
	panel.rows = panel.rows[:0]
	for index := range panel.tracks {
		value := &panel.tracks[index]
		if value.end_time < gui.times.start || value.start_time >= gui.times.end {
			continue
		}
		if value.device_index < len(gui.devices) && !gui.devices[value.device_index].is_visible {
			continue
		}
		// A track that is completely erased is only useful for restoring it.
		if value.count == 0 && gui.view.tool != tool_restore {
			continue
		}
		panel.rows = append(panel.rows, index)
	}
}

// found_points returns the points of a track that are on the map, or else the ones
// that could be restored.
func (gui *editor) found_points(value *found_track) (points []trkpt, is_erased bool) {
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

// find_selected_tracks notes which tracks have all of their points selected.
func (gui *editor) find_selected_tracks() {
	for index := range gui.found.tracks {
		value := &gui.found.tracks[index]
		value.is_selected = false
		if len(gui.selection.points) == 0 || value.is_hidden {
			continue
		}
		points, _ := gui.found_points(value)
		value.is_selected = len(points) > 0
		for position := range points {
			if _, ok := gui.selection.points[points[position].id]; !ok {
				value.is_selected = false
				break
			}
		}
	}
}

// select_track selects the points of a track, and makes sure that they can be seen.
// The map doesn't move if they already can.
func (gui *editor) select_track(index int, is_adding bool) {
	value := &gui.found.tracks[index]
	if value.is_hidden {
		return
	}
	points, is_erased := gui.found_points(value)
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
	gui.found.latest = index
	if is_adding {
		gui.toggle_points(chosen)
	} else {
		gui.select_points(chosen, false)
	}
	camera := &gui.view.camera
	camera.bring_into_view(bounds, fit_margin_dp*camera.density)
}

// find_next returns the next track that is later, or earlier if the direction is
// negative, than the ones that are selected.
func (panel *tracks_panel) find_next(direction int) (int, bool) {
	from := -1
	for row, index := range panel.rows {
		if panel.tracks[index].is_selected {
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
	// The latest track is first.
	for row := from - direction; row >= 0 && row < len(panel.rows); row -= direction {
		if index := panel.rows[row]; !panel.tracks[index].is_hidden {
			return index, true
		}
	}
	return 0, false
}

func (gui *editor) step_track(direction int) {
	panel := &gui.found
	gui.update_track_rows()
	if index, ok := panel.find_next(direction); ok {
		gui.select_track(index, false)
		panel.list.show_row(slices.Index(panel.rows, index))
	}
}

func (gui *editor) set_all_tracks_hidden(is_hidden bool) {
	for _, index := range gui.found.rows {
		gui.found.tracks[index].is_hidden = is_hidden
	}
	gui.refresh_shown()
}

func (gui *editor) handle_tracks(gtx layout.Context) {
	panel := &gui.found
	for gui.here_button.Clicked(gtx) {
		gui.when_was_i_here()
	}
	for gui.clear_area_button.Clicked(gtx) {
		gui.clear_area()
	}
	for gui.previous_track_button.Clicked(gtx) {
		gui.step_track(-1)
	}
	for gui.next_track_button.Clicked(gtx) {
		gui.step_track(1)
	}
	for panel.all_button.Clicked(gtx) {
		gui.set_all_tracks_hidden(false)
	}
	for panel.none_button.Clicked(gtx) {
		gui.set_all_tracks_hidden(true)
	}
	for _, index := range panel.rows {
		for panel.tick_buttons[index].Clicked(gtx) {
			panel.tracks[index].is_hidden = !panel.tracks[index].is_hidden
			gui.refresh_shown()
		}
		for {
			click, ok := panel.row_buttons[index].Update(gtx)
			if !ok {
				break
			}
			gui.select_track(index, click.Modifiers.Contain(key.ModShift))
		}
	}
}

// layout_pinned_rows draws rows that stay at the top of a panel, and the rest of the
// panel below them.
func layout_pinned_rows(gtx layout.Context, contents layout.Widget, rows ...layout.Widget) layout.Dimensions {
	size := gtx.Constraints.Max
	top := 0
	for _, row := range rows {
		bottom := top + gtx.Dp(pinned_row_dp)
		place(gtx, image.Rect(0, top, size.X, bottom), row)
		fill(gtx, image.Rect(0, bottom-one_dp(gtx), size.X, bottom), theme.border)
		top = bottom
	}
	place(gtx, image.Rect(0, top, size.X, size.Y), contents)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_tracks_panel(gtx layout.Context) layout.Dimensions {
	gui.handle_tracks(gtx)
	gui.update_track_rows()
	_, has_previous := gui.found.find_next(-1)
	_, has_next := gui.found.find_next(1)
	return layout_pinned_rows(gtx, gui.layout_track_list, gui.layout_here_row, func(gtx layout.Context) layout.Dimensions {
		return gui.layout_step_buttons(
			gtx, &gui.previous_track_button, &gui.next_track_button, "Previous track", "Next track", has_previous, has_next,
		)
	})
}

// layout_here_row has an X for clearing the area while there is one.
func (gui *editor) layout_here_row(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	right := size.X
	if gui.is_here() {
		right -= size.Y
		place(gtx, image.Rect(right, 0, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, &gui.clear_area_button, button_look{icon: "close", is_centered: true, is_selected: true})
		})
	}
	place(gtx, image.Rect(0, 0, right, size.Y), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.here_button, button_look{
			icon: "when_was_i_here", label: "When was I here",
			is_centered: true, is_selected: gui.is_here(), is_disabled: gui.current == nil,
		})
	})
	return layout.Dimensions{Size: size}
}

// layout_step_buttons is a row with Previous and Next.
func (gui *editor) layout_step_buttons(
	gtx layout.Context,
	previous_button *widget.Clickable,
	next_button *widget.Clickable,
	previous string,
	next string,
	has_previous bool,
	has_next bool,
) layout.Dimensions {
	size := gtx.Constraints.Max
	middle := size.X / 2
	place(gtx, image.Rect(0, 0, middle, size.Y), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, previous_button, button_look{
			icon: "previous", label: previous, is_centered: true, is_disabled: !has_previous,
		})
	})
	place(gtx, image.Rect(middle, 0, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, next_button, button_look{
			icon: "next", label: next, is_icon_last: true, is_centered: true, is_disabled: !has_next,
		})
	})
	fill(gtx, image.Rect(middle, 0, middle+one_dp(gtx), size.Y), theme.border)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_track_list(gtx layout.Context) layout.Dimensions {
	panel := &gui.found
	size := gtx.Constraints.Max
	if gui.current == nil {
		return layout.Dimensions{Size: size}
	}
	header := gtx.Dp(track_header_dp)
	place(gtx, image.Rect(0, 0, size.X, header), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.row(gtx, nil, track_header_dp, false, func(gtx layout.Context) layout.Dimensions {
			small := func(button *widget.Clickable, label string) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return gui.kit.button(gtx, button, button_look{label: label})
				})
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(
				gtx,
				layout.Flexed(1, gui.kit.label_widget(format_tracks(len(panel.rows)), theme.text)),
				small(&panel.all_button, "All"),
				small(&panel.none_button, "None"),
			)
		})
	})
	fill(gtx, image.Rect(0, header-one_dp(gtx), size.X, header), theme.border)

	place(gtx, image.Rect(0, header, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		return panel.list.layout(gtx, len(panel.rows), func(gtx layout.Context, row int) layout.Dimensions {
			return gui.layout_track_row(gtx, panel.rows[row])
		})
	})
	return layout.Dimensions{Size: size}
}

func format_tracks(count int) string {
	if count == 1 {
		return "1 track"
	}
	return format_count(count) + " tracks"
}

func (gui *editor) layout_track_row(gtx layout.Context, index int) layout.Dimensions {
	panel := &gui.found
	value := &panel.tracks[index]
	height := gtx.Dp(track_row_dp)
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
		return gui.kit.row(gtx, row_button, unit.Dp(track_row_dp), value.is_selected, func(gtx layout.Context) layout.Dimensions {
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
				return layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceSides}.Layout(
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
