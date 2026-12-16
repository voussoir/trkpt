package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// settings are what the program remembers between runs.
type settings struct {
	DarkMode       bool                     `json:"dark_mode"`
	HideHomepoints bool                     `json:"hide_homepoints"`
	HideTimeline   bool                     `json:"hide_timeline"`
	BrushRadius    float32                  `json:"brush_radius"`
	TileURL        string                   `json:"tile_url"`
	Panels         map[panel_id]panel_state `json:"panels"`
	LeftDock       saved_dock               `json:"left_dock"`
	RightDock      saved_dock               `json:"right_dock"`
	Floating       []panel_id               `json:"floating"`
}

type saved_dock struct {
	Width  float32       `json:"width"`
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

func (gui *editor) current_settings() settings {
	save_dock := func(side *dock) saved_dock {
		saved := saved_dock{Width: side.Width, Groups: []saved_group{}}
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
		HideTimeline:   gui.timeline.is_closed,
		BrushRadius:    gui.view.brush_radius,
		TileURL:        gui.view.tiles.url_template,
		Panels:         make(map[panel_id]panel_state),
		LeftDock:       save_dock(&gui.panels.left),
		RightDock:      save_dock(&gui.panels.right),
		Floating:       append([]panel_id{}, gui.panels.floating...),
	}
	for id, current_panel := range gui.panels.panels {
		current.Panels[id] = current_panel.state
	}
	// This one only opens when it is needed.
	zone_state := current.Panels[panel_time_zone]
	zone_state.IsOpen = false
	current.Panels[panel_time_zone] = zone_state
	return current
}

// apply_settings ignores anything that doesn't make sense, since the file can be
// edited by hand, or come from another version.
func (gui *editor) apply_settings(saved *settings) {
	if saved == nil {
		return
	}
	gui.set_dark_mode(saved.DarkMode)
	gui.view.hide_homepoints = saved.HideHomepoints
	gui.timeline.is_closed = saved.HideTimeline
	if saved.BrushRadius > 0 {
		gui.view.brush_radius = saved.BrushRadius
		gui.view.resize_brush(1)
	}
	for id, state := range saved.Panels {
		if current, ok := gui.panels.panels[id]; ok && state.Width > 0 && state.Height > 0 {
			current.state = state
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
	load_dock := func(saved saved_dock) dock {
		side := dock{Width: max(panel_min_width_dp, saved.Width)}
		for _, group := range saved.Groups {
			if ids := take(group.Panels); len(ids) > 0 {
				side.Groups = append(side.Groups, &dock_group{
					Panels: ids, Active: group.Active, Weight: max(0.05, group.Weight),
				})
			}
		}
		return side
	}
	left := load_dock(saved.LeftDock)
	right := load_dock(saved.RightDock)
	floating := take(saved.Floating)
	if len(placed) == 0 {
		return
	}
	gui.panels.left = left
	gui.panels.right = right
	gui.panels.floating = floating
	// A panel that was added in a newer version isn't in the file.
	for _, id := range gui.panels.order {
		if !placed[id] && id != panel_time_zone {
			gui.panels.floating = append(gui.panels.floating, id)
		}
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
}
