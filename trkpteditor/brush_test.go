package main

import (
	"testing"

	"gioui.org/f32"
)

func TestSelectedDotsNearEachOtherAreDrawnOnce(t *testing.T) {
	camera := map_camera{center: world_point{x: 0.5, y: 0.5}, zoom: 10, density: 1, width: 800, height: 600}
	layer := &dot_layer{is_selected: true}
	var dots []dot
	for x := 0.0; x < 70; x += 0.25 {
		dots = append(dots, dot{position: camera.world_from_screen(400+x, 300)})
	}
	layer.set(dots)
	layer.prepare(&camera)
	places := layer.find_places(&camera)
	// The circles have a radius of 7, so this is one for every 3.5 pixels.
	if count := len(places[0]); count < 20 || count > 22 {
		t.Errorf("%d circles are drawn, want about 21", count)
	}
	if places[0][0] != (f32.Point{}) {
		t.Errorf("the first circle is at %v", places[0][0])
	}
}
