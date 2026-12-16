package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#include <stdlib.h>

void trkpteditor_menu_add(const char *title);
void trkpteditor_menu_add_item(const char *label, const char *shortcut, int action);
void trkpteditor_menu_add_separator(void);
void trkpteditor_menu_set_enabled(int action, int enabled);
void trkpteditor_menu_set_checked(int action, int checked);
*/
import "C"

import (
	"strings"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
)

const (
	// The menu bar handles its own shortcuts.
	menus_handle_shortcuts = true
	menus_include_quit     = false
)

// There is only one menu bar for the whole program on a Mac.
var mac_menu_queue *menu_queue

type native_menu struct {
	menu_queue
	window    *app.Window
	installed bool
	enabled   map[menu_action]bool
	checked   map[menu_action]bool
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
	mac_menu_queue = &bar.menu_queue
	bar.window.Run(func() {
		for _, contents := range application_menus(menus_include_quit) {
			with_c_string(without_mnemonic(contents.title), func(title *C.char) {
				C.trkpteditor_menu_add(title)
			})
			for _, item := range contents.items {
				if item.is_separator() {
					C.trkpteditor_menu_add_separator()
					continue
				}
				with_c_string(without_mnemonic(item.label), func(label *C.char) {
					// An uppercase letter means that Shift is needed.
					shortcut := strings.ToLower(string(item.shortcut))
					if item.has_shift {
						shortcut = strings.ToUpper(shortcut)
					}
					with_c_string(shortcut, func(shortcut *C.char) {
						C.trkpteditor_menu_add_item(label, shortcut, C.int(item.action))
					})
				})
			}
		}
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
