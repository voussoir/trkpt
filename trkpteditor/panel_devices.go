package main

import (
	"image"

	"gioui.org/layout"
	"gioui.org/unit"
)

const device_row_dp = 30

func (gui *editor) layout_devices_panel(gtx layout.Context) layout.Dimensions {
	for _, device := range gui.devices {
		for device.visible_button.Clicked(gtx) {
			device.is_visible = !device.is_visible
			gui.refresh_shown()
		}
		for device.locked_button.Clicked(gtx) {
			device.is_locked = !device.is_locked
		}
	}
	counts := make([]int, len(gui.devices))
	for _, track := range gui.shown {
		counts[track.device_index] = len(track.points)
	}
	return gui.kit.list(gtx, &gui.device_list, len(gui.devices), func(gtx layout.Context, index int) layout.Dimensions {
		return gui.layout_device_row(gtx, gui.devices[index], index, counts[index])
	})
}

func (gui *editor) layout_device_row(gtx layout.Context, device *device_layer, index int, count int) layout.Dimensions {
	text_color := theme.text
	if device.is_locked {
		text_color = theme.text_faded
	}
	visible_icon, visible_color := "visible", theme.text
	if !device.is_visible {
		visible_icon, visible_color = "hidden", theme.text_faded
	}
	locked_icon, locked_color := "unlocked", theme.text_faded
	if device.is_locked {
		locked_icon, locked_color = "lock", theme.text
	}

	return gui.kit.row(gtx, nil, device_row_dp, false, func(gtx layout.Context) layout.Dimensions {
		square := func(contents layout.Widget) layout.Widget {
			return func(gtx layout.Context) layout.Dimensions {
				side := gtx.Dp(unit.Dp(device_row_dp - 4))
				gtx.Constraints = layout.Exact(image.Pt(side, side))
				return contents(gtx)
			}
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(
			gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return gui.kit.dot(gtx, device_color(index))
			}),
			layout.Rigid(layout.Spacer{Width: ui_padding_dp}.Layout),
			layout.Flexed(1, gui.kit.label_widget(device.device_id, text_color)),
			layout.Rigid(gui.kit.small_label_widget(format_count(count), theme.text_faded)),
			layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
			layout.Rigid(square(func(gtx layout.Context) layout.Dimensions {
				return gui.kit.button(gtx, &device.visible_button, button_look{icon: visible_icon, color: visible_color})
			})),
			layout.Rigid(square(func(gtx layout.Context) layout.Dimensions {
				return gui.kit.button(gtx, &device.locked_button, button_look{icon: locked_icon, color: locked_color})
			})),
		)
	})
}
