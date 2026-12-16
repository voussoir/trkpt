package main

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMenuItemsAreDistinct(t *testing.T) {
	actions := make(map[menu_action]bool)
	shortcuts := make(map[string]bool)
	for _, contents := range application_menus(true) {
		letters := make(map[string]bool)
		for _, item := range contents.items {
			_, after, found := strings.Cut(item.label, "&")
			if !found || after == "" {
				t.Errorf("%q has no letter marked with &", item.label)
				continue
			}
			letter := strings.ToLower(after[:1])
			if letters[letter] || actions[item.action] || shortcuts[string(item.shortcut)] {
				t.Errorf("%q repeats the letter, action or shortcut of another item", item.label)
			}
			letters[letter] = true
			actions[item.action] = true
			shortcuts[string(item.shortcut)] = true
		}
	}
}

func TestMenuLabels(t *testing.T) {
	var labels []string
	for _, contents := range application_menus(true) {
		for _, item := range contents.items {
			labels = append(labels, item.windows_label())
		}
	}
	want := []string{
		"&Open...\tCtrl+O", "&Quit\tCtrl+Q",
		"Zoom &in\tCtrl+Plus", "Zoom &out\tCtrl+Minus", "&Fit track\tCtrl+0",
	}
	if !reflect.DeepEqual(labels, want) {
		t.Errorf("the labels are %q", labels)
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
