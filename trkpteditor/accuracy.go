package main

import (
	"image"
	"math"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const accuracy_row_dp = 26

// The accuracy of a point is how far away it could really be, in meters, so a smaller
// number is better. Points without one count as infinitely far, and are only shown
// with any_accuracy.
var any_accuracy = math.Inf(1)

// accuracy_steps are the positions of the slider. Most points are very accurate, so
// there are more steps there.
var accuracy_steps = []float64{
	1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 20, 25, 30, 40, 50, 75, 100, any_accuracy,
}

// nearest_accuracy_step returns a position in accuracy_steps.
func nearest_accuracy_step(limit float64) int {
	last := len(accuracy_steps) - 1
	if math.IsInf(limit, 1) {
		return last
	}
	nearest := 0
	for index, step := range accuracy_steps[:last] {
		if math.Abs(step-limit) < math.Abs(accuracy_steps[nearest]-limit) {
			nearest = index
		}
	}
	return nearest
}

func describe_accuracy(limit float64) string {
	if math.IsInf(limit, 1) {
		return "Any accuracy"
	}
	return format_float(limit) + " m or better"
}

// split_by_accuracy separates the points that are accurate enough from the rest. When
// they all are, this returns the same slice.
func split_by_accuracy(points []trkpt, limit float64) (accurate []trkpt, hidden []trkpt) {
	first := 0
	for first < len(points) && points[first].accuracy <= limit {
		first++
	}
	if first == len(points) {
		return points, nil
	}
	accurate = append(make([]trkpt, 0, len(points)), points[:first]...)
	for _, point := range points[first:] {
		if point.accuracy <= limit {
			accurate = append(accurate, point)
		} else {
			hidden = append(hidden, point)
		}
	}
	return accurate, hidden
}

// An absence is when a device went outside the area of "When was I here" between two
// points inside it.
type absence struct {
	// The time and accuracy of the most accurate point outside.
	time     int64
	accuracy float64
}

// filter_accuracy chooses which of the points that were loaded can be shown.
func (view *loaded_view) filter_accuracy(limit float64) {
	view.max_accuracy = limit
	view.tracks, view.inaccurate = nil, nil
	for _, track := range view.all_tracks {
		accurate, hidden := split_by_accuracy(track.points, limit)
		if len(accurate) > 0 {
			track.points = accurate
			view.tracks = append(view.tracks, track)
		}
		if len(hidden) > 0 {
			track.points = hidden
			view.inaccurate = append(view.inaccurate, track)
		}
	}
	if view.area == nil {
		return
	}
	if len(view.tracks) > 0 {
		// This includes erased points, so that they can be restored.
		view.times = times_of_tracks(view.tracks)
	}
	view.absences = make(map[string][]int64)
	for device_id, absences := range view.all_absences {
		for _, value := range absences {
			if value.accuracy <= limit {
				view.absences[device_id] = append(view.absences[device_id], value.time)
			}
		}
	}
}

// set_accuracy changes which points are shown straight away. The database isn't read
// again until finish_accuracy, because the slider could still be moving.
func (gui *editor) set_accuracy(limit float64) {
	if limit == gui.max_accuracy {
		return
	}
	gui.view.cancel()
	gui.max_accuracy = limit
	gui.source.set_max_accuracy(limit)
	if !gui.is_accuracy_changing {
		gui.is_accuracy_changing = true
		// Unticked tracks can disappear and come back while the slider moves.
		gui.accuracy_hidden = gui.found.hidden_spans()
	}
	if gui.current == nil {
		return
	}
	is_every_day_here := gui.is_every_day_here()
	gui.current.filter_accuracy(limit)
	if is_every_day_here {
		gui.times = gui.current.times
	}
	gui.list_tracks(gui.accuracy_hidden)
	gui.refresh_shown()
}

// finish_accuracy is for when the slider has been let go.
func (gui *editor) finish_accuracy() {
	gui.is_accuracy_changing = false
	gui.accuracy_hidden = nil
	if gui.current != nil {
		gui.count_density()
	}
	gui.settings_changed()
}

// count_density counts the points in the whole database again.
func (gui *editor) count_density() {
	gui.density.start(gui.current.path, gui.max_accuracy)
	gui.adjust_density_for_unsaved()
}

// count_inaccurate is how many points would also be showing, if it wasn't for their
// accuracy.
func (gui *editor) count_inaccurate() int {
	count := 0
	for _, track := range gui.current.inaccurate {
		if track.device_index < len(gui.devices) && !gui.devices[track.device_index].is_visible {
			continue
		}
		points := filter_times(track.points, gui.times)
		for index := range points {
			if !gui.edits.is_deleted(&points[index]) {
				count++
			}
		}
	}
	return count
}

// has_accurate is whether any of the points in the range are accurate enough, even if
// they're hidden in another way.
func (gui *editor) has_accurate() bool {
	for _, track := range gui.current.tracks {
		if len(filter_times(track.points, gui.times)) > 0 {
			return true
		}
	}
	return false
}

type accuracy_panel struct {
	// The button on the timeline, and where its middle is on the panel there.
	button   widget.Clickable
	button_x int
	slider   widget.Float
}

// toggle_accuracy_panel opens the slider just above the button, if the timeline is at
// the bottom.
func (gui *editor) toggle_accuracy_panel() {
	panels := gui.panels
	if panels.is_visible(panel_accuracy) {
		panels.hide(panel_accuracy)
		return
	}
	if gui.current == nil {
		return
	}
	state := &panels.panels[panel_accuracy].state
	width, height := float32(panels.size.X)/panels.density, float32(panels.size.Y)/panels.density
	bottom := height - float32(panels.dock_size(&panels.bottom))/panels.density
	middle := float32(gui.accuracy.button_x) / panels.density
	state.X = max(0, min(middle-state.Width/2, width-state.Width))
	state.Y = max(0, bottom-state.Height)
	panels.show(panel_accuracy)
}

// handle_accuracy must be called in every frame, to notice when the slider is let go.
func (gui *editor) handle_accuracy(gtx layout.Context) {
	slider := &gui.accuracy.slider
	last := float64(len(accuracy_steps) - 1)
	if slider.Update(gtx) {
		gui.set_accuracy(accuracy_steps[int(math.Round(float64(slider.Value)*last))])
	}
	if slider.Dragging() {
		return
	}
	slider.Value = float32(float64(nearest_accuracy_step(gui.max_accuracy)) / last)
	if gui.is_accuracy_changing {
		gui.finish_accuracy()
	}
}

func (gui *editor) layout_accuracy_panel(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	padding, row := gtx.Dp(ui_padding_dp), gtx.Dp(accuracy_row_dp)
	// This has a label at each side.
	labels := func(top int, left layout.Widget, right layout.Widget) {
		place(gtx, image.Rect(padding, top, size.X-padding, top+row), func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(
				gtx, layout.Rigid(left), layout.Rigid(right),
			)
		})
	}
	hidden := ""
	if gui.inaccurate_count > 0 {
		hidden = format_points(gui.inaccurate_count) + " hidden"
	}
	labels(0, gui.kit.label_widget(describe_accuracy(gui.max_accuracy), theme.text), gui.kit.label_widget(hidden, theme.text_faded))
	place(gtx, image.Rect(0, row, size.X, 2*row), func(gtx layout.Context) layout.Dimensions {
		return material.Slider(gui.kit.style, &gui.accuracy.slider).Layout(gtx)
	})
	labels(
		2*row, gui.kit.small_label_widget("Only the most accurate", theme.text_faded),
		gui.kit.small_label_widget("Every point", theme.text_faded),
	)
	return layout.Dimensions{Size: size}
}
