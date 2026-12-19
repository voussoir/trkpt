package main

import (
	"image"
	"testing"
)

func TestSelectedDotsNearEachOtherAreDrawnOnce(t *testing.T) {
	camera := map_camera{center: world_point{x: 0.5, y: 0.5}, zoom: 10, density: 1, width: 800, height: 600}
	layer := &dot_layer{is_selected: true}
	var dots []dot
	for x := 0.0; x < 70; x += 0.25 {
		dots = append(dots, dot{position: camera.world_from_screen(400+x, 300)})
	}
	layer.set(dots)
	layer.tiles.center = camera.center
	layer.tiles.scale = camera.world_size()
	places := layer.find_places(&camera, image.Rect(-400, -300, 400, 300))
	// The circles have a radius of 7, so this is one for every 3.5 pixels.
	if count := len(places[0]); count < 20 || count > 22 {
		t.Errorf("%d circles are drawn, want about 21", count)
	}
	if places[0][0] != (pixel_point{}) {
		t.Errorf("the first circle is at %v", places[0][0])
	}
}

func TestPreviewEraseHidesSelectedDots(t *testing.T) {
	camera := map_camera{center: world_point{x: 0.5, y: 0.5}, zoom: 10, density: 1, width: 800, height: 600}
	layer := &dot_layer{is_selected: true}
	var dots []dot
	for index, x := range []float32{400, 450, 500} {
		dots = append(dots, dot{id: int64(index + 1), position: camera.world_from_screen(float64(x), 300)})
	}
	layer.set(dots)
	layer.tiles.center = camera.center
	layer.tiles.scale = camera.world_size()
	layer.preview_erase(map[int64]bool{2: true})
	places := layer.find_places(&camera, image.Rect(-400, -300, 400, 300))
	if len(places[0]) != 2 {
		t.Errorf("%d selected circles are drawn, want 2", len(places[0]))
	}
}
