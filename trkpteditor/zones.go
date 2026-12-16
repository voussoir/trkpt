package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	// Windows has no time zone database that Go can read.
	_ "time/tzdata"

	"gioui.org/layout"
	"gioui.org/widget"
)

const zone_row_dp = 26

// zone_names is a selection to choose from. Any other name from the time zone
// database can be typed.
var zone_names = []string{
	"UTC",
	"Pacific/Honolulu", "America/Anchorage", "America/Los_Angeles", "America/Phoenix",
	"America/Denver", "America/Chicago", "America/New_York", "America/Halifax",
	"America/St_Johns", "America/Mexico_City", "America/Bogota", "America/Lima",
	"America/Santiago", "America/Sao_Paulo", "America/Argentina/Buenos_Aires",
	"Atlantic/Reykjavik", "Europe/London", "Europe/Dublin", "Europe/Lisbon",
	"Europe/Paris", "Europe/Madrid", "Europe/Berlin", "Europe/Rome", "Europe/Amsterdam",
	"Europe/Stockholm", "Europe/Oslo", "Europe/Copenhagen", "Europe/Warsaw",
	"Europe/Athens", "Europe/Helsinki", "Europe/Kyiv", "Europe/Istanbul", "Europe/Moscow",
	"Africa/Casablanca", "Africa/Lagos", "Africa/Cairo", "Africa/Johannesburg", "Africa/Nairobi",
	"Asia/Jerusalem", "Asia/Dubai", "Asia/Tehran", "Asia/Karachi", "Asia/Kolkata",
	"Asia/Kathmandu", "Asia/Dhaka", "Asia/Bangkok", "Asia/Ho_Chi_Minh", "Asia/Jakarta",
	"Asia/Singapore", "Asia/Manila", "Asia/Hong_Kong", "Asia/Shanghai", "Asia/Taipei",
	"Asia/Seoul", "Asia/Tokyo",
	"Australia/Perth", "Australia/Darwin", "Australia/Adelaide", "Australia/Brisbane",
	"Australia/Sydney", "Pacific/Auckland",
}

type zones_panel struct {
	list            widget.List
	filter          widget.Editor
	computer_button widget.Clickable
	buttons         []widget.Clickable
}

// describe_zone includes the offset, since it depends on the time of year.
func describe_zone(location *time.Location, moment int64) string {
	name := location.String()
	if location == time.Local {
		name = "Computer's time zone"
	}
	_, seconds := time.UnixMilli(moment).In(location).Zone()
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	return fmt.Sprintf("%s (UTC%s%02d:%02d)", name, sign, seconds/3600, seconds/60%60)
}

// matching_zones finds names by part of the city or region. A complete name from
// the time zone database is offered even if it isn't in the list.
func matching_zones(text string) []string {
	wanted := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), " ", "_"))
	var found []string
	for _, name := range zone_names {
		if strings.Contains(strings.ToLower(name), wanted) {
			found = append(found, name)
		}
	}
	if len(found) == 0 && wanted != "" && wanted != "local" {
		if location, err := time.LoadLocation(strings.TrimSpace(text)); err == nil {
			found = append(found, location.String())
		}
	}
	return found
}

// set_location changes the time zone. A whole day becomes the same date in the
// new zone. Other ranges stay at the same moments.
func (gui *editor) set_location(location *time.Location) {
	if gui.current == nil {
		gui.location = location
		return
	}
	first := day_from_milliseconds(gui.times.start, gui.location)
	last := day_from_milliseconds(gui.times.end-1, gui.location)
	whole_days := gui.times.start == first.times(gui.location).start && gui.times.end == last.times(gui.location).end
	gui.location = location
	if whole_days && gui.current.area == nil {
		gui.show_times(time_range{start: first.times(location).start, end: last.times(location).end}, false)
	}
}

func (gui *editor) layout_zones_panel(gtx layout.Context) layout.Dimensions {
	panel := &gui.zones
	panel.filter.SingleLine = true
	names := matching_zones(panel.filter.Text())
	if len(panel.buttons) < len(zone_names)+1 {
		panel.buttons = make([]widget.Clickable, len(zone_names)+1)
	}
	for panel.computer_button.Clicked(gtx) {
		gui.set_location(time.Local)
		gui.panels.hide(panel_time_zone)
	}
	for index, name := range names {
		for panel.buttons[index].Clicked(gtx) {
			if location, err := time.LoadLocation(name); err == nil {
				gui.set_location(location)
				gui.panels.hide(panel_time_zone)
			}
		}
	}

	size := gtx.Constraints.Max
	padding := gtx.Dp(ui_padding_dp)
	field_bottom := padding + gtx.Dp(28)
	place(gtx, image.Rect(padding, padding, size.X-padding, field_bottom), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.text_field(gtx, &panel.filter, "City or region", false)
	})
	place(gtx, image.Rect(0, field_bottom+padding, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		return gui.kit.list(gtx, &panel.list, len(names)+1, func(gtx layout.Context, index int) layout.Dimensions {
			button := &panel.computer_button
			location := time.Local
			if index > 0 {
				button = &panel.buttons[index-1]
				// These names are known to be good.
				location, _ = time.LoadLocation(names[index-1])
			}
			is_selected := location.String() == gui.location.String()
			return gui.kit.row(gtx, button, zone_row_dp, is_selected, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, gui.kit.label_widget(describe_zone(location, gui.times.start), theme.text))
			})
		})
	})
	return layout.Dimensions{Size: size}
}
