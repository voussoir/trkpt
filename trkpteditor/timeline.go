package main

import (
	"image"
	"math"
	"sort"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

const (
	timeline_axis_dp = 18
	// Rows are at least this high, and share any more space that there is.
	timeline_row_dp = 26
	// The part with the names and buttons of the devices.
	timeline_name_dp          = 200
	timeline_narrow_name_dp   = 120
	timeline_narrow_dp        = 480
	timeline_field_dp         = 150
	timeline_label_dp         = 78
	timeline_header_dp        = 760
	timeline_narrow_header_dp = 420
	// How close the mouse must be to an end of the range to drag it.
	timeline_grab_dp  = 7
	double_click_time = 400 * time.Millisecond

	minute_milliseconds = 60 * 1000
	hour_milliseconds   = 60 * minute_milliseconds
	day_milliseconds    = 24 * hour_milliseconds

	timeline_shortest = 10 * minute_milliseconds

	// A bucket with one point every second is drawn at full height.
	timeline_full_count = density_bucket / 1000

	// Gio redraws many short paths much faster than one long one.
	bars_per_path = 50

	time_field_format = "2006-01-02 15:04:05"
)

type timeline_drag int

const (
	drag_nothing timeline_drag = iota
	drag_start
	drag_end
	drag_range
	drag_window
	// Pressed outside the range, but not moved far enough to begin a new one.
	drag_new_pending
	drag_new
)

// A timeline shows when there are points, and which range of times is showing on
// the map.
type timeline struct {
	// The times at the left and right edges.
	window time_range

	mode        timeline_drag
	pointer     pointer.ID
	drag_from   float32
	drag_times  time_range
	drag_window time_range
	// Whether this drag has changed the range yet.
	has_changed bool
	last_press  time.Duration
	has_pressed bool
	// Where the mouse is, while it is over the graph.
	cursor_x     float32
	has_cursor   bool
	graph_width  int
	graph_height int
	// Where the graph is in the panel.
	graph_left int
	row_height int
	rows       scroll_list

	// Where the boxes for typing times are in the header.
	boxes       image.Rectangle
	start_field time_field
	end_field   time_field

	// The bars are kept between frames.
	operations op.Ops
	bars       op.CallOp
	bars_key   timeline_bars_key
}

type timeline_bars_key struct {
	window   time_range
	version  int
	size     image.Point
	row      int
	devices  string
	is_dark  bool
	is_valid bool
}

// A time_field shows one end of the range as text that can be edited.
type time_field struct {
	editor      widget.Editor
	shown       string
	has_problem bool
}

// graph_time converts a position on the graph into a time.
func (line *timeline) graph_time(x float32) int64 {
	fraction := float64(x) / float64(max(1, line.graph_width))
	return line.window.start + int64(fraction*float64(line.window.end-line.window.start))
}

func (line *timeline) graph_x(moment int64) float64 {
	return float64(moment-line.window.start) / float64(line.window.end-line.window.start) * float64(line.graph_width)
}

// show moves the window so that a range fits inside it, with some space around.
func (line *timeline) show(times time_range) {
	length := max(times.end-times.start, timeline_shortest)
	margin := length / 20
	middle := (times.start + times.end) / 2
	line.window = time_range{start: middle - length/2 - margin, end: middle + length/2 + margin}
}

// zoom keeps the time under the mouse still.
func (line *timeline) zoom(x float32, factor float64, longest int64) {
	anchor := line.graph_time(x)
	length := float64(line.window.end - line.window.start)
	new_length := math.Max(timeline_shortest, math.Min(float64(longest), length*factor))
	start := float64(anchor) - float64(anchor-line.window.start)*new_length/length
	line.window = time_range{start: int64(start), end: int64(start + new_length)}
}

func (line *timeline) scroll(milliseconds int64) {
	line.window.start += milliseconds
	line.window.end += milliseconds
}

// timeline_counts returns nothing for a hidden device, which leaves its row empty.
func (gui *editor) timeline_counts(snapshot density_snapshot, device *device_layer) []density_count {
	if !device.is_visible {
		return nil
	}
	return snapshot.counts_of(device.device_id)
}

func (gui *editor) handle_timeline(gtx layout.Context) {
	line := &gui.timeline
	for {
		received, ok := gtx.Event(pointer.Filter{
			Target: line,
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll |
				pointer.Move | pointer.Enter | pointer.Leave,
			ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		})
		if !ok {
			return
		}
		moved, ok := received.(pointer.Event)
		if !ok {
			continue
		}
		switch moved.Kind {
		case pointer.Enter, pointer.Move, pointer.Drag:
			line.cursor_x = moved.Position.X
			line.has_cursor = true
		case pointer.Leave:
			line.has_cursor = false
		}
		if gui.current == nil {
			continue
		}
		switch moved.Kind {
		case pointer.Scroll:
			// There is nothing for a swipe to pan to above or below.
			if !gui.view.is_swipe(moved) {
				line.zoom(moved.Position.X, math.Exp2(float64(moved.Scroll.Y)/scroll_per_zoom_level), gui.longest_window())
			}
			milliseconds_per_pixel := float64(line.window.end-line.window.start) / float64(max(1, line.graph_width))
			line.scroll(int64(float64(moved.Scroll.X) * milliseconds_per_pixel))

		case pointer.Press:
			if line.mode != drag_nothing {
				continue
			}
			switch moved.Buttons {
			case pointer.ButtonPrimary:
				if line.has_pressed && moved.Time-line.last_press < double_click_time {
					line.show(gui.times)
					line.has_pressed = false
					continue
				}
				line.last_press = moved.Time
				line.has_pressed = true
				line.mode = gui.timeline_target(gtx, moved.Position)
			case pointer.ButtonSecondary, pointer.ButtonTertiary:
				// As on the map, these always move the view.
				line.has_pressed = false
				line.mode = drag_window
			default:
				// More than one button at once.
				continue
			}
			line.pointer = moved.PointerID
			line.drag_from = moved.Position.X
			line.drag_times = gui.times
			line.has_changed = false
			line.drag_window = line.window

		case pointer.Drag:
			if moved.PointerID == line.pointer {
				distance := math.Abs(float64(moved.Position.X - line.drag_from))
				if line.mode == drag_new_pending && distance > float64(gtx.Dp(click_distance_dp)) {
					line.mode = drag_new
				}
				gui.drag_timeline(moved.Position.X)
			}

		case pointer.Release, pointer.Cancel:
			line.mode = drag_nothing
		}
	}
}

// longest_window is a little more than all of the times that have points.
func (gui *editor) longest_window() int64 {
	times, ok := gui.density.snapshot().times(gui.hidden_devices())
	if !ok {
		times = gui.times
	}
	length := max(times.end-times.start, gui.times.end-gui.times.start, day_milliseconds)
	return length + length/5
}

// timeline_target decides what a drag will do, from where it begins.
func (gui *editor) timeline_target(gtx layout.Context, position f32.Point) timeline_drag {
	line := &gui.timeline
	grab := float64(gtx.Dp(timeline_grab_dp))
	from_start := math.Abs(float64(position.X) - line.graph_x(gui.times.start))
	from_end := math.Abs(float64(position.X) - line.graph_x(gui.times.end))
	switch {
	case from_start <= grab && from_start <= from_end:
		return drag_start
	case from_end <= grab:
		return drag_end
	case gui.times.contains(line.graph_time(position.X)):
		return drag_range
	}
	return drag_new_pending
}

func (gui *editor) drag_timeline(x float32) {
	line := &gui.timeline
	milliseconds_per_pixel := float64(line.window.end-line.window.start) / float64(max(1, line.graph_width))
	distance := int64(float64(x-line.drag_from) * milliseconds_per_pixel)

	// Whole minutes are easier to read, but not when they are far apart.
	step := int64(minute_milliseconds)
	if milliseconds_per_pixel < 1000 {
		step = 1000
	}
	snap := func(moment int64) int64 {
		return int64(math.Round(float64(moment)/float64(step))) * step
	}

	times := line.drag_times
	switch line.mode {
	case drag_start:
		times.start = min(snap(times.start+distance), times.end-step)
	case drag_end:
		times.end = max(snap(times.end+distance), times.start+step)
	case drag_range:
		distance = snap(distance)
		times.start += distance
		times.end += distance
	case drag_new:
		// It can be dragged in either direction from where it began.
		first, last := snap(line.graph_time(line.drag_from)), snap(line.graph_time(x))
		times.start = min(first, last)
		times.end = max(first, last, times.start+step)
	case drag_window:
		line.window = time_range{start: line.drag_window.start - distance, end: line.drag_window.end - distance}
		return
	default:
		return
	}
	if times != gui.times {
		// The whole drag is one step to go back from.
		if !line.has_changed {
			line.has_changed = true
			gui.remember()
		}
		gui.show_times(times, map_stays)
	}
}

func (gui *editor) layout_timeline_panel(gtx layout.Context) layout.Dimensions {
	gui.handle_timeline(gtx)
	size := gtx.Constraints.Max
	if gui.current == nil || len(gui.devices) == 0 {
		return layout.Dimensions{Size: size}
	}

	line := &gui.timeline
	names := timeline_name_dp
	if size.X < gtx.Dp(timeline_narrow_dp) {
		names = timeline_narrow_name_dp
	}
	line.graph_left = min(gtx.Dp(unit.Dp(names)), size.X/2)
	rows_height := size.Y - gtx.Dp(timeline_axis_dp)
	line.row_height = max(gtx.Dp(timeline_row_dp), rows_height/len(gui.devices))

	gui.handle_devices(gtx)
	place(gtx, image.Rect(0, 0, line.graph_left, rows_height), func(gtx layout.Context) layout.Dimensions {
		return line.rows.layout(gtx, len(gui.devices), func(gtx layout.Context, index int) layout.Dimensions {
			return gui.layout_device_row(gtx, gui.devices[index], index, line.row_height)
		})
	})
	place(gtx, image.Rect(line.graph_left, 0, size.X, size.Y), func(gtx layout.Context) layout.Dimensions {
		gui.draw_timeline(gtx, rows_height)
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	return layout.Dimensions{Size: size}
}

// layout_timeline_header has the range of times in the middle of the panel, with the
// accuracy filter before it, and the time zone at the right.
func (gui *editor) layout_timeline_header(gtx layout.Context) layout.Dimensions {
	gui.handle_time_fields(gtx)
	for gui.zone_button.Clicked(gtx) {
		if gui.panels.is_visible(panel_time_zone) {
			gui.panels.hide(panel_time_zone)
		} else {
			gui.show_time_zones()
		}
	}
	for gui.accuracy.button.Clicked(gtx) {
		gui.toggle_accuracy_panel()
	}
	size := gtx.Constraints.Max
	if gui.current == nil {
		return layout.Dimensions{Size: size}
	}
	is_narrow := size.X < gtx.Dp(timeline_narrow_header_dp)
	field := func(value *time_field) layout.FlexChild {
		contents := func(gtx layout.Context) layout.Dimensions {
			width := gtx.Dp(timeline_field_dp)
			if is_narrow {
				width = gtx.Constraints.Max.X
			}
			gtx.Constraints = layout.Exact(image.Pt(width, size.Y-2*gtx.Dp(2)))
			return gui.kit.text_field(gtx, &value.editor, time_field_format, value.has_problem)
		}
		if is_narrow {
			return layout.Flexed(1, contents)
		}
		return layout.Rigid(contents)
	}
	children := []layout.FlexChild{
		field(&gui.timeline.start_field),
		layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
		layout.Rigid(gui.kit.label_widget("to", theme.text)),
		layout.Rigid(layout.Spacer{Width: ui_gap_dp}.Layout),
		field(&gui.timeline.end_field),
	}
	fields := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	}
	gap := gtx.Dp(ui_gap_dp)
	if is_narrow {
		place(gtx, image.Rect(gap, 0, size.X-gap, size.Y), fields)
		return layout.Dimensions{Size: size}
	}

	// These are measured first, to find out where they go.
	measure := func(contents layout.Widget) (op.CallOp, int) {
		recorder := op.Record(gtx.Ops)
		gtx := gtx
		gtx.Constraints.Min = image.Pt(0, size.Y)
		dimensions := contents(gtx)
		return recorder.Stop(), dimensions.Size.X
	}
	draw := func(contents op.CallOp, x int) {
		defer op.Offset(image.Pt(x, 0)).Push(gtx.Ops).Pop()
		contents.Add(gtx.Ops)
	}
	zone, zone_width := measure(func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.zone_button, button_look{label: describe_zone(gui.location, gui.times.start)})
	})
	zone_x := size.X - gap - zone_width
	draw(zone, zone_x)
	boxes, boxes_width := measure(fields)
	accuracy, accuracy_width := measure(func(gtx layout.Context) layout.Dimensions {
		return gui.kit.button(gtx, &gui.accuracy.button, button_look{label: describe_accuracy(gui.max_accuracy)})
	})
	middle := gui.panels.panels[panel_timeline].header_middle
	boxes_x := max(gap, min(middle-boxes_width/2, zone_x-gap-boxes_width))
	// Where the part at the left of the boxes ends.
	left_end := boxes_x - gap
	if smallest := 2*gap + accuracy_width; smallest <= zone_x-gap-boxes_width {
		boxes_x = max(boxes_x, smallest)
		left_end = boxes_x - gap - accuracy_width
		draw(accuracy, left_end)
		gui.accuracy.button_x = left_end + accuracy_width/2 + size.X/2 - middle
		left_end -= gap
	}
	draw(boxes, boxes_x)
	gui.timeline.boxes = image.Rect(boxes_x, 0, boxes_x+boxes_width, size.Y)

	message, message_color := gui.time_field_problem(), theme.problem
	if message == "" && gui.inaccurate_count > 0 {
		message, message_color = format_count(gui.inaccurate_count)+" hidden", theme.text_faded
	}
	place(gtx, image.Rect(gap, 0, left_end, size.Y), func(gtx layout.Context) layout.Dimensions {
		return layout.E.Layout(gtx, gui.kit.label_widget(message, message_color))
	})
	return layout.Dimensions{Size: size}
}

func (gui *editor) time_field_problem() string {
	line := &gui.timeline
	if !line.start_field.has_problem && !line.end_field.has_problem {
		return ""
	}
	for _, field := range []*time_field{&line.start_field, &line.end_field} {
		if _, ok := parse_time(field.editor.Text(), gui.location); !ok {
			return "Use a time like 2026-12-31 14:30."
		}
	}
	return "The start must be before the end."
}

func (gui *editor) handle_time_fields(gtx layout.Context) {
	line := &gui.timeline
	for _, field := range []*time_field{&line.start_field, &line.end_field} {
		field.editor.SingleLine = true
		field.editor.Submit = true
		submitted := false
		for {
			received, ok := field.editor.Update(gtx)
			if !ok {
				break
			}
			switch received.(type) {
			case widget.SubmitEvent:
				submitted = true
			case widget.ChangeEvent:
				field.has_problem = false
			}
		}
		for {
			received, ok := gtx.Event(key.Filter{Focus: &field.editor, Name: key.NameEscape})
			if !ok {
				break
			}
			if pressed, ok := received.(key.Event); ok && pressed.State == key.Press {
				field.shown = ""
				gtx.Execute(key.FocusCmd{})
			}
		}
		if submitted {
			gui.submit_time_fields()
		}
	}
	gui.refresh_time_field(gtx, &line.start_field, gui.times.start)
	gui.refresh_time_field(gtx, &line.end_field, gui.times.end)
}

// refresh_time_field updates the text when the range has changed elsewhere, such
// as by dragging the timeline.
func (gui *editor) refresh_time_field(gtx layout.Context, field *time_field, moment int64) {
	text := time.UnixMilli(moment).In(gui.location).Format(time_field_format)
	if text != field.shown {
		field.shown = text
		field.has_problem = false
		field.editor.SetText(text)
	}
}

func (gui *editor) submit_time_fields() {
	line := &gui.timeline
	times := gui.times
	valid := true
	read := func(field *time_field, moment *int64) {
		// Text that wasn't changed keeps its milliseconds, which aren't shown.
		if field.editor.Text() == field.shown {
			return
		}
		parsed, ok := parse_time(field.editor.Text(), gui.location)
		if !ok {
			field.has_problem = true
			valid = false
			return
		}
		*moment = parsed
	}
	read(&line.start_field, &times.start)
	read(&line.end_field, &times.end)
	if valid && times.end <= times.start {
		line.start_field.has_problem = true
		line.end_field.has_problem = true
		valid = false
	}
	if valid && times != gui.times {
		gui.remember()
		gui.show_times(times, map_fits_if_empty)
		line.show(times)
	}
}

// parse_time accepts a date with or without a time and seconds.
func parse_time(text string, location *time.Location) (int64, bool) {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "T", " ")), " ")
	for _, format := range []string{"2006-1-2 15:4:5", "2006-1-2 15:4", "2006-1-2"} {
		parsed, err := time.ParseInLocation(format, text, location)
		if err == nil {
			return parsed.UnixMilli(), true
		}
	}
	return 0, false
}

func (gui *editor) draw_timeline(gtx layout.Context, rows_height int) {
	line := &gui.timeline
	size := gtx.Constraints.Max
	line.graph_width = size.X
	line.graph_height = rows_height
	if line.window.end <= line.window.start {
		line.show(gui.times)
	}

	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, line)
	area.Pop()

	gui.draw_ticks(gtx)
	start := int(math.Round(math.Max(-1e6, math.Min(1e6, line.graph_x(gui.times.start)))))
	end := int(math.Round(math.Max(-1e6, math.Min(1e6, line.graph_x(gui.times.end)))))
	fill(gtx, image.Rect(start, 0, max(end, start+1), line.graph_height), theme.timeline_shade)

	gui.prepare_bars(gtx)
	// The bars scroll along with the names.
	scrolled := line.rows.Position.First*line.row_height + line.rows.Position.Offset
	visible := clip.Rect{Max: image.Pt(size.X, rows_height)}.Push(gtx.Ops)
	offset := op.Offset(image.Pt(0, -scrolled)).Push(gtx.Ops)
	line.bars.Add(gtx.Ops)
	offset.Pop()
	visible.Pop()

	width := max(2, gtx.Dp(2))
	grab := gtx.Dp(timeline_grab_dp)
	for _, x := range []int{start, end} {
		fill(gtx, image.Rect(x-width/2, 0, x-width/2+width, line.graph_height), theme.accent)
		// The cursor shows that it can be dragged. The events still go to the
		// whole graph.
		pass := pointer.PassOp{}.Push(gtx.Ops)
		handle := clip.Rect(image.Rect(x-grab, 0, x+grab, line.graph_height)).Push(gtx.Ops)
		pointer.CursorColResize.Add(gtx.Ops)
		handle.Pop()
		pass.Pop()
	}
}

// prepare_bars draws how many points each device has at each time.
func (gui *editor) prepare_bars(gtx layout.Context) {
	line := &gui.timeline
	snapshot := gui.density.snapshot()
	key := timeline_bars_key{
		window:   line.window,
		version:  snapshot.version,
		size:     gtx.Constraints.Max,
		row:      line.row_height,
		devices:  gui.device_visibility(),
		is_dark:  theme.is_dark,
		is_valid: true,
	}
	if line.bars_key == key {
		return
	}
	line.bars_key = key
	line.operations.Reset()
	recorder := op.Record(&line.operations)
	for row, device := range gui.devices {
		bottom := line.row_height * (row + 1)
		height := line.row_height - gtx.Dp(3)
		heights := line.bar_heights(gui.timeline_counts(snapshot, device), height)
		draw_bars(&line.operations, heights, bottom, func(shape clip.Op) {
			paint.FillShape(&line.operations, device_color(row), shape)
		})
	}
	line.bars = recorder.Stop()
}

// bar_heights returns a height in pixels for each column of the graph. Where one
// column covers several buckets, it shows the fullest one, so that short trips
// can still be seen when looking at years.
func (line *timeline) bar_heights(counts []density_count, height int) []int {
	heights := make([]int, line.graph_width)
	first := sort.Search(len(counts), func(index int) bool {
		return (counts[index].number+1)*density_bucket > line.window.start
	})
	for _, count := range counts[first:] {
		moment := count.number * density_bucket
		if moment >= line.window.end {
			break
		}
		left := max(0, int(math.Floor(line.graph_x(moment))))
		right := min(line.graph_width, max(left+1, int(math.Floor(line.graph_x(moment+density_bucket)))))
		// A square root makes small numbers visible next to large ones.
		fraction := math.Min(1, math.Sqrt(float64(count.count)/timeline_full_count))
		value := max(1, int(math.Round(fraction*float64(height))))
		for column := left; column < right; column++ {
			heights[column] = max(heights[column], value)
		}
	}
	return heights
}

// draw_bars joins neighboring columns of the same height into one rectangle.
func draw_bars(operations *op.Ops, heights []int, bottom int, finish func(clip.Op)) {
	var path clip.Path
	count := 0
	flush := func() {
		if count > 0 {
			finish(clip.Outline{Path: path.End()}.Op())
			count = 0
		}
	}
	for start := 0; start < len(heights); {
		end := start + 1
		for end < len(heights) && heights[end] == heights[start] {
			end++
		}
		if heights[start] > 0 {
			if count == 0 {
				path = clip.Path{}
				path.Begin(operations)
			}
			left, right := float32(start), float32(end)
			top, base := float32(bottom-heights[start]), float32(bottom)
			path.MoveTo(f32.Pt(left, top))
			path.LineTo(f32.Pt(right, top))
			path.LineTo(f32.Pt(right, base))
			path.LineTo(f32.Pt(left, base))
			path.Close()
			count++
			if count == bars_per_path {
				flush()
			}
		}
		start = end
	}
	flush()
}

// A tick_step is how far apart the labels under the timeline are.
type tick_step struct {
	length int64
	format string
	next   func(time.Time) time.Time
}

func minute_step(minutes int) tick_step {
	return tick_step{
		length: int64(minutes) * minute_milliseconds,
		format: "15:04",
		next: func(moment time.Time) time.Time {
			// Counting from midnight keeps the labels on round times, even on
			// days when the clocks change.
			passed := moment.Hour()*60 + moment.Minute()
			return time.Date(
				moment.Year(), moment.Month(), moment.Day(),
				0, (passed/minutes+1)*minutes, 0, 0, moment.Location(),
			)
		},
	}
}

func date_step(years int, months int, days int, length int64, format string) tick_step {
	return tick_step{
		length: length,
		format: format,
		next: func(moment time.Time) time.Time {
			return time.Date(
				moment.Year()+years, moment.Month()+time.Month(months), moment.Day()+days,
				0, 0, 0, 0, moment.Location(),
			)
		},
	}
}

var tick_steps = []tick_step{
	minute_step(1),
	minute_step(5),
	minute_step(15),
	minute_step(60),
	minute_step(180),
	minute_step(360),
	date_step(0, 0, 1, day_milliseconds, "2 Jan"),
	date_step(0, 0, 7, 7*day_milliseconds, "2 Jan"),
	date_step(0, 1, 0, 30*day_milliseconds, "Jan 2006"),
	date_step(0, 3, 0, 91*day_milliseconds, "Jan 2006"),
	date_step(1, 0, 0, 365*day_milliseconds, "2006"),
	date_step(5, 0, 0, 5*365*day_milliseconds, "2006"),
}

// timeline_ticks returns the times to label, with at least the given number of
// milliseconds between them.
func timeline_ticks(window time_range, shortest int64, location *time.Location) ([]time.Time, tick_step) {
	step := tick_steps[len(tick_steps)-1]
	for _, candidate := range tick_steps {
		if candidate.length >= shortest {
			step = candidate
			break
		}
	}

	moment := time.UnixMilli(window.start).In(location)
	// Begin on a round date, so that the labels stay put while scrolling.
	switch {
	case step.length >= 365*day_milliseconds:
		years := int(step.length / (365 * day_milliseconds))
		moment = time.Date(moment.Year()/years*years, 1, 1, 0, 0, 0, 0, location)
	case step.length >= 30*day_milliseconds:
		months := int(step.length / (30 * day_milliseconds))
		moment = time.Date(moment.Year(), (moment.Month()-1)/time.Month(months)*time.Month(months)+1, 1, 0, 0, 0, 0, location)
	case step.length >= 7*day_milliseconds:
		moment = time.Date(moment.Year(), moment.Month(), moment.Day()-int(moment.Weekday()+6)%7, 0, 0, 0, 0, location)
	case step.length >= day_milliseconds:
		moment = time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, location)
	default:
		moment = step.next(moment)
	}

	var ticks []time.Time
	for moment.UnixMilli() < window.end && len(ticks) < 200 {
		if moment.UnixMilli() >= window.start {
			ticks = append(ticks, moment)
		}
		following := step.next(moment)
		if !following.After(moment) {
			// When the clocks go back, a round time can come around again.
			following = moment.Add(time.Duration(step.length) * time.Millisecond)
		}
		moment = following
	}
	return ticks, step
}

func (gui *editor) draw_ticks(gtx layout.Context) {
	line := &gui.timeline
	milliseconds_per_pixel := float64(line.window.end-line.window.start) / float64(max(1, line.graph_width))
	shortest := int64(float64(gtx.Dp(timeline_label_dp)) * milliseconds_per_pixel)
	ticks, step := timeline_ticks(line.window, shortest, gui.location)
	width := one_dp(gtx)
	for _, tick := range ticks {
		x := int(math.Round(line.graph_x(tick.UnixMilli())))
		fill(gtx, image.Rect(x, 0, x+width, line.graph_height+gtx.Dp(3)), theme.border)

		format := step.format
		if step.length < day_milliseconds && tick.Hour() == 0 && tick.Minute() == 0 {
			// Midnight is where the date changes.
			format = "2 Jan"
		}
		at := op.Offset(image.Pt(x+gtx.Dp(3), line.graph_height+gtx.Dp(1))).Push(gtx.Ops)
		label_gtx := gtx
		label_gtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max}
		gui.kit.sized_label(label_gtx, tick.Format(format), theme.text_faded, 11, 1)
		at.Pop()
	}
}
