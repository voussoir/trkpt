package main

import (
	"slices"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

const day_row_dp = 26

// The days are shortcuts for choosing a range of times.
type days_panel struct {
	list    scroll_list
	rows    []day_summary
	buttons []widget.Clickable
	// What the rows were made from, to notice when they need to be made again.
	version    int
	location   *time.Location
	visibility string
	here       *loaded_view
	edits      int
	// Whether the list should scroll to the day that is showing.
	should_scroll bool
	// Shows every day again during "When was I here".
	all_button widget.Clickable
	// Where a span begins, when Shift is held.
	anchor     day
	has_anchor bool
}

func (gui *editor) update_days() {
	snapshot := gui.density.snapshot()
	panel := &gui.days
	visibility := gui.device_visibility()
	var here *loaded_view
	if gui.is_here() {
		here = gui.current
	}
	if panel.version == snapshot.version && panel.location == gui.location && panel.visibility == visibility &&
		panel.here == here && panel.edits == gui.edits.version {
		return
	}
	panel.visibility = visibility
	panel.version = snapshot.version
	panel.location = gui.location
	panel.here = here
	panel.edits = gui.edits.version
	if here != nil {
		panel.rows = gui.count_days_here()
	} else {
		panel.rows = snapshot.days(gui.location, gui.hidden_devices())
	}
	if len(panel.buttons) < len(panel.rows) {
		panel.buttons = make([]widget.Clickable, len(panel.rows))
	}
}

// count_days_here only counts points inside the area, and uses the same counting as
// for the whole database.
func (gui *editor) count_days_here() []day_summary {
	counts := density_snapshot{
		device_ids: gui.current.device_ids,
		counts:     make([][]density_count, len(gui.current.device_ids)),
	}
	for device, device_id := range counts.device_ids {
		var points []trkpt
		for _, track := range gui.current.tracks {
			if track.device_index == device {
				points = track.points
			}
		}
		var added []trkpt
		for _, point := range gui.edits.added_points(device_id) {
			if gui.current.area.contains(point.lat, point.lon) {
				added = append(added, point)
			}
		}
		remaining, _ := gui.edits.split(with_added(points, added))
		for index := range remaining {
			counts.add(device, remaining[index].time)
		}
	}
	return counts.days(gui.location, gui.hidden_devices())
}

func (gui *editor) layout_days_panel(gtx layout.Context) layout.Dimensions {
	for gui.previous_day_button.Clicked(gtx) {
		gui.show_previous_day()
	}
	for gui.next_day_button.Clicked(gtx) {
		gui.show_next_day()
	}
	has_previous, has_next := false, false
	if gui.current != nil {
		has_previous, has_next = gui.has_neighbors()
	}
	return layout_pinned_rows(gtx, gui.layout_day_list, func(gtx layout.Context) layout.Dimensions {
		return gui.layout_step_buttons(
			gtx, &gui.previous_day_button, &gui.next_day_button, "Previous day", "Next day", has_previous, has_next,
		)
	})
}

// find_day_here returns the nearest day with points in the area that is later, or
// earlier if the direction is negative, than the range of times that is showing.
func (gui *editor) find_day_here(direction int) (day, bool) {
	gui.update_days()
	rows := gui.days.rows
	if gui.is_every_day_here() {
		if direction > 0 || len(rows) == 0 {
			return day{}, false
		}
		return rows[0].day, true
	}
	var found day
	ok := false
	// The latest is first.
	for _, row := range rows {
		times := row.day.times(gui.location)
		if direction < 0 && times.end <= gui.times.start {
			return row.day, true
		}
		if direction > 0 && times.start >= gui.times.end {
			found, ok = row.day, true
		}
	}
	return found, ok
}

func (gui *editor) layout_day_list(gtx layout.Context) layout.Dimensions {
	gui.update_days()
	panel := &gui.days
	for index := range panel.rows {
		for {
			click, ok := panel.buttons[index].Update(gtx)
			if !ok {
				break
			}
			gui.click_day(panel.rows[index].day, click.Modifiers.Contain(key.ModShift))
		}
	}

	for panel.all_button.Clicked(gtx) {
		gui.choose_times(gui.current.times)
	}

	if len(panel.rows) == 0 {
		message := ""
		if gui.density.snapshot().loading && !gui.is_here() {
			message = "Finding days with points..."
		} else if len(gui.devices) > 0 && len(gui.visible_devices()) == 0 {
			message = "Every device is hidden."
		} else if gui.is_here() {
			message = "There are no days with points here."
		}
		return layout.UniformInset(ui_padding_dp).Layout(gtx, gui.kit.label_widget(message, theme.text_faded))
	}
	// The first row is for going back to every day.
	first := 0
	if gui.is_here() {
		first = 1
	}
	if panel.should_scroll {
		panel.should_scroll = false
		if row := slices.IndexFunc(panel.rows, gui.is_day_showing); row >= 0 {
			panel.list.show_row(row + first)
		}
	}
	return panel.list.layout(gtx, len(panel.rows)+first, func(gtx layout.Context, index int) layout.Dimensions {
		if index < first {
			return gui.layout_all_days_row(gtx)
		}
		index -= first
		return gui.layout_day_row(gtx, &panel.buttons[index], panel.rows[index])
	})
}

func (gui *editor) click_day(clicked day, extend bool) {
	panel := &gui.days
	if !extend || !panel.has_anchor {
		panel.anchor = clicked
		panel.has_anchor = true
		gui.show_day(clicked)
		return
	}
	first, last := panel.anchor, clicked
	if last.before(first) {
		first, last = last, first
	}
	gui.choose_times(time_range{
		start: first.times(gui.location).start,
		end:   last.times(gui.location).end,
	})
}

func (gui *editor) layout_all_days_row(gtx layout.Context) layout.Dimensions {
	total := 0
	for _, row := range gui.days.rows {
		total += row.total
	}
	label := "All " + format_count(len(gui.days.rows)) + " days"
	if len(gui.days.rows) == 1 {
		label = "The only day"
	}
	return gui.kit.row(gtx, &gui.days.all_button, day_row_dp, gui.is_every_day_here(), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(
			gtx,
			layout.Flexed(1, gui.kit.label_widget(label, theme.text)),
			layout.Rigid(gui.kit.small_label_widget(format_count(total), theme.text_faded)),
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
		)
	})
}

func (gui *editor) is_day_showing(summary day_summary) bool {
	times := summary.day.times(gui.location)
	return !gui.is_every_day_here() && times.start < gui.times.end && times.end > gui.times.start
}

func (gui *editor) layout_day_row(gtx layout.Context, button *widget.Clickable, summary day_summary) layout.Dimensions {
	return gui.kit.row(gtx, button, day_row_dp, gui.is_day_showing(summary), func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, gui.kit.label_widget(summary.day.format(date_format), theme.text)),
		}
		for device, count := range summary.counts {
			if count == 0 || len(gui.visible_devices()) == 1 {
				continue
			}
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return gui.kit.dot(gtx, device_color(device))
				}),
				layout.Rigid(layout.Spacer{Width: ui_gap_dp / 2}.Layout),
			)
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
			layout.Rigid(gui.kit.small_label_widget(format_count(summary.total), theme.text_faded)),
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
		)
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}
