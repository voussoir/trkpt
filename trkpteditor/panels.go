package main

import (
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	panel_title_dp      = 28
	panel_grip_dp       = 14
	panel_min_width_dp  = 180
	panel_min_height_dp = 110
	// How far the mouse must move before a panel comes loose.
	panel_drag_dp = 6
	// How close to the side of the window a panel must be dropped to dock there,
	// if nothing is docked on that side yet.
	dock_edge_dp      = 36
	dock_splitter_dp  = 5
	dock_max_fraction = 0.45
	// This has room for the title, one row and the dates of the timeline.
	bottom_dock_min_dp = 72
)

type panel_id string

const (
	panel_days       panel_id = "days"
	panel_tracks     panel_id = "tracks"
	panel_homepoints panel_id = "homepoints"
	panel_details    panel_id = "details"
	panel_timeline   panel_id = "timeline"
	panel_time_zone  panel_id = "time zone"
	panel_accuracy   panel_id = "accuracy"
)

// popup_panels only open from a button on the timeline, or from the menu. They are
// closed again when the program starts.
var popup_panels = []panel_id{panel_time_zone, panel_accuracy}

// A panel_state is the part of a panel that is remembered. Positions and sizes
// are in dp, and only matter while it is floating.
type panel_state struct {
	IsOpen bool    `json:"is_open"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

type panel struct {
	id       panel_id
	title    string
	contents layout.Widget
	// The header is optional. It goes in the title bar, if it fits there, or else
	// above the contents. Its width is in dp.
	header       layout.Widget
	header_width float32
	// Where the middle of the panel is in the header, in pixels.
	header_middle int
	state         panel_state

	title_drag   drag_area
	grip_drag    drag_area
	close_button widget.Clickable
	// Its address is used for blocking the mouse, so it can't be empty.
	blocker int
}

// A dock_group is one or more panels that share a space as tabs.
type dock_group struct {
	Panels []panel_id
	Active panel_id
	// The share of the height, relative to the others.
	Weight float32

	splitter drag_area
	blocker  int
}

// A dock is one side of the window. At the left and right, the groups are above
// each other. At the bottom, they are next to each other.
type dock struct {
	Groups []*dock_group
	// The width, or the height at the bottom.
	Size float32

	splitter drag_area
}

type drop_target struct {
	dock *dock
	// Join the group as a tab, or else make a new group at this position.
	join     bool
	position int
	preview  image.Rectangle
}

// A panel_area lays out the docked and floating panels around the map.
type panel_area struct {
	kit    *ui_kit
	panels map[panel_id]*panel
	order  []panel_id
	left   dock
	right  dock
	bottom dock
	// The last is drawn on top.
	floating  []panel_id
	is_hidden bool
	// changed is called when there is something new to remember.
	changed func()

	size     image.Point
	density  float32
	drag     panel_drag
	dropping *drop_target
	// Where each visible group was drawn, for finding where to drop a panel.
	group_bounds map[*dock_group]image.Rectangle
}

type panel_drag struct {
	panel    *panel
	start    f32.Point
	offset   f32.Point
	is_loose bool
}

func new_panel_area(kit *ui_kit) *panel_area {
	return &panel_area{
		kit:          kit,
		panels:       make(map[panel_id]*panel),
		changed:      func() {},
		group_bounds: make(map[*dock_group]image.Rectangle),
	}
}

func (area *panel_area) add(id panel_id, title string, width float32, height float32, contents layout.Widget) {
	area.panels[id] = &panel{
		id:       id,
		title:    title,
		contents: contents,
		state:    panel_state{IsOpen: true, X: 60, Y: 40, Width: width, Height: height},
	}
	area.order = append(area.order, id)
}

func (area *panel_area) is_open(id panel_id) bool {
	return area.panels[id].state.IsOpen
}

func (area *panel_area) is_visible(id panel_id) bool {
	if area.is_hidden || !area.is_open(id) {
		return false
	}
	_, group := area.find_group(id)
	return group == nil || area.active_panel(group) == id
}

// show opens a panel, and brings it in front of any that cover it.
func (area *panel_area) show(id panel_id) {
	area.is_hidden = false
	area.panels[id].state.IsOpen = true
	if _, group := area.find_group(id); group != nil {
		group.Active = id
	} else {
		area.raise(id)
	}
	area.changed()
}

func (area *panel_area) hide(id panel_id) {
	area.panels[id].state.IsOpen = false
	area.changed()
}

func (area *panel_area) raise(id panel_id) {
	area.floating = append(without_panel(area.floating, id), id)
}

func without_panel(panels []panel_id, id panel_id) []panel_id {
	var remaining []panel_id
	for _, candidate := range panels {
		if candidate != id {
			remaining = append(remaining, candidate)
		}
	}
	return remaining
}

func (area *panel_area) docks() []*dock {
	return []*dock{&area.left, &area.right, &area.bottom}
}

func (area *panel_area) find_group(id panel_id) (*dock, *dock_group) {
	for _, side := range area.docks() {
		for _, group := range side.Groups {
			for _, candidate := range group.Panels {
				if candidate == id {
					return side, group
				}
			}
		}
	}
	return nil, nil
}

// undock removes a panel from its group, and the group too if it is now empty.
func (area *panel_area) undock(id panel_id) {
	side, group := area.find_group(id)
	if group == nil {
		return
	}
	group.Panels = without_panel(group.Panels, id)
	if len(group.Panels) > 0 {
		if group.Active == id {
			group.Active = group.Panels[0]
		}
		return
	}
	var remaining []*dock_group
	for _, candidate := range side.Groups {
		if candidate != group {
			remaining = append(remaining, candidate)
		}
	}
	side.Groups = remaining
}

func (group *dock_group) open_panels(area *panel_area) []panel_id {
	var open []panel_id
	for _, id := range group.Panels {
		if area.is_open(id) {
			open = append(open, id)
		}
	}
	return open
}

// active_panel is the tab that is showing. If the chosen one is closed, it is
// the first that isn't.
func (area *panel_area) active_panel(group *dock_group) panel_id {
	open := group.open_panels(area)
	for _, id := range open {
		if id == group.Active {
			return id
		}
	}
	if len(open) > 0 {
		return open[0]
	}
	return ""
}

func (area *panel_area) visible_groups(side *dock) []*dock_group {
	var visible []*dock_group
	for _, group := range side.Groups {
		if len(group.open_panels(area)) > 0 {
			visible = append(visible, group)
		}
	}
	return visible
}

func (area *panel_area) dp(value float32) int {
	return int(math.Round(float64(value * area.density)))
}

// dock_size is the width of a dock, or the height at the bottom, in pixels.
func (area *panel_area) dock_size(side *dock) int {
	if area.is_hidden || len(area.visible_groups(side)) == 0 {
		return 0
	}
	smallest, window := area.dp(panel_min_width_dp), area.size.X
	if side == &area.bottom {
		smallest, window = area.dp(bottom_dock_min_dp), area.size.Y
	}
	return min(max(area.dp(side.Size), smallest), int(float64(window)*dock_max_fraction))
}

// dock_bounds is where a dock is, or where it would be if it had this size.
func (area *panel_area) dock_bounds(side *dock, size int) image.Rectangle {
	bottom := area.size.Y - area.dock_size(&area.bottom)
	switch side {
	case &area.left:
		return image.Rect(0, 0, size, bottom)
	case &area.right:
		return image.Rect(area.size.X-size, 0, area.size.X, bottom)
	}
	return image.Rect(0, area.size.Y-size, area.size.X, area.size.Y)
}

func (area *panel_area) layout(gtx layout.Context, center layout.Widget) layout.Dimensions {
	area.size = gtx.Constraints.Max
	area.density = gtx.Metric.PxPerDp
	area.handle_events(gtx)
	clear(area.group_bounds)

	place(gtx, image.Rect(
		area.dock_size(&area.left), 0,
		area.size.X-area.dock_size(&area.right), area.size.Y-area.dock_size(&area.bottom),
	), center)
	for _, side := range area.docks() {
		area.layout_dock(gtx, side, area.dock_bounds(side, area.dock_size(side)))
	}

	if !area.is_hidden {
		if area.dropping != nil {
			fill(gtx, area.dropping.preview, theme.drop_target)
		}
		for _, id := range area.floating {
			if area.is_open(id) {
				area.layout_floating(gtx, area.panels[id])
			}
		}
	}
	return layout.Dimensions{Size: area.size}
}

func (area *panel_area) handle_events(gtx layout.Context) {
	for _, id := range area.order {
		current := area.panels[id]
		for current.close_button.Clicked(gtx) {
			area.hide(id)
		}
		for _, moved := range current.title_drag.events(gtx) {
			area.handle_title(current, moved)
		}
		for _, moved := range current.grip_drag.events(gtx) {
			area.handle_grip(current, moved)
		}
	}
	for _, side := range area.docks() {
		for _, moved := range side.splitter.events(gtx) {
			area.handle_dock_splitter(side, moved)
		}
		groups := area.visible_groups(side)
		for index, group := range groups {
			for _, moved := range group.splitter.events(gtx) {
				if index+1 < len(groups) {
					area.handle_group_splitter(side, group, groups[index+1], moved)
				}
			}
		}
	}
}

func (area *panel_area) handle_title(current *panel, moved drag_event) {
	switch moved.kind {
	case pointer.Press:
		_, group := area.find_group(current.id)
		if group != nil {
			group.Active = current.id
		} else {
			area.raise(current.id)
		}
		area.drag = panel_drag{panel: current, start: moved.position}
		area.drag.offset = moved.position.Sub(layout.FPt(area.floating_bounds(current).Min))

	case pointer.Drag:
		if area.drag.panel != current {
			return
		}
		distance := moved.position.Sub(area.drag.start)
		if !area.drag.is_loose {
			if math.Hypot(float64(distance.X), float64(distance.Y)) < float64(area.dp(panel_drag_dp)) {
				return
			}
			area.drag.is_loose = true
			area.loosen(current)
		}
		position := moved.position.Sub(area.drag.offset)
		current.state.X = position.X / area.density
		current.state.Y = position.Y / area.density
		area.dropping = area.find_drop_target(moved.position)

	case pointer.Release:
		if area.drag.is_loose {
			if area.dropping != nil {
				area.drop(current.id, *area.dropping)
			}
			// Remember where it can be seen, if the window was made smaller.
			bounds := area.floating_bounds(current)
			current.state.X = float32(bounds.Min.X) / area.density
			current.state.Y = float32(bounds.Min.Y) / area.density
		}
		area.drag = panel_drag{}
		area.dropping = nil
		area.changed()

	case pointer.Cancel:
		area.drag = panel_drag{}
		area.dropping = nil
	}
}

// loosen makes a docked panel float under the mouse.
func (area *panel_area) loosen(current *panel) {
	if _, group := area.find_group(current.id); group == nil {
		return
	}
	area.undock(current.id)
	area.raise(current.id)
	width := area.floating_bounds(current).Dx()
	area.drag.offset = f32.Pt(
		min(float32(area.dp(panel_min_width_dp)/2), float32(width)/2),
		float32(area.dp(panel_title_dp))/2,
	)
}

func (area *panel_area) drop(id panel_id, target drop_target) {
	area.floating = without_panel(area.floating, id)
	if target.join {
		group := target.dock.Groups[target.position]
		group.Panels = append(group.Panels, id)
		group.Active = id
		return
	}
	group := &dock_group{Panels: []panel_id{id}, Active: id, Weight: 1}
	if len(target.dock.Groups) == 0 {
		target.dock.Size = area.panels[id].state.Width
		if target.dock == &area.bottom {
			target.dock.Size = area.panels[id].state.Height
		}
	}
	groups := append([]*dock_group(nil), target.dock.Groups[:target.position]...)
	groups = append(groups, group)
	target.dock.Groups = append(groups, target.dock.Groups[target.position:]...)
}

// find_drop_side returns nil if a panel dropped here would float.
func (area *panel_area) find_drop_side(x int, y int) *dock {
	edge := area.dp(dock_edge_dp)
	left_size := area.dock_size(&area.left)
	right_size := area.dock_size(&area.right)
	bottom_size := area.dock_size(&area.bottom)
	switch {
	case bottom_size > 0 && y >= area.size.Y-bottom_size:
		return &area.bottom
	case x < max(left_size, edge):
		return &area.left
	case x >= area.size.X-max(right_size, edge):
		return &area.right
	case y >= area.size.Y-edge:
		return &area.bottom
	}
	return nil
}

func (area *panel_area) find_drop_target(position f32.Point) *drop_target {
	x, y := int(position.X), int(position.Y)
	side := area.find_drop_side(x, y)
	if side == nil {
		return nil
	}

	for index, group := range side.Groups {
		bounds, ok := area.group_bounds[group]
		if !ok || !image.Pt(x, y).In(bounds) {
			continue
		}
		if y < bounds.Min.Y+area.dp(panel_title_dp) {
			return &drop_target{dock: side, join: true, position: index, preview: bounds}
		}
		middle := bounds.Min.Add(bounds.Size().Div(2))
		is_before := y < middle.Y
		if side == &area.bottom {
			is_before = x < middle.X
		}
		switch {
		case is_before && side == &area.bottom:
			bounds.Max.X = middle.X
		case is_before:
			bounds.Max.Y = middle.Y
		case side == &area.bottom:
			bounds.Min.X = middle.X
		default:
			bounds.Min.Y = middle.Y
		}
		if !is_before {
			index++
		}
		return &drop_target{dock: side, position: index, preview: bounds}
	}

	size := area.dock_size(side)
	if size == 0 {
		size = area.dp(area.drag.panel.state.Width)
		if side == &area.bottom {
			size = area.dp(area.drag.panel.state.Height)
		}
	}
	return &drop_target{dock: side, position: len(side.Groups), preview: area.dock_bounds(side, size)}
}

func (area *panel_area) handle_grip(current *panel, moved drag_event) {
	switch moved.kind {
	case pointer.Press:
		area.raise(current.id)
	case pointer.Drag:
		bounds := area.floating_bounds(current)
		current.state.X = float32(bounds.Min.X) / area.density
		current.state.Y = float32(bounds.Min.Y) / area.density
		current.state.Width = max(panel_min_width_dp, (moved.position.X-float32(bounds.Min.X))/area.density)
		current.state.Height = max(panel_min_height_dp, (moved.position.Y-float32(bounds.Min.Y))/area.density)
	case pointer.Release:
		area.changed()
	}
}

func (area *panel_area) handle_dock_splitter(side *dock, moved drag_event) {
	switch moved.kind {
	case pointer.Drag:
		size, smallest, window := moved.position.X, float32(panel_min_width_dp), float32(area.size.X)
		switch side {
		case &area.right:
			size = window - size
		case &area.bottom:
			smallest, window = bottom_dock_min_dp, float32(area.size.Y)
			size = window - moved.position.Y
		}
		side.Size = max(smallest, min(window*dock_max_fraction, size)/area.density)
	case pointer.Release:
		area.changed()
	}
}

func (area *panel_area) handle_group_splitter(side *dock, first *dock_group, second *dock_group, moved drag_event) {
	switch moved.kind {
	case pointer.Drag:
		start, end, position := area.group_bounds[first].Min.Y, area.group_bounds[second].Max.Y, int(moved.position.Y)
		smallest := area.dp(panel_title_dp) * 2
		if side == &area.bottom {
			start, end, position = area.group_bounds[first].Min.X, area.group_bounds[second].Max.X, int(moved.position.X)
			smallest = area.dp(panel_min_width_dp)
		}
		if end-start < smallest*2 {
			return
		}
		border := max(start+smallest, min(end-smallest, position))
		total := first.Weight + second.Weight
		first.Weight = total * float32(border-start) / float32(end-start)
		second.Weight = total - first.Weight
	case pointer.Release:
		area.changed()
	}
}

func (area *panel_area) layout_dock(gtx layout.Context, side *dock, bounds image.Rectangle) {
	groups := area.visible_groups(side)
	if bounds.Empty() || len(groups) == 0 {
		return
	}
	is_bottom := side == &area.bottom
	total := float32(0)
	for _, group := range groups {
		total += group.Weight
	}

	// Each group begins where the one before it ended.
	length := bounds.Dy()
	if is_bottom {
		length = bounds.Dx()
	}
	start := 0
	passed := float32(0)
	for index, group := range groups {
		passed += group.Weight
		end := int(float32(length) * passed / total)
		if index == len(groups)-1 {
			end = length
		}
		group_bounds := image.Rect(bounds.Min.X, bounds.Min.Y+start, bounds.Max.X, bounds.Min.Y+end)
		if is_bottom {
			group_bounds = image.Rect(bounds.Min.X+start, bounds.Min.Y, bounds.Min.X+end, bounds.Max.Y)
		}
		area.group_bounds[group] = group_bounds
		place(gtx, group_bounds, func(gtx layout.Context) layout.Dimensions {
			area.layout_group(gtx, group, group_bounds.Min)
			return layout.Dimensions{Size: group_bounds.Size()}
		})
		start = end
	}

	// The borders are drawn over the panels, and are easier to grab than they
	// look.
	line := one_dp(gtx)
	grab := gtx.Dp(dock_splitter_dp)
	for _, group := range groups[:len(groups)-1] {
		edge := area.group_bounds[group].Max
		if is_bottom {
			fill(gtx, image.Rect(edge.X-line, bounds.Min.Y, edge.X, bounds.Max.Y), theme.border)
			group.splitter.layout(gtx, image.Rect(edge.X-grab/2, bounds.Min.Y, edge.X+grab/2+1, bounds.Max.Y), image.Point{}, pointer.CursorColResize)
		} else {
			fill(gtx, image.Rect(bounds.Min.X, edge.Y-line, bounds.Max.X, edge.Y), theme.border)
			group.splitter.layout(gtx, image.Rect(bounds.Min.X, edge.Y-grab/2, bounds.Max.X, edge.Y+grab/2+1), image.Point{}, pointer.CursorRowResize)
		}
	}
	if is_bottom {
		y := bounds.Min.Y + line
		fill(gtx, image.Rect(bounds.Min.X, y-line, bounds.Max.X, y), theme.border)
		side.splitter.layout(gtx, image.Rect(bounds.Min.X, y-grab/2-1, bounds.Max.X, y+grab/2), image.Point{}, pointer.CursorRowResize)
		return
	}
	x := bounds.Max.X
	if side == &area.right {
		x = bounds.Min.X + line
	}
	fill(gtx, image.Rect(x-line, bounds.Min.Y, x, bounds.Max.Y), theme.border)
	side.splitter.layout(gtx, image.Rect(x-grab/2-1, bounds.Min.Y, x+grab/2, bounds.Max.Y), image.Point{}, pointer.CursorColResize)
}

// layout_group draws a docked group, with a tab for each of its panels.
func (area *panel_area) layout_group(gtx layout.Context, group *dock_group, origin image.Point) {
	size := gtx.Constraints.Max
	fill(gtx, image.Rectangle{Max: size}, theme.background)
	block_pointer(gtx, size, &group.blocker)
	title_height := gtx.Dp(panel_title_dp)
	fill(gtx, image.Rect(0, 0, size.X, title_height), theme.title)

	active := area.panels[area.active_panel(group)]
	close_side := title_height
	open := group.open_panels(area)
	available := size.X - close_side
	tab_x := 0
	for index, id := range open {
		current := area.panels[id]
		// Tabs are as wide as they need to be, if they all fit.
		width := area.measure_title(gtx, current.title)
		if share := (available - tab_x) / (len(open) - index); width > share {
			width = share
		}
		if len(open) == 1 {
			width = available
		}
		tab := image.Rect(tab_x, 0, tab_x+width, title_height)
		area.layout_tab(gtx, current, tab, current == active && len(open) > 1, origin)
		tab_x += width
	}
	if len(open) == 1 {
		tab_x = area.measure_title(gtx, active.title)
	}
	area.layout_panel_body(gtx, active, tab_x)
}

// layout_panel_body draws everything except for the titles, which end at the
// given position.
func (area *panel_area) layout_panel_body(gtx layout.Context, current *panel, title_end int) {
	size := gtx.Constraints.Max
	title_height := gtx.Dp(panel_title_dp)
	place(gtx, image.Rect(size.X-title_height, 0, size.X, title_height), func(gtx layout.Context) layout.Dimensions {
		return area.kit.button(gtx, &current.close_button, button_look{icon: "close", color: theme.text_faded})
	})

	top := title_height
	if current.header != nil {
		in_title := image.Rect(title_end, 0, size.X-title_height, title_height-one_dp(gtx))
		if in_title.Dx() >= area.dp(current.header_width) {
			current.header_middle = size.X/2 - in_title.Min.X
			place(gtx, in_title, current.header)
		} else {
			top += title_height
			current.header_middle = size.X / 2
			place(gtx, image.Rect(0, title_height, size.X, top), current.header)
		}
	}
	fill(gtx, image.Rect(0, title_height-one_dp(gtx), size.X, title_height), theme.border)
	place(gtx, image.Rect(0, top, size.X, size.Y), current.contents)
}

func (area *panel_area) measure_title(gtx layout.Context, title string) int {
	recorder := op.Record(gtx.Ops)
	gtx.Constraints.Min = image.Point{}
	dimensions := area.kit.label(gtx, title, theme.text)
	recorder.Stop()
	return dimensions.Size.X + 2*gtx.Dp(ui_padding_dp)
}

func (area *panel_area) layout_tab(gtx layout.Context, current *panel, bounds image.Rectangle, is_highlighted bool, origin image.Point) {
	if bounds.Empty() {
		return
	}
	if is_highlighted {
		fill(gtx, bounds, theme.background)
	}
	area.layout_title_text(gtx, current.title, bounds)
	current.title_drag.layout(gtx, bounds, origin, pointer.CursorDefault)
}

func (area *panel_area) layout_title_text(gtx layout.Context, title string, bounds image.Rectangle) {
	place(gtx, bounds, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: ui_padding_dp, Right: ui_padding_dp / 2}.Layout(gtx, area.kit.label_widget(title, theme.text))
		})
	})
}

// floating_bounds keeps a panel inside the window.
func (area *panel_area) floating_bounds(current *panel) image.Rectangle {
	state := current.state
	width := min(area.dp(max(panel_min_width_dp, state.Width)), area.size.X)
	height := min(area.dp(max(panel_min_height_dp, state.Height)), area.size.Y)
	x := max(0, min(area.size.X-width, area.dp(state.X)))
	y := max(0, min(area.size.Y-height, area.dp(state.Y)))
	return image.Rect(x, y, x+width, y+height)
}

func (area *panel_area) layout_floating(gtx layout.Context, current *panel) {
	bounds := area.floating_bounds(current)
	// A soft edge, so that it stands out from the map.
	shadow := bounds.Inset(-gtx.Dp(2))
	fill(gtx, shadow.Add(image.Pt(0, gtx.Dp(1))), rgba(0x000000, 0x30))

	place(gtx, bounds, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Max
		fill(gtx, image.Rectangle{Max: size}, theme.background)
		block_pointer(gtx, size, &current.blocker)
		title_height := gtx.Dp(panel_title_dp)
		title := image.Rect(0, 0, size.X-title_height, title_height)
		fill(gtx, image.Rect(0, 0, size.X, title_height), theme.title)
		area.layout_title_text(gtx, current.title, title)
		current.title_drag.layout(gtx, title, bounds.Min, pointer.CursorDefault)
		area.layout_panel_body(gtx, current, area.measure_title(gtx, current.title))

		grip := gtx.Dp(panel_grip_dp)
		draw_grip(gtx, image.Rect(size.X-grip, size.Y-grip, size.X, size.Y))
		current.grip_drag.layout(gtx, image.Rect(size.X-grip, size.Y-grip, size.X, size.Y), bounds.Min, pointer.CursorNorthWestSouthEastResize)
		stroke_rectangle(gtx, image.Rectangle{Max: size}, one_dp(gtx), theme.border)
		return layout.Dimensions{Size: size}
	})
}

func draw_grip(gtx layout.Context, bounds image.Rectangle) {
	unit_size := max(1, gtx.Dp(unit.Dp(2)))
	for row := range 3 {
		for column := range 3 {
			if row+column < 2 {
				continue
			}
			x := bounds.Max.X - unit_size*2*(3-column) - unit_size/2
			y := bounds.Max.Y - unit_size*2*(3-row) - unit_size/2
			fill(gtx, image.Rect(x, y, x+unit_size, y+unit_size), theme.text_faded)
		}
	}
}
