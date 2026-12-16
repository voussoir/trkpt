package main

import (
	"image"
	"math"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	scroll_bar_dp       = 12
	scroll_thumb_dp     = 6
	scroll_thumb_min_dp = 36
)

// A scroll_list is a column of rows with a scrollbar.
//
// Gio has a scrollbar too, but it doesn't work well with long lists. It draws the
// thumb larger than its true size, so that it can be grabbed, but then scrolls as
// if it were the true size.
type scroll_list struct {
	layout.List

	bar drag_area
	// Where the thumb is being held, in pixels from its top.
	grab float32
	// Where the top of the thumb has been dragged to.
	dragged_to float32

	// These are from the last time it was drawn.
	view_height int
	row_count   int
}

// scroll_metrics are all in pixels.
type scroll_metrics struct {
	thumb_height float32
	// How far the top of the thumb can move, and how far the rows can.
	thumb_travel float32
	row_travel   float32
	// How far the rows have moved.
	scrolled float32
}

// show_row scrolls just far enough to show a whole row.
func (list *scroll_list) show_row(row int) {
	position := &list.Position
	switch {
	case row <= position.First:
		position.First, position.Offset = row, 0
	case position.Count > 2 && row >= position.First+position.Count-1:
		// The last row that is showing may be cut off.
		position.First, position.Offset = row-position.Count+2, 0
	}
}

// measure returns false if every row fits without scrolling.
func (list *scroll_list) measure(thumb_minimum int) (scroll_metrics, bool) {
	// The length is exact when every row has the same height, which is so for all
	// of the long lists.
	length := float32(list.Position.Length)
	height := float32(list.view_height)
	if list.row_count == 0 || length <= height || height <= 0 {
		return scroll_metrics{}, false
	}
	thumb := min(height, max(float32(thumb_minimum), height*height/length))
	row_height := length / float32(list.row_count)
	travel := length - height
	scrolled := float32(list.Position.First)*row_height + float32(list.Position.Offset)
	return scroll_metrics{
		thumb_height: thumb,
		thumb_travel: height - thumb,
		row_travel:   travel,
		scrolled:     max(0, min(travel, scrolled)),
	}, true
}

func (metrics scroll_metrics) thumb_top() float32 {
	return metrics.thumb_travel * metrics.scrolled / metrics.row_travel
}

// scroll_to moves the rows to match the top of the thumb.
func (list *scroll_list) scroll_to(metrics scroll_metrics, thumb_top float32) {
	if metrics.thumb_travel <= 0 {
		return
	}
	target := float64(metrics.row_travel) * float64(thumb_top/metrics.thumb_travel)
	row_height := float64(list.Position.Length) / float64(list.row_count)
	first := math.Floor(target / row_height)
	list.Position.First = int(first)
	list.Position.Offset = int(math.Round(target - first*row_height))
	list.Position.BeforeEnd = true
}

func (list *scroll_list) handle_bar(gtx layout.Context) {
	for _, moved := range list.bar.events(gtx) {
		metrics, ok := list.measure(gtx.Dp(scroll_thumb_min_dp))
		if !ok {
			continue
		}
		switch moved.kind {
		case pointer.Press:
			list.grab = moved.position.Y - metrics.thumb_top()
			list.dragged_to = metrics.thumb_top()
			if list.grab >= 0 && list.grab <= metrics.thumb_height {
				continue
			}
			// A click elsewhere on the track brings the middle of the thumb there.
			list.grab = metrics.thumb_height / 2
		case pointer.Drag:
		default:
			continue
		}
		list.dragged_to = max(0, min(metrics.thumb_travel, moved.position.Y-list.grab))
		list.scroll_to(metrics, list.dragged_to)
	}
}

func (list *scroll_list) layout(gtx layout.Context, count int, element layout.ListElement) layout.Dimensions {
	list.handle_bar(gtx)

	size := gtx.Constraints.Max
	bar_width := gtx.Dp(scroll_bar_dp)
	list.Axis = layout.Vertical
	list.view_height = size.Y
	list.row_count = count
	rows_gtx := gtx
	rows_gtx.Constraints = layout.Exact(image.Pt(max(0, size.X-bar_width), size.Y))
	list.List.Layout(rows_gtx, count, element)

	metrics, ok := list.measure(gtx.Dp(scroll_thumb_min_dp))
	if !ok {
		return layout.Dimensions{Size: size}
	}
	top := metrics.thumb_top()
	value := theme.scrollbar
	if list.bar.is_pressed {
		// Rows move by whole pixels, which would make the thumb shake.
		top = list.dragged_to
		value = theme.text_faded
	}
	width := gtx.Dp(scroll_thumb_dp)
	left := size.X - (bar_width+width)/2
	thumb := image.Rect(
		left, int(math.Round(float64(top))),
		left+width, int(math.Round(float64(top+metrics.thumb_height))),
	)
	paint.FillShape(gtx.Ops, value, clip.UniformRRect(thumb, width/2).Op(gtx.Ops))
	list.bar.layout(gtx, image.Rect(size.X-bar_width, 0, size.X, size.Y), image.Point{}, pointer.CursorDefault)
	return layout.Dimensions{Size: size}
}
