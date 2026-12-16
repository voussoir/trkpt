package main

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/widget"
)

const device_button_dp = 24

// visible_devices returns positions in gui.devices.
func (gui *editor) visible_devices() []int {
	var visible []int
	for index, device := range gui.devices {
		if device.is_visible {
			visible = append(visible, index)
		}
	}
	return visible
}

func (gui *editor) hidden_devices() map[string]bool {
	hidden := make(map[string]bool)
	for _, device := range gui.devices {
		if !device.is_visible {
			hidden[device.device_id] = true
		}
	}
	return hidden
}

// device_visibility is different whenever different devices are visible.
func (gui *editor) device_visibility() string {
	visibility := make([]byte, len(gui.devices))
	for index, device := range gui.devices {
		visibility[index] = '0'
		if device.is_visible {
			visibility[index] = '1'
		}
	}
	return string(visibility)
}

func (gui *editor) handle_devices(gtx layout.Context) {
	for _, device := range gui.devices {
		for device.visible_button.Clicked(gtx) {
			device.is_visible = !device.is_visible
			gui.refresh_shown()
		}
		for device.locked_button.Clicked(gtx) {
			device.is_locked = !device.is_locked
		}
	}
}

// layout_device_row has the name of a device and its buttons. The graph beside it
// is drawn separately.
func (gui *editor) layout_device_row(gtx layout.Context, device *device_layer, index int, height int) layout.Dimensions {
	text_color := theme.text
	if device.is_locked || !device.is_visible {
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
	button := func(clickable *widget.Clickable, icon string, value color.NRGBA) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			side := gtx.Dp(device_button_dp)
			gtx.Constraints = layout.Exact(image.Pt(side, side))
			return gui.kit.button(gtx, clickable, button_look{icon: icon, color: value})
		})
	}

	size := image.Pt(gtx.Constraints.Max.X, height)
	gtx.Constraints = layout.Constraints{Min: image.Pt(0, height), Max: size}
	layout.Inset{Left: ui_padding_dp}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(
			gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return gui.kit.dot(gtx, device_color(index))
			}),
			layout.Rigid(layout.Spacer{Width: ui_padding_dp}.Layout),
			layout.Flexed(1, gui.kit.label_widget(device.device_id, text_color)),
			button(&device.visible_button, visible_icon, visible_color),
			button(&device.locked_button, locked_icon, locked_color),
		)
	})
	return layout.Dimensions{Size: size}
}
