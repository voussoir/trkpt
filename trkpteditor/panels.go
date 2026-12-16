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
)

type panel_id string

const (
	panel_devices    panel_id = "devices"
	panel_days       panel_id = "days"
	panel_visits     panel_id = "visits"
	panel_homepoints panel_id = "homepoints"
	panel_details    panel_id = "details"
	panel_time_zone  panel_id = "time zone"
)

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
	state    panel_state

	title_drag   drag_area
	grip_drag    drag_area
	close_button widget.Clickable
	// Its address is used for blocking the mouse, so it can't be empty.
	blocker int
}

// A dock_group is one or more panels that share a space as tabs.
type dock_group struct {
	Panels []panel_id `json:"panels"`
	Active panel_id   `json:"active"`
	// The share of the height, relative to the others.
	Weight float32 `json:"weight"`

	splitter drag_area
	blocker  int
}

type dock struct {
	Groups []*dock_group `json:"groups"`
	Width  float32       `json:"width"`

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

func (area *panel_area) find_group(id panel_id) (*dock, *dock_group) {
	for _, side := range []*dock{&area.left, &area.right} {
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

func (area *panel_area) dock_width(side *dock) int {
	if area.is_hidden || len(area.visible_groups(side)) == 0 {
		return 0
	}
	width := max(area.dp(side.Width), area.dp(panel_min_width_dp))
	return min(width, int(float64(area.size.X)*dock_max_fraction))
}

func (area *panel_area) layout(gtx layout.Context, center layout.Widget) layout.Dimensions {
	area.size = gtx.Constraints.Max
	area.density = gtx.Metric.PxPerDp
	area.handle_events(gtx)
	clear(area.group_bounds)

	left_width := area.dock_width(&area.left)
	right_width := area.dock_width(&area.right)
	place(gtx, image.Rect(left_width, 0, area.size.X-right_width, area.size.Y), center)
	area.layout_dock(gtx, &area.left, image.Rect(0, 0, left_width, area.size.Y))
	area.layout_dock(gtx, &area.right, image.Rect(area.size.X-right_width, 0, area.size.X, area.size.Y))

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
	for _, side := range []*dock{&area.left, &area.right} {
		for _, moved := range side.splitter.events(gtx) {
			area.handle_dock_splitter(side, moved)
		}
		groups := area.visible_groups(side)
		for index, group := range groups {
			for _, moved := range group.splitter.events(gtx) {
				if index+1 < len(groups) {
					area.handle_group_splitter(group, groups[index+1], moved)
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
		target.dock.Width = area.panels[id].state.Width
	}
	groups := append([]*dock_group(nil), target.dock.Groups[:target.position]...)
	groups = append(groups, group)
	target.dock.Groups = append(groups, target.dock.Groups[target.position:]...)
}

func (area *panel_area) find_drop_target(position f32.Point) *drop_target {
	x, y := int(position.X), int(position.Y)
	edge := area.dp(dock_edge_dp)
	left_width := area.dock_width(&area.left)
	right_width := area.dock_width(&area.right)

	var side *dock
	var bounds image.Rectangle
	switch {
	case x < max(left_width, edge):
		side = &area.left
		width := left_width
		if width == 0 {
			width = area.dp(area.drag.panel.state.Width)
		}
		bounds = image.Rect(0, 0, width, area.size.Y)
	case x >= area.size.X-max(right_width, edge):
		side = &area.right
		width := right_width
		if width == 0 {
			width = area.dp(area.drag.panel.state.Width)
		}
		bounds = image.Rect(area.size.X-width, 0, area.size.X, area.size.Y)
	default:
		return nil
	}

	for index, group := range side.Groups {
		group_bounds, ok := area.group_bounds[group]
		if !ok || y < group_bounds.Min.Y || y >= group_bounds.Max.Y {
			continue
		}
		middle := (group_bounds.Min.Y + group_bounds.Max.Y) / 2
		title := group_bounds.Min.Y + area.dp(panel_title_dp)
		switch {
		case y < title:
			return &drop_target{dock: side, join: true, position: index, preview: group_bounds}
		case y < middle:
			group_bounds.Max.Y = middle
			return &drop_target{dock: side, position: index, preview: group_bounds}
		default:
			group_bounds.Min.Y = middle
			return &drop_target{dock: side, position: index + 1, preview: group_bounds}
		}
	}
	return &drop_target{dock: side, position: len(side.Groups), preview: bounds}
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
		width := moved.position.X
		if side == &area.right {
			width = float32(area.size.X) - moved.position.X
		}
		widest := float32(area.size.X) * dock_max_fraction / area.density
		side.Width = max(panel_min_width_dp, min(widest, width/area.density))
	case pointer.Release:
		area.changed()
	}
}

func (area *panel_area) handle_group_splitter(above *dock_group, below *dock_group, moved drag_event) {
	switch moved.kind {
	case pointer.Drag:
		top := area.group_bounds[above].Min.Y
		bottom := area.group_bounds[below].Max.Y
		smallest := area.dp(panel_title_dp) * 2
		if bottom-top < smallest*2 {
			return
		}
		border := max(top+smallest, min(bottom-smallest, int(moved.position.Y)))
		total := above.Weight + below.Weight
		above.Weight = total * float32(border-top) / float32(bottom-top)
		below.Weight = total - above.Weight
	case pointer.Release:
		area.changed()
	}
}

func (area *panel_area) layout_dock(gtx layout.Context, side *dock, bounds image.Rectangle) {
	if bounds.Empty() {
		return
	}
	groups := area.visible_groups(side)
	total := float32(0)
	for _, group := range groups {
		total += group.Weight
	}

	top := bounds.Min.Y
	passed := float32(0)
	for index, group := range groups {
		passed += group.Weight
		bottom := bounds.Min.Y + int(float32(bounds.Dy())*passed/total)
		if index == len(groups)-1 {
			bottom = bounds.Max.Y
		}
		group_bounds := image.Rect(bounds.Min.X, top, bounds.Max.X, bottom)
		area.group_bounds[group] = group_bounds
		place(gtx, group_bounds, func(gtx layout.Context) layout.Dimensions {
			area.layout_group(gtx, group, group_bounds.Min)
			return layout.Dimensions{Size: group_bounds.Size()}
		})
		top = bottom
	}

	// The borders are drawn over the panels, and are easier to grab than they
	// look.
	line := one_dp(gtx)
	grab := gtx.Dp(dock_splitter_dp)
	for _, group := range groups[:len(groups)-1] {
		y := area.group_bounds[group].Max.Y
		fill(gtx, image.Rect(bounds.Min.X, y-line, bounds.Max.X, y), theme.border)
		group.splitter.layout(gtx, image.Rect(bounds.Min.X, y-grab/2, bounds.Max.X, y+grab/2+1), image.Point{}, pointer.CursorRowResize)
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
	place(gtx, image.Rect(size.X-close_side, 0, size.X, title_height), func(gtx layout.Context) layout.Dimensions {
		return area.kit.button(gtx, &active.close_button, button_look{icon: "close", color: theme.text_faded})
	})
	fill(gtx, image.Rect(0, title_height-one_dp(gtx), size.X, title_height), theme.border)
	place(gtx, image.Rect(0, title_height, size.X, size.Y), active.contents)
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
		place(gtx, image.Rect(size.X-title_height, 0, size.X, title_height), func(gtx layout.Context) layout.Dimensions {
			return area.kit.button(gtx, &current.close_button, button_look{icon: "close", color: theme.text_faded})
		})
		fill(gtx, image.Rect(0, title_height-one_dp(gtx), size.X, title_height), theme.border)
		place(gtx, image.Rect(0, title_height, size.X, size.Y), current.contents)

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
