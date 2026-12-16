package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const (
	ui_text_size       = 13
	ui_small_text_size = 12
	ui_icon_dp         = 18
	ui_padding_dp      = 8
	ui_gap_dp          = 6
	ui_dot_dp          = 10
)

// A ui_kit draws the pieces that the panels and bars are made of.
type ui_kit struct {
	shaper *text.Shaper
	style  *material.Theme
	icons  map[string]*widget.Icon
}

func new_ui_kit(shaper *text.Shaper) *ui_kit {
	kit := &ui_kit{
		shaper: shaper,
		style:  material.NewTheme(),
		icons:  make(map[string]*widget.Icon),
	}
	kit.style.Shaper = shaper
	kit.style.TextSize = ui_text_size
	for _, name := range []string{
		"cursor", "delete", "end_here", "eraser", "export", "homepoint", "interpolate", "isolate_segment", "lasso",
		"lock", "rectangle", "start_here", "straighten",
		"undo", "when_was_i_here",
	} {
		kit.icons[name] = must_load_icon(name)
	}
	// The Android app has no icons for these. They come from the same set of
	// Material icons as many of the others.
	for name, data := range map[string][]byte{
		"back":      icons.NavigationArrowBack,
		"checked":   icons.ToggleCheckBox,
		"close":     icons.NavigationClose,
		"hidden":    icons.ActionVisibilityOff,
		"next":      icons.NavigationChevronRight,
		"previous":  icons.NavigationChevronLeft,
		"radio_off": icons.ToggleRadioButtonUnchecked,
		"radio_on":  icons.ToggleRadioButtonChecked,
		"redo":      icons.ContentRedo,
		"restore":   icons.ImageBrush,
		"save":      icons.ContentSave,
		"unchecked": icons.ToggleCheckBoxOutlineBlank,
		"unlocked":  icons.ActionLockOpen,
		"visible":   icons.ActionVisibility,
	} {
		icon, err := widget.NewIcon(data)
		if err != nil {
			panic(err)
		}
		kit.icons[name] = icon
	}
	kit.apply_theme()
	return kit
}

// apply_theme must be called after changing the theme.
func (kit *ui_kit) apply_theme() {
	kit.style.Palette = material.Palette{
		Bg:         theme.background,
		Fg:         theme.text,
		ContrastBg: theme.accent,
		ContrastFg: theme.background,
	}
}

func fill(gtx layout.Context, bounds image.Rectangle, value color.NRGBA) {
	paint.FillShape(gtx.Ops, value, clip.Rect(bounds).Op())
}

func stroke_rectangle(gtx layout.Context, bounds image.Rectangle, width int, value color.NRGBA) {
	fill(gtx, image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+width), value)
	fill(gtx, image.Rect(bounds.Min.X, bounds.Max.Y-width, bounds.Max.X, bounds.Max.Y), value)
	fill(gtx, image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Min.X+width, bounds.Max.Y), value)
	fill(gtx, image.Rect(bounds.Max.X-width, bounds.Min.Y, bounds.Max.X, bounds.Max.Y), value)
}

func one_dp(gtx layout.Context) int {
	return max(1, gtx.Dp(1))
}

// place draws something inside an exact rectangle.
func place(gtx layout.Context, bounds image.Rectangle, contents layout.Widget) {
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	defer op.Offset(bounds.Min).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: bounds.Size()}.Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(bounds.Size())
	contents(gtx)
}

// block_pointer stops the mouse from reaching whatever is underneath. The tag
// must be a pointer that is different for each place this is used.
func block_pointer(gtx layout.Context, size image.Point, tag event.Tag) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	for {
		_, ok := gtx.Event(pointer.Filter{
			Target:  tag,
			Kinds:   pointer.Press | pointer.Scroll,
			ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		})
		if !ok {
			return
		}
	}
}

func text_material(operations *op.Ops, value color.NRGBA) op.CallOp {
	recorder := op.Record(operations)
	paint.ColorOp{Color: value}.Add(operations)
	return recorder.Stop()
}

func (kit *ui_kit) sized_label(
	gtx layout.Context,
	label string,
	value color.NRGBA,
	size unit.Sp,
	max_lines int,
) layout.Dimensions {
	// Text that is given a minimum width takes up all of it, so that whatever
	// comes after it is lined up at the side.
	minimum := gtx.Constraints.Min.X
	gtx.Constraints.Min = image.Point{}
	dimensions := widget.Label{MaxLines: max_lines}.Layout(
		gtx, kit.shaper, font.Font{}, size, label, text_material(gtx.Ops, value),
	)
	dimensions.Size.X = max(dimensions.Size.X, minimum)
	return dimensions
}

// label is one line of text. It ends with … if it doesn't fit.
func (kit *ui_kit) label(gtx layout.Context, label string, value color.NRGBA) layout.Dimensions {
	return kit.sized_label(gtx, label, value, ui_text_size, 1)
}

func (kit *ui_kit) small_label(gtx layout.Context, label string, value color.NRGBA) layout.Dimensions {
	return kit.sized_label(gtx, label, value, ui_small_text_size, 1)
}

func (kit *ui_kit) label_widget(label string, value color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions { return kit.label(gtx, label, value) }
}

func (kit *ui_kit) small_label_widget(label string, value color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions { return kit.small_label(gtx, label, value) }
}

func (kit *ui_kit) icon(gtx layout.Context, name string, side unit.Dp, value color.NRGBA) layout.Dimensions {
	size := gtx.Dp(side)
	gtx.Constraints = layout.Exact(image.Pt(size, size))
	return kit.icons[name].Layout(gtx, value)
}

func (kit *ui_kit) dot(gtx layout.Context, value color.NRGBA) layout.Dimensions {
	side := gtx.Dp(ui_dot_dp)
	size := image.Pt(side, side)
	paint.FillShape(gtx.Ops, value, clip.Ellipse{Max: size}.Op(gtx.Ops))
	return layout.Dimensions{Size: size}
}

type button_look struct {
	// Either may be empty.
	icon  string
	label string

	// Whether the icon is at the right of the label.
	is_icon_last bool
	// Otherwise, a label begins at the left.
	is_centered bool

	is_disabled bool
	// A selected button stays highlighted.
	is_selected bool
	// The color of the icon and label. If this is empty, it is the usual one.
	color color.NRGBA
}

// button fills at least the minimum size it is given.
func (kit *ui_kit) button(gtx layout.Context, clickable *widget.Clickable, look button_look) layout.Dimensions {
	return clickable.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		value := look.color
		if value == (color.NRGBA{}) {
			value = theme.text
		}
		if look.is_disabled {
			value = theme.text_faded
		}

		minimum := gtx.Constraints.Min
		recorder := op.Record(gtx.Ops)
		gtx.Constraints.Min = image.Point{}
		padding := unit.Dp(ui_padding_dp)
		if look.label == "" {
			padding = ui_padding_dp / 2
		}
		dimensions := layout.Inset{Left: padding, Right: padding}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			var children []layout.FlexChild
			if look.icon != "" {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return kit.icon(gtx, look.icon, ui_icon_dp, value)
				}))
			}
			if look.icon != "" && look.label != "" {
				children = append(children, layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout))
			}
			if look.label != "" {
				children = append(children, layout.Rigid(kit.label_widget(look.label, value)))
			}
			if look.is_icon_last {
				slices.Reverse(children)
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		})
		contents := recorder.Stop()

		size := image.Pt(max(minimum.X, dimensions.Size.X), max(minimum.Y, dimensions.Size.Y))
		if look.is_selected {
			fill(gtx, image.Rectangle{Max: size}, theme.selected)
		} else if clickable.Hovered() && !look.is_disabled {
			fill(gtx, image.Rectangle{Max: size}, theme.hover)
		}
		offset := image.Pt((size.X-dimensions.Size.X)/2, (size.Y-dimensions.Size.Y)/2)
		if look.label != "" && !look.is_centered {
			offset.X = 0
		}
		defer op.Offset(offset).Push(gtx.Ops).Pop()
		contents.Add(gtx.Ops)
		return layout.Dimensions{Size: size}
	})
}

// row is a clickable line in a list.
func (kit *ui_kit) row(
	gtx layout.Context,
	clickable *widget.Clickable,
	height unit.Dp,
	is_selected bool,
	contents layout.Widget,
) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(height))
	gtx.Constraints = layout.Exact(size)
	draw := func(gtx layout.Context) layout.Dimensions {
		if is_selected {
			fill(gtx, image.Rectangle{Max: size}, theme.selected)
		} else if clickable != nil && clickable.Hovered() {
			fill(gtx, image.Rectangle{Max: size}, theme.hover)
		}
		gtx.Constraints.Min = image.Pt(0, size.Y)
		layout.Inset{Left: ui_padding_dp, Right: ui_padding_dp}.Layout(gtx, contents)
		return layout.Dimensions{Size: size}
	}
	if clickable == nil {
		return draw(gtx)
	}
	return clickable.Layout(gtx, draw)
}

// text_field is a single line that can be typed in.
func (kit *ui_kit) text_field(gtx layout.Context, editor *widget.Editor, hint string, has_problem bool) layout.Dimensions {
	size := gtx.Constraints.Min
	border := theme.border
	if has_problem {
		border = theme.problem
	} else if gtx.Focused(editor) {
		border = theme.accent
	}
	fill(gtx, image.Rectangle{Max: size}, theme.input)
	stroke_rectangle(gtx, image.Rectangle{Max: size}, one_dp(gtx), border)

	style := material.Editor(kit.style, editor, hint)
	style.HintColor = theme.text_faded
	style.SelectionColor = theme.selected
	padding := gtx.Dp(ui_gap_dp)
	inner := image.Rect(padding, 0, size.X-padding, size.Y)
	place(gtx, inner, func(gtx layout.Context) layout.Dimensions {
		// Measure it first, to center it.
		recorder := op.Record(gtx.Ops)
		gtx.Constraints.Min.Y = 0
		dimensions := style.Layout(gtx)
		contents := recorder.Stop()
		defer op.Offset(image.Pt(0, (gtx.Constraints.Max.Y-dimensions.Size.Y)/2)).Push(gtx.Ops).Pop()
		contents.Add(gtx.Ops)
		return dimensions
	})
	return layout.Dimensions{Size: size}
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

// A drag_area follows the mouse while it is held down. It reports positions
// relative to a fixed place in the window, so they stay correct when the thing
// being dragged moves.
type drag_area struct {
	origin     image.Point
	is_pressed bool
	pointer    pointer.ID
}

type drag_event struct {
	kind     pointer.Kind
	position f32.Point
}

// events must be called once for every frame, before the area is drawn.
func (area *drag_area) events(gtx layout.Context) []drag_event {
	var found []drag_event
	for {
		received, ok := gtx.Event(pointer.Filter{
			Target: area,
			Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel,
		})
		if !ok {
			return found
		}
		moved, ok := received.(pointer.Event)
		if !ok {
			continue
		}
		switch moved.Kind {
		case pointer.Press:
			if area.is_pressed || moved.Buttons != pointer.ButtonPrimary {
				continue
			}
			area.is_pressed = true
			area.pointer = moved.PointerID
		case pointer.Drag:
			if !area.is_pressed || moved.PointerID != area.pointer {
				continue
			}
		case pointer.Release, pointer.Cancel:
			if !area.is_pressed {
				continue
			}
			area.is_pressed = false
		}
		found = append(found, drag_event{
			kind:     moved.Kind,
			position: moved.Position.Add(layout.FPt(area.origin)),
		})
	}
}

// layout makes a rectangle draggable. The origin is where the current drawing
// position is, relative to the fixed place.
func (area *drag_area) layout(gtx layout.Context, bounds image.Rectangle, origin image.Point, cursor pointer.Cursor) {
	area.origin = origin.Add(bounds.Min)
	defer op.Offset(bounds.Min).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: bounds.Size()}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, area)
	cursor.Add(gtx.Ops)
}
