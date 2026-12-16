package main

import "image/color"

type color_theme struct {
	is_dark bool

	background  color.NRGBA
	title       color.NRGBA
	border      color.NRGBA
	hover       color.NRGBA
	selected    color.NRGBA
	text        color.NRGBA
	text_faded  color.NRGBA
	problem     color.NRGBA
	accent      color.NRGBA
	input       color.NRGBA
	scrollbar   color.NRGBA
	drop_target color.NRGBA

	map_empty    color.NRGBA
	map_label    color.NRGBA
	area_outline color.NRGBA
	area_shade   color.NRGBA

	timeline_shade color.NRGBA

	// Devices are given these in order.
	devices []color.NRGBA
}

func rgb(value uint32) color.NRGBA {
	return rgba(value, 0xff)
}

func rgba(value uint32, alpha uint8) color.NRGBA {
	return color.NRGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: alpha}
}

// The first device color is trkpt's fuchsia. The others are chosen to stand out
// from each other and from the colors that OSM uses for roads, parks and water.
var (
	light_theme = color_theme{
		background:     rgb(0xf7f7f7),
		title:          rgb(0xe9e9e9),
		border:         rgb(0xc4c4c4),
		hover:          rgb(0xdedede),
		selected:       rgb(0xcfe0f7),
		text:           rgb(0x222222),
		text_faded:     rgb(0x8a8a8a),
		problem:        rgb(0xb3261e),
		accent:         rgb(0x1a66cc),
		input:          rgb(0xffffff),
		scrollbar:      rgba(0x000000, 0x50),
		drop_target:    rgba(0x1a66cc, 0x50),
		map_empty:      rgb(0xdddddd),
		map_label:      rgba(0xffffff, 0xcc),
		area_outline:   rgb(0x1a66cc),
		area_shade:     rgba(0x1a66cc, 0x14),
		timeline_shade: rgba(0x1a66cc, 0x2c),
		devices: []color.NRGBA{
			rgb(0xff00ff), rgb(0x0052ff), rgb(0xe63c00), rgb(0x008060),
			rgb(0x6a1bd1), rgb(0x8a4b08), rgb(0xc20052), rgb(0x1a1a1a),
		},
	}
	dark_theme = color_theme{
		is_dark:        true,
		background:     rgb(0x2b2b2b),
		title:          rgb(0x383838),
		border:         rgb(0x141414),
		hover:          rgb(0x464646),
		selected:       rgb(0x33508a),
		text:           rgb(0xe6e6e6),
		text_faded:     rgb(0x8c8c8c),
		problem:        rgb(0xff8a80),
		accent:         rgb(0x7fb0ff),
		input:          rgb(0x1c1c1c),
		scrollbar:      rgba(0xffffff, 0x50),
		drop_target:    rgba(0x7fb0ff, 0x50),
		map_empty:      rgb(0x222222),
		map_label:      rgba(0x1c1c1c, 0xcc),
		area_outline:   rgb(0x7fb0ff),
		area_shade:     rgba(0x7fb0ff, 0x18),
		timeline_shade: rgba(0x7fb0ff, 0x34),
		devices: []color.NRGBA{
			rgb(0xff00ff), rgb(0x4d9dff), rgb(0xff8a3d), rgb(0x2ee6a6),
			rgb(0xb388ff), rgb(0xffd54f), rgb(0xff5c93), rgb(0xf2f2f2),
		},
	}

	// theme is only used by the goroutine that draws the window.
	theme = &light_theme
)

// These are the same in both themes, as in trkpt.
var (
	color_track_start      = rgb(0x4caf50)
	color_track_end        = rgb(0xdc3d33)
	color_homepoint        = rgb(0xffc107)
	color_homepoint_radius = rgba(0xffc107, 0x40)
)

func device_color(device_index int) color.NRGBA {
	return theme.devices[device_index%len(theme.devices)]
}
