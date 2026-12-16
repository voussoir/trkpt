package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strconv"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	bar_height_dp      = 32
	bar_padding_dp     = 10
	bar_gap_dp         = 12
	bar_text_size      = 13
	device_dot_dp      = 10
	device_dot_gap_dp  = 5
	max_device_name_dp = 180
)

var (
	color_bar           = color.NRGBA{R: 0xf4, G: 0xf4, B: 0xf4, A: 0xff}
	color_bar_border    = color.NRGBA{R: 0xbb, G: 0xbb, B: 0xbb, A: 0xff}
	color_bar_hover     = color.NRGBA{R: 0xdd, G: 0xdd, B: 0xdd, A: 0xff}
	color_text          = color.NRGBA{R: 0x22, G: 0x22, B: 0x22, A: 0xff}
	color_text_disabled = color.NRGBA{R: 0xa5, G: 0xa5, B: 0xa5, A: 0xff}
	color_text_problem  = color.NRGBA{R: 0xb3, G: 0x26, B: 0x1e, A: 0xff}
)

// An editor is the whole contents of the window.
type editor struct {
	view   *map_view
	source *loader
	shaper *text.Shaper

	// The window provides these, so that tests can run without one.
	choose_file      func()
	set_title        func(string)
	quit             func()
	set_menu_enabled func(menu_action, bool)
	// Some platforms leave the menu's shortcuts for the program to handle.
	handle_shortcuts bool

	current *day_view
	problem string

	previous_button widget.Clickable
	next_button     widget.Clickable
}

func new_editor(view *map_view, source *loader, shaper *text.Shaper) *editor {
	return &editor{
		view:             view,
		source:           source,
		shaper:           shaper,
		choose_file:      func() {},
		set_title:        func(string) {},
		quit:             func() {},
		set_menu_enabled: func(menu_action, bool) {},
	}
}

func (gui *editor) open(path string) {
	gui.problem = ""
	gui.source.open_latest(path)
}

func (gui *editor) open_day(chosen day) {
	gui.problem = ""
	gui.source.open_day(gui.current.path, chosen)
}

func (gui *editor) handle_result() {
	result := gui.source.take_result()
	if result == nil {
		return
	}
	if result.err != nil {
		// Whatever was open before stays open.
		gui.problem = result.err.Error()
		return
	}
	gui.problem = ""
	gui.current = result.view
	gui.view.show_tracks(result.view.tracks)
	gui.set_title(filepath.Base(result.view.path) + " - " + program_name)
}

func (gui *editor) layout(gtx layout.Context) layout.Dimensions {
	gui.handle_result()
	gui.handle_keys(gtx)
	gui.handle_buttons(gtx)
	gui.set_menu_enabled(menu_fit_track, !gui.view.tracks.is_empty())

	return layout.Flex{Axis: layout.Vertical}.Layout(
		gtx,
		layout.Flexed(1, gui.view.layout),
		layout.Rigid(gui.layout_status_bar),
	)
}

func (gui *editor) handle_menu(action menu_action) {
	camera := &gui.view.camera
	switch action {
	case menu_open:
		gui.choose_file()
	case menu_quit:
		gui.quit()
	case menu_zoom_in:
		camera.step_zoom(1, camera.width/2, camera.height/2)
	case menu_zoom_out:
		camera.step_zoom(-1, camera.width/2, camera.height/2)
	case menu_fit_track:
		gui.view.fit_requested = true
	}
}

func (gui *editor) handle_keys(gtx layout.Context) {
	if !gui.handle_shortcuts {
		return
	}
	for _, contents := range application_menus(true) {
		for _, item := range contents.items {
			filter := key.Filter{Name: item.shortcut, Required: key.ModShortcut}
			if item.shortcut == "+" {
				// Plus needs Shift on some keyboards.
				filter.Optional = key.ModShift
			}
			for {
				received, ok := gtx.Event(filter)
				if !ok {
					break
				}
				if pressed, ok := received.(key.Event); ok && pressed.State == key.Press {
					gui.handle_menu(item.action)
				}
			}
		}
	}
}

func (gui *editor) handle_buttons(gtx layout.Context) {
	for gui.previous_button.Clicked(gtx) {
		if gui.can_change_day() && gui.current.has_previous {
			gui.open_day(gui.current.previous_day)
		}
	}
	for gui.next_button.Clicked(gtx) {
		if gui.can_change_day() && gui.current.has_next {
			gui.open_day(gui.current.next_day)
		}
	}
}

// can_change_day is false while loading, since the previous and next days are
// only known for the day that is showing.
func (gui *editor) can_change_day() bool {
	return gui.current != nil && !gui.source.is_loading()
}

func (gui *editor) layout_status_bar(gtx layout.Context) layout.Dimensions {
	return gui.layout_bar(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{}
		add := func(widget layout.Widget) {
			children = append(children, layout.Rigid(widget))
		}
		add_gap := func() {
			add(layout.Spacer{Width: bar_gap_dp}.Layout)
		}

		if gui.current != nil {
			enabled := gui.can_change_day()
			add(func(gtx layout.Context) layout.Dimensions {
				return gui.layout_bar_button(gtx, &gui.previous_button, "Previous day", enabled && gui.current.has_previous)
			})
			add(func(gtx layout.Context) layout.Dimensions {
				return gui.layout_bar_button(gtx, &gui.next_button, "Next day", enabled && gui.current.has_next)
			})
			add_gap()
			add(gui.label_widget(gui.current.day.String(), color_text))
			add_gap()
			for index := range gui.current.tracks {
				track := &gui.current.tracks[index]
				add(func(gtx layout.Context) layout.Dimensions {
					return gui.layout_device(gtx, track)
				})
				add_gap()
			}
		}

		message, value := gui.status_message()
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			inset := layout.Inset{Left: bar_padding_dp}
			if gui.current != nil {
				inset.Left = 0
			}
			return inset.Layout(gtx, gui.label_widget(message, value))
		}))
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (gui *editor) status_message() (string, color.NRGBA) {
	switch {
	case gui.source.is_loading():
		return "Loading...", color_text
	case gui.problem != "":
		return gui.problem, color_text_problem
	case gui.current == nil:
		return "Open a trkpt database to begin.", color_text
	case len(gui.current.tracks) == 0:
		return "No points on this day.", color_text
	}
	return "", color_text
}

func (gui *editor) layout_device(gtx layout.Context, track *device_track) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(
		gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			side := gtx.Dp(device_dot_dp)
			size := image.Pt(side, side)
			paint.FillShape(
				gtx.Ops,
				device_color(track.device_index),
				clip.Ellipse{Max: size}.Op(gtx.Ops),
			)
			return layout.Dimensions{Size: size}
		}),
		layout.Rigid(layout.Spacer{Width: device_dot_gap_dp}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(max_device_name_dp))
			return gui.label_widget(track.device_id, color_text)(gtx)
		}),
		layout.Rigid(gui.label_widget(": "+format_points(len(track.points)), color_text)),
	)
}

func format_points(count int) string {
	if count == 1 {
		return "1 point"
	}
	return format_count(count) + " points"
}

// format_count adds commas between thousands.
func format_count(count int) string {
	digits := strconv.Itoa(count)
	for position := len(digits) - 3; position > 0; position -= 3 {
		digits = fmt.Sprintf("%s,%s", digits[:position], digits[position:])
	}
	return digits
}

// layout_bar draws a bar across the window, with a border between it and the map
// above.
func (gui *editor) layout_bar(gtx layout.Context, contents layout.Widget) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(bar_height_dp))
	border := max(1, gtx.Dp(1))
	paint.FillShape(gtx.Ops, color_bar, clip.Rect{Max: size}.Op())
	paint.FillShape(gtx.Ops, color_bar_border, clip.Rect{Max: image.Pt(size.X, border)}.Op())

	defer op.Offset(image.Pt(0, border)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Constraints{
		Min: image.Pt(0, size.Y-border),
		Max: image.Pt(size.X, size.Y-border),
	}
	contents(gtx)
	return layout.Dimensions{Size: size}
}

// layout_bar_button fills at least the minimum size it is given.
func (gui *editor) layout_bar_button(
	gtx layout.Context,
	button *widget.Clickable,
	label string,
	enabled bool,
) layout.Dimensions {
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		value := color_text
		background := color_bar
		if !enabled {
			value = color_text_disabled
		} else if button.Hovered() {
			background = color_bar_hover
		}

		minimum := gtx.Constraints.Min
		recorder := op.Record(gtx.Ops)
		gtx.Constraints.Min = image.Point{}
		dimensions := layout.Inset{Left: bar_padding_dp, Right: bar_padding_dp}.Layout(
			gtx, gui.label_widget(label, value),
		)
		contents := recorder.Stop()

		size := image.Pt(max(minimum.X, dimensions.Size.X), max(minimum.Y, dimensions.Size.Y))
		paint.FillShape(gtx.Ops, background, clip.Rect{Max: size}.Op())
		defer op.Offset(image.Pt(0, (size.Y-dimensions.Size.Y)/2)).Push(gtx.Ops).Pop()
		contents.Add(gtx.Ops)
		return layout.Dimensions{Size: size}
	})
}

func (gui *editor) label_widget(label string, value color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		return widget.Label{MaxLines: 1}.Layout(
			gtx,
			gui.shaper,
			font.Font{},
			unit.Sp(bar_text_size),
			label,
			text_material(gtx.Ops, value),
		)
	}
}
