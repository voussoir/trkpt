#import <AppKit/AppKit.h>
#import <objc/runtime.h>

#include "_cgo_export.h"
#include "window_darwin.h"

@interface TrkpteditorMenuTarget : NSObject
- (void)choose:(NSMenuItem *)sender;
- (void)popUp:(NSMenu *)menu;
@end

@implementation TrkpteditorMenuTarget
- (void)choose:(NSMenuItem *)sender {
	trkpteditor_menu_chosen((int)sender.tag);
}

// This waits until the menu is closed.
- (void)popUp:(NSMenu *)menu {
	[menu popUpMenuPositioningItem:nil atLocation:[NSEvent mouseLocation] inView:nil];
}
@end

// Some items show a key that works without Cmd. The program handles those keys
// itself, because they might be meant for a text field.
@interface TrkpteditorMenu : NSMenu
@end

@implementation TrkpteditorMenu
- (BOOL)performKeyEquivalent:(NSEvent *)event {
	if (!(event.modifierFlags & NSEventModifierFlagCommand)) {
		return NO;
	}
	return [super performKeyEquivalent:event];
}
@end

// Menu items don't keep their targets alive.
static TrkpteditorMenuTarget *target;
static NSMenu *current_menu;
static NSMenu *recent_menu;

// All of these must be called on the main thread.

void trkpteditor_menu_add(const char *title) {
	if (target == nil) {
		target = [[TrkpteditorMenuTarget alloc] init];
	}
	current_menu = [[TrkpteditorMenu alloc] initWithTitle:@(title)];
	current_menu.autoenablesItems = NO;
	NSMenuItem *container = [[NSMenuItem alloc] initWithTitle:@(title) action:nil keyEquivalent:@""];
	container.submenu = current_menu;
	[NSApp.mainMenu addItem:container];
}

static NSMenuItem *add_item(NSString *label, NSString *shortcut, int action) {
	NSMenuItem *item = [current_menu addItemWithTitle:label action:@selector(choose:) keyEquivalent:shortcut];
	item.target = target;
	item.tag = action;
	item.enabled = action != 0;
	return item;
}

void trkpteditor_menu_add_item(const char *label, const char *shortcut, int action) {
	add_item(@(label), @(shortcut), action);
	if (strcmp(shortcut, "+") == 0) {
		// Let the shortcut work without holding Shift as well.
		NSMenuItem *alternative = add_item(@(label), @"=", action);
		alternative.hidden = YES;
		alternative.allowsKeyEquivalentWhenHidden = YES;
	}
}

// This is for the item that was added last.
void trkpteditor_menu_show_key(const char *key, int has_shift, int has_alt) {
	NSMenuItem *item = current_menu.itemArray.lastObject;
	item.keyEquivalent = @(key);
	item.keyEquivalentModifierMask =
		(has_shift ? NSEventModifierFlagShift : 0) | (has_alt ? NSEventModifierFlagOption : 0);
}

void trkpteditor_menu_add_separator(void) {
	[current_menu addItem:[NSMenuItem separatorItem]];
}

void trkpteditor_menu_add_recent(const char *label) {
	recent_menu = [[NSMenu alloc] initWithTitle:@(label)];
	recent_menu.autoenablesItems = NO;
	NSMenuItem *container = [current_menu addItemWithTitle:@(label) action:nil keyEquivalent:@""];
	container.submenu = recent_menu;
}

// Items that are added after this replace the recent files.
void trkpteditor_recent_begin(void) {
	current_menu = recent_menu;
	[recent_menu removeAllItems];
}

static void for_each_item(int action, void (^use)(NSMenuItem *)) {
	for (NSMenuItem *container in NSApp.mainMenu.itemArray) {
		for (NSMenuItem *item in container.submenu.itemArray) {
			if (item.target == target && item.tag == action) {
				use(item);
			}
		}
	}
}

void trkpteditor_menu_set_enabled(int action, int enabled) {
	for_each_item(action, ^(NSMenuItem *item) {
		item.enabled = enabled != 0;
	});
}

void trkpteditor_menu_set_checked(int action, int checked) {
	for_each_item(action, ^(NSMenuItem *item) {
		item.state = checked ? NSControlStateValueOn : NSControlStateValueOff;
	});
}

static BOOL has_unsaved;
static int quit_action;

void trkpteditor_set_unsaved(int unsaved) {
	has_unsaved = unsaved != 0;
}

static NSApplicationTerminateReply should_terminate(id self, SEL command, NSApplication *sender) {
	if (!has_unsaved) {
		trkpteditor_report_window();
		return NSTerminateNow;
	}
	// Ask first. The program closes itself afterwards.
	trkpteditor_menu_chosen(quit_action);
	return NSTerminateCancel;
}

// This covers the Quit menu, quitting from the Dock, and logging out.
void trkpteditor_watch_quit(int action) {
	quit_action = action;
	id<NSApplicationDelegate> delegate = NSApp.delegate;
	class_addMethod([delegate class], @selector(applicationShouldTerminate:), (IMP)should_terminate, "Q@:@");
	// NSApplication only looks for the method when the delegate is set.
	NSApp.delegate = nil;
	NSApp.delegate = delegate;
}

void trkpteditor_ask(CFTypeRef view_ref, const char *message, const char *yes, const char *no) {
	NSView *view = (__bridge NSView *)view_ref;
	NSAlert *alert = [[NSAlert alloc] init];
	alert.alertStyle = NSAlertStyleWarning;
	alert.messageText = @(message);
	[alert addButtonWithTitle:@(yes)];
	[alert addButtonWithTitle:@"Cancel"].keyEquivalent = @"\033";
	BOOL has_no = strlen(no) > 0;
	if (has_no) {
		[alert addButtonWithTitle:@(no)];
	}
	[alert beginSheetModalForWindow:view.window completionHandler:^(NSModalResponse response) {
		// These match prompt_answer.
		int answer = 0;
		if (response == NSAlertFirstButtonReturn) {
			answer = 1;
		} else if (response == NSAlertThirdButtonReturn) {
			answer = 2;
		}
		trkpteditor_answered(answer);
	}];
}

void trkpteditor_popup_begin(void) {
	current_menu = [[NSMenu alloc] initWithTitle:@""];
	current_menu.autoenablesItems = NO;
}

void trkpteditor_popup_show(void) {
	// The program is waiting for this function, so the menu has to be shown later.
	// Gio draws from the main dispatch queue, which would be blocked if the menu
	// was shown from there too.
	[target performSelectorOnMainThread:@selector(popUp:) withObject:current_menu waitUntilDone:NO];
}
