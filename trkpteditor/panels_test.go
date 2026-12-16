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
		{Panels: []panel_id{panel_devices}, Active: panel_devices, Weight: 0.3},
		{Panels: []panel_id{panel_days}, Active: panel_days, Weight: 0.7},
	}
	tester.gui.panels.right.Groups = nil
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
	if !reflect.DeepEqual(panels.floating, []panel_id{panel_devices}) {
		t.Fatalf("%v is floating", panels.floating)
	}
	// The title must still be under the mouse.
	bounds := panels.floating_bounds(panels.panels[panel_devices])
	title := image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+panel_title_dp)
	if !image.Pt(500, 300-test_panels_top).In(title) {
		t.Errorf("the title is at %v", title)
	}

	// Then move it while it floats.
	tester.drag(f32.Pt(500, 300), f32.Pt(540, 330))
	if moved := panels.floating_bounds(panels.panels[panel_devices]); moved != bounds.Add(image.Pt(40, 30)) {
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
		name  string
		drop  f32.Point
		left  [][]panel_id
		right [][]panel_id
	}{
		{"empty side", f32.Pt(990, 300), [][]panel_id{{panel_days}}, [][]panel_id{{panel_devices}}},
		{"as a tab", f32.Pt(100, test_panels_top+10), [][]panel_id{{panel_days, panel_devices}}, nil},
		{"above", f32.Pt(100, test_panels_top+100), [][]panel_id{{panel_devices}, {panel_days}}, nil},
		{"below", f32.Pt(100, 560), [][]panel_id{{panel_days}, {panel_devices}}, nil},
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
	}
}

func TestClosingAndReopeningAPanel(t *testing.T) {
	tester := new_panels_tester(t)
	tester.click(250-panel_title_dp/2, test_panels_top+panel_title_dp/2)
	if tester.gui.panels.is_open(panel_devices) || tester.checked[menu_devices] {
		t.Fatal("the X did not close the panel")
	}
	tester.gui.handle_menu(menu_devices)
	tester.frame()
	if !tester.gui.panels.is_open(panel_devices) || !tester.checked[menu_devices] {
		t.Error("the menu did not open the panel again")
	}
	expect_dock(t, "left", tester.gui.panels.left, []panel_id{panel_devices}, []panel_id{panel_days})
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
	if !close_to(float64(panels.left.Width), 300, 2) {
		t.Errorf("the dock is %v wide, want 300", panels.left.Width)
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
	bounds := panels.floating_bounds(panels.panels[panel_devices])
	if !bounds.In(image.Rect(0, 0, 400, 300)) {
		t.Errorf("the panel is at %v", bounds)
	}
}
