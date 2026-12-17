package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	recent_limit = 5
	// Longer paths are shortened in the middle.
	recent_label_length = 70
)

// add_recent puts a file at the top of the list of recent files.
func (gui *editor) add_recent(path string) {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	recent := []string{path}
	for _, other := range gui.recent {
		if !is_same_path(path, other) {
			recent = append(recent, other)
		}
	}
	recent = recent[:min(len(recent), recent_limit)]
	if slices.Equal(recent, gui.recent) {
		return
	}
	gui.recent = recent
	gui.set_recent(recent_items(recent))
	gui.settings_changed()
}

// is_same_path ignores capitals on Windows, where they make no difference.
func is_same_path(a string, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (gui *editor) open_recent(index int) {
	if index < 0 || index >= len(gui.recent) {
		return
	}
	path := gui.recent[index]
	gui.confirm_unsaved(func() { gui.open(path) })
}

// recent_items are the contents of the Open Recent menu.
func recent_items(paths []string) []menu_item {
	if len(paths) == 0 {
		return []menu_item{{label: "No recent files"}}
	}
	home, _ := os.UserHomeDir()
	var items []menu_item
	for index, path := range paths {
		label := strings.ReplaceAll(shorten_path(path, home), "&", "&&")
		if runtime.GOOS != "darwin" {
			// These can be chosen with the keyboard.
			label = "&" + strconv.Itoa(index+1) + "  " + label
		}
		items = append(items, menu_item{action: menu_recent_first + menu_action(index), label: label})
	}
	return items
}

// shorten_path always keeps the whole name of the file.
func shorten_path(path string, home string) string {
	if runtime.GOOS != "windows" && home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		path = "~" + path[len(home):]
	}
	letters := []rune(path)
	if len(letters) <= recent_label_length {
		return path
	}
	name := []rune(string(filepath.Separator) + filepath.Base(path))
	room := max(0, recent_label_length-len(name)-1)
	return string(letters[:min(room, len(letters)-len(name))]) + "…" + string(name)
}
