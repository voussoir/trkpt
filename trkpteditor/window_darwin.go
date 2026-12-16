package main

/*
#include <CoreFoundation/CoreFoundation.h>

void trkpteditor_watch_window(CFTypeRef view);
void trkpteditor_restore_window(CFTypeRef view, int x, int y, int width, int height, int maximized);
*/
import "C"

// There is only one window.
var mac_save_window func(window_state)

// watch_window must be called on the main thread.
func watch_window(view uintptr, saved *window_state, save func(window_state)) {
	mac_save_window = save
	if saved.is_sensible() {
		C.trkpteditor_restore_window(
			C.CFTypeRef(view), C.int(saved.X), C.int(saved.Y), C.int(saved.Width), C.int(saved.Height),
			c_bool(saved.IsMaximized),
		)
	}
	C.trkpteditor_watch_window(C.CFTypeRef(view))
}

//export trkpteditor_window_closing
func trkpteditor_window_closing(x C.int, y C.int, width C.int, height C.int, maximized C.int) {
	if mac_save_window != nil {
		mac_save_window(window_state{
			X: int(x), Y: int(y), Width: int(width), Height: int(height), IsMaximized: maximized != 0,
		})
	}
}
