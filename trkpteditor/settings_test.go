package main

import (
	"os"
	"path/filepath"
	"reflect"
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
	first.gui.handle_menu(menu_days)
	first.gui.handle_menu(menu_timeline)
	first.gui.handle_menu(menu_dark_mode)
	theme = &light_theme

	second := new_editor_tester(t)
	second.gui.apply_settings(load_settings(path))
	if !theme.is_dark {
		t.Error("dark mode was forgotten")
	}
	if !second.gui.timeline.is_closed || second.gui.panels.is_open(panel_days) {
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
		LeftDock: saved_dock{Groups: []saved_group{{Panels: []panel_id{"unknown", panel_days, panel_days}}}},
		Floating: []panel_id{panel_days, panel_details},
	})
	tester.frame()
	count := 0
	for _, group := range append(tester.gui.panels.left.Groups, tester.gui.panels.right.Groups...) {
		count += len(group.Panels)
	}
	// Every panel is somewhere, exactly once, except for the time zone.
	if total := count + len(tester.gui.panels.floating); total != len(tester.gui.panels.order)-1 {
		t.Errorf("there are %d panels, want %d", total, len(tester.gui.panels.order)-1)
	}
}

func TestResetPanels(t *testing.T) {
	tester := new_editor_tester(t)
	usual := tester.gui.current_settings()
	tester.gui.panels.undock(panel_details)
	tester.gui.panels.raise(panel_details)
	tester.gui.handle_menu(menu_days)
	tester.gui.handle_menu(menu_reset_panels)
	if !reflect.DeepEqual(tester.gui.current_settings(), usual) {
		t.Error("the panels are not back where they started")
	}
}
