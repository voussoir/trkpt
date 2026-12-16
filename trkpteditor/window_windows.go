package main

import (
	"log"
	"unsafe"

	"gioui.org/app"
)

const (
	wm_close      = 0x0010
	wm_endsession = 0x0016

	sw_shownormal            = 1
	sw_showminimized         = 2
	sw_showmaximized         = 3
	wpf_restore_to_maximized = 0x0002
)

var (
	get_window_placement = user32.NewProc("GetWindowPlacement")
	set_window_placement = user32.NewProc("SetWindowPlacement")
)

// A window_placement is Windows' own WINDOWPLACEMENT.
type window_placement struct {
	length    uint32
	flags     uint32
	show      uint32
	minimized struct{ x, y int32 }
	maximized struct{ x, y int32 }
	normal    struct{ left, top, right, bottom int32 }
}

// window_options are for creating the window. Beginning maximized avoids showing
// it at another size first.
func window_options(saved *window_state) []app.Option {
	if saved.is_sensible() && saved.IsMaximized {
		return []app.Option{app.Maximized.Option()}
	}
	return nil
}

// read_window must be called on the window's own thread.
func read_window(hwnd uintptr) (window_state, bool) {
	placement := window_placement{length: uint32(unsafe.Sizeof(window_placement{}))}
	if result, _, err := get_window_placement.Call(hwnd, uintptr(unsafe.Pointer(&placement))); result == 0 {
		log.Printf("Reading the position of the window: %v", err)
		return window_state{}, false
	}
	return window_state{
		X:      int(placement.normal.left),
		Y:      int(placement.normal.top),
		Width:  int(placement.normal.right - placement.normal.left),
		Height: int(placement.normal.bottom - placement.normal.top),
		IsMaximized: placement.show == sw_showmaximized ||
			(placement.show == sw_showminimized && placement.flags&wpf_restore_to_maximized != 0),
	}, true
}

// restore_window must be called on the window's own thread. Windows moves the
// window if it would be outside every screen.
func restore_window(hwnd uintptr, saved *window_state) {
	if !saved.is_sensible() {
		return
	}
	placement := window_placement{length: uint32(unsafe.Sizeof(window_placement{})), show: sw_shownormal}
	if saved.IsMaximized {
		placement.show = sw_showmaximized
	}
	placement.normal.left = int32(saved.X)
	placement.normal.top = int32(saved.Y)
	placement.normal.right = int32(saved.X + saved.Width)
	placement.normal.bottom = int32(saved.Y + saved.Height)
	// Moving to a screen with a different scale makes Windows change the size as
	// well. The second time, the window is already on the right screen.
	for range 2 {
		if result, _, err := set_window_placement.Call(hwnd, uintptr(unsafe.Pointer(&placement))); result == 0 {
			log.Printf("Restoring the position of the window: %v", err)
			return
		}
	}
}
