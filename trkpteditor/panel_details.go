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
	list           widget.List
	values         []widget.Selectable
	start_button   widget.Clickable
	end_button     widget.Clickable
	segment_button widget.Clickable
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

func homepoint_details(home homepoint) []detail {
	pruning := strconv.Itoa(home.prune_level)
	if home.prune_level >= 0 && home.prune_level < len(prune_level_names) {
		pruning = prune_level_names[home.prune_level]
	}
	return []detail{
		{"Homepoint", home.name},
		{"Latitude", fmt.Sprintf("%.7f", home.lat)},
		{"Longitude", fmt.Sprintf("%.7f", home.lon)},
		{"Radius", format_distance(home.radius)},
		{"Pruning", pruning},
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
	panel := &gui.details
	point := gui.view.selected_point
	for panel.start_button.Clicked(gtx) {
		if point != nil {
			gui.show_times(time_range{start: point.time, end: max(gui.times.end, point.time+1)}, false)
		}
	}
	for panel.end_button.Clicked(gtx) {
		if point != nil {
			gui.show_times(time_range{start: min(gui.times.start, point.time), end: point.time + 1}, false)
		}
	}
	for panel.segment_button.Clicked(gtx) {
		if point == nil {
			continue
		}
		start, end, ok := gui.view.tracks.find_segment(*point)
		if ok {
			gui.problem = ""
			gui.wanted = nil
			gui.source.open_trip(gui.current.path, point.device_id, start, end)
		}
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

	home, has_home := gui.selected_homepoint()
	switch {
	case gui.view.selected_point != nil:
		add_details(point_details(*gui.view.selected_point, gui.location))
		add_gap()
		for _, action := range []struct {
			button *widget.Clickable
			look   button_look
		}{
			{&panel.start_button, button_look{icon: "start_here", label: "Use as start"}},
			{&panel.end_button, button_look{icon: "end_here", label: "Use as end"}},
			{&panel.segment_button, button_look{icon: "isolate_segment", label: "Isolate segment"}},
		} {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = gtx.Dp(detail_button_dp)
				return gui.kit.button(gtx, action.button, action.look)
			})
		}
	case has_home:
		add_details(homepoint_details(home))
	default:
		for index, track := range gui.shown {
			if index > 0 {
				add_gap()
			}
			add_details(track_details(track, gui.stats[index]))
		}
	}

	return gui.kit.list(gtx, &panel.list, len(rows)+1, func(gtx layout.Context, index int) layout.Dimensions {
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
