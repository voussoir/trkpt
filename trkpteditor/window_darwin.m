#import <AppKit/AppKit.h>

#include "_cgo_export.h"
#include "window_darwin.h"

static __weak NSWindow *watched;
// The frame from before the window was zoomed, which macOS doesn't reveal.
static NSRect normal_frame;
static int change_count;

static BOOL is_normal(NSWindow *window) {
	return !window.zoomed && !window.miniaturized && (window.styleMask & NSWindowStyleMaskFullScreen) == 0;
}

static void frame_changed(void) {
	// Zooming is animated, and looks like ordinary resizing until it has finished.
	int count = ++change_count;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC / 2), dispatch_get_main_queue(), ^{
		NSWindow *window = watched;
		if (count == change_count && window != nil && is_normal(window)) {
			normal_frame = window.frame;
		}
	});
}

void trkpteditor_report_window(void) {
	NSWindow *window = watched;
	if (window == nil) {
		return;
	}
	if (is_normal(window)) {
		normal_frame = window.frame;
	}
	BOOL is_full_screen = (window.styleMask & NSWindowStyleMaskFullScreen) != 0;
	trkpteditor_window_closing(
		(int)round(normal_frame.origin.x), (int)round(normal_frame.origin.y),
		(int)round(normal_frame.size.width), (int)round(normal_frame.size.height),
		window.zoomed && !is_full_screen
	);
}

// The window isn't finished when Gio first mentions it, and Gio would change its
// frame afterwards. Both of these wait for that.

void trkpteditor_watch_window(CFTypeRef view_ref) {
	NSView *view = (__bridge NSView *)view_ref;
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *window = view.window;
		if (window == nil) {
			return;
		}
		watched = window;
		if (normal_frame.size.width == 0) {
			normal_frame = window.frame;
		}
		NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
		for (NSNotificationName name in @[NSWindowDidMoveNotification, NSWindowDidResizeNotification]) {
			[center addObserverForName:name object:window queue:nil usingBlock:^(NSNotification *note) {
				frame_changed();
			}];
		}
		[center addObserverForName:NSWindowWillCloseNotification object:window queue:nil usingBlock:^(NSNotification *note) {
			trkpteditor_report_window();
		}];
	});
}

// is_reachable is whether enough of the title bar is on a screen to drag it.
static BOOL is_reachable(NSRect frame) {
	NSRect title = NSMakeRect(NSMinX(frame), NSMaxY(frame) - 28, NSWidth(frame), 28);
	for (NSScreen *screen in NSScreen.screens) {
		NSRect shared = NSIntersectionRect(title, screen.visibleFrame);
		if (NSWidth(shared) >= 80 && NSHeight(shared) >= 14) {
			return YES;
		}
	}
	return NO;
}

void trkpteditor_restore_window(CFTypeRef view_ref, int x, int y, int width, int height, int maximized) {
	NSView *view = (__bridge NSView *)view_ref;
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *window = view.window;
		if (window == nil) {
			return;
		}
		NSRect frame = NSMakeRect(x, y, width, height);
		[window setFrame:frame display:YES];
		if (!is_reachable(frame)) {
			[window center];
		}
		normal_frame = window.frame;
		if (maximized && !window.zoomed) {
			[window zoom:nil];
		}
	});
}
