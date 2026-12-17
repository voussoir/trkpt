package main

import (
	"log"
	"syscall"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
	"golang.org/x/sys/windows"
)

const (
	// The menus only display their shortcuts. Windows needs changes to the
	// message loop to handle them, and that belongs to Gio.
	menus_handle_shortcuts = false
	menus_include_quit     = true

	mf_string     = 0x0000
	mf_byposition = 0x0400
	mf_grayed     = 0x0001
	mf_checked    = 0x0008
	mf_popup      = 0x0010
	mf_separator  = 0x0800
	wm_command    = 0x0111
	wm_syskeydown = 0x0104
	wm_syskeyup   = 0x0105
	vk_f10        = 0x79

	mb_yesnocancel = 0x0003
	mb_yesno       = 0x0004
	mb_iconwarning = 0x0030
	id_yes         = 6
	id_no          = 7

	// The first message that programs can use for themselves is WM_APP.
	wm_show_popup   = 0x8000 + 0x100
	tpm_right_click = 0x0002
	tpm_return_id   = 0x0100
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	append_menu         = user32.NewProc("AppendMenuW")
	call_window_proc    = user32.NewProc("CallWindowProcW")
	check_menu_item     = user32.NewProc("CheckMenuItem")
	create_menu         = user32.NewProc("CreateMenu")
	create_popup_menu   = user32.NewProc("CreatePopupMenu")
	delete_menu         = user32.NewProc("DeleteMenu")
	destroy_menu        = user32.NewProc("DestroyMenu")
	get_cursor_position = user32.NewProc("GetCursorPos")
	post_message        = user32.NewProc("PostMessageW")
	track_popup_menu    = user32.NewProc("TrackPopupMenu")
	def_window_proc     = user32.NewProc("DefWindowProcW")
	enable_menu_item    = user32.NewProc("EnableMenuItem")
	message_box         = user32.NewProc("MessageBoxW")
	set_menu            = user32.NewProc("SetMenu")
	set_window_long_ptr = user32.NewProc("SetWindowLongPtrW")
	set_window_text     = user32.NewProc("SetWindowTextW")

	menu_wndproc_callback = syscall.NewCallback(menu_wndproc)
	menu_original_wndproc uintptr
	menu_window_queue     *menu_queue
	menu_save_window      func(window_state)
	// The contents of the next popup menu.
	popup_items = make(chan []menu_item, 1)
)

type native_menu struct {
	menu_queue
	window_memory
	touchpad *touchpad
	window   *app.Window
	hwnd     uintptr
	bar      uintptr
	enabled  map[menu_action]bool
	checked  map[menu_action]bool
	// The Open Recent menu, and what is in it.
	recent_menu uintptr
	recent      []menu_item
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
	view, ok := received.(app.Win32ViewEvent)
	if !ok {
		return
	}
	if !view.Valid() {
		// The window has closed, and took its menus with it.
		bar.hwnd = 0
		bar.bar = 0
		bar.recent_menu = 0
		return
	}
	if bar.hwnd != 0 {
		return
	}
	bar.hwnd = view.HWND
	menu_window_queue = &bar.menu_queue
	menu_save_window = bar.save_window
	menu_touchpad = bar.touchpad
	bar.window.Run(func() {
		bar.install()
		watch_touches(bar.hwnd)
		restore_window(bar.hwnd, bar.saved_window)
	})
}

// install must be called on the window's own thread.
func (bar *native_menu) install() {
	handle, _, err := create_menu.Call()
	if handle == 0 {
		log.Printf("Creating the menu bar: %v", err)
		return
	}
	for _, contents := range application_menus(menus_include_quit) {
		popup, _, err := create_popup_menu.Call()
		if popup == 0 {
			log.Printf("Creating the %s menu: %v", contents.title, err)
			continue
		}
		bar.append_menu_items(popup, contents.items)
		append_menu_text(handle, mf_string|mf_popup, popup, contents.title)
	}

	// The messages must be received before there is anything to click.
	// This index is GWLP_WNDPROC, which is -4.
	menu_original_wndproc, _, _ = set_window_long_ptr.Call(bar.hwnd, ^uintptr(3), menu_wndproc_callback)
	if result, _, err := set_menu.Call(bar.hwnd, handle); result == 0 {
		log.Printf("Showing the menu bar: %v", err)
		return
	}
	bar.bar = handle
}

// set_recent replaces the contents of the Open Recent menu.
func (bar *native_menu) set_recent(items []menu_item) {
	bar.recent = items
	if bar.bar == 0 || bar.recent_menu == 0 {
		return
	}
	bar.window.Run(func() {
		// This returns zero once there is nothing left.
		for result := uintptr(1); result != 0; {
			result, _, _ = delete_menu.Call(bar.recent_menu, 0, mf_byposition)
		}
		bar.append_menu_items(bar.recent_menu, items)
	})
}

func (bar *native_menu) append_menu_items(handle uintptr, items []menu_item) {
	for _, item := range items {
		switch {
		case item.is_separator():
			append_menu.Call(handle, mf_separator, 0, 0)
		case item.is_recent_menu:
			popup, _, err := create_popup_menu.Call()
			if popup == 0 {
				log.Printf("Creating the %s menu: %v", item.label, err)
				continue
			}
			bar.recent_menu = popup
			bar.append_menu_items(popup, bar.recent)
			append_menu_text(handle, mf_string|mf_popup, popup, item.label)
		case item.is_disabled():
			append_menu_text(handle, mf_string|mf_grayed, 0, item.label)
		default:
			append_menu_text(handle, mf_string, uintptr(item.action), item.windows_label())
		}
	}
}

// popup shows a menu at the mouse. Windows waits inside TrackPopupMenu until the
// menu is closed, so this is started by a message instead of being called from the
// goroutine that draws the window, which would stop the window from being drawn.
func (bar *native_menu) popup(items []menu_item) {
	select {
	case popup_items <- items:
		post_message.Call(bar.hwnd, wm_show_popup, 0, 0)
	default:
		// Another one is about to be shown.
	}
}

func show_popup(hwnd uintptr, items []menu_item) {
	handle, _, err := create_popup_menu.Call()
	if handle == 0 {
		log.Printf("Creating a popup menu: %v", err)
		return
	}
	defer destroy_menu.Call(handle)
	new(native_menu).append_menu_items(handle, items)
	var position struct{ x, y int32 }
	get_cursor_position.Call(uintptr(unsafe.Pointer(&position)))
	chosen, _, _ := track_popup_menu.Call(
		handle, tpm_right_click|tpm_return_id, uintptr(position.x), uintptr(position.y), 0, hwnd, 0,
	)
	if chosen != 0 {
		menu_window_queue.choose(menu_action(chosen))
	}
}

func append_menu_text(handle uintptr, flags uintptr, id uintptr, label string) {
	text, err := windows.UTF16PtrFromString(label)
	if err != nil {
		log.Printf("Adding %q to a menu: %v", label, err)
		return
	}
	result, _, err := append_menu.Call(handle, flags, id, uintptr(unsafe.Pointer(text)))
	if result == 0 {
		log.Printf("Adding %q to a menu: %v", label, err)
	}
}

func (bar *native_menu) set_enabled(action menu_action, enabled bool) {
	previous, known := bar.enabled[action]
	if bar.bar == 0 || (known && previous == enabled) {
		return
	}
	bar.enabled[action] = enabled
	flags := uintptr(0)
	if !enabled {
		flags = mf_grayed
	}
	bar.window.Run(func() { enable_menu_item.Call(bar.bar, uintptr(action), flags) })
}

func (bar *native_menu) set_checked(action menu_action, checked bool) {
	if bar.bar == 0 || bar.checked[action] == checked {
		return
	}
	bar.checked[action] = checked
	flags := uintptr(0)
	if checked {
		flags = mf_checked
	}
	bar.window.Run(func() { check_menu_item.Call(bar.bar, uintptr(action), flags) })
}

// set_title avoids Gio's own title option. Gio sets the size of the window again
// at the same time, without leaving room for a menu bar, so the window would
// become slightly shorter every time.
func (bar *native_menu) set_title(title string) {
	if bar.hwnd == 0 {
		return
	}
	text, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	bar.window.Run(func() { set_window_text.Call(bar.hwnd, uintptr(unsafe.Pointer(text))) })
}

// set_unsaved isn't needed on Windows, where Gio reports every way of closing the
// window.
func (bar *native_menu) set_unsaved(bool) {}

// ask waits for the answer, so it must not be called from the goroutine that
// draws the window. Windows chooses the words on the buttons, which are Yes, No
// and Cancel.
func (bar *native_menu) ask(question prompt) prompt_answer {
	text, err := windows.UTF16PtrFromString(question.message)
	if err != nil {
		return answer_cancel
	}
	caption, _ := windows.UTF16PtrFromString(program_name)
	flags := uintptr(mb_yesno | mb_iconwarning)
	if question.no != "" {
		flags = mb_yesnocancel | mb_iconwarning
	}
	result, _, _ := message_box.Call(
		bar.hwnd, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(caption)), flags,
	)
	switch {
	case result == id_yes:
		return answer_yes
	case result == id_no && question.no != "":
		return answer_no
	}
	return answer_cancel
}

func menu_wndproc(hwnd uintptr, message uintptr, wparam uintptr, lparam uintptr) uintptr {
	switch {
	case message == wm_command && lparam == 0 && wparam>>16 == 0:
		// The high word and lparam are zero when the source is a menu.
		menu_window_queue.choose(menu_action(wparam & 0xffff))
		return 0

	case (message == wm_pointerwheel || message == wm_pointerhwheel) && handle_wheel(message, wparam):
		return 0

	case message == wm_input:
		// Only touchpads were asked for. Windows still has to clean up after this.
		menu_wheel.touched(message_time())

	case message == wm_show_popup:
		select {
		case items := <-popup_items:
			show_popup(hwnd, items)
		default:
		}
		return 0

	case (message == wm_syskeydown || message == wm_syskeyup) && wparam == vk_f10:
		// Gio keeps F10 for itself, but it should open the menu bar.
		result, _, _ := def_window_proc.Call(hwnd, message, wparam, lparam)
		return result
	}
	if message == wm_close || (message == wm_endsession && wparam != 0) {
		// The window might stay open, if there are unsaved changes. Then this
		// happens again later.
		if state, ok := read_window(hwnd); ok {
			menu_save_window(state)
		}
	}
	result, _, _ := call_window_proc.Call(menu_original_wndproc, hwnd, message, wparam, lparam)
	return result
}
