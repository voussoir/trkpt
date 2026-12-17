package main

// How many steps can be gone back through.
const history_limit = 50

// A shown_state is what was chosen to be shown, and how. The devices aren't included,
// because they can be shown or hidden with one click.
type shown_state struct {
	times time_range
	// Nil unless "When was I here" was being used.
	area          *area
	before_search time_range
	hidden        []track_span
	center        world_point
	zoom          float64
}

// is_same_choice is whether two states show the same times in the same area. Nothing
// else counts as a step to go back to.
func (state *shown_state) is_same_choice(other *shown_state) bool {
	return state.times == other.times && is_same_area(state.area, other.area)
}

// A restored_state is waiting for what it shows to be loaded.
type restored_state struct {
	shown_state
	is_going_back bool
}

func (gui *editor) current_state() shown_state {
	state := shown_state{
		times:         gui.times,
		area:          gui.current.area,
		before_search: gui.before_search,
		hidden:        gui.found.hidden_spans(),
		center:        gui.view.camera.center,
		zoom:          gui.view.camera.zoom,
	}
	if gui.wanted != nil || gui.is_loading_times {
		// The area is about to be cleared.
		state.area = nil
	}
	return state
}

// remember must be called before choosing something else to show.
func (gui *editor) remember() {
	if gui.current == nil {
		return
	}
	state := gui.current_state()
	if last := len(gui.history) - 1; last >= 0 && gui.history[last].is_same_choice(&state) {
		// What was chosen after it couldn't be read, or turned out to be the same.
		gui.history = gui.history[:last]
	}
	gui.history = append(gui.history, state)
	if len(gui.history) > history_limit {
		gui.history = gui.history[len(gui.history)-history_limit:]
	}
}

func (gui *editor) can_go_back() bool {
	if gui.current == nil || len(gui.history) == 0 {
		return false
	}
	state := shown_state{times: gui.times, area: gui.current.area}
	for index := range gui.history {
		if !gui.history[index].is_same_choice(&state) {
			return true
		}
	}
	return false
}

// go_back returns to what was showing before the last choice. Edits aren't affected.
func (gui *editor) go_back() {
	if !gui.can_go_back() {
		return
	}
	current := gui.current_state()
	for len(gui.history) > 0 {
		last := len(gui.history) - 1
		state := gui.history[last]
		gui.history = gui.history[:last]
		if !state.is_same_choice(&current) {
			gui.restore(restored_state{shown_state: state, is_going_back: true})
			return
		}
	}
}

// restore shows something again. If it only needs a different range of times in the
// same area, everything is already loaded.
func (gui *editor) restore(state restored_state) {
	is_leaving := gui.wanted != nil || gui.is_loading_times
	gui.begin_loading()
	if state.is_going_back && state.area != nil && !is_leaving && is_same_area(state.area, gui.current.area) {
		gui.source.abandon()
		gui.view.cancel()
		gui.finish_restoring(&state.shown_state)
		gui.refresh_shown()
		return
	}
	gui.restoring = &state
	if state.area != nil {
		gui.source.open_area(gui.current.path, *state.area)
	} else {
		gui.is_loading_times = true
		gui.source.open_times(gui.current.path, state.times, map_stays)
	}
}

// finish_restoring is for when the points have been loaded. Call refresh_shown
// afterwards.
func (gui *editor) finish_restoring(state *shown_state) {
	before := gui.times
	gui.times = state.times
	gui.before_search = state.before_search
	gui.found.hide(state.hidden)
	gui.update_track_rows()
	gui.view.camera.center = state.center
	gui.view.camera.zoom = state.zoom
	gui.view.fit_requested = false
	gui.show_on_timeline(gui.times, before)
}

// begin_loading must be called before the loader is given something new to do.
func (gui *editor) begin_loading() {
	gui.problem = ""
	gui.wanted = nil
	gui.restoring = nil
	gui.growing = nil
	gui.is_loading_times = false
	gui.is_stepping_days = false
}

// reload reads what is showing again, for when it's out of date.
func (gui *editor) reload() {
	gui.restore(restored_state{shown_state: gui.current_state()})
}
