#import <AppKit/AppKit.h>

#include "_cgo_export.h"

@interface TrkpteditorMenuTarget : NSObject
- (void)choose:(NSMenuItem *)sender;
@end

@implementation TrkpteditorMenuTarget
- (void)choose:(NSMenuItem *)sender {
	trkpteditor_menu_chosen((int)sender.tag);
}
@end

// Menu items don't keep their targets alive.
static TrkpteditorMenuTarget *target;
static NSMenu *current_menu;

// All of these must be called on the main thread.

void trkpteditor_menu_add(const char *title) {
	if (target == nil) {
		target = [[TrkpteditorMenuTarget alloc] init];
	}
	current_menu = [[NSMenu alloc] initWithTitle:@(title)];
	current_menu.autoenablesItems = NO;
	NSMenuItem *container = [[NSMenuItem alloc] initWithTitle:@(title) action:nil keyEquivalent:@""];
	container.submenu = current_menu;
	[NSApp.mainMenu addItem:container];
}

static NSMenuItem *add_item(NSString *label, NSString *shortcut, int action) {
	NSMenuItem *item = [current_menu addItemWithTitle:label action:@selector(choose:) keyEquivalent:shortcut];
	item.target = target;
	item.tag = action;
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

void trkpteditor_menu_add_separator(void) {
	[current_menu addItem:[NSMenuItem separatorItem]];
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
