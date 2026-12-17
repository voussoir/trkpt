package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
)

func TestSettingsAreRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "folder", "settings.json")
	first := new_editor_tester(t)
	t.Cleanup(func() { theme = &light_theme })
	first.gui.save_settings = func(current settings) {
		if err := save_settings(path, current); err != nil {
			t.Fatal(err)
		}
	}
	first.drag(f32.Pt(60, test_panels_top+14), f32.Pt(500, 300), f32.Pt(600, 200))
	first.gui.handle_menu(menu_tracks)
	first.gui.handle_menu(menu_timeline)
	first.gui.handle_menu(menu_dark_mode)
	theme = &light_theme

	second := new_editor_tester(t)
	second.gui.apply_settings(load_settings(path))
	if !theme.is_dark {
		t.Error("dark mode was forgotten")
	}
	if second.gui.panels.is_open(panel_timeline) || second.gui.panels.is_open(panel_tracks) {
		t.Error("a closed panel came back")
	}
	if !reflect.DeepEqual(first.gui.current_settings(), second.gui.current_settings()) {
		t.Errorf("saved %+v\nand loaded %+v", first.gui.current_settings(), second.gui.current_settings())
	}
}

func TestBadSettingsAreIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if load_settings(path) != nil {
		t.Error("loaded settings that don't exist")
	}
	if err := os.WriteFile(path, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if load_settings(path) != nil {
		t.Error("loaded a damaged file")
	}

	// Unknown and repeated panels, and an empty file.
	tester := new_editor_tester(t)
	usual := tester.gui.current_settings()
	tester.gui.apply_settings(&settings{})
	if !reflect.DeepEqual(tester.gui.current_settings(), usual) {
		t.Error("an empty file lost the panels")
	}
	tester.gui.apply_settings(&settings{
		LeftDock: saved_dock{Groups: []saved_group{{Panels: []panel_id{"unknown", panel_tracks, panel_tracks}}}},
		Floating: []panel_id{panel_tracks, panel_details},
	})
	tester.frame()
	count := 0
	for _, group := range slices.Concat(tester.gui.panels.left.Groups, tester.gui.panels.right.Groups, tester.gui.panels.bottom.Groups) {
		count += len(group.Panels)
	}
	// Every panel is somewhere, exactly once, except for the popups.
	if total := count + len(tester.gui.panels.floating); total != len(tester.gui.panels.order)-len(popup_panels) {
		t.Errorf("there are %d panels, want %d", total, len(tester.gui.panels.order)-len(popup_panels))
	}
}

func TestResetPanels(t *testing.T) {
	tester := new_editor_tester(t)
	usual := tester.gui.current_settings()
	tester.gui.panels.undock(panel_details)
	tester.gui.panels.raise(panel_details)
	tester.gui.handle_menu(menu_tracks)
	tester.gui.handle_menu(menu_reset_panels)
	if !reflect.DeepEqual(tester.gui.current_settings(), usual) {
		t.Error("the panels are not back where they started")
	}
}

func TestSettingsFromOlderVersions(t *testing.T) {
	for _, example := range []struct {
		name          string
		panels        string
		left          string
		floating      string
		want_left     [][]panel_id
		want_floating []panel_id
	}{
		{
			"days and visits as tabs", `"days", "visits"`, `["days", "visits", "homepoints"]`, ``,
			[][]panel_id{{panel_days, panel_homepoints}, {panel_tracks}}, nil,
		},
		{
			"tracks without days", `"tracks"`, `["tracks", "homepoints"]`, ``,
			[][]panel_id{{panel_days, panel_homepoints}, {panel_tracks}}, nil,
		},
		{
			"tracks alone", `"tracks"`, `["tracks"]`, `"homepoints"`,
			[][]panel_id{{panel_days}, {panel_tracks}}, []panel_id{panel_homepoints},
		},
		{
			"visits floating", `"days", "visits"`, `["homepoints", "days"]`, `"visits"`,
			[][]panel_id{{panel_homepoints, panel_days}}, []panel_id{panel_tracks},
		},
		{
			"days floating", `"days", "visits"`, `["homepoints", "visits"]`, `"days"`,
			[][]panel_id{{panel_homepoints}, {panel_tracks}}, []panel_id{panel_days},
		},
		{
			"already current", `"days", "tracks"`, `["tracks", "days", "homepoints"]`, ``,
			[][]panel_id{{panel_tracks, panel_days, panel_homepoints}}, nil,
		},
	} {
		var states []string
		for _, name := range strings.Split(example.panels, ", ") {
			states = append(states, name+`: {"is_open": true, "x": 60, "y": 40, "width": 300, "height": 320}`)
		}
		path := filepath.Join(t.TempDir(), "settings.json")
		old := fmt.Sprintf(`{
			"panels": {%s},
			"left_dock": {"size": 310, "groups": [{"panels": %s, "active": "visits", "weight": 1}]},
			"floating": [%s]
		}`, strings.Join(states, ", "), example.left, example.floating)
		if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
			t.Fatal(err)
		}
		tester := new_editor_tester(t)
		tester.gui.apply_settings(load_settings(path))
		tester.frame()
		panels := tester.gui.panels
		expect_dock(t, example.name+": left", panels.left, example.want_left...)
		if !reflect.DeepEqual(panels.floating, example.want_floating) {
			t.Errorf("%s: %v is floating", example.name, panels.floating)
		}
		total := float32(0)
		for _, group := range panels.left.Groups {
			total += group.Weight
		}
		if !close_to(float64(total), 1, 0.001) || panels.panels[panel_tracks].state.Width != 300 {
			t.Errorf("%s: the weights add up to %v", example.name, total)
		}
	}
}

// This is what version 0.1.0 wrote before the timeline became a panel.
func TestSettingsFromBeforeTheTimelineWasAPanel(t *testing.T) {
	for _, example := range []struct {
		extra   string
		is_open bool
	}{{`"hide_timeline": false`, true}, {`"hide_timeline": true`, false}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		old := `{
			"dark_mode": false,
			` + example.extra + `,
			"panels": {
				"devices": {"is_open": true, "x": 60, "y": 40, "width": 240, "height": 200},
				"days": {"is_open": true, "x": 60, "y": 40, "width": 240, "height": 320}
			},
			"left_dock": {"width": 310, "groups": [
				{"panels": ["devices"], "active": "devices", "weight": 0.3},
				{"panels": ["days", "visits", "homepoints"], "active": "visits", "weight": 0.7}
			]},
			"right_dock": {"width": 250, "groups": []},
			"floating": ["details"]
		}`
		if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
			t.Fatal(err)
		}
		tester := new_editor_tester(t)
		tester.gui.apply_settings(load_settings(path))
		tester.frame()
		panels := tester.gui.panels
		expect_dock(t, "left", panels.left, []panel_id{panel_days, panel_homepoints}, []panel_id{panel_tracks})
		expect_dock(t, "bottom", panels.bottom, []panel_id{panel_timeline})
		if panels.left.Size != 310 || panels.left.Groups[0].Active != panel_days {
			t.Errorf("the left dock is %v wide and shows %s", panels.left.Size, panels.left.Groups[0].Active)
		}
		if !reflect.DeepEqual(panels.floating, []panel_id{panel_details}) {
			t.Errorf("%v is floating", panels.floating)
		}
		if panels.is_open(panel_timeline) != example.is_open {
			t.Errorf("%s: the timeline is open is %v", example.extra, panels.is_open(panel_timeline))
		}
	}
}

func TestTheWindowIsRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "folder", "settings.json")
	first := window_state{X: -1500, Y: 40, Width: 900, Height: 700, IsMaximized: true}
	file := &settings_file{path: path}
	// There are no settings yet.
	file.save_window(first)
	if loaded := load_settings(path); loaded == nil || loaded.Window == nil || *loaded.Window != first {
		t.Fatalf("loaded %+v", loaded)
	}

	// Saving either of them must keep the other.
	tester := new_editor_tester(t)
	usual := tester.gui.current_settings()
	tester.gui.apply_settings(load_settings(path))
	if !reflect.DeepEqual(tester.gui.current_settings(), usual) {
		t.Error("a file with only the window lost the panels")
	}
	current := tester.gui.current_settings()
	current.BrushRadius = 99
	file.save(current)
	if loaded := load_settings(path); loaded.Window == nil || *loaded.Window != first || loaded.BrushRadius != 99 {
		t.Errorf("saving the settings left %+v", loaded)
	}
	second := window_state{X: 10, Y: 20, Width: 800, Height: 600}
	file.save_window(second)
	if loaded := load_settings(path); *loaded.Window != second || loaded.BrushRadius != 99 {
		t.Errorf("saving the window left %+v", loaded)
	}

	// A file that can't be read is left alone.
	if err := os.WriteFile(path, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	file.save_window(first)
	if data, _ := os.ReadFile(path); string(data) != "{ not json" {
		t.Errorf("the damaged file became %s", data)
	}
}

func TestSensibleWindows(t *testing.T) {
	var missing *window_state
	if missing.is_sensible() {
		t.Error("a missing window is sensible")
	}
	for _, example := range []struct {
		state window_state
		want  bool
	}{
		{window_state{X: -1920, Y: -300, Width: 1200, Height: 800}, true},
		{window_state{}, false},
		{window_state{Width: 1200, Height: -800}, false},
		{window_state{X: 1 << 40, Width: 1200, Height: 800}, false},
	} {
		if example.state.is_sensible() != example.want {
			t.Errorf("%+v is sensible is %v", example.state, !example.want)
		}
	}
}
