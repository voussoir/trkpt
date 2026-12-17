package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>

void trkpteditor_menu_add(const char *title);
void trkpteditor_menu_add_item(const char *label, const char *shortcut, int action);
void trkpteditor_menu_show_key(const char *key, int has_shift, int has_alt);
void trkpteditor_menu_add_separator(void);
void trkpteditor_menu_add_recent(const char *label);
void trkpteditor_recent_begin(void);
void trkpteditor_menu_set_enabled(int action, int enabled);
void trkpteditor_menu_set_checked(int action, int checked);
void trkpteditor_watch_quit(int action);
void trkpteditor_set_unsaved(int unsaved);
void trkpteditor_popup_begin(void);
void trkpteditor_popup_show(void);
void trkpteditor_ask(CFTypeRef view, const char *message, const char *yes, const char *no);
*/
import "C"

import (
	"strings"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/key"
)

const (
	// The menu bar handles its own shortcuts.
	menus_handle_shortcuts = true
	menus_include_quit     = false
)

// There is only one menu bar for the whole program on a Mac.
var mac_menu_queue *menu_queue

// The answer to the question that is showing. There is only ever one.
var mac_answers = make(chan prompt_answer, 1)

type native_menu struct {
	menu_queue
	window *app.Window
	window_memory
	touchpad  *touchpad
	installed bool
	unsaved   bool
	view      uintptr
	enabled   map[menu_action]bool
	checked   map[menu_action]bool
	recent    []menu_item
}

func new_native_menu(window *app.Window) *native_menu {
	return &native_menu{
		menu_queue: menu_queue{changed: window.Invalidate},
		window:     window,
		enabled:    make(map[menu_action]bool),
		checked:    make(map[menu_action]bool),
	}
}

func (bar *native_menu) handle_event(received event.Event) {
	view, ok := received.(app.AppKitViewEvent)
	if !ok || !view.Valid() || bar.installed {
		return
	}
	bar.installed = true
	bar.view = view.View
	mac_menu_queue = &bar.menu_queue
	bar.window.Run(func() {
		watch_window(bar.view, bar.saved_window, bar.save_window)
		watch_touchpad(bar.view, bar.touchpad)
		C.trkpteditor_watch_quit(C.int(menu_quit))
		for _, contents := range application_menus(menus_include_quit) {
			with_c_string(without_mnemonic(contents.title), func(title *C.char) {
				C.trkpteditor_menu_add(title)
			})
			add_mac_items(contents.items)
		}
		C.trkpteditor_recent_begin()
		add_mac_items(bar.recent)
	})
}

// set_recent replaces the contents of the Open Recent menu.
func (bar *native_menu) set_recent(items []menu_item) {
	bar.recent = items
	if !bar.installed {
		return
	}
	bar.window.Run(func() {
		C.trkpteditor_recent_begin()
		add_mac_items(items)
	})
}

// add_mac_items adds to whichever menu was begun last.
func add_mac_items(items []menu_item) {
	for _, item := range items {
		if item.is_separator() {
			C.trkpteditor_menu_add_separator()
			continue
		}
		with_c_string(without_mnemonic(item.label), func(label *C.char) {
			if item.is_recent_menu {
				C.trkpteditor_menu_add_recent(label)
				return
			}
			shortcut := strings.ToLower(string(item.shortcut))
			if item.has_shift {
				// Macs want what the key types with Shift.
				shortcut = strings.NewReplacer("[", "{", "]", "}").Replace(strings.ToUpper(shortcut))
			}
			with_c_string(shortcut, func(shortcut *C.char) {
				C.trkpteditor_menu_add_item(label, shortcut, C.int(item.action))
			})
			if item.plain_key != "" {
				with_c_string(mac_key(item.plain_key), func(plain_key *C.char) {
					C.trkpteditor_menu_show_key(plain_key, c_bool(item.has_shift), c_bool(item.has_alt))
				})
			}
		})
	}
}

// mac_key is how a Mac's menus refer to a key.
func mac_key(name key.Name) string {
	switch name {
	case key.NameDeleteForward:
		// This is the backspace key, which Macs call delete.
		return "\b"
	case key.NameLeftArrow:
		// This is NSLeftArrowFunctionKey.
		return "\uf702"
	}
	return strings.ToLower(string(name))
}

// popup shows a menu at the mouse. It doesn't wait for anything to be chosen.
func (bar *native_menu) popup(items []menu_item) {
	bar.window.Run(func() {
		C.trkpteditor_popup_begin()
		add_mac_items(items)
		C.trkpteditor_popup_show()
	})
}

func (bar *native_menu) set_enabled(action menu_action, enabled bool) {
	previous, known := bar.enabled[action]
	if !bar.installed || (known && previous == enabled) {
		return
	}
	bar.enabled[action] = enabled
	bar.window.Run(func() { C.trkpteditor_menu_set_enabled(C.int(action), c_bool(enabled)) })
}

func (bar *native_menu) set_checked(action menu_action, checked bool) {
	if !bar.installed || bar.checked[action] == checked {
		return
	}
	bar.checked[action] = checked
	bar.window.Run(func() { C.trkpteditor_menu_set_checked(C.int(action), c_bool(checked)) })
}

// set_unsaved is needed because quitting a Mac program doesn't close its windows
// first, so Gio doesn't report it.
func (bar *native_menu) set_unsaved(unsaved bool) {
	if !bar.installed || bar.unsaved == unsaved {
		return
	}
	bar.unsaved = unsaved
	bar.window.Run(func() { C.trkpteditor_set_unsaved(c_bool(unsaved)) })
}

// ask waits for the answer, so it must not be called from the goroutine that
// draws the window.
func (bar *native_menu) ask(question prompt) prompt_answer {
	bar.window.Run(func() {
		with_c_string(question.message, func(message *C.char) {
			with_c_string(question.yes, func(yes *C.char) {
				with_c_string(question.no, func(no *C.char) {
					C.trkpteditor_ask(C.CFTypeRef(bar.view), message, yes, no)
				})
			})
		})
	})
	return <-mac_answers
}

//export trkpteditor_answered
func trkpteditor_answered(answer C.int) {
	mac_answers <- prompt_answer(answer)
}

func c_bool(value bool) C.int {
	if value {
		return 1
	}
	return 0
}

func (bar *native_menu) set_title(title string) {
	bar.window.Option(app.Title(title))
}

func with_c_string(value string, use func(*C.char)) {
	converted := C.CString(value)
	defer C.free(unsafe.Pointer(converted))
	use(converted)
}

//export trkpteditor_menu_chosen
func trkpteditor_menu_chosen(action C.int) {
	if mac_menu_queue != nil {
		mac_menu_queue.choose(menu_action(action))
	}
}
