package main

// A window_state is where the window was when it was last closed. Windows measures
// in pixels from the top left of the main screen, and Macs in points from the
// bottom left.
type window_state struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
	// The position and size are for when it isn't maximized any more.
	IsMaximized bool `json:"is_maximized"`
}

// is_sensible is false for a missing or damaged window_state. Positions can be
// negative, when there are several screens.
func (state *window_state) is_sensible() bool {
	const smallest, largest = 100, 30000
	return state != nil &&
		state.Width >= smallest && state.Width <= largest &&
		state.Height >= smallest && state.Height <= largest &&
		max(state.X, -state.X, state.Y, -state.Y) <= largest
}

// A window_memory is what the native code needs to bring the window back.
type window_memory struct {
	// This is nil the first time.
	saved_window *window_state
	// save_window can be called from any thread.
	save_window func(window_state)
}
