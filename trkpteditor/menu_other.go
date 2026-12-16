//go:build !windows && !darwin

package main

import (
	"gioui.org/app"
	"gioui.org/io/event"
)

const (
	menus_handle_shortcuts = false
	menus_include_quit     = true
)

// Other platforms have no native menu bar here, but the shortcuts still work.
type native_menu struct {
	menu_queue
	window *app.Window
}

func new_native_menu(window *app.Window) *native_menu {
	return &native_menu{menu_queue: menu_queue{changed: window.Invalidate}, window: window}
}

func (bar *native_menu) handle_event(event.Event) {}

func (bar *native_menu) set_enabled(menu_action, bool) {}

func (bar *native_menu) set_checked(menu_action, bool) {}

func (bar *native_menu) set_title(title string) {
	bar.window.Option(app.Title(title))
}
