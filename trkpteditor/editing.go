package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const (
	tool_panel_width_dp  = 250
	tool_panel_height_dp = 64
)

// A stroke is being drawn with the eraser or the restore brush.
type stroke struct {
	deleted bool
	touched map[int64]bool
	points  []trkpt
}

type editing_controls struct {
	select_button  widget.Clickable
	eraser_button  widget.Clickable
	restore_button widget.Clickable
	lasso_button   widget.Clickable
	back_button    widget.Clickable
	undo_button    widget.Clickable
	redo_button    widget.Clickable
	save_button    widget.Clickable
	size_slider    widget.Float
	blocker        int
}

// A prompt is a question for the user. Its message can be answered with yes or
// no. If no is empty, the only other choice is to cancel.
type prompt struct {
	message string
	yes     string
	no      string
}

type prompt_answer int

const (
	answer_cancel prompt_answer = iota
	answer_yes
	answer_no
)

func (gui *editor) set_tool(tool map_tool) {
	gui.view.cancel()
	gui.view.tool = tool
	if !gui.view.shows_erased() && gui.selection.count(true) > 0 {
		gui.refresh_selection()
	}
	// The tracks that are completely erased are only listed for restoring.
	gui.update_track_rows()
}

func (gui *editor) continue_stroke(from world_point, to world_point, radius float64) {
	view := gui.view
	if gui.stroke == nil {
		gui.stroke = &stroke{deleted: view.tool == tool_eraser, touched: make(map[int64]bool)}
	}
	current := gui.stroke
	before := len(current.points)
	layer := view.tracks
	if !current.deleted {
		layer = gui.erased_tracks
	}
	layer.visit_brush(from, to, radius, func(source *device_track, index int, position world_point) {
		point := source.points[index]
		if current.touched[point.id] || gui.devices[source.device_index].is_locked {
			return
		}
		current.touched[point.id] = true
		current.points = append(current.points, point)
		if !current.deleted {
			view.touched.add(dot{position: position, device_index: source.device_index})
		}
	})
	if current.deleted && len(current.points) > before {
		view.tracks.preview_erase(current.touched)
		view.chosen.preview_erase(current.touched)
	}
}

func (gui *editor) end_stroke(is_finished bool) {
	current := gui.stroke
	gui.stroke = nil
	gui.view.touched.set(nil)
	gui.view.tracks.clear_preview_erase()
	gui.view.chosen.clear_preview_erase()
	if !is_finished || current == nil || len(current.points) == 0 {
		return
	}
	gui.make_edit(set_deleted(current.points, current.deleted))
}

func (gui *editor) make_edit(step edit_step) {
	if step.is_empty() {
		return
	}
	gui.edits.add(step)
	gui.after_edit(step)
}

// after_edit updates everything that depends on what was edited.
func (gui *editor) after_edit(step edit_step) {
	var erased, restored []trkpt
	for _, edit := range step.points {
		was_deleted, is_deleted := edit.before.deleted != 0, edit.after.deleted != 0
		switch {
		case !was_deleted && is_deleted:
			erased = append(erased, edit.after)
		case was_deleted && !is_deleted:
			restored = append(restored, edit.after)
		}
	}
	gui.density.adjust(erased, -1)
	gui.density.adjust(restored, 1)
	gui.problem = ""
	if len(step.homes) > 0 {
		gui.refresh_homepoints()
	}
	if len(step.points) > 0 {
		gui.count_tracks()
		gui.refresh_shown()
	}
	gui.update_title()
}

func (gui *editor) undo() {
	gui.view.cancel()
	if step, ok := gui.edits.undo(); ok {
		gui.after_edit(step)
	}
}

func (gui *editor) redo() {
	gui.view.cancel()
	if step, ok := gui.edits.redo(); ok {
		gui.after_edit(step)
	}
}

func (gui *editor) count_tracks() {
	panel := &gui.found
	if gui.current == nil {
		return
	}
	for index := range panel.tracks {
		value := &panel.tracks[index]
		points := gui.current.tracks[value.track].points[value.first:value.last]
		value.count = 0
		for position := range points {
			if !gui.edits.is_deleted(&points[position]) {
				value.count++
			}
		}
		for _, point := range gui.edits.added_points(value.device_id) {
			if point.deleted == 0 && value.contains(point.time) && !has_time(points, point.time) {
				value.count++
			}
		}
	}
}

func (gui *editor) has_unsaved() bool {
	return gui.edits.unsaved_count() > 0
}

func (gui *editor) update_title() {
	if gui.current == nil {
		return
	}
	title := filepath.Base(gui.current.path)
	if gui.has_unsaved() {
		title += "*"
	}
	gui.set_title(title + " - " + program_name)
}

// save writes the unsaved changes in the background. The function is called
// afterwards, unless something went wrong.
func (gui *editor) save(skip_conflicts bool, afterwards func()) {
	gui.view.cancel()
	gui.submit_home_form()
	if gui.is_saving || gui.current == nil {
		return
	}
	if !gui.has_unsaved() {
		afterwards()
		return
	}
	gui.problem = ""
	gui.notice = ""
	gui.is_saving = true
	path := gui.current.path
	changes := gui.edits.unsaved()
	gui.run_in_background(func() func() {
		result := save_changes(path, changes, skip_conflicts)
		return func() { gui.finish_save(result, changes.count(), skip_conflicts, afterwards) }
	})
}

func (gui *editor) finish_save(result save_result, total int, skip_conflicts bool, afterwards func()) {
	gui.is_saving = false
	waiting := gui.after_save
	gui.after_save = nil
	var unfinished *unfinished_save
	if errors.As(result.err, &unfinished) {
		gui.offer_repair(unfinished, func() { gui.save(skip_conflicts, afterwards) })
		return
	}
	if result.err != nil {
		gui.problem = result.err.Error()
		return
	}

	if result.conflicts.count() > 0 && result.written.count() == 0 && result.fingerprint == (file_fingerprint{}) {
		// Nothing has been written.
		remaining := total - result.conflicts.count()
		if remaining == 0 {
			gui.problem = fmt.Sprintf(
				"Nothing was saved, because %s changed in the database since you opened it.",
				describe_conflicts(result.conflicts),
			)
			return
		}
		gui.ask(prompt{
			message: fmt.Sprintf(
				"%s changed in the database since you opened it, so edits to them can't be saved. "+
					"Do you want to save the other %s?",
				describe_conflicts(result.conflicts), format_changes(remaining),
			),
			yes: "Save the others",
		}, func(answer prompt_answer) {
			if answer == answer_yes {
				gui.save(true, afterwards)
			}
		})
		return
	}

	// If the counts are still being read, some are from before saving and some
	// are from after, so begin again.
	was_counting := gui.density.snapshot().loading
	if was_counting {
		gui.density.start(gui.current.path, gui.max_accuracy)
	}
	gui.edits.mark_saved(result.written, result.new_points)
	for _, point := range result.new_points {
		if is_erased, ok := gui.selection.points[point.old_id]; ok {
			delete(gui.selection.points, point.old_id)
			gui.selection.points[point.id] = is_erased
		}
	}
	gui.edits.forget(result.conflicts)
	gui.fingerprint = result.fingerprint
	if result.conflicts.count() > 0 {
		gui.reload()
	}
	if was_counting {
		gui.adjust_density_for_unsaved()
	}
	gui.count_tracks()
	gui.refresh_homepoints()
	gui.refresh_shown()
	gui.update_title()
	gui.notice = "Saved " + format_changes(result.written.count())
	afterwards()
	if waiting != nil {
		waiting()
	}
}

// adjust_density_for_unsaved is for after the points in the database have been
// counted again.
func (gui *editor) adjust_density_for_unsaved() {
	for _, change := range gui.edits.unsaved().points {
		was_deleted := change.was == nil || change.was.deleted != 0
		switch is_deleted := change.now.deleted != 0; {
		case was_deleted && !is_deleted:
			gui.density.adjust([]trkpt{change.now}, 1)
		case !was_deleted && is_deleted:
			gui.density.adjust([]trkpt{change.now}, -1)
		}
	}
}

func format_changes(count int) string {
	if count == 1 {
		return "1 change"
	}
	return format_count(count) + " changes"
}

// describe_conflicts is the beginning of a sentence, such as "2 points were".
func describe_conflicts(conflicts change_set) string {
	var parts []string
	if count := len(conflicts.points); count > 0 {
		parts = append(parts, format_points(count))
	}
	if count := len(conflicts.homes); count == 1 {
		parts = append(parts, "1 homepoint")
	} else if count > 1 {
		parts = append(parts, format_count(count)+" homepoints")
	}
	verb := " were"
	if conflicts.count() == 1 {
		verb = " was"
	}
	return strings.Join(parts, " and ") + verb
}

// confirm_unsaved asks about unsaved changes before doing something that would
// lose them. If the user cancels, nothing else happens.
func (gui *editor) confirm_unsaved(proceed func()) {
	if gui.is_saving {
		gui.after_save = func() { gui.confirm_unsaved(proceed) }
		return
	}
	if !gui.has_unsaved() {
		proceed()
		return
	}
	gui.ask(prompt{
		message: fmt.Sprintf(
			"There are %s to %s that haven't been saved. Do you want to save them?",
			format_changes(gui.edits.unsaved_count()), filepath.Base(gui.current.path),
		),
		yes: "Save",
		no:  "Don't save",
	}, func(answer prompt_answer) {
		switch answer {
		case answer_yes:
			gui.save(false, proceed)
		case answer_no:
			proceed()
		}
	})
}

// request_quit closes the window, after asking about unsaved changes.
func (gui *editor) request_quit() {
	gui.confirm_unsaved(func() {
		gui.can_close = true
		gui.quit()
	})
}

// find_typing_field returns the text field that is being typed in, or nil.
func (gui *editor) find_typing_field(gtx layout.Context) *widget.Editor {
	for _, field := range []*widget.Editor{
		&gui.zones.filter, &gui.home_form.name, &gui.home_form.radius,
		&gui.timeline.start_field.editor, &gui.timeline.end_field.editor,
	} {
		if gtx.Focused(field) {
			return field
		}
	}
	return nil
}

// is_typing is whether letters should go to a text field instead of choosing
// tools.
func (gui *editor) is_typing(gtx layout.Context) bool {
	return gui.find_typing_field(gtx) != nil
}

func (gui *editor) handle_tool_keys(gtx layout.Context) {
	filters := []event.Filter{
		key.Filter{Name: key.NameSpace},
		key.Filter{Name: key.NameEscape},
	}
	if !gui.is_typing(gtx) {
		// A key only goes to whichever asks for it first, so asking for these
		// would keep them from the text field.
		filters = append(filters,
			key.Filter{Name: key.NameLeftArrow, Required: key.ModAlt},
			key.Filter{Name: "E"},
			key.Filter{Name: "R"},
			key.Filter{Name: "L"},
			key.Filter{Name: "S"},
			key.Filter{Name: key.NameDeleteForward},
			key.Filter{Name: key.NameDeleteBackward},
			key.Filter{Name: key.NameDeleteForward, Required: key.ModShift},
			key.Filter{Name: key.NameDeleteBackward, Required: key.ModShift},
			key.Filter{Name: "I"},
			key.Filter{Name: "T"},
			key.Filter{Name: "["},
			key.Filter{Name: "]"},
		)
	}
	for {
		received, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		pressed, ok := received.(key.Event)
		if !ok {
			continue
		}
		if pressed.Name == key.NameSpace {
			gui.view.is_space_held = pressed.State == key.Press && !gui.is_typing(gtx)
			continue
		}
		if pressed.State != key.Press || gui.is_typing(gtx) {
			continue
		}
		switch pressed.Name {
		case key.NameEscape:
			switch {
			case gui.view.cancel():
			case gui.view.tool != tool_select:
				gui.set_tool(tool_select)
			default:
				gui.deselect()
			}
		case key.NameDeleteForward, key.NameDeleteBackward:
			// Otherwise, dropping what is being dragged would undo this.
			gui.view.cancel()
			if pressed.Modifiers.Contain(key.ModShift) {
				gui.change_selected(false)
			} else {
				gui.delete_selected()
			}
		case "I":
			gui.view.cancel()
			gui.isolate_segment()
		case "T":
			gui.view.cancel()
			gui.connect_selected(menu_straighten)
		case key.NameLeftArrow:
			gui.go_back()
		case "L":
			gui.set_tool(tool_lasso)
		case "S":
			gui.set_tool(tool_select)
		case "E":
			gui.set_tool(tool_eraser)
		case "R":
			gui.set_tool(tool_restore)
		case "[":
			gui.view.resize_brush(1 / brush_step)
		case "]":
			gui.view.resize_brush(brush_step)
		}
	}
}

func (gui *editor) handle_editing(gtx layout.Context) {
	gui.handle_tool_keys(gtx)
	controls := &gui.controls
	for controls.select_button.Clicked(gtx) {
		gui.set_tool(tool_select)
	}
	for controls.eraser_button.Clicked(gtx) {
		gui.set_tool(tool_eraser)
	}
	for controls.restore_button.Clicked(gtx) {
		gui.set_tool(tool_restore)
	}
	for controls.lasso_button.Clicked(gtx) {
		gui.set_tool(tool_lasso)
	}
	for controls.back_button.Clicked(gtx) {
		gui.go_back()
	}
	for controls.undo_button.Clicked(gtx) {
		gui.undo()
	}
	for controls.redo_button.Clicked(gtx) {
		gui.redo()
	}
	for controls.save_button.Clicked(gtx) {
		gui.save(false, func() {})
	}
}

func (gui *editor) layout_tool_buttons(gtx layout.Context) layout.Dimensions {
	controls := &gui.controls
	button := func(clickable *widget.Clickable, icon string, tool map_tool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, clickable, button_look{icon: icon, is_selected: gui.view.tool == tool})
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(
		gtx,
		button(&controls.select_button, "select", tool_select),
		button(&controls.lasso_button, "lasso", tool_lasso),
		button(&controls.restore_button, "restore", tool_restore),
		button(&controls.eraser_button, "eraser", tool_eraser),
	)
}

func (gui *editor) layout_back_button(gtx layout.Context) layout.Dimensions {
	return gui.kit.button(gtx, &gui.controls.back_button, button_look{icon: "back", is_disabled: !gui.can_go_back()})
}

func (gui *editor) layout_save_buttons(gtx layout.Context) layout.Dimensions {
	controls := &gui.controls
	button := func(clickable *widget.Clickable, look button_look) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return gui.kit.button(gtx, clickable, look)
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(
		gtx,
		button(&controls.undo_button, button_look{icon: "undo", is_disabled: len(gui.edits.undo_steps) == 0}),
		button(&controls.redo_button, button_look{icon: "redo", is_disabled: len(gui.edits.redo_steps) == 0}),
		button(&controls.save_button, button_look{icon: "save", is_disabled: !gui.has_unsaved() || gui.is_saving}),
	)
}

func (gui *editor) layout_tool_controls(gtx layout.Context) layout.Dimensions {
	switch gui.view.tool {
	case tool_eraser, tool_restore:
		return gui.layout_brush_panel(gtx)
	}
	return layout.Dimensions{}
}

func (gui *editor) layout_brush_panel(gtx layout.Context) layout.Dimensions {
	view := gui.view
	slider := &gui.controls.size_slider
	smallest, largest := math.Log(smallest_brush), math.Log(largest_brush)
	if slider.Update(gtx) {
		view.brush_radius = float32(math.Exp(smallest + float64(slider.Value)*(largest-smallest)))
	} else if !slider.Dragging() {
		slider.Value = float32((math.Log(float64(view.brush_radius)) - smallest) / (largest - smallest))
	}

	name := "Eraser"
	if view.tool == tool_restore {
		name = "Restore brush"
	}
	message, message_color := format_distance(view.brush_meters())+" wide", theme.text_faded
	if gui.is_everything_locked() {
		message, message_color = "Every visible device is locked", theme.problem
	}

	return gui.layout_tool_panel(gtx, name, message, message_color, &gui.controls.blocker, func(gtx layout.Context) layout.Dimensions {
		return material.Slider(gui.kit.style, slider).Layout(gtx)
	})
}

func (gui *editor) is_everything_locked() bool {
	for _, device := range gui.devices {
		if device.is_visible && !device.is_locked {
			return false
		}
	}
	return len(gui.devices) > 0
}
