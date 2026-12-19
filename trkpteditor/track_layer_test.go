package main

import (
	"image"
	"math"
	"reflect"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func test_track(device_index int, points ...[3]float64) device_track {
	track := device_track{device_id: "phone", device_index: device_index}
	for _, point := range points {
		track.points = append(track.points, trkpt{
			time: int64(point[0] * 60 * 1000),
			lat:  point[1],
			lon:  point[2],
		})
	}
	return track
}

func TestLinesBreakAtGapsOverFiveMinutes(t *testing.T) {
	layer := new_track_layer()
	layer.set_tracks([]device_track{test_track(0,
		[3]float64{0, 10, 20},
		[3]float64{5, 10.1, 20},
		[3]float64{10.001, 10.2, 20},
		[3]float64{11, 10.3, 20},
		[3]float64{60, 10.4, 20},
	)})
	track := layer.tracks[0]
	if want := []int{0, 2, 4}; !reflect.DeepEqual(track.segments, want) {
		t.Errorf("segments begin at %v, want %v", track.segments, want)
	}
	if track.segment_end(0) != 2 || track.segment_end(2) != 5 {
		t.Errorf("segments end at %d and %d", track.segment_end(0), track.segment_end(2))
	}
}

func TestTracksCrossThe180thMeridianDirectly(t *testing.T) {
	layer := new_track_layer()
	layer.set_tracks([]device_track{
		test_track(0, [3]float64{0, 0, 179.9}, [3]float64{1, 0, -179.9}, [3]float64{2, 0, 179.95}),
		test_track(1, [3]float64{0, 0, -179.8}),
	})
	if width := layer.bounds.max.x - layer.bounds.min.x; !close_to(width, 0.3/360, 1e-9) {
		t.Errorf("the tracks are %v degrees wide, want 0.3", width*360)
	}
}

func layout_tracks(layer *track_layer, camera *map_camera) {
	var operations op.Ops
	gtx := layout.Context{
		Ops:         &operations,
		Metric:      unit.Metric{PxPerDp: float32(camera.density), PxPerSp: float32(camera.density)},
		Constraints: layout.Exact(image.Pt(int(camera.width), int(camera.height))),
	}
	layer.layout_lines(gtx, camera)
	layer.layout_markers(gtx, camera)
}

func TestPanningReusesTheDrawing(t *testing.T) {
	layer := new_track_layer()
	layer.set_tracks([]device_track{test_track(0, [3]float64{0, 34.1, -117.7}, [3]float64{1, 34.11, -117.71})})
	camera := test_camera()

	expect := func(count int, after string) {
		t.Helper()
		layout_tracks(layer, &camera)
		if layer.tiles.reset_count != count {
			t.Errorf("%s: prepared %d times, want %d", after, layer.tiles.reset_count, count)
		}
	}
	expect(1, "first frame")
	expect(1, "nothing changed")
	camera.pan(f32.Pt(400, 300))
	expect(1, "short pan")
	camera.pan(f32.Pt(400, 300))
	camera.pan(f32.Pt(400, 300))
	expect(1, "long pan")
	camera.zoom_at(camera.zoom+0.5, 500, 300)
	expect(2, "zoom")
	layer.set_tracks([]device_track{test_track(0, [3]float64{0, 34.1, -117.7})})
	expect(3, "new tracks")
}

func TestFitShowsTheWholeTrack(t *testing.T) {
	for _, track := range []device_track{
		test_track(0, [3]float64{0, 34.1, -117.7}, [3]float64{1, 34.5, -117.2}),
		test_track(0, [3]float64{0, 34.1, -117.7}, [3]float64{1, 34.1, -110}),
		test_track(0, [3]float64{0, 34.1, 179}, [3]float64{1, 34.5, -179}),
		test_track(0, [3]float64{0, 34.1, -117.7}),
	} {
		layer := new_track_layer()
		layer.set_tracks([]device_track{track})
		camera := test_camera()
		camera.fit(layer.bounds, 50)

		if camera.zoom > max_fit_zoom {
			t.Errorf("zoomed in to %v", camera.zoom)
		}
		for _, point := range layer.tracks[0].points {
			// The camera may be looking at the next copy of the world.
			point.x += math.Round(camera.center.x - point.x)
			x, y := camera.screen_from_world(point)
			if x < 49.9 || x > camera.width-49.9 || y < 49.9 || y > camera.height-49.9 {
				t.Errorf("a point is at %v, %v, which is outside the margin", x, y)
			}
		}
	}
}

func TestPointsOnTheSamePixelAreSkipped(t *testing.T) {
	track := device_track{device_id: "phone"}
	for index := range 1000 {
		track.points = append(track.points, trkpt{time: int64(index * 1000), lat: 34.1, lon: -117.7})
	}
	layer := new_track_layer()
	layer.set_tracks([]device_track{track})
	layer.tiles.center = layer.tracks[0].points[0]
	layer.tiles.scale = 1 << 26
	count := 0
	layer.add_points(&layer.tracks[0], image.Rect(-100, -100, 100, 100), func(line_shape) { count++ })
	if count != 1 {
		t.Errorf("one visible point is drawn %d times", count)
	}
}

func TestPreviewEraseSkipsPointsAndJoinsTheirNeighbors(t *testing.T) {
	track := device_track{device_id: "phone"}
	for index := range 3 {
		track.points = append(track.points, trkpt{
			id: int64(index + 1), time: int64(index * 1000), lat: 34.1 + float64(index)*0.001, lon: -117.7,
		})
	}
	layer := new_track_layer()
	layer.set_tracks([]device_track{track})
	layer.tiles.center = layer.tracks[0].points[0]
	layer.tiles.scale = 1 << 20
	layer.preview_erase(map[int64]bool{2: true})

	var lines []line_shape
	layer.add_lines(&layer.tracks[0], image.Rect(-100, -100, 100, 100), func(shape line_shape) {
		lines = append(lines, shape)
	})
	if len(lines) != 1 {
		t.Fatalf("%d lines are drawn, want one from the first point to the last", len(lines))
	}
	first := layer.tiles.relative(layer.tracks[0].points[0])
	last := layer.tiles.relative(layer.tracks[0].points[2])
	if lines[0].from != first || lines[0].to != last {
		t.Errorf("the line is from %v to %v, want %v to %v", lines[0].from, lines[0].to, first, last)
	}

	points := 0
	layer.add_points(&layer.tracks[0], image.Rect(-100, -100, 100, 100), func(line_shape) {
		points++
	})
	if points != 2 {
		t.Errorf("%d points are drawn, want 2", points)
	}
}

func TestColorOfDevice(t *testing.T) {
	first := test_track(0, [3]float64{0, 1, 1})
	second := test_track(2, [3]float64{0, 1, 1})
	second.device_id = "tablet"
	layer := new_track_layer()
	layer.set_tracks([]device_track{first, second})
	if layer.color_of("phone") != device_color(0) || layer.color_of("tablet") != device_color(2) {
		t.Errorf("got %v and %v", layer.color_of("phone"), layer.color_of("tablet"))
	}
}
