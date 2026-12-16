package main

import (
	"time"
	"unsafe"
)

const (
	wm_pointerwheel  = 0x024e
	wm_pointerhwheel = 0x024f

	pt_touchpad      = 5
	pointer_mod_ctrl = 0x0008
	vk_control       = 0x11
)

var (
	get_key_state    = user32.NewProc("GetKeyState")
	get_message_time = user32.NewProc("GetMessageTime")
	get_pointer_info = user32.NewProc("GetPointerInfo")

	menu_touchpad *touchpad
	menu_wheel    wheel_watcher
)

// A pointer_info is Windows' own POINTER_INFO.
type pointer_info struct {
	kind          uint32
	id            uint32
	frame         uint32
	flags         uint32
	source_device uintptr
	window        uintptr
	positions     [4]struct{ x, y int32 }
	time          uint32
	history_count uint32
	input_data    int32
	key_states    uint32
	counter       uint64
	button_change uint32
}

// swipe_pixels is how far the map moves for each unit of scrolling. Web browsers
// move about this far too.
func swipe_pixels(density float64) float64 {
	return 100.0 / wheel_step * density
}

// handle_wheel returns true if the message was a pinch, so Gio shouldn't have it.
// Windows turns pinches into turning the wheel while holding Ctrl. That means
// Ctrl and an ordinary wheel can zoom as well.
func handle_wheel(message uintptr, wparam uintptr) bool {
	distance := int(int16(wparam >> 16))
	var info pointer_info
	found, _, _ := get_pointer_info.Call(wparam&0xffff, uintptr(unsafe.Pointer(&info)))
	milliseconds, _, _ := get_message_time.Call()
	is_touchpad := menu_wheel.is_from_touchpad(
		distance, found != 0 && info.kind == pt_touchpad, time.Duration(uint32(milliseconds))*time.Millisecond,
	)
	menu_touchpad.is_swiping.Store(is_touchpad)

	// For a pinch, Ctrl might only be mentioned in the message.
	control, _, _ := get_key_state.Call(vk_control)
	is_control := int16(control) < 0 || (found != 0 && info.key_states&pointer_mod_ctrl != 0)
	if message != wm_pointerwheel || !is_control {
		return false
	}
	menu_touchpad.pinched(float64(distance) / scroll_per_zoom_level)
	return true
}
