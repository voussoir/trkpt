#import <AppKit/AppKit.h>

#include "_cgo_export.h"

// This sees the events just before Gio does. Gio ignores pinches, and doesn't say
// what kind of device is scrolling.
void trkpteditor_watch_touchpad(CFTypeRef view_ref) {
	__weak NSView *view = (__bridge NSView *)view_ref;
	NSEventMask mask = NSEventMaskScrollWheel | NSEventMaskMagnify;
	[NSEvent addLocalMonitorForEventsMatchingMask:mask handler:^NSEvent *(NSEvent *event) {
		if (view == nil || event.window != view.window) {
			return event;
		}
		if (event.type == NSEventTypeMagnify) {
			trkpteditor_pinched(event.magnification);
		} else {
			// Only fingers have phases. Wheels don't.
			trkpteditor_scrolled(event.phase != NSEventPhaseNone || event.momentumPhase != NSEventPhaseNone);
		}
		return event;
	}];
}
