package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// settings are what the program remembers between runs.
type settings struct {
	DarkMode       bool `json:"dark_mode"`
	HideHomepoints bool `json:"hide_homepoints"`
	// This is from before the timeline was a panel. It is only read.
	HideTimeline bool    `json:"hide_timeline,omitempty"`
	BrushRadius  float32 `json:"brush_radius"`
	// In meters, or 0 for no limit. It's missing from older files.
	MaxAccuracy *float64                 `json:"max_accuracy,omitempty"`
	TileURL     string                   `json:"tile_url"`
	Panels      map[panel_id]panel_state `json:"panels"`
	LeftDock    saved_dock               `json:"left_dock"`
	RightDock   saved_dock               `json:"right_dock"`
	BottomDock  saved_dock               `json:"bottom_dock"`
	Floating    []panel_id               `json:"floating"`
	// The latest is first.
	Recent []string `json:"recent,omitempty"`
	// This is only in the file, and not in current_settings.
	Window *window_state `json:"window,omitempty"`
}

type saved_dock struct {
	// The height, for the dock at the bottom.
	Size   float32       `json:"width"`
	Groups []saved_group `json:"groups"`
}

type saved_group struct {
	Panels []panel_id `json:"panels"`
	Active panel_id   `json:"active"`
	Weight float32    `json:"weight"`
}

// default_settings_path returns "" if there is nowhere to keep settings.
func default_settings_path() string {
	folder, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(folder, program_name, "settings.json")
}

// load_settings returns nil if there are none yet, or they can't be read.
func load_settings(path string) *settings {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var loaded settings
	if err == nil {
		err = json.Unmarshal(data, &loaded)
	}
	if err != nil {
		log.Printf("Reading the settings in %s: %v", path, err)
		return nil
	}
	return &loaded
}

func save_settings(path string, current settings) error {
	data, err := json.MarshalIndent(current, "", "    ")
	if err != nil {
		return err
	}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	// Renaming a finished file means a crash can't leave half of one.
	temporary, err := os.CreateTemp(folder, "settings-*.partial")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, write_error := temporary.Write(append(data, '\n'))
	close_error := temporary.Close()
	if err := errors.Join(write_error, close_error); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

// A settings_file can be used from any thread. The window is kept separately from
// the other settings, because it is saved by the window's own thread.
type settings_file struct {
	// Empty if there is nowhere to keep settings.
	path   string
	mutex  sync.Mutex
	window *window_state
}

func (file *settings_file) save(current settings) {
	file.mutex.Lock()
	defer file.mutex.Unlock()
	current.Window = file.window
	file.write(current)
}

// save_window leaves the rest of the file as it is.
func (file *settings_file) save_window(window window_state) {
	file.mutex.Lock()
	defer file.mutex.Unlock()
	if !window.is_sensible() || (file.window != nil && *file.window == window) {
		return
	}
	file.window = &window
	current := load_settings(file.path)
	if current == nil {
		if _, err := os.Stat(file.path); err == nil {
			// It might have a mistake from being edited by hand. Closing the window
			// shouldn't be what destroys it.
			return
		}
		current = &settings{}
	}
	current.Window = file.window
	file.write(*current)
}

func (file *settings_file) write(current settings) {
	if file.path == "" {
		return
	}
	if err := save_settings(file.path, current); err != nil {
		log.Printf("Saving the settings: %v", err)
	}
}

func (gui *editor) current_settings() settings {
	save_dock := func(side *dock) saved_dock {
		saved := saved_dock{Size: side.Size, Groups: []saved_group{}}
		for _, group := range side.Groups {
			saved.Groups = append(saved.Groups, saved_group{
				Panels: group.Panels, Active: group.Active, Weight: group.Weight,
			})
		}
		return saved
	}
	current := settings{
		DarkMode:       theme.is_dark,
		HideHomepoints: gui.view.hide_homepoints,
		BrushRadius:    gui.view.brush_radius,
		TileURL:        gui.view.tiles.url_template,
		Panels:         make(map[panel_id]panel_state),
		LeftDock:       save_dock(&gui.panels.left),
		RightDock:      save_dock(&gui.panels.right),
		BottomDock:     save_dock(&gui.panels.bottom),
		Recent:         slices.Clone(gui.recent),
		Floating:       append([]panel_id{}, gui.panels.floating...),
	}
	for id, current_panel := range gui.panels.panels {
		current.Panels[id] = current_panel.state
	}
	for _, id := range popup_panels {
		state := current.Panels[id]
		state.IsOpen = false
		current.Panels[id] = state
	}
	max_accuracy := gui.max_accuracy
	if max_accuracy == any_accuracy {
		// Infinity can't be written as JSON.
		max_accuracy = 0
	}
	current.MaxAccuracy = &max_accuracy
	return current
}

// rename_old_panels is for settings from when Visits was a panel, which Tracks took
// the place of. It returns whether Days and Tracks still need to be arranged, because
// the file doesn't have both of them.
func (saved *settings) rename_old_panels() bool {
	_, has_days := saved.Panels[panel_days]
	_, has_tracks := saved.Panels[panel_tracks]
	if has_tracks {
		return !has_days
	}
	const old = panel_id("visits")
	if state, ok := saved.Panels[old]; ok {
		saved.Panels[panel_tracks] = state
	}
	rename := func(ids []panel_id) {
		for index, id := range ids {
			if id == old {
				ids[index] = panel_tracks
			}
		}
	}
	for _, side := range []*saved_dock{&saved.LeftDock, &saved.RightDock, &saved.BottomDock} {
		for index := range side.Groups {
			group := &side.Groups[index]
			rename(group.Panels)
			if group.Active == old {
				group.Active = panel_tracks
			}
		}
	}
	rename(saved.Floating)
	return true
}

// arrange_days_and_tracks puts Tracks below Days, where both can be seen. Panels that
// are floating, or docked in different places, stay where they are.
func (gui *editor) arrange_days_and_tracks() {
	panels := gui.panels
	side, group := panels.find_group(panel_tracks)
	if group == nil {
		return
	}
	position := slices.Index(side.Groups, group)
	weight := group.Weight
	// The group that will be directly above Tracks, if it has to share its space.
	var above *dock_group
	if len(group.Panels) > 1 {
		above = group
		panels.undock(panel_tracks)
		group = &dock_group{Panels: []panel_id{panel_tracks}, Active: panel_tracks}
		side.Groups = slices.Insert(side.Groups, position+1, group)
	}
	if _, days := panels.find_group(panel_days); days == nil && !slices.Contains(panels.floating, panel_days) {
		if above == nil {
			above = &dock_group{}
			side.Groups = slices.Insert(side.Groups, position, above)
		}
		above.Panels = append([]panel_id{panel_days}, above.Panels...)
		above.Active = panel_days
	}
	if above != nil {
		above.Weight = weight * days_weight
		group.Weight = weight * (1 - days_weight)
	}
}

// apply_settings ignores anything that doesn't make sense, since the file can be
// edited by hand, or come from another version.
func (gui *editor) apply_settings(saved *settings) {
	if saved == nil {
		return
	}
	gui.set_dark_mode(saved.DarkMode)
	gui.view.hide_homepoints = saved.HideHomepoints
	if saved.BrushRadius > 0 {
		gui.view.brush_radius = saved.BrushRadius
		gui.view.resize_brush(1)
	}
	if limit := saved.MaxAccuracy; limit != nil && *limit >= 0 {
		gui.max_accuracy = any_accuracy
		if *limit > 0 {
			gui.max_accuracy = *limit
		}
		gui.source.set_max_accuracy(gui.max_accuracy)
	}
	gui.recent = slices.DeleteFunc(slices.Clone(saved.Recent), func(path string) bool { return path == "" })
	gui.recent = gui.recent[:min(len(gui.recent), recent_limit)]
	needs_arranging := saved.rename_old_panels()
	for id, state := range saved.Panels {
		if current, ok := gui.panels.panels[id]; ok && state.Width > 0 && state.Height > 0 {
			current.state = state
		}
	}

	if saved.HideTimeline {
		gui.panels.panels[panel_timeline].state.IsOpen = false
	}

	// Where each panel goes if the file doesn't say.
	usual := make(map[panel_id]int)
	for index, side := range gui.panels.docks() {
		for _, group := range side.Groups {
			for _, id := range group.Panels {
				usual[id] = index
			}
		}
	}

	placed := make(map[panel_id]bool)
	take := func(ids []panel_id) []panel_id {
		var taken []panel_id
		for _, id := range ids {
			if _, exists := gui.panels.panels[id]; exists && !placed[id] {
				placed[id] = true
				taken = append(taken, id)
			}
		}
		return taken
	}
	load_dock := func(saved saved_dock, usual_size float32) dock {
		side := dock{Size: saved.Size}
		if side.Size <= 0 {
			side.Size = usual_size
		}
		for _, group := range saved.Groups {
			if ids := take(group.Panels); len(ids) > 0 {
				side.Groups = append(side.Groups, &dock_group{
					Panels: ids, Active: group.Active, Weight: max(0.05, group.Weight),
				})
			}
		}
		return side
	}
	left := load_dock(saved.LeftDock, gui.panels.left.Size)
	right := load_dock(saved.RightDock, gui.panels.right.Size)
	bottom := load_dock(saved.BottomDock, gui.panels.bottom.Size)
	floating := take(saved.Floating)
	if len(placed) == 0 {
		return
	}
	gui.panels.left = left
	gui.panels.right = right
	gui.panels.bottom = bottom
	gui.panels.floating = floating
	if needs_arranging {
		gui.arrange_days_and_tracks()
		_, days := gui.panels.find_group(panel_days)
		placed[panel_days] = placed[panel_days] || days != nil
	}
	// A panel that was added in a newer version isn't in the file.
	for _, id := range gui.panels.order {
		if placed[id] || slices.Contains(popup_panels, id) {
			continue
		}
		side := gui.panels.docks()[usual[id]]
		side.Groups = append(side.Groups, &dock_group{Panels: []panel_id{id}, Active: id, Weight: 1})
	}
}

func (gui *editor) set_dark_mode(is_dark bool) {
	theme = &light_theme
	if is_dark {
		theme = &dark_theme
	}
	gui.kit.apply_theme()
	gui.view.tiles.set_inverted(is_dark)
	gui.view.tracks.redraw()
	for _, layer := range []*dot_layer{gui.view.erased, gui.view.touched, gui.view.chosen} {
		layer.redraw()
	}
}
