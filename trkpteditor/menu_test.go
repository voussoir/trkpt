package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
)

func TestMenuItemsAreDistinct(t *testing.T) {
	actions := make(map[menu_action]bool)
	shortcuts := make(map[string]bool)
	for _, contents := range application_menus(true) {
		letters := make(map[string]bool)
		for _, item := range contents.items {
			if item.is_separator() {
				continue
			}
			_, after, found := strings.Cut(item.label, "&")
			if !found || after == "" {
				t.Errorf("%q has no letter marked with &", item.label)
				continue
			}
			letter := strings.ToLower(after[:1])
			_, shortcut, _ := strings.Cut(item.windows_label(), "\t")
			if letters[letter] || actions[item.action] || (shortcut != "" && shortcuts[shortcut]) {
				t.Errorf("%q repeats the letter, action or shortcut of another item", item.label)
			}
			letters[letter] = true
			actions[item.action] = true
			shortcuts[shortcut] = true
		}
	}
}

func TestMenuLabels(t *testing.T) {
	for _, example := range []struct {
		item menu_item
		want string
	}{
		{menu_item{label: "&Open...", shortcut: "O"}, "&Open...\tCtrl+O"},
		{menu_item{label: "Zoom &in", shortcut: "+"}, "Zoom &in\tCtrl+Plus"},
		{menu_item{label: "Zoom &out", shortcut: "-"}, "Zoom &out\tCtrl+Minus"},
		{menu_item{label: "&Lasso", plain_key: "L"}, "&Lasso\tL"},
		{menu_item{label: "&Delete", plain_key: key.NameDeleteForward}, "&Delete\tDel"},
		{menu_item{label: "&Back", plain_key: key.NameLeftArrow, has_alt: true}, "&Back\tAlt+Left"},
		{menu_item{label: "&Restore", plain_key: key.NameDeleteForward, has_shift: true}, "&Restore\tShift+Del"},
		{menu_item{label: "Ne&xt", shortcut: "[", has_shift: true}, "Ne&xt\tCtrl+Shift+["},
		{menu_item{label: "&Devices"}, "&Devices"},
	} {
		if got := example.item.windows_label(); got != example.want {
			t.Errorf("got %q, want %q", got, example.want)
		}
	}
	if got := without_mnemonic("Zoom &in"); got != "Zoom in" {
		t.Errorf("without & the label is %q", got)
	}
}

func TestMenuQueue(t *testing.T) {
	changes := make(chan struct{}, 2)
	queue := menu_queue{changed: func() { changes <- struct{}{} }}
	queue.choose(menu_open)
	queue.choose(menu_zoom_in)
	if chosen := queue.take(); !reflect.DeepEqual(chosen, []menu_action{menu_open, menu_zoom_in}) {
		t.Errorf("chose %v", chosen)
	}
	if chosen := queue.take(); len(chosen) != 0 {
		t.Errorf("then chose %v", chosen)
	}
	for range 2 {
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			t.Fatal("the window was not asked to redraw")
		}
	}
}

// Native menus report choices on the window's own thread. If that waited for the
// window to redraw, the program would freeze.
func TestMenuQueueDoesNotWaitForTheRedraw(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	queue := menu_queue{changed: func() { <-release }}
	finished := make(chan struct{})
	go func() {
		queue.choose(menu_open)
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("choosing a menu item waited for the redraw")
	}
}
