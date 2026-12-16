package main

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

const scroll_test_days = 1000

// scrolling_tester has enough days that the thumb is at its smallest size.
func scrolling_tester(t *testing.T) *editor_tester {
	path := create_test_database(t, "trkpt_test.db", "3")
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	must_exec(t, connection, `
		WITH RECURSIVE numbers(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM numbers WHERE n + 1 < ?)
		INSERT INTO trkpt(device_id, time, lat, lon, accuracy) SELECT 'phone', ? - n * 86400000, 10, 20, 5 FROM numbers
	`, scroll_test_days, december(9, 12, 0).UnixMilli())

	tester := new_panels_tester(t)
	tester.gui.open(path)
	tester.wait(t)
	if count := len(tester.gui.days.rows); count != scroll_test_days {
		t.Fatalf("there are %d days, want %d", count, scroll_test_days)
	}
	return tester
}

// days_list_bounds is where the list is in the window.
func days_list_bounds(tester *editor_tester) (top float32, bottom float32, bar_x float32) {
	bounds := tester.gui.panels.group_bounds[tester.gui.panels.left.Groups[1]]
	top = float32(test_panels_top + bounds.Min.Y + panel_title_dp + 2*pinned_row_dp)
	return top, float32(test_panels_top + bounds.Max.Y), float32(bounds.Max.X - 7)
}

func (tester *editor_tester) hold(kind pointer.Kind, position f32.Point) {
	tester.clock += 10 * time.Millisecond
	tester.router.Queue(pointer.Event{
		Kind: kind, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: position, Time: tester.clock,
	})
	tester.frame()
	tester.frame()
}

func TestGrabbingTheThumbDoesNotMoveTheList(t *testing.T) {
	// Near the top, middle and bottom of the thumb.
	for _, grab := range []float32{5, 18, 32} {
		tester := scrolling_tester(t)
		top, _, x := days_list_bounds(tester)
		tester.hold(pointer.Press, f32.Pt(x, top+grab))
		if first := tester.gui.days.list.Position.First; first != 0 {
			t.Errorf("pressing %v from the top scrolled to row %d", grab, first)
		}
		// One pixel of the track is only a few rows.
		tester.hold(pointer.Move, f32.Pt(x, top+grab+1))
		if first := tester.gui.days.list.Position.First; first > 5 {
			t.Errorf("after grabbing %v from the top, moving one pixel scrolled to row %d", grab, first)
		}
	}
}

func TestTheThumbAndListReachTheEndTogether(t *testing.T) {
	tester := scrolling_tester(t)
	top, bottom, x := days_list_bounds(tester)
	const grab = 10
	thumb := float32(scroll_thumb_min_dp)
	travel := bottom - top - thumb
	list := &tester.gui.days.list

	tester.hold(pointer.Press, f32.Pt(x, top+grab))
	tester.hold(pointer.Move, f32.Pt(x, top+grab+travel/2))
	middle := list.Position.First + list.Position.Count/2
	if middle < scroll_test_days/2-10 || middle > scroll_test_days/2+10 {
		t.Errorf("with the thumb in the middle, row %d is in the middle", middle)
	}

	tester.hold(pointer.Move, f32.Pt(x, top+grab+travel-4))
	if last := list.Position.First + list.Position.Count; last >= scroll_test_days {
		t.Error("the list reached the end before the thumb did")
	}
	tester.hold(pointer.Move, f32.Pt(x, top+grab+travel))
	if last := list.Position.First + list.Position.Count; last != scroll_test_days || list.Position.BeforeEnd {
		t.Errorf("with the thumb at the bottom, the last row is %d", last)
	}

	// Going too far must not change where the thumb is held.
	tester.hold(pointer.Move, f32.Pt(x, bottom+200))
	tester.hold(pointer.Move, f32.Pt(x, top+grab))
	if list.Position.First != 0 || list.Position.Offset != 0 {
		t.Errorf("back at the top, the list is at row %d", list.Position.First)
	}
}

func TestClickingTheTrackMovesTheThumbThere(t *testing.T) {
	tester := scrolling_tester(t)
	top, bottom, x := days_list_bounds(tester)
	tester.hold(pointer.Press, f32.Pt(x, (top+bottom)/2))
	list := &tester.gui.days.list
	middle := list.Position.First + list.Position.Count/2
	if middle < scroll_test_days/2-10 || middle > scroll_test_days/2+10 {
		t.Errorf("after clicking the middle of the track, row %d is in the middle", middle)
	}
}

func TestTheMouseWheelStillScrolls(t *testing.T) {
	tester := scrolling_tester(t)
	top, _, _ := days_list_bounds(tester)
	tester.router.Queue(pointer.Event{
		Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, top+50), Scroll: f32.Pt(0, 10*day_row_dp),
	})
	tester.frame()
	tester.frame()
	if first := tester.gui.days.list.Position.First; first != 10 {
		t.Errorf("scrolled to row %d, want 10", first)
	}
}
