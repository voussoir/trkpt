package main

import (
	"log"
	"time"
	"unsafe"
)

const (
	wm_input         = 0x00ff
	wm_pointerwheel  = 0x024e
	wm_pointerhwheel = 0x024f

	pt_touchpad      = 5
	pointer_mod_ctrl = 0x0008
	vk_control       = 0x11

	// How touchpads identify themselves.
	hid_page_digitizer = 0x0d
	hid_usage_touchpad = 0x05
	// Also report while another window has the focus, because a window can be
	// scrolled without it.
	ridev_inputsink = 0x0100
)

var (
	get_key_state    = user32.NewProc("GetKeyState")
	get_message_time = user32.NewProc("GetMessageTime")
	get_pointer_info = user32.NewProc("GetPointerInfo")
	register_raw     = user32.NewProc("RegisterRawInputDevices")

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

// A raw_input_device is Windows' own RAWINPUTDEVICE.
type raw_input_device struct {
	page   uint16
	usage  uint16
	flags  uint32
	window uintptr
}

// watch_touches asks for a WM_INPUT message whenever fingers are on a touchpad. It
// works even if a touchpad is connected later.
func watch_touches(hwnd uintptr) {
	device := raw_input_device{
		page: hid_page_digitizer, usage: hid_usage_touchpad, flags: ridev_inputsink, window: hwnd,
	}
	result, _, err := register_raw.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device))
	if result == 0 {
		log.Printf("Watching the touchpad: %v", err)
	}
}

func message_time() time.Duration {
	milliseconds, _, _ := get_message_time.Call()
	return time.Duration(uint32(milliseconds)) * time.Millisecond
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
	is_touchpad := menu_wheel.is_from_touchpad(found != 0 && info.kind == pt_touchpad, message_time())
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
