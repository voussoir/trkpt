package main

import (
	"image"
	"image/color"
	"math"
	"sort"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

const (
	attribution     = "© OpenStreetMap contributors"
	attribution_url = "https://www.openstreetmap.org/copyright"

	// How far to scroll to change the zoom by one level. A mouse wheel on
	// Windows moves 120 per notch, so this is half a level per notch, the same
	// as trkpt's zoom buttons.
	scroll_per_zoom_level = 240

	double_click_time     = 400 * time.Millisecond
	double_click_distance = 6
	// A click can move this far without counting as dragging the map.
	click_distance_dp = 4

	// How many zoom levels out to look for a tile to show while one is loading.
	max_placeholder_levels = 6

	map_button_dp     = 40
	map_icon_dp       = 20
	map_margin_dp     = 12
	fit_margin_dp     = 48
	map_text_size     = 12
	map_text_inset_dp = 4
	map_button_gap_dp = 8
)

type map_view struct {
	camera map_camera
	tiles  *tile_store
	tracks *track_layer
	shaper *text.Shaper

	homepoints      []homepoint
	hide_homepoints bool
	selected_home   int64
	has_home        bool
	searched_area   *area
	// on_search is called for "When was I here", which needs an open database.
	on_search  func()
	can_search bool
	// on_clear_area is called when the X on the outline of the area is clicked.
	on_clear_area func()

	tool map_tool
	// The size of the brush on screen, in dp.
	brush_radius float32
	// Holding the space bar moves the map while another tool is chosen.
	is_space_held bool
	cursor        f32.Point
	has_cursor    bool
	is_stroking   bool
	stroke_from   world_point
	// Points that are erased, while the restore brush is showing them.
	erased *dot_layer
	// Points that the current stroke has touched.
	touched *dot_layer
	// on_stroke is called for each movement of the brush. The radius is in world
	// units.
	on_stroke func(from world_point, to world_point, radius float64)
	// on_stroke_end is called when the button is released, or with false if the
	// stroke should be abandoned.
	on_stroke_end func(is_finished bool)
	// begin_drag is asked when the map is pressed with the Select tool. If it returns
	// true, continue_drag and end_drag follow, and the map doesn't move.
	begin_drag        func(x float64, y float64) bool
	continue_drag     func(x float64, y float64)
	end_drag          func(is_finished bool)
	is_object_dragged bool
	// Where the lines will be when a dragged point is dropped.
	preview [][]trkpt
	// The outline that is being drawn with the lasso or the rectangle.
	outline []world_point
	// Where that began. Until the mouse moves, it could be a click instead.
	outline_start    f32.Point
	is_outline_moved bool
	is_adding        bool
	on_lasso         func(outline []world_point, is_adding bool)
	// The selected points.
	chosen *dot_layer
	// is_swiping is whether the latest scrolling came from a touchpad.
	is_swiping func() bool
	// on_right_click is called when the right button is clicked without dragging.
	on_right_click func(x float64, y float64)
	// layout_controls draws over the map.
	layout_controls layout.Widget

	// on_click is called when the map is clicked without being dragged. With Shift,
	// is_adding is true.
	on_click func(x float64, y float64, is_adding bool)

	// Fitting waits for the next frame, when the size of the map is known.
	fit_requested bool

	home_icon          *widget.Icon
	zoom_in_icon       *widget.Icon
	zoom_out_icon      *widget.Icon
	search_icon        *widget.Icon
	close_icon         *widget.Icon
	zoom_in_button     widget.Clickable
	zoom_out_button    widget.Clickable
	search_button      widget.Clickable
	area_button        widget.Clickable
	attribution_button widget.Clickable

	dragging      bool
	drag_pointer  pointer.ID
	drag_position f32.Point
	drag_distance float64
	// Whether this could still turn out to be a click.
	is_click       bool
	is_right_click bool

	last_press_time     time.Duration
	last_press_position f32.Point
	can_double_click    bool
}

func new_map_view(tiles *tile_store, shaper *text.Shaper) *map_view {
	close_icon, err := widget.NewIcon(icons.NavigationClose)
	if err != nil {
		panic(err)
	}
	return &map_view{
		camera:         map_camera{center: world_from_lat_lon(20, 0), zoom: 3, density: 1},
		tiles:          tiles,
		tracks:         new_track_layer(),
		shaper:         shaper,
		brush_radius:   default_brush_radius,
		erased:         &dot_layer{},
		touched:        &dot_layer{},
		on_click:       func(float64, float64, bool) {},
		on_stroke:      func(world_point, world_point, float64) {},
		on_stroke_end:  func(bool) {},
		on_clear_area:  func() {},
		on_search:      func() {},
		begin_drag:     func(float64, float64) bool { return false },
		continue_drag:  func(float64, float64) {},
		end_drag:       func(bool) {},
		on_lasso:       func([]world_point, bool) {},
		on_right_click: func(float64, float64) {},
		is_swiping:     func() bool { return false },
		chosen:         &dot_layer{is_selected: true},
		layout_controls: func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{}
		},
		home_icon:     must_load_icon("homepoint"),
		zoom_in_icon:  must_load_icon("zoom_in"),
		zoom_out_icon: must_load_icon("zoom_out"),
		search_icon:   must_load_icon("when_was_i_here"),
		close_icon:    close_icon,
	}
}

func (view *map_view) layout(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	view.camera.resize(size.X, size.Y, gtx.Metric.PxPerDp)
	if view.fit_requested {
		view.fit_requested = false
		if !view.tracks.is_empty() {
			view.camera.fit(view.tracks.bounds, float64(gtx.Dp(fit_margin_dp)))
		}
	}
	view.handle_buttons(gtx)
	view.handle_pointer(gtx)

	// The mouse area ends before the buttons are drawn. If the buttons were
	// inside it, the map would also receive every click on them.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, view)
	paint.Fill(gtx.Ops, theme.map_empty)
	view.draw_tiles(gtx.Ops)
	view.layout_area(gtx)
	// This is the same order as trkpt.
	view.tracks.layout_lines(gtx, &view.camera)
	if view.shows_erased() {
		view.erased.layout(gtx, &view.camera)
	}
	view.layout_homepoints(gtx)
	view.tracks.layout_markers(gtx, &view.camera)
	view.chosen.layout(gtx, &view.camera)
	view.layout_preview(gtx)
	view.layout_lasso(gtx)
	view.touched.layout(gtx, &view.camera)
	view.layout_brush(gtx)
	area.Pop()

	view.layout_area_button(gtx)
	view.layout_map_buttons(gtx)
	view.layout_attribution(gtx)
	view.layout_problem(gtx)
	view.layout_controls(gtx)
	return layout.Dimensions{Size: size}
}

// shows_erased is whether erased points can be seen. Only some tools are for them.
func (view *map_view) shows_erased() bool {
	return view.tool == tool_restore || view.tool.chooses_points()
}

func (view *map_view) handle_buttons(gtx layout.Context) {
	for view.zoom_in_button.Clicked(gtx) {
		view.camera.step_zoom(1, view.camera.width/2, view.camera.height/2)
	}
	for view.zoom_out_button.Clicked(gtx) {
		view.camera.step_zoom(-1, view.camera.width/2, view.camera.height/2)
	}
	for view.search_button.Clicked(gtx) {
		if view.can_search {
			view.on_search()
		}
	}
	for view.attribution_button.Clicked(gtx) {
		open_in_browser(attribution_url)
	}
}

func (view *map_view) handle_pointer(gtx layout.Context) {
	for {
		received, ok := gtx.Event(pointer.Filter{
			Target: view,
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll |
				pointer.Move | pointer.Enter | pointer.Leave,
			ScrollX: pointer.ScrollRange{Min: math.MinInt32, Max: math.MaxInt32},
			ScrollY: pointer.ScrollRange{Min: math.MinInt32, Max: math.MaxInt32},
		})
		if !ok {
			return
		}
		moved, ok := received.(pointer.Event)
		if !ok {
			continue
		}

		switch moved.Kind {
		case pointer.Enter, pointer.Move, pointer.Press, pointer.Drag:
			view.cursor = moved.Position
			view.has_cursor = true
		case pointer.Leave:
			view.has_cursor = view.is_stroking
		}

		switch moved.Kind {
		case pointer.Scroll:
			view.handle_scroll(moved)

		case pointer.Press:
			if view.is_busy() {
				continue
			}
			// Otherwise the space bar would press the last button that was clicked.
			gtx.Execute(key.FocusCmd{})
			if moved.Buttons == pointer.ButtonPrimary && view.is_brush_ready() {
				view.drag_pointer = moved.PointerID
				view.begin_stroke(moved.Position)
				continue
			}
			if moved.Buttons == pointer.ButtonPrimary && view.is_lasso_ready() {
				view.drag_pointer = moved.PointerID
				view.is_adding = moved.Modifiers.Contain(key.ModShift)
				view.outline = []world_point{view.camera.world_from_screen(float64(moved.Position.X), float64(moved.Position.Y))}
				view.outline_start = moved.Position
				view.is_outline_moved = false
				continue
			}
			// Clicking with Shift adds to the selection, so that doesn't drag it.
			if moved.Buttons == pointer.ButtonPrimary && !view.is_space_held && !moved.Modifiers.Contain(key.ModShift) &&
				view.begin_drag(float64(moved.Position.X), float64(moved.Position.Y)) {
				view.drag_pointer = moved.PointerID
				view.is_object_dragged = true
				view.can_double_click = false
				continue
			}
			// The right and middle buttons move the map with any tool.
			switch moved.Buttons {
			case pointer.ButtonPrimary, pointer.ButtonSecondary, pointer.ButtonTertiary:
			default:
				// More than one button at once.
				continue
			}
			view.dragging = true
			view.is_click = moved.Buttons == pointer.ButtonPrimary && view.tool == tool_select
			view.is_right_click = moved.Buttons == pointer.ButtonSecondary
			view.drag_pointer = moved.PointerID
			view.drag_position = moved.Position
			view.drag_distance = 0
			if view.is_click {
				view.handle_double_click(gtx, moved)
			}

		case pointer.Drag:
			if view.is_stroking && moved.PointerID == view.drag_pointer {
				view.continue_stroke(moved.Position)
				continue
			}
			if view.outline != nil && moved.PointerID == view.drag_pointer {
				distance := moved.Position.Sub(view.outline_start)
				if math.Hypot(float64(distance.X), float64(distance.Y)) > float64(gtx.Dp(click_distance_dp)) {
					view.is_outline_moved = true
				}
				view.extend_outline(view.camera.world_from_screen(float64(moved.Position.X), float64(moved.Position.Y)))
				continue
			}
			if view.is_object_dragged && moved.PointerID == view.drag_pointer {
				view.continue_drag(float64(moved.Position.X), float64(moved.Position.Y))
				continue
			}
			if !view.dragging || moved.PointerID != view.drag_pointer {
				continue
			}
			delta := moved.Position.Sub(view.drag_position)
			view.drag_distance += math.Hypot(float64(delta.X), float64(delta.Y))
			view.camera.pan(delta)
			view.drag_position = moved.Position

		case pointer.Release, pointer.Cancel:
			if view.is_stroking {
				view.end_stroke(moved.Kind == pointer.Release)
				continue
			}
			if view.outline != nil || view.is_object_dragged {
				view.stop_dragging(moved.Kind == pointer.Release)
				continue
			}
			if view.dragging && moved.Kind == pointer.Release &&
				view.drag_distance <= float64(gtx.Dp(click_distance_dp)) {
				if view.is_click {
					view.on_click(float64(moved.Position.X), float64(moved.Position.Y), moved.Modifiers.Contain(key.ModShift))
				} else if view.is_right_click {
					view.on_right_click(float64(moved.Position.X), float64(moved.Position.Y))
				}
			}
			view.dragging = false
		}
	}
}

// is_swipe is whether scrolling came from two fingers on a touchpad, and should only
// pan. Holding Ctrl, or Cmd on a Mac, always zooms.
func (view *map_view) is_swipe(moved pointer.Event) bool {
	is_zooming := moved.Modifiers.Contain(key.ModCtrl) || moved.Modifiers.Contain(key.ModShortcut)
	return view.is_swiping() && !is_zooming
}

// handle_scroll moves the map for a swipe, and zooms for a wheel.
func (view *map_view) handle_scroll(moved pointer.Event) {
	swipe := moved.Scroll.Mul(-float32(swipe_pixels(view.camera.density)))
	if view.is_swipe(moved) {
		view.camera.pan(swipe)
		return
	}
	// Some wheels can also be pushed sideways.
	view.camera.pan(f32.Pt(swipe.X, 0))
	zoom := view.camera.zoom - float64(moved.Scroll.Y)/scroll_per_zoom_level
	view.camera.zoom_at(zoom, float64(moved.Position.X), float64(moved.Position.Y))
}

// is_busy is whether a mouse button is already being used for something.
func (view *map_view) is_busy() bool {
	return view.dragging || view.is_stroking || view.outline != nil || view.is_object_dragged
}

// stop_dragging ends an outline or the dragging of an object.
func (view *map_view) stop_dragging(is_finished bool) {
	if outline := view.outline; outline != nil {
		view.outline = nil
		if is_finished && view.is_outline_moved {
			view.on_lasso(outline, view.is_adding)
		} else if is_finished {
			view.on_click(float64(view.outline_start.X), float64(view.outline_start.Y), view.is_adding)
		}
	}
	if view.is_object_dragged {
		view.is_object_dragged = false
		view.end_drag(is_finished)
	}
}

// cancel abandons whatever the mouse is doing. It returns false if it was nothing.
func (view *map_view) cancel() bool {
	if !view.is_stroking && view.outline == nil && !view.is_object_dragged {
		return false
	}
	view.end_stroke(false)
	view.stop_dragging(false)
	return true
}

func (view *map_view) handle_double_click(gtx layout.Context, press pointer.Event) {
	distance := press.Position.Sub(view.last_press_position)
	limit := float64(gtx.Dp(double_click_distance))
	is_double := view.can_double_click &&
		press.Time-view.last_press_time <= double_click_time &&
		math.Hypot(float64(distance.X), float64(distance.Y)) <= limit

	view.last_press_time = press.Time
	view.last_press_position = press.Position
	// A third click should begin a new pair, not count as a second double click.
	view.can_double_click = !is_double

	if is_double {
		view.camera.step_zoom(1, float64(press.Position.X), float64(press.Position.Y))
	}
}

// A placed_tile is a tile and where to draw it. The column is not wrapped, so it
// may be outside the world when the map crosses the 180th meridian.
type placed_tile struct {
	key    tile_key
	column int
}

func (view *map_view) tile_zoom() int {
	zoom := int(math.Round(view.camera.zoom))
	return max(0, min(max_tile_zoom, zoom))
}

// visible_tiles lists the tiles in view, with those nearest the center first.
func (view *map_view) visible_tiles() []placed_tile {
	zoom := view.tile_zoom()
	count := 1 << zoom
	first := view.camera.world_from_screen(0, 0)
	last := view.camera.world_from_screen(view.camera.width, view.camera.height)

	left := int(math.Floor(first.x * float64(count)))
	right := int(math.Floor(last.x * float64(count)))
	top := max(0, int(math.Floor(first.y*float64(count))))
	bottom := min(count-1, int(math.Floor(last.y*float64(count))))

	var visible []placed_tile
	for row := top; row <= bottom; row++ {
		for column := left; column <= right; column++ {
			visible = append(visible, placed_tile{
				key:    tile_key{zoom: zoom, x: wrap_tile(column, count), y: row},
				column: column,
			})
		}
	}

	center_x := view.camera.center.x*float64(count) - 0.5
	center_y := view.camera.center.y*float64(count) - 0.5
	distance := func(placed placed_tile) float64 {
		return math.Hypot(float64(placed.column)-center_x, float64(placed.key.y)-center_y)
	}
	sort.SliceStable(visible, func(a int, b int) bool {
		return distance(visible[a]) < distance(visible[b])
	})
	return visible
}

func (view *map_view) draw_tiles(operations *op.Ops) {
	view.tiles.begin_frame()
	visible := view.visible_tiles()

	// The request includes tiles that are already loaded. The store skips them.
	keys := make([]tile_key, len(visible))
	for index, placed := range visible {
		keys[index] = placed.key
		view.draw_tile(operations, placed)
	}
	view.tiles.request(keys)
}

func (view *map_view) draw_tile(operations *op.Ops, placed placed_tile) {
	bounds := view.tile_bounds(placed.key.zoom, placed.column, placed.key.y)

	if loaded, ok := view.tiles.get(placed.key); ok {
		draw_image_part(operations, loaded, f32.Point{}, 1, bounds)
		return
	}

	// Show the matching part of a tile from further out.
	ancestor := placed.key
	for level := 1; level <= max_placeholder_levels && ancestor.zoom > 0; level++ {
		ancestor = ancestor.parent()
		loaded, ok := view.tiles.get(ancestor)
		if !ok {
			continue
		}
		scale := 1 << level
		offset := f32.Point{
			X: float32(placed.key.x%scale) / float32(scale),
			Y: float32(placed.key.y%scale) / float32(scale),
		}
		draw_image_part(operations, loaded, offset, 1/float32(scale), bounds)
		break
	}

	// When zooming out, the four tiles from further in may still be loaded.
	// Draw whichever exist over the top, since they are sharper.
	for index := range 4 {
		column := index % 2
		row := index / 2
		child := tile_key{
			zoom: placed.key.zoom + 1,
			x:    placed.key.x*2 + column,
			y:    placed.key.y*2 + row,
		}
		if loaded, ok := view.tiles.get(child); ok {
			child_bounds := view.tile_bounds(child.zoom, placed.column*2+column, child.y)
			draw_image_part(operations, loaded, f32.Point{}, 1, child_bounds)
		}
	}
}

// tile_bounds is rounded to whole pixels, so that neighboring tiles share exact
// edges and no gaps show between them.
func (view *map_view) tile_bounds(zoom int, column int, row int) image.Rectangle {
	count := float64(int(1) << zoom)
	left, top := view.camera.screen_from_world(world_point{
		x: float64(column) / count,
		y: float64(row) / count,
	})
	right, bottom := view.camera.screen_from_world(world_point{
		x: float64(column+1) / count,
		y: float64(row+1) / count,
	})
	return image.Rect(
		int(math.Round(left)), int(math.Round(top)),
		int(math.Round(right)), int(math.Round(bottom)),
	)
}

// draw_image_part fills bounds with a square part of an image. The offset and
// size of the part are fractions of the whole image.
func draw_image_part(
	operations *op.Ops,
	source paint.ImageOp,
	offset f32.Point,
	fraction float32,
	bounds image.Rectangle,
) {
	if bounds.Empty() {
		return
	}
	source_size := source.Size()
	scale_x := float32(bounds.Dx()) / (float32(source_size.X) * fraction)
	scale_y := float32(bounds.Dy()) / (float32(source_size.Y) * fraction)
	origin := f32.Point{
		X: float32(bounds.Min.X) - offset.X*float32(source_size.X)*scale_x,
		Y: float32(bounds.Min.Y) - offset.Y*float32(source_size.Y)*scale_y,
	}

	defer clip.Rect(bounds).Push(operations).Pop()
	transform := f32.AffineId().Scale(f32.Point{}, f32.Pt(scale_x, scale_y)).Offset(origin)
	defer op.Affine(transform).Push(operations).Pop()
	source.Add(operations)
	paint.PaintOp{}.Add(operations)
}

// map_buttons_bounds is at the top right of the map.
func (view *map_view) map_buttons_bounds(gtx layout.Context) image.Rectangle {
	side := gtx.Dp(map_button_dp)
	margin := gtx.Dp(map_margin_dp)
	right := int(view.camera.width) - margin
	return image.Rect(right-side, margin, right, margin+3*side+2*gtx.Dp(map_button_gap_dp))
}

// layout_map_buttons has the zoom buttons, with When was I here below them.
func (view *map_view) layout_map_buttons(gtx layout.Context) {
	side := gtx.Dp(map_button_dp)
	position := view.map_buttons_bounds(gtx).Min
	button := func(clickable *widget.Clickable, icon *widget.Icon, look button_look) {
		defer op.Offset(position).Push(gtx.Ops).Pop()
		layout_icon_button(gtx, clickable, icon, side, look)
		position.Y += side + gtx.Dp(map_button_gap_dp)
	}
	button(&view.zoom_in_button, view.zoom_in_icon, button_look{})
	button(&view.zoom_out_button, view.zoom_out_icon, button_look{})
	button(&view.search_button, view.search_icon, button_look{
		is_disabled: !view.can_search, is_selected: view.searched_area != nil,
	})
}

// layout_icon_button only uses the parts of the look that aren't about its contents.
func layout_icon_button(
	gtx layout.Context,
	button *widget.Clickable,
	icon *widget.Icon,
	side int,
	look button_look,
) {
	size := image.Pt(side, side)
	gtx.Constraints = layout.Exact(size)
	button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		background, icon_color := theme.background, theme.text
		if look.is_disabled {
			icon_color = theme.text_faded
		} else if button.Hovered() {
			background = theme.hover
		}
		paint.FillShape(gtx.Ops, theme.border, clip.Rect{Max: size}.Op())
		inside := clip.Rect(image.Rect(1, 1, side-1, side-1)).Op()
		paint.FillShape(gtx.Ops, background, inside)
		if look.is_selected {
			paint.FillShape(gtx.Ops, theme.selected, inside)
		}
		if !look.is_disabled {
			pointer.CursorPointer.Add(gtx.Ops)
		}

		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			icon_side := gtx.Dp(map_icon_dp)
			gtx.Constraints = layout.Exact(image.Pt(icon_side, icon_side))
			return icon.Layout(gtx, icon_color)
		})
	})
}

func (view *map_view) layout_attribution(gtx layout.Context) {
	gtx.Constraints.Min = gtx.Constraints.Max
	layout.SE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return view.attribution_button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return view.layout_map_label(gtx, attribution, theme.text)
		})
	})
}

func (view *map_view) layout_problem(gtx layout.Context) {
	problem := view.tiles.current_problem()
	if problem == "" {
		return
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	layout.SW.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// Leave room for the attribution.
		gtx.Constraints.Max.X /= 2
		return view.layout_map_label(gtx, "Couldn't load map tiles: "+problem, theme.problem)
	})
}

// layout_map_label draws text on a translucent background.
func (view *map_view) layout_map_label(
	gtx layout.Context,
	label string,
	value color.NRGBA,
) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	recorder := op.Record(gtx.Ops)
	dimensions := layout.UniformInset(map_text_inset_dp).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return widget.Label{}.Layout(
			gtx,
			view.shaper,
			font.Font{},
			unit.Sp(map_text_size),
			label,
			text_material(gtx.Ops, value),
		)
	})
	contents := recorder.Stop()

	paint.FillShape(gtx.Ops, theme.map_label, clip.Rect{Max: dimensions.Size}.Op())
	contents.Add(gtx.Ops)
	return dimensions
}
