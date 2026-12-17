package main

import (
	"runtime"
	"strings"
	"sync"

	"gioui.org/io/key"
)

// A menu_action is something the user can choose from the menu bar. The numbers
// are also used as the IDs of the native menu items.
type menu_action int

const (
	menu_open menu_action = iota + 1
	menu_quit
	menu_zoom_in
	menu_zoom_out
	menu_fit_track
	menu_previous_day
	menu_next_day
	menu_previous_track
	menu_next_track
	menu_hide_panels
	menu_timeline
	menu_days
	menu_tracks
	menu_homepoints
	menu_details
	menu_when_was_i_here
	menu_export
	menu_dark_mode
	menu_reset_panels
	menu_save
	menu_undo
	menu_redo
	menu_select
	menu_eraser
	menu_restore
	menu_lasso
	menu_delete
	menu_add_homepoint
	menu_interpolate
	menu_straighten
	menu_use_start
	menu_use_end
	menu_isolate
	menu_restore_points
	menu_back
	menu_open_recent
	menu_accuracy
	menu_select_all
	menu_deselect
	// There is one of these for each recent file, so nothing can come after it.
	menu_recent_first
)

// menu_panels are the items that show and hide panels.
var menu_panels = map[menu_action]panel_id{
	menu_days:       panel_days,
	menu_tracks:     panel_tracks,
	menu_homepoints: panel_homepoints,
	menu_details:    panel_details,
	menu_timeline:   panel_timeline,
}

type menu_item struct {
	action menu_action
	// As in Windows, & comes before the letter that chooses the item when the
	// menu is open. Macs don't have these, so it is removed there.
	label string
	// The shortcut is used with Ctrl, or with Cmd on a Mac.
	shortcut key.Name
	// Whether Shift is needed as well, for either kind of key.
	has_shift bool
	// This is for keys that work without Ctrl, and is only for showing. The menu
	// must not handle them, because they might be meant for a text field.
	plain_key key.Name
	// Whether the plain key needs Alt, which is Option on a Mac.
	has_alt bool
	// Whether this opens another menu. Its contents are given to set_recent.
	is_recent_menu bool
}

// menu_separator is a line between items.
var menu_separator = menu_item{}

func (item menu_item) is_separator() bool {
	return item == menu_separator
}

// is_disabled is for text that can't be chosen.
func (item menu_item) is_disabled() bool {
	return item.action == 0
}

type menu struct {
	title string
	items []menu_item
}

// application_menus lists the contents of the menu bar. Each platform turns this
// into native menus. Macs already have Quit in the menu named after the program.
func application_menus(include_quit bool) []menu {
	file := menu{title: "&File", items: []menu_item{
		{action: menu_open, label: "&Open...", shortcut: "O"},
		{action: menu_open_recent, label: "Open &Recent", is_recent_menu: true},
		{action: menu_save, label: "&Save", shortcut: "S"},
		{action: menu_export, label: "&Export to GPX...", shortcut: "E"},
	}}
	if include_quit {
		file.items = append(file.items, menu_separator, menu_item{action: menu_quit, label: "&Quit", shortcut: "Q"})
	}
	// This is what each platform's own programs use.
	redo := menu_item{action: menu_redo, label: "&Redo", shortcut: "Y"}
	if runtime.GOOS == "darwin" {
		redo.shortcut = "Z"
		redo.has_shift = true
	}
	edit := menu{title: "&Edit", items: []menu_item{
		{action: menu_undo, label: "&Undo", shortcut: "Z"},
		redo,
		menu_separator,
		{action: menu_select, label: "&Select", plain_key: "S"},
		{action: menu_lasso, label: "&Lasso", plain_key: "L"},
		{action: menu_restore, label: "Restore &brush", plain_key: "R"},
		{action: menu_eraser, label: "&Eraser", plain_key: "E"},
		menu_separator,
		{action: menu_select_all, label: "Select &all", shortcut: "A"},
		{action: menu_deselect, label: "Desele&ct", shortcut: "D"},
		menu_separator,
		{action: menu_delete, label: "&Delete", plain_key: key.NameDeleteForward},
		{action: menu_restore_points, label: "Restore &points", plain_key: key.NameDeleteForward, has_shift: true},
		{action: menu_straighten, label: "S&traighten", plain_key: "T"},
		{action: menu_isolate, label: "&Isolate segment", plain_key: "I"},
	}}
	view := menu{title: "&View", items: []menu_item{
		{action: menu_zoom_in, label: "Zoom &in", shortcut: "+"},
		{action: menu_zoom_out, label: "Zoom &out", shortcut: "-"},
		{action: menu_fit_track, label: "&Fit track", shortcut: "0"},
		menu_separator,
		{action: menu_back, label: "&Back", plain_key: key.NameLeftArrow, has_alt: true},
		// The lists have the latest first, so [ goes up and ] goes down.
		{action: menu_next_day, label: "Ne&xt day", shortcut: "[", has_shift: true},
		{action: menu_previous_day, label: "Previous da&y", shortcut: "]", has_shift: true},
		{action: menu_next_track, label: "&Next track", shortcut: "["},
		{action: menu_previous_track, label: "&Previous track", shortcut: "]"},
		{action: menu_when_was_i_here, label: "&When was I here", shortcut: "L"},
		{action: menu_accuracy, label: "Acc&uracy filter"},
		menu_separator,
		{action: menu_days, label: "&Days"},
		{action: menu_tracks, label: "Tr&acks"},
		{action: menu_homepoints, label: "Ho&mepoints"},
		{action: menu_details, label: "Detai&ls"},
		{action: menu_timeline, label: "&Timeline"},
		{action: menu_hide_panels, label: "&Hide panels", shortcut: "\\"},
		{action: menu_reset_panels, label: "&Reset panels"},
		menu_separator,
		{action: menu_dark_mode, label: "Dar&k mode"},
	}}
	return []menu{file, edit, view}
}

// with_shortcut shows the same shortcut as the menu bar does for this action.
func (item menu_item) with_shortcut() menu_item {
	for _, contents := range application_menus(true) {
		for _, same := range contents.items {
			if same.action == item.action {
				same.label = item.label
				return same
			}
		}
	}
	return item
}

// context_menu lists what can be done with whatever was right-clicked.
func (gui *editor) context_menu() []menu_item {
	if actions := gui.selection_actions(); len(actions) > 0 {
		var items []menu_item
		for _, current := range actions {
			if current.action == menu_use_start {
				items = append(items, menu_separator)
			}
			items = append(items, menu_item{action: current.action, label: current.menu_label}.with_shortcut())
		}
		return append(items, menu_separator, menu_item{action: menu_add_homepoint, label: "Add &homepoint here"})
	}
	if _, ok := gui.selected_homepoint(); ok {
		return []menu_item{menu_item{action: menu_delete, label: "&Delete homepoint"}.with_shortcut()}
	}
	return []menu_item{{action: menu_add_homepoint, label: "Add &homepoint here"}}
}

// without_mnemonic is for Macs. Two & in a row are for showing one.
func without_mnemonic(label string) string {
	parts := strings.Split(label, "&&")
	for index := range parts {
		parts[index] = strings.ReplaceAll(parts[index], "&", "")
	}
	return strings.Join(parts, "&")
}

// windows_label shows the shortcut at the right side of the menu.
func (item menu_item) windows_label() string {
	names := strings.NewReplacer(
		"+", "Plus", "-", "Minus",
		string(key.NameDeleteForward), "Del", string(key.NameLeftArrow), "Left",
	)
	shortcut := names.Replace(string(item.shortcut + item.plain_key))
	if shortcut == "" {
		return item.label
	}
	if item.has_shift {
		shortcut = "Shift+" + shortcut
	}
	if item.has_alt {
		shortcut = "Alt+" + shortcut
	}
	if item.shortcut != "" {
		shortcut = "Ctrl+" + shortcut
	}
	return item.label + "\t" + shortcut
}

// A menu_queue holds the actions that were chosen until the next frame. Native
// menus report them from the system's own thread.
type menu_queue struct {
	mutex   sync.Mutex
	chosen  []menu_action
	changed func()
}

func (queue *menu_queue) choose(action menu_action) {
	queue.mutex.Lock()
	queue.chosen = append(queue.chosen, action)
	queue.mutex.Unlock()
	// On a Mac, Gio's Invalidate waits for itself forever if it is called from
	// the system's thread, which is the one that runs this.
	go queue.changed()
}

// take returns the actions chosen since the last call.
func (queue *menu_queue) take() []menu_action {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	chosen := queue.chosen
	queue.chosen = nil
	return chosen
}
