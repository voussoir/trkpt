package main

import (
	"fmt"
	"strconv"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	detail_name_dp   = 84
	detail_button_dp = 30
)

type details_panel struct {
	list          scroll_list
	values        []widget.Selectable
	point_buttons map[menu_action]*widget.Clickable
	home_button   widget.Clickable
}

type detail struct {
	name  string
	value string
}

func point_details(point trkpt, location *time.Location) []detail {
	details := []detail{
		{"Device", point.device_id},
		{"Time", time.UnixMilli(point.time).In(location).Format(exact_time_format)},
		{"Unix time", strconv.FormatInt(point.time, 10)},
		// trkpt shows seven places, which is about a centimeter.
		{"Latitude", fmt.Sprintf("%.7f", point.lat)},
		{"Longitude", fmt.Sprintf("%.7f", point.lon)},
	}
	if point.ele.Valid {
		details = append(details, detail{"Elevation", fmt.Sprintf("%.1f m", point.ele.Float64)})
	}
	details = append(details, detail{"Accuracy", fmt.Sprintf("%.1f m", point.accuracy)})
	if point.sat.Valid {
		details = append(details, detail{"Satellites", strconv.FormatInt(point.sat.Int64, 10)})
	}
	if point.provider.Valid {
		details = append(details, detail{"Provider", point.provider.String})
	}
	return details
}

// homepoint_details are the ones that can't be typed.
func homepoint_details(home homepoint) []detail {
	return []detail{
		{"Latitude", fmt.Sprintf("%.7f", home.lat)},
		{"Longitude", fmt.Sprintf("%.7f", home.lon)},
	}
}

func track_details(track device_track, stats track_stats) []detail {
	return []detail{
		{"Device", track.device_id},
		{"Points", format_count(stats.count)},
		{"Distance", format_distance(stats.distance)},
		{"Duration", format_duration(stats.moving)},
		{"Pauses", format_duration(stats.paused)},
		{"Speed", format_speed(stats.speed())},
	}
}

func (gui *editor) handle_details(gtx layout.Context) {
	for action, button := range gui.details.point_buttons {
		for button.Clicked(gtx) {
			gui.handle_menu(action)
		}
	}
	for gui.details.home_button.Clicked(gtx) {
		gui.delete_selected()
	}
}

// point_button returns the same button each time, so that it can notice clicks.
func (panel *details_panel) point_button(action menu_action) *widget.Clickable {
	if panel.point_buttons == nil {
		panel.point_buttons = make(map[menu_action]*widget.Clickable)
	}
	if panel.point_buttons[action] == nil {
		panel.point_buttons[action] = new(widget.Clickable)
	}
	return panel.point_buttons[action]
}

func (gui *editor) layout_details_panel(gtx layout.Context) layout.Dimensions {
	gui.handle_details(gtx)
	panel := &gui.details

	var rows []layout.Widget
	value_index := 0
	add_details := func(details []detail) {
		for _, current := range details {
			if value_index >= len(panel.values) {
				panel.values = append(panel.values, widget.Selectable{})
			}
			position := value_index
			value_index++
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return gui.layout_detail(gtx, current, &panel.values[position])
			})
		}
	}
	add_gap := func() {
		rows = append(rows, layout.Spacer{Height: ui_wide_gap_dp}.Layout)
	}

	add_button := func(button *widget.Clickable, look button_look) {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			gtx.Constraints.Min.Y = gtx.Dp(detail_button_dp)
			return gui.kit.button(gtx, button, look)
		})
	}

	home, has_home := gui.selected_homepoint()
	switch {
	case len(gui.selection.points) > 0:
		if point, ok := gui.selection.only_point(); ok {
			add_details(point_details(point, gui.location))
			add_gap()
		} else {
			for index := range gui.selection.devices {
				add_details(selection_details(&gui.selection.devices[index], gui.location))
				add_gap()
			}
		}
		for _, current := range gui.selection_actions() {
			add_button(panel.point_button(current.action), button_look{
				icon: current.icon, label: current.label,
				is_selected: gui.pairing != nil && gui.pairing.action == current.action,
			})
		}
	case has_home:
		gui.handle_home_form(gtx, home)
		rows = append(rows, gui.home_form_rows(home)...)
		add_gap()
		add_details(homepoint_details(home))
		add_gap()
		add_button(&panel.home_button, button_look{icon: "delete", label: "Delete homepoint"})
	default:
		for index, track := range gui.shown {
			if index > 0 {
				add_gap()
			}
			add_details(track_details(track, gui.stats[index]))
		}
	}

	return panel.list.layout(gtx, len(rows)+1, func(gtx layout.Context, index int) layout.Dimensions {
		if index == 0 {
			return layout.Spacer{Height: ui_gap_dp}.Layout(gtx)
		}
		return rows[index-1](gtx)
	})
}

// layout_detail draws a name and a value. The value can be selected and copied.
func (gui *editor) layout_detail(gtx layout.Context, current detail, state *widget.Selectable) layout.Dimensions {
	inset := layout.Inset{Left: ui_padding_dp, Right: ui_padding_dp, Top: 2, Bottom: 2}
	return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(
			gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				width := gtx.Dp(detail_name_dp)
				gtx.Constraints.Min.X = width
				gtx.Constraints.Max.X = width
				return gui.kit.label(gtx, current.name, theme.text_faded)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				state.SetText(current.value)
				return state.Layout(
					gtx, gui.kit.shaper, font.Font{}, unit.Sp(ui_text_size),
					text_material(gtx.Ops, theme.text), text_material(gtx.Ops, theme.selected),
				)
			}),
		)
	})
}
