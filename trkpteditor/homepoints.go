package main

// refresh_homepoints applies the edits to the homepoints.
func (gui *editor) refresh_homepoints() {
	if gui.current == nil {
		return
	}
	gui.view.homepoints = gui.edits.current_homepoints(gui.current.homepoints)
	if _, ok := gui.selected_homepoint(); !ok {
		gui.view.has_home = false
	}
}
