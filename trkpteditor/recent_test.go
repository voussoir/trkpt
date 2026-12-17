package main

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRecentFiles(t *testing.T) {
	tester := new_editor_tester(t)
	gui := tester.gui
	var shown []menu_item
	gui.set_recent = func(items []menu_item) { shown = items }
	saves := 0
	gui.save_settings = func(settings) { saves++ }

	var paths []string
	for range recent_limit + 1 {
		path := database_with_points(t, []test_point{{"phone", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), 5, 0}})
		paths = append(paths, path)
		gui.open(path)
		tester.wait(t)
	}
	want := []string{paths[5], paths[4], paths[3], paths[2], paths[1]}
	if !reflect.DeepEqual(gui.recent, want) || len(shown) != recent_limit || saves != 6 {
		t.Fatalf("the recent files are %v, with %d in the menu", gui.recent, len(shown))
	}

	// Choosing one moves it to the top.
	gui.handle_menu(shown[3].action)
	tester.wait(t)
	want = []string{paths[2], paths[5], paths[4], paths[3], paths[1]}
	if gui.current.path != paths[2] || !reflect.DeepEqual(gui.recent, want) {
		t.Errorf("opened %s, and the recent files are %v", gui.current.path, gui.recent)
	}
	// Opening the same one again, or loading something else from it, changes nothing.
	gui.handle_menu(menu_recent_first)
	tester.wait(t)
	gui.show_previous_day()
	tester.wait(t)
	if !reflect.DeepEqual(gui.recent, want) || saves != 7 {
		t.Errorf("after %d saves, the recent files are %v", saves, gui.recent)
	}

	// One that can't be opened isn't added.
	gui.open(filepath.Join(t.TempDir(), "missing.db"))
	tester.wait(t)
	if !reflect.DeepEqual(gui.recent, want) || gui.problem == "" {
		t.Errorf("after a missing file, the recent files are %v", gui.recent)
	}
	gui.handle_menu(menu_recent_first + recent_limit)
}

func TestOpeningARecentFileAsksAboutUnsavedChanges(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	gui.recent = append(gui.recent, visited_database(t))
	gui.select_track(0, false)
	gui.change_selected(true)
	before := gui.current.path
	asked := 0
	answer := answer_cancel
	gui.ask = func(question prompt, answered func(prompt_answer)) {
		asked++
		answered(answer)
	}
	gui.handle_menu(menu_recent_first + 1)
	tester.wait(t)
	if asked != 1 || gui.current.path != before || !gui.has_unsaved() {
		t.Errorf("asked %d times, and %s is open", asked, gui.current.path)
	}
	answer = answer_no
	gui.handle_menu(menu_recent_first + 1)
	tester.wait(t)
	if gui.current.path == before || gui.has_unsaved() {
		t.Error("the other file wasn't opened")
	}
}

func TestRecentFilesAreRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	first := new_editor_tester(t)
	first.gui.save_settings = func(current settings) {
		if err := save_settings(path, current); err != nil {
			t.Fatal(err)
		}
	}
	first.gui.open(visited_database(t))
	first.wait(t)
	second := new_editor_tester(t)
	second.gui.apply_settings(load_settings(path))
	if len(second.gui.recent) != 1 || !reflect.DeepEqual(second.gui.recent, first.gui.recent) {
		t.Errorf("remembered %v, want %v", second.gui.recent, first.gui.recent)
	}
	second.gui.apply_settings(&settings{Recent: []string{"a", "", "b", "c", "d", "e", "f"}})
	if want := []string{"a", "b", "c", "d", "e"}; !reflect.DeepEqual(second.gui.recent, want) {
		t.Errorf("from a file with too many, remembered %v", second.gui.recent)
	}
}

func TestRecentLabels(t *testing.T) {
	if items := recent_items(nil); len(items) != 1 || !items[0].is_disabled() || items[0].is_separator() {
		t.Errorf("without any files, the menu has %+v", items)
	}
	separator := string(filepath.Separator)
	home := separator + "home"
	path := filepath.Join(home, "phones", "a & b.db")
	want := filepath.Join("~", "phones", "a & b.db")
	if runtime.GOOS == "windows" {
		want = path
	}
	if got := shorten_path(path, home); got != want {
		t.Errorf("%s became %s", path, got)
	}
	if got := shorten_path(home+"work"+separator+"a.db", home); got != home+"work"+separator+"a.db" {
		t.Errorf("another folder became %s", got)
	}

	// It's the name of the file that matters most.
	for _, name := range []string{"trkpt.db", strings.Repeat("é", 100) + ".db"} {
		long := filepath.Join(separator+strings.Repeat("folder"+separator, 20), name)
		got := shorten_path(long, home)
		if !strings.HasSuffix(got, "…"+separator+name) || len([]rune(got)) > max(recent_label_length, len([]rune(name))+2) {
			t.Errorf("a long path became %s", got)
		}
	}

	items := recent_items([]string{path})
	if label := items[0].label; !strings.Contains(label, "a && b.db") {
		t.Errorf("the label is %q", label)
	}
	if got := without_mnemonic("&1  a && b.db"); got != "1  a & b.db" {
		t.Errorf("without its letter, the label is %q", got)
	}
}
