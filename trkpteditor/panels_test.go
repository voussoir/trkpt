package main

import (
	"image"
	"reflect"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// In a 1000 by 600 window, the left dock is 250 wide and begins under the
// toolbar.
const test_panels_top = toolbar_height_dp

// new_panels_tester uses a simpler arrangement than the real one.
func new_panels_tester(t *testing.T) *editor_tester {
	tester := new_editor_tester(t)
	tester.gui.panels.left.Groups = []*dock_group{
		{Panels: []panel_id{panel_homepoints}, Active: panel_homepoints, Weight: 0.3},
		{Panels: []panel_id{panel_days}, Active: panel_days, Weight: 0.7},
	}
	tester.gui.panels.right.Groups = nil
	tester.gui.panels.bottom.Groups = nil
	// Short enough to have room to move in the test window.
	tester.gui.panels.panels[panel_homepoints].state.Height = 200
	tester.frame()
	tester.frame()
	return tester
}

func dock_layout(side dock) [][]panel_id {
	var groups [][]panel_id
	for _, group := range side.Groups {
		groups = append(groups, group.Panels)
	}
	return groups
}

func expect_dock(t *testing.T, name string, side dock, want ...[]panel_id) {
	t.Helper()
	if got := dock_layout(side); !reflect.DeepEqual(got, want) {
		t.Errorf("the %s dock has %v, want %v", name, got, want)
	}
}

func TestDraggingAPanelOutMakesItFloat(t *testing.T) {
	tester := new_panels_tester(t)
	panels := tester.gui.panels
	tester.drag(f32.Pt(60, test_panels_top+14), f32.Pt(80, test_panels_top+20), f32.Pt(500, 300))

	expect_dock(t, "left", panels.left, []panel_id{panel_days})
	if !reflect.DeepEqual(panels.floating, []panel_id{panel_homepoints}) {
		t.Fatalf("%v is floating", panels.floating)
	}
	// The title must still be under the mouse.
	bounds := panels.floating_bounds(panels.panels[panel_homepoints])
	title := image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+panel_title_dp)
	if !image.Pt(500, 300-test_panels_top).In(title) {
		t.Errorf("the title is at %v", title)
	}

	// Then move it while it floats.
	tester.drag(f32.Pt(500, 300), f32.Pt(540, 330))
	if moved := panels.floating_bounds(panels.panels[panel_homepoints]); moved != bounds.Add(image.Pt(40, 30)) {
		t.Errorf("it moved from %v to %v", bounds, moved)
	}
}

func TestASmallMovementDoesNotUndock(t *testing.T) {
	tester := new_panels_tester(t)
	tester.drag(f32.Pt(60, test_panels_top+14), f32.Pt(62, test_panels_top+16))
	if len(tester.gui.panels.floating) != 0 {
		t.Error("a click made the panel float")
	}
}

func TestDocking(t *testing.T) {
	middle := f32.Pt(500, 300)
	for _, example := range []struct {
		name   string
		drop   f32.Point
		left   [][]panel_id
		right  [][]panel_id
		bottom [][]panel_id
	}{
		{"empty side", f32.Pt(990, 300), [][]panel_id{{panel_days}}, [][]panel_id{{panel_homepoints}}, nil},
		{"as a tab", f32.Pt(100, test_panels_top+10), [][]panel_id{{panel_days, panel_homepoints}}, nil, nil},
		{"above", f32.Pt(100, test_panels_top+100), [][]panel_id{{panel_homepoints}, {panel_days}}, nil, nil},
		{"bottom", f32.Pt(500, 590), [][]panel_id{{panel_days}}, nil, [][]panel_id{{panel_homepoints}}},
		{"below", f32.Pt(100, 560), [][]panel_id{{panel_days}, {panel_homepoints}}, nil, nil},
	} {
		tester := new_panels_tester(t)
		tester.drag(f32.Pt(60, test_panels_top+14), middle, example.drop)
		if len(tester.gui.panels.floating) != 0 {
			t.Errorf("%s: the panel is still floating", example.name)
		}
		if got := dock_layout(tester.gui.panels.left); !reflect.DeepEqual(got, example.left) {
			t.Errorf("%s: the left dock has %v, want %v", example.name, got, example.left)
		}
		if got := dock_layout(tester.gui.panels.right); !reflect.DeepEqual(got, example.right) {
			t.Errorf("%s: the right dock has %v, want %v", example.name, got, example.right)
		}
		if got := dock_layout(tester.gui.panels.bottom); !reflect.DeepEqual(got, example.bottom) {
			t.Errorf("%s: the bottom dock has %v, want %v", example.name, got, example.bottom)
		}
	}
}

func TestDroppingAPanelBetweenGroups(t *testing.T) {
	first := &dock_group{Panels: []panel_id{panel_days}, Active: panel_days, Weight: 0.4}
	last := &dock_group{Panels: []panel_id{panel_tracks}, Active: panel_tracks, Weight: 0.6}
	area := &panel_area{
		panels: map[panel_id]*panel{
			panel_homepoints: {id: panel_homepoints, state: panel_state{Width: 250}},
		},
	}
	area.left.Groups = []*dock_group{first, last}
	area.floating = []panel_id{panel_homepoints}

	area.drop(panel_homepoints, drop_target{dock: &area.left, position: 1})

	if len(area.left.Groups) != 3 || area.left.Groups[0] != first || area.left.Groups[2] != last {
		t.Fatalf("the left dock has %v, want the new group between the originals", dock_layout(area.left))
	}
	inserted := area.left.Groups[1]
	if !reflect.DeepEqual(inserted.Panels, []panel_id{panel_homepoints}) || inserted.Active != panel_homepoints || inserted.Weight != 1 {
		t.Errorf("the inserted group is %+v", inserted)
	}
	if len(area.floating) != 0 {
		t.Errorf("%v is still floating", area.floating)
	}
}

func TestRaisingAFloatingPanelMovesItToTheFront(t *testing.T) {
	area := &panel_area{floating: []panel_id{panel_days, panel_tracks, panel_details}}
	previous := area.floating
	area.raise(panel_tracks)

	if want := []panel_id{panel_days, panel_details, panel_tracks}; !reflect.DeepEqual(area.floating, want) {
		t.Errorf("%v is floating, want %v", area.floating, want)
	}
	if want := []panel_id{panel_days, panel_tracks, panel_details}; !reflect.DeepEqual(previous, want) {
		t.Errorf("raising the panel changed the previous slice to %v", previous)
	}
}

func TestUndockingPanelsRemovesThemFromTheirGroups(t *testing.T) {
	first := &dock_group{Panels: []panel_id{panel_days, panel_tracks}, Active: panel_days}
	second := &dock_group{Panels: []panel_id{panel_details}, Active: panel_details}
	area := &panel_area{}
	area.left.Groups = []*dock_group{first, second}
	previous_panels := first.Panels
	previous_groups := area.left.Groups

	area.undock(panel_days)
	if want := []panel_id{panel_tracks}; !reflect.DeepEqual(first.Panels, want) || first.Active != panel_tracks {
		t.Errorf("the group has %v with %s active, want %v", first.Panels, first.Active, want)
	}
	if want := []panel_id{panel_days, panel_tracks}; !reflect.DeepEqual(previous_panels, want) {
		t.Errorf("undocking changed the previous panels to %v", previous_panels)
	}
	if len(area.left.Groups) != 2 {
		t.Fatalf("the left dock has %v", dock_layout(area.left))
	}

	area.undock(panel_tracks)
	if len(area.left.Groups) != 1 || area.left.Groups[0] != second {
		t.Errorf("the left dock has %v, want only the other group", dock_layout(area.left))
	}
	if want := []*dock_group{first, second}; !reflect.DeepEqual(previous_groups, want) {
		t.Errorf("undocking changed the previous groups to %v", previous_groups)
	}
}

func TestChoosingTheActivePanel(t *testing.T) {
	for _, example := range []struct {
		name   string
		open   map[panel_id]bool
		active panel_id
		want   panel_id
	}{
		{"active is open later in the group", map[panel_id]bool{panel_days: true, panel_tracks: true}, panel_tracks, panel_tracks},
		{"active is closed", map[panel_id]bool{panel_days: true}, panel_details, panel_days},
		{"fallback skips closed panels", map[panel_id]bool{panel_tracks: true}, panel_details, panel_tracks},
		{"all are closed", map[panel_id]bool{}, panel_days, ""},
	} {
		area := &panel_area{panels: make(map[panel_id]*panel)}
		group := &dock_group{Active: example.active}
		for _, id := range []panel_id{panel_days, panel_tracks, panel_details} {
			area.panels[id] = &panel{id: id, state: panel_state{IsOpen: example.open[id]}}
			group.Panels = append(group.Panels, id)
		}
		if got := area.active_panel(group); got != example.want {
			t.Errorf("%s: got %q, want %q", example.name, got, example.want)
		}
	}
}

func TestOnlyGroupsWithOpenPanelsAreVisible(t *testing.T) {
	area := &panel_area{panels: map[panel_id]*panel{
		panel_days:    {state: panel_state{IsOpen: true}},
		panel_tracks:  {state: panel_state{IsOpen: false}},
		panel_details: {state: panel_state{IsOpen: true}},
	}}
	closed := &dock_group{Panels: []panel_id{panel_tracks}, Active: panel_tracks}
	open_later := &dock_group{Panels: []panel_id{panel_tracks, panel_days}, Active: panel_tracks}
	open := &dock_group{Panels: []panel_id{panel_details}, Active: panel_details}
	side := &dock{Groups: []*dock_group{closed, open_later, open}}

	got := area.visible_groups(side)
	if len(got) != 2 || got[0] != open_later || got[1] != open {
		t.Errorf("the visible groups are %v, want the two groups with open panels in order", got)
	}
}

func TestClosingAndReopeningAPanel(t *testing.T) {
	tester := new_panels_tester(t)
	tester.click(250-panel_title_dp/2, test_panels_top+panel_title_dp/2)
	if tester.gui.panels.is_open(panel_homepoints) || tester.checked[menu_homepoints] {
		t.Fatal("the X did not close the panel")
	}
	tester.gui.handle_menu(menu_homepoints)
	tester.frame()
	if !tester.gui.panels.is_open(panel_homepoints) || !tester.checked[menu_homepoints] {
		t.Error("the menu did not open the panel again")
	}
	expect_dock(t, "left", tester.gui.panels.left, []panel_id{panel_homepoints}, []panel_id{panel_days})
}

func TestHidePanelsGivesTheMapTheWindow(t *testing.T) {
	tester := new_panels_tester(t)
	if width := tester.gui.view.camera.width; width != 750 {
		t.Errorf("the map is %v wide, want 750", width)
	}
	tester.gui.handle_menu(menu_hide_panels)
	tester.frame()
	if width := tester.gui.view.camera.width; width != 1000 {
		t.Errorf("with panels hidden, the map is %v wide, want 1000", width)
	}
	tester.gui.handle_menu(menu_hide_panels)
	tester.frame()
	if width := tester.gui.view.camera.width; width != 750 {
		t.Errorf("with panels back, the map is %v wide, want 750", width)
	}
}

func TestFloatingPanelsBlockTheMap(t *testing.T) {
	tester := new_panels_tester(t)
	tester.drag(f32.Pt(60, test_panels_top+14), f32.Pt(500, 300))
	camera := tester.gui.view.camera

	inside := f32.Pt(500, 300+panel_title_dp+60)
	tester.drag(inside, inside.Add(f32.Pt(60, 40)))
	tester.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: inside, Scroll: f32.Pt(0, -240)})
	tester.frame()
	tester.frame()
	if tester.gui.view.camera != camera {
		t.Error("the mouse reached the map through a panel")
	}

	outside := f32.Pt(900, 560)
	tester.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: outside, Scroll: f32.Pt(0, -240)})
	tester.frame()
	tester.frame()
	if tester.gui.view.camera.zoom != camera.zoom+1 {
		t.Error("the map did not zoom outside the panel")
	}
}

func TestResizingPanels(t *testing.T) {
	tester := new_panels_tester(t)
	panels := tester.gui.panels
	tester.drag(f32.Pt(249, 400), f32.Pt(300, 400))
	if !close_to(float64(panels.left.Size), 300, 2) {
		t.Errorf("the dock is %v wide, want 300", panels.left.Size)
	}

	border := panels.group_bounds[panels.left.Groups[0]].Max.Y
	tester.drag(f32.Pt(100, float32(test_panels_top+border)), f32.Pt(100, float32(test_panels_top+border+50)))
	if moved := panels.group_bounds[panels.left.Groups[0]].Max.Y; moved < border+48 || moved > border+52 {
		t.Errorf("the border moved from %d to %d, want 50 lower", border, moved)
	}
}

func TestPanelsStayInsideASmallerWindow(t *testing.T) {
	tester := new_panels_tester(t)
	tester.drag(f32.Pt(60, test_panels_top+14), f32.Pt(500, 300), f32.Pt(900, 500))
	panels := tester.gui.panels
	panels.size = image.Pt(400, 300)
	bounds := panels.floating_bounds(panels.panels[panel_homepoints])
	if !bounds.In(image.Rect(0, 0, 400, 300)) {
		t.Errorf("the panel is at %v", bounds)
	}
}

func TestBottomDock(t *testing.T) {
	tester := new_editor_tester(t)
	panels := tester.gui.panels
	expect_dock(t, "bottom", panels.bottom, []panel_id{panel_timeline})
	top := float32(600 - panels.dock_size(&panels.bottom))
	if height := tester.gui.view.camera.height; height != float64(top)-toolbar_height_dp {
		t.Errorf("the map is %v high, and the bottom dock begins at %v", height, top)
	}

	// Details goes to the right of the timeline, in the same dock.
	tester.drag(f32.Pt(800, test_panels_top+14), f32.Pt(500, 300), f32.Pt(900, top+50))
	expect_dock(t, "bottom", panels.bottom, []panel_id{panel_timeline}, []panel_id{panel_details})
	first := panels.group_bounds[panels.bottom.Groups[0]]
	second := panels.group_bounds[panels.bottom.Groups[1]]
	if first.Max.X != second.Min.X || first.Min.Y != second.Min.Y || second.Max.X != 1000 {
		t.Errorf("the groups are at %v and %v", first, second)
	}

	// Move the border between them, and then make the dock taller.
	border := float32(first.Max.X)
	tester.drag(f32.Pt(border, top+50), f32.Pt(border+100, top+50))
	if moved := panels.group_bounds[panels.bottom.Groups[0]].Max.X; moved < first.Max.X+98 || moved > first.Max.X+102 {
		t.Errorf("the border moved from %d to %d, want 100 further", first.Max.X, moved)
	}
	tester.drag(f32.Pt(300, top), f32.Pt(300, top-60))
	if grown := panels.dock_size(&panels.bottom) - int(600-top); grown < 58 || grown > 62 {
		t.Errorf("the dock grew by %d, want 60", grown)
	}

	// And dropped on its title, as a tab.
	top = float32(600 - panels.dock_size(&panels.bottom))
	x := float32(panels.group_bounds[panels.bottom.Groups[1]].Min.X)
	tester.drag(f32.Pt(x+20, top+14), f32.Pt(500, 300), f32.Pt(30, top+10))
	expect_dock(t, "bottom", panels.bottom, []panel_id{panel_timeline, panel_details})
}

func TestTheTimelineFloatsAndComesBack(t *testing.T) {
	tester := new_editor_tester(t)
	tester.gui.open(two_device_database(t))
	tester.wait(t)
	panels := tester.gui.panels
	top := float32(600 - panels.dock_size(&panels.bottom))
	tester.drag(f32.Pt(20, top+14), f32.Pt(400, 200))
	expect_dock(t, "bottom", panels.bottom)
	if !reflect.DeepEqual(panels.floating, []panel_id{panel_timeline}) {
		t.Fatalf("%v is floating", panels.floating)
	}
	if height := tester.gui.view.camera.height; height != 600-toolbar_height_dp {
		t.Errorf("the map is %v high, want all of it", height)
	}

	// It still works while it floats.
	line := &tester.gui.timeline
	bounds := panels.floating_bounds(panels.panels[panel_timeline])
	graph := func(moment int64) f32.Point {
		return f32.Pt(
			float32(bounds.Min.X+line.graph_left)+float32(line.graph_x(moment)),
			float32(toolbar_height_dp+bounds.Max.Y-timeline_axis_dp-30),
		)
	}
	tester.drag(graph(at_hour(9, 0)), graph(at_hour(9, 8)))
	tester.wait(t)
	expect_times(t, tester, time_range{at_hour(9, 8), at_hour(10, 0)})

	title := f32.Pt(float32(bounds.Min.X+20), float32(toolbar_height_dp+bounds.Min.Y+14))
	tester.drag(title, f32.Pt(500, 300), f32.Pt(500, 595))
	expect_dock(t, "bottom", panels.bottom, []panel_id{panel_timeline})
}
