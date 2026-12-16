package main

import (
	"image"
	"math"
	"testing"

	"gioui.org/f32"
)

func close_to(a float64, b float64, tolerance float64) bool {
	return math.Abs(a-b) <= tolerance
}

func test_camera() map_camera {
	return map_camera{
		center:  world_from_lat_lon(34.1, -117.7),
		zoom:    12,
		width:   1000,
		height:  600,
		density: 2,
	}
}

func TestMercatorRoundTrip(t *testing.T) {
	for _, place := range [][2]float64{{0, 0}, {34.1234567, -117.7654321}, {-33.86, 151.21}, {71.1725, 25.784444}} {
		lat, lon := lat_lon_from_world(world_from_lat_lon(place[0], place[1]))
		if !close_to(lat, place[0], 1e-9) || !close_to(lon, place[1], 1e-9) {
			t.Errorf("%v became %v, %v", place, lat, lon)
		}
	}
}

// These tile numbers come from the formula published on the OSM wiki.
func TestMercatorMatchesOSMTileNumbers(t *testing.T) {
	for _, example := range []struct {
		lat, lon float64
		zoom     int
		x, y     int
	}{
		{0, 0, 1, 1, 1},
		{51.5074, -0.1278, 10, 511, 340},
		{34.0522, -118.2437, 12, 702, 1635},
	} {
		point := world_from_lat_lon(example.lat, example.lon)
		count := float64(int(1) << example.zoom)
		x, y := int(point.x*count), int(point.y*count)
		if x != example.x || y != example.y {
			t.Errorf("%v: got tile %d, %d", example, x, y)
		}
	}
}

func TestScreenRoundTrip(t *testing.T) {
	camera := test_camera()
	x, y := camera.screen_from_world(camera.world_from_screen(123, 456))
	if !close_to(x, 123, 1e-4) || !close_to(y, 456, 1e-4) {
		t.Errorf("got %v, %v", x, y)
	}
}

func TestZoomKeepsThePlaceUnderTheCursor(t *testing.T) {
	camera := test_camera()
	before := camera.world_from_screen(800, 100)
	camera.zoom_at(15.3, 800, 100)
	x, y := camera.screen_from_world(before)
	if !close_to(x, 800, 1e-3) || !close_to(y, 100, 1e-3) {
		t.Errorf("the place under the cursor moved to %v, %v", x, y)
	}
}

func TestStepZoomUsesWholeLevels(t *testing.T) {
	for _, example := range []struct {
		from      float64
		direction int
		want      float64
	}{
		{12, 1, 13}, {12.4, 1, 13}, {12.999, 1, 14},
		{12, -1, 11}, {12.4, -1, 12}, {12.001, -1, 11},
		{max_zoom, 1, max_zoom}, {min_zoom, -1, min_zoom},
	} {
		camera := test_camera()
		camera.zoom = example.from
		camera.step_zoom(example.direction, 500, 300)
		if camera.zoom != example.want {
			t.Errorf("from %v, direction %d: got %v, want %v", example.from, example.direction, camera.zoom, example.want)
		}
	}
}

func TestPanMovesWithTheMouse(t *testing.T) {
	camera := test_camera()
	place := camera.world_from_screen(500, 300)
	camera.pan(f32.Pt(40, -25))
	x, y := camera.screen_from_world(place)
	if !close_to(x, 540, 1e-3) || !close_to(y, 275, 1e-3) {
		t.Errorf("the place moved to %v, %v, want 540, 275", x, y)
	}
}

func TestPanStopsAtThePoles(t *testing.T) {
	camera := test_camera()
	camera.zoom = 4
	camera.pan(f32.Pt(0, 1e7))
	if top := camera.world_from_screen(0, 0).y; !close_to(top, 0, 1e-9) {
		t.Errorf("the top of the map is at %v, want 0", top)
	}
}

func test_view(camera map_camera) *map_view {
	return &map_view{camera: camera}
}

func TestVisibleTilesCoverTheScreen(t *testing.T) {
	for _, zoom := range []float64{2, 3.49, 3.51, 12.5, 19, 20, 22.3, max_zoom} {
		camera := test_camera()
		camera.zoom = zoom
		camera.clamp()
		view := test_view(camera)

		covered := 0
		for _, placed := range view.visible_tiles() {
			bounds := view.tile_bounds(placed.key.zoom, placed.column, placed.key.y)
			visible_part := bounds.Intersect(image.Rect(0, 0, 1000, 600))
			covered += visible_part.Dx() * visible_part.Dy()
		}
		if covered != 1000*600 {
			t.Errorf("zoom %v: tiles cover %d pixels of %d", zoom, covered, 1000*600)
		}
	}
}

func TestTilesWrapAcrossThe180thMeridian(t *testing.T) {
	camera := test_camera()
	camera.center = world_from_lat_lon(0, 179.99)
	view := test_view(camera)

	west, east := false, false
	count := 1 << view.tile_zoom()
	for _, placed := range view.visible_tiles() {
		if placed.key.x < 0 || placed.key.x >= count {
			t.Fatalf("tile number %d is outside the world", placed.key.x)
		}
		west = west || placed.key.x == 0
		east = east || placed.key.x == count-1
	}
	if !west || !east {
		t.Errorf("expected tiles from both sides of the meridian")
	}
}

func TestVisibleTilesStartAtTheCenter(t *testing.T) {
	view := test_view(test_camera())
	first := view.visible_tiles()[0]
	count := float64(int(1) << view.tile_zoom())
	if first.key.x != int(view.camera.center.x*count) || first.key.y != int(view.camera.center.y*count) {
		t.Errorf("the first tile was %v", first.key)
	}
}
