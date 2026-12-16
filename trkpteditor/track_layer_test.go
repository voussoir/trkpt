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
		if layer.preparation_count != count {
			t.Errorf("%s: prepared %d times, want %d", after, layer.preparation_count, count)
		}
	}
	expect(1, "first frame")
	expect(1, "nothing changed")
	camera.pan(f32.Pt(400, 300))
	expect(1, "short pan")
	camera.pan(f32.Pt(400, 300))
	camera.pan(f32.Pt(400, 300))
	expect(2, "long pan")
	camera.zoom_at(camera.zoom+0.5, 500, 300)
	expect(3, "zoom")
	layer.set_tracks([]device_track{test_track(0, [3]float64{0, 34.1, -117.7})})
	expect(4, "new tracks")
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

func TestLargeTracksAreDrawnOverSeveralFrames(t *testing.T) {
	// A zigzag, where every point can be seen.
	track := device_track{device_id: "phone"}
	for index := range 12 * corners_per_batch {
		track.points = append(track.points, trkpt{
			time: int64(index * 1000), lat: 34.1 + 0.001*float64(index%2), lon: -117.7 + 0.0001*float64(index%400),
		})
	}
	layer := new_track_layer()
	layer.set_tracks([]device_track{track})
	camera := test_camera()
	camera.zoom = 15

	layout_tracks(layer, &camera)
	total := len(layer.batches)
	if total < 12 {
		t.Fatalf("there are %d batches, want at least 12", total)
	}
	if layer.revealed != batches_per_frame {
		t.Errorf("the first frame has %d batches, want %d", layer.revealed, batches_per_frame)
	}
	for range total {
		layout_tracks(layer, &camera)
	}
	if layer.revealed != total || layer.preparation_count != 1 {
		t.Errorf("%d of %d batches are drawn, after preparing %d times", layer.revealed, total, layer.preparation_count)
	}
}

func TestPointsOnTheSamePixelAreSkipped(t *testing.T) {
	track := device_track{device_id: "phone"}
	for index := range 10 * corners_per_batch {
		track.points = append(track.points, trkpt{time: int64(index * 1000), lat: 34.1, lon: -117.7})
	}
	layer := new_track_layer()
	layer.set_tracks([]device_track{track})
	camera := test_camera()
	camera.zoom = 18
	layout_tracks(layer, &camera)
	if len(layer.batches) != 1 {
		t.Errorf("one visible point needs %d batches, want 1", len(layer.batches))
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
