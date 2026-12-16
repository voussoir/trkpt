package main

import (
	"image"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

const day_row_dp = 26

type days_panel struct {
	list    scroll_list
	rows    []day_summary
	buttons []widget.Clickable
	// What the rows were made from, to notice when they need to be made again.
	version    int
	location   *time.Location
	visibility string
	// Where a span begins, when Shift is held.
	anchor     day
	has_anchor bool
}

func (gui *editor) update_days() {
	snapshot := gui.density.snapshot()
	panel := &gui.days
	visibility := gui.device_visibility()
	if panel.version == snapshot.version && panel.location == gui.location && panel.visibility == visibility {
		return
	}
	panel.visibility = visibility
	panel.version = snapshot.version
	panel.location = gui.location
	panel.rows = snapshot.days(gui.location, gui.hidden_devices())
	if len(panel.buttons) < len(panel.rows) {
		panel.buttons = make([]widget.Clickable, len(panel.rows))
	}
}

func (gui *editor) layout_days_panel(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	top := gtx.Dp(pinned_row_dp)
	place(gtx, image.Rect(0, 0, size.X, top), gui.layout_day_buttons)
	place(gtx, image.Rect(0, top, size.X, size.Y), gui.layout_day_list)
	return layout.Dimensions{Size: size}
}

func (gui *editor) layout_day_buttons(gtx layout.Context) layout.Dimensions {
	for gui.previous_button.Clicked(gtx) {
		gui.show_previous_day()
	}
	for gui.next_button.Clicked(gtx) {
		gui.show_next_day()
	}
	size := gtx.Constraints.Max
	has_previous, has_next := false, false
	if gui.current != nil {
		has_previous, has_next = gui.has_neighbors()
	}
	line := one_dp(gtx)
	middle := size.X / 2
	place(gtx, image.Rect(0, 0, middle, size.Y-line), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.previous_button, button_look{
			icon: "previous", label: "Previous day", is_centered: true, is_disabled: !has_previous,
		})
	})
	place(gtx, image.Rect(middle, 0, size.X, size.Y-line), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.next_button, button_look{
			icon: "next", label: "Next day", is_icon_last: true, is_centered: true, is_disabled: !has_next,
		})
	})
	fill(gtx, image.Rect(middle, 0, middle+line, size.Y), theme.border)
	fill(gtx, image.Rect(0, size.Y-line, size.X, size.Y), theme.border)
	return layout.Dimensions{Size: size}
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

	if len(panel.rows) == 0 {
		message := ""
		if gui.density.snapshot().loading {
			message = "Finding days with points..."
		} else if len(gui.devices) > 0 && len(gui.visible_devices()) == 0 {
			message = "Every device is hidden."
		}
		return layout.UniformInset(ui_padding_dp).Layout(gtx, gui.kit.label_widget(message, theme.text_faded))
	}
	return panel.list.layout(gtx, len(panel.rows), func(gtx layout.Context, index int) layout.Dimensions {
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
	gui.load_times(time_range{
		start: first.times(gui.location).start,
		end:   last.times(gui.location).end,
	}, true)
}

func (gui *editor) layout_day_row(gtx layout.Context, button *widget.Clickable, summary day_summary) layout.Dimensions {
	times := summary.day.times(gui.location)
	is_selected := times.start < gui.times.end && times.end > gui.times.start
	return gui.kit.row(gtx, button, day_row_dp, is_selected, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, gui.kit.label_widget(summary.day.format(day_list_format), theme.text)),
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
