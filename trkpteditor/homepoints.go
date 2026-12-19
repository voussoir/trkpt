package main

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
)

const (
	default_home_name   = "New homepoint"
	default_home_radius = 25
	// The same as HOMEPOINT_PRUNE_STAYS, which is trkpt's default.
	default_prune_level = 1

	home_field_dp  = 26
	home_handle_dp = 4
)

// A home_form edits the selected homepoint, in the Details panel.
type home_form struct {
	// The homepoint that the fields are for.
	id     int64
	is_set bool

	name   widget.Editor
	radius widget.Editor
	// What was last put in the fields. Anything else was typed.
	shown_name     string
	shown_radius   string
	name_problem   bool
	radius_problem bool
	level_buttons  [3]widget.Clickable
	wants_focus    bool
}

func (gui *editor) refresh_homepoints() {
	if gui.current == nil {
		return
	}
	gui.view.homepoints = gui.edits.current_homepoints(gui.current.homepoints)
	if _, ok := gui.selected_homepoint(); !ok {
		gui.view.has_home = false
	}
	// Otherwise, text from before this change would look like it was typed after
	// it, and be applied again.
	is_found := false
	for _, home := range gui.view.homepoints {
		if gui.home_form.is_set && home.id == gui.home_form.id {
			gui.home_form.show(home)
			is_found = true
		}
	}
	gui.home_form.is_set = gui.home_form.is_set && is_found
}

// preview_homepoint shows a homepoint as it would be if dragging stopped now.
func (gui *editor) preview_homepoint(changed homepoint) {
	for index := range gui.view.homepoints {
		if gui.view.homepoints[index].id == changed.id {
			gui.view.homepoints[index] = changed
		}
	}
}

// add_homepoint makes a homepoint with trkpt's defaults, and then lets the user
// type its name.
func (gui *editor) add_homepoint(lat float64, lon float64) {
	if gui.current == nil {
		return
	}
	home := homepoint{
		// trkpt uses random IDs too.
		id:          rand.Int64N(math.MaxInt64-1) + 1,
		lat:         lat,
		lon:         wrap_longitude(lon),
		radius:      default_home_radius,
		name:        default_home_name,
		prune_level: default_prune_level,
	}
	gui.view.hide_homepoints = false
	gui.make_edit(edit_step{homes: []home_edit{{after: &home}}})
	gui.select_homepoint(home)
	gui.home_form.wants_focus = true
	gui.panels.show(panel_details)
}

// change_homepoint does nothing if the homepoint is the same as it was.
func (gui *editor) change_homepoint(changed homepoint) {
	for _, home := range gui.edits.current_homepoints(gui.current.homepoints) {
		if home.id == changed.id && home != changed {
			gui.make_edit(edit_step{homes: []home_edit{{before: &home, after: &changed}}})
			return
		}
	}
}

func (gui *editor) delete_homepoint(home homepoint) {
	gui.make_edit(edit_step{homes: []home_edit{{before: &home}}})
}

func format_radius(radius float64) string {
	return strconv.FormatFloat(radius, 'f', -1, 64)
}

func parse_radius(text string) (float64, bool) {
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "m"))
	radius, err := strconv.ParseFloat(text, 64)
	// This is written so that NaN is refused too.
	if err != nil || !(radius > 0 && radius < earth_circumference) {
		return 0, false
	}
	return radius, true
}

// show puts a homepoint's values in the fields, unless they are being typed in.
func (form *home_form) show(home homepoint) {
	is_new := !form.is_set || form.id != home.id
	form.id = home.id
	form.is_set = true
	if radius := format_radius(home.radius); is_new || radius != form.shown_radius {
		form.shown_radius = radius
		form.radius_problem = false
		form.radius.SetText(radius)
	}
	if is_new || home.name != form.shown_name {
		form.shown_name = home.name
		form.name_problem = false
		form.name.SetText(home.name)
	}
}

// submit_home_form applies what was typed. Text that isn't allowed is marked, and
// not applied.
func (gui *editor) submit_home_form() {
	form := &gui.home_form
	if !form.is_set {
		return
	}
	for _, home := range gui.view.homepoints {
		if home.id != form.id {
			continue
		}
		name := strings.TrimSpace(form.name.Text())
		radius, is_radius := parse_radius(form.radius.Text())
		form.name_problem = name == ""
		form.radius_problem = !is_radius
		if form.name.Text() != form.shown_name && name != "" {
			home.name = name
		}
		if form.radius.Text() != form.shown_radius && is_radius {
			home.radius = radius
		}
		gui.change_homepoint(home)
		// Put back anything that means the same, such as extra spaces.
		if !form.name_problem && !form.radius_problem {
			form.is_set = false
			form.show(home)
		}
		return
	}
}

func (gui *editor) handle_home_form(gtx layout.Context, home homepoint) {
	form := &gui.home_form
	if form.is_set && form.id != home.id {
		// Another one was selected before pressing Enter.
		gui.submit_home_form()
	}
	form.show(home)

	if form.wants_focus {
		form.wants_focus = false
		form.name.SetCaret(utf8.RuneCountInString(home.name), 0)
		gtx.Execute(key.FocusCmd{Tag: &form.name})
	}
	for _, field := range []*widget.Editor{&form.name, &form.radius} {
		field.SingleLine = true
		field.Submit = true
		for {
			received, ok := field.Update(gtx)
			if !ok {
				break
			}
			switch received.(type) {
			case widget.ChangeEvent:
				form.name_problem = false
				form.radius_problem = false
			case widget.SubmitEvent:
				gui.submit_home_form()
				if !form.name_problem && !form.radius_problem {
					gtx.Execute(key.FocusCmd{})
				}
			}
		}
	}
	is_focused := gtx.Focused(&form.name) || gtx.Focused(&form.radius)
	if gui.was_in_home_form && !is_focused {
		gui.submit_home_form()
	}
	gui.was_in_home_form = is_focused

	for level := range form.level_buttons {
		for form.level_buttons[level].Clicked(gtx) {
			changed := home
			changed.prune_level = level
			gui.change_homepoint(changed)
		}
	}
}

func (gui *editor) home_form_rows(home homepoint) []layout.Widget {
	form := &gui.home_form
	field := func(name string, editor *widget.Editor, hint string, has_problem *bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: ui_padding_dp, Right: ui_padding_dp, Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(
					gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						width := gtx.Dp(detail_name_dp)
						gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
						return gui.kit.label(gtx, name, theme.text_faded)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, gtx.Dp(home_field_dp)))
						return gui.kit.text_field(gtx, editor, hint, *has_problem)
					}),
				)
			})
		}
	}
	rows := []layout.Widget{
		field("Homepoint", &form.name, "Name", &form.name_problem),
		field("Radius (m)", &form.radius, "Meters", &form.radius_problem),
		layout.Spacer{Height: ui_gap_dp}.Layout,
	}
	for level, name := range prune_level_names {
		icon := "radio_off"
		if home.prune_level == level {
			icon = "radio_on"
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Dp(detail_button_dp-4))
			return gui.kit.button(gtx, &form.level_buttons[level], button_look{icon: icon, label: name})
		})
	}
	return rows
}

// layout_home_handles shows that the selected homepoint can be resized.
func (view *map_view) layout_home_handles(gtx layout.Context, home *homepoint) {
	x, y := view.camera.screen_from_lat_lon(home.lat, home.lon)
	radius := home.radius / view.camera.meters_per_pixel(home.lat)
	if radius >= max_homepoint_circle {
		return
	}
	draw_circle(gtx, x, y, radius, float32(gtx.Dp(2)), theme.accent)
	size := float64(gtx.Dp(home_handle_dp))
	for _, direction := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		center_x, center_y := x+direction[0]*radius, y+direction[1]*radius
		draw_square(gtx, center_x, center_y, size+1, theme.accent)
		draw_square(gtx, center_x, center_y, size, theme.background)
	}
}

func draw_square(gtx layout.Context, x float64, y float64, half float64, value color.NRGBA) {
	fill(gtx, image.Rect(
		int(math.Round(x-half)), int(math.Round(y-half)),
		int(math.Round(x+half)), int(math.Round(y+half)),
	), value)
}
