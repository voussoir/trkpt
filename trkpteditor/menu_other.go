//go:build !windows && !darwin

package main

import (
	"log"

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
	window_memory
	touchpad *touchpad
	window   *app.Window
}

func new_native_menu(window *app.Window) *native_menu {
	return &native_menu{menu_queue: menu_queue{changed: window.Invalidate}, window: window}
}

func (bar *native_menu) handle_event(event.Event) {}

func (bar *native_menu) set_enabled(menu_action, bool) {}

func (bar *native_menu) set_checked(menu_action, bool) {}

func (bar *native_menu) set_unsaved(bool) {}

func (bar *native_menu) set_recent([]menu_item) {}

// ask cancels, because there is nothing to ask with here.
func (bar *native_menu) ask(question prompt) prompt_answer {
	log.Print(question.message)
	return answer_cancel
}

// popup does nothing, because there are no native menus here.
func (bar *native_menu) popup([]menu_item) {}

func (bar *native_menu) set_title(title string) {
	bar.window.Option(app.Title(title))
}
