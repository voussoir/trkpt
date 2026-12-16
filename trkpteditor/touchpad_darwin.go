package main

/*
#include <CoreFoundation/CoreFoundation.h>

void trkpteditor_watch_touchpad(CFTypeRef view);
*/
import "C"

import "math"

var mac_touchpad *touchpad

// watch_touchpad must be called on the main thread.
func watch_touchpad(view uintptr, pad *touchpad) {
	mac_touchpad = pad
	C.trkpteditor_watch_touchpad(C.CFTypeRef(view))
}

// swipe_pixels is how far the map moves for each unit of scrolling. Macs already
// measure swipes in pixels, so the map follows the fingers.
func swipe_pixels(density float64) float64 {
	return 1
}

//export trkpteditor_scrolled
func trkpteditor_scrolled(is_swipe C.int) {
	mac_touchpad.is_swiping.Store(is_swipe != 0)
}

//export trkpteditor_pinched
func trkpteditor_pinched(magnification C.double) {
	// This is how much larger things should become, such as 0.02 for 2%.
	mac_touchpad.pinched(math.Log2(math.Max(0.1, 1+float64(magnification))))
}
