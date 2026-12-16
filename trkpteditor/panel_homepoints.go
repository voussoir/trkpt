package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/widget"
)

const homepoint_row_dp = 30

type homepoints_panel struct {
	list        scroll_list
	show_button widget.Clickable
	row_buttons []widget.Clickable
}

func (gui *editor) select_homepoint(home homepoint) {
	gui.view.selected_home = home.id
	gui.view.has_home = true
	gui.view.selected_point = nil
}

func (gui *editor) deselect() {
	gui.submit_home_form()
	gui.home_form.is_set = false
	gui.pairing = nil
	gui.view.has_home = false
	gui.view.selected_point = nil
}

func (gui *editor) selected_homepoint() (homepoint, bool) {
	if !gui.view.has_home {
		return homepoint{}, false
	}
	for _, home := range gui.view.homepoints {
		if home.id == gui.view.selected_home {
			return home, true
		}
	}
	return homepoint{}, false
}

func (gui *editor) layout_homepoints_panel(gtx layout.Context) layout.Dimensions {
	panel := &gui.homepoints
	homepoints := gui.view.homepoints
	if len(panel.row_buttons) < len(homepoints) {
		panel.row_buttons = make([]widget.Clickable, len(homepoints))
	}
	for panel.show_button.Clicked(gtx) {
		gui.view.hide_homepoints = !gui.view.hide_homepoints
		gui.settings_changed()
	}
	for index, home := range homepoints {
		for panel.row_buttons[index].Clicked(gtx) {
			gui.select_homepoint(home)
			gui.view.camera.go_to(home.lat, home.lon)
		}
	}

	size := gtx.Constraints.Max
	header := gtx.Dp(homepoint_row_dp)
	place(gtx, image.Rect(0, 0, size.X, header), func(gtx layout.Context) layout.Dimensions {
		icon := "checked"
		if gui.view.hide_homepoints {
			icon = "unchecked"
		}
		return gui.kit.button(gtx, &panel.show_button, button_look{icon: icon, label: "Show on map"})
	})
	fill(gtx, image.Rect(0, header-one_dp(gtx), size.X, header), theme.border)
	place(gtx, image.Rect(0, header, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		if len(homepoints) == 0 && gui.current != nil {
			return layout.UniformInset(ui_padding_dp).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return gui.kit.label(gtx, "This database has no homepoints.", theme.text_faded)
			})
		}
		return panel.list.layout(gtx, len(homepoints), func(gtx layout.Context, index int) layout.Dimensions {
			home := homepoints[index]
			is_selected := gui.view.has_home && gui.view.selected_home == home.id
			return gui.kit.row(gtx, &panel.row_buttons[index], homepoint_row_dp, is_selected, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(
					gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return gui.kit.icon(gtx, "homepoint", ui_icon_dp, color_homepoint)
					}),
					layout.Rigid(layout.Spacer{Width: ui_padding_dp}.Layout),
					layout.Flexed(1, gui.kit.label_widget(home.name, theme.text)),
					layout.Rigid(gui.kit.small_label_widget(format_distance(home.radius), theme.text_faded)),
					layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
				)
			})
		})
	})
	return layout.Dimensions{Size: size}
}
