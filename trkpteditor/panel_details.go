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
	point_buttons [6]widget.Clickable
	home_button   widget.Clickable
}

type detail struct {
	name  string
	value string
}

func point_details(point trkpt, location *time.Location) []detail {
	details := []detail{
		{"Device", point.device_id},
		{"Time", time.UnixMilli(point.time).In(location).Format("Mon 2 Jan 2006 15:04:05.000")},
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

// point_actions are the buttons for the selected point.
var point_actions = []struct {
	action menu_action
	icon   string
	label  string
}{
	{menu_delete, "delete", "Delete point"},
	{menu_interpolate, "interpolate", "Interpolate"},
	{menu_straighten, "straighten", "Straighten"},
	{menu_use_start, "start_here", "Use as start"},
	{menu_use_end, "end_here", "Use as end"},
	{menu_isolate, "isolate_segment", "Isolate segment"},
}

func (gui *editor) handle_details(gtx layout.Context) {
	for index, current := range point_actions {
		for gui.details.point_buttons[index].Clicked(gtx) {
			gui.handle_menu(current.action)
		}
	}
	for gui.details.home_button.Clicked(gtx) {
		gui.delete_selected()
	}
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
	case gui.view.selected_point != nil:
		add_details(point_details(*gui.view.selected_point, gui.location))
		add_gap()
		for index, current := range point_actions {
			add_button(&panel.point_buttons[index], button_look{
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
