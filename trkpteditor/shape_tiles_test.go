package main

import (
	"image"
	"image/color"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// covered_by works out the same thing as cover_line by looking at many places inside a
// pixel.
func covered_by(shape line_shape, radius float64, column int, row int) float64 {
	const steps = 16
	count := 0
	for index := range steps * steps {
		x := float64(column) + (float64(index%steps)+0.5)/steps
		y := float64(row) + (float64(index/steps)+0.5)/steps
		length_x, length_y := shape.to.x-shape.from.x, shape.to.y-shape.from.y
		along := 0.0
		if squared := length_x*length_x + length_y*length_y; squared > 0 {
			along = max(0, min(1, ((x-shape.from.x)*length_x+(y-shape.from.y)*length_y)/squared))
		}
		if math.Hypot(x-shape.from.x-along*length_x, y-shape.from.y-along*length_y) <= radius {
			count++
		}
	}
	return float64(count) / (steps * steps)
}

func TestLinesCoverTheRightPixels(t *testing.T) {
	const far = shape_tile_side + 400
	for _, shape := range []line_shape{
		{pixel_point{30.3, 40.7}, pixel_point{30.3, 40.7}},
		{pixel_point{10, 20}, pixel_point{60, 20}},
		{pixel_point{20, 10}, pixel_point{20, 60}},
		{pixel_point{60, 50}, pixel_point{5, 12}},
		{pixel_point{5, 50}, pixel_point{60, 44}},
		{pixel_point{30, 5}, pixel_point{33, 70}},
		// Most of these are outside the tile.
		{pixel_point{-300, -200}, pixel_point{far, far}},
		{pixel_point{-1e7, 30}, pixel_point{1e7, 31}},
		{pixel_point{-3, -3}, pixel_point{-3, -3}},
		{pixel_point{-50, -50}, pixel_point{-20, -90}},
	} {
		for _, radius := range []float64{1.25, 3.5, 7} {
			mask := make([]uint8, shape_tile_side*shape_tile_side)
			cover_line(mask, shape, radius)
			for row := range 80 {
				for column := range 80 {
					got := float64(mask[row*shape_tile_side+column]) / 255
					if want := covered_by(shape, radius, column, row); !close_to(got, want, 0.12) {
						t.Fatalf("%v with radius %v covers %v of %d, %d, want %v", shape, radius, got, column, row, want)
					}
				}
			}
		}
	}
}

func TestPaintingAMask(t *testing.T) {
	picture := image.NewRGBA(image.Rect(0, 0, shape_tile_side, shape_tile_side))
	mask := make([]uint8, shape_tile_side*shape_tile_side)
	mask[0], mask[1] = 255, 128
	orange := color.NRGBA{R: 255, G: 136, B: 0, A: 255}
	paint_mask(picture, mask, orange)
	if got := picture.RGBAAt(0, 0); got != (color.RGBA{255, 136, 0, 255}) {
		t.Errorf("a covered pixel is %v", got)
	}
	// Half of the light is a number that's higher than half.
	if got := picture.RGBAAt(1, 0); got.A != 128 || got.R < 185 || got.R > 190 || got.B != 0 {
		t.Errorf("a half covered pixel is %v", got)
	}
	if got := picture.RGBAAt(2, 0); got != (color.RGBA{}) {
		t.Errorf("a pixel that isn't covered is %v", got)
	}
	// Covering it again with another color hides the first.
	mask[0], mask[1] = 0, 255
	paint_mask(picture, mask, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	if got := picture.RGBAAt(1, 0); got != (color.RGBA{1, 2, 3, 255}) {
		t.Errorf("after painting over it, the pixel is %v", got)
	}
}

// Nothing may be drawn away from the shapes, however many there are.
func TestManyLinesLeaveNothingBelowThem(t *testing.T) {
	var shapes []line_shape
	for index := range 20000 {
		angle := float64(index) * 2.4
		next := angle + 2.4
		shapes = append(shapes, line_shape{
			pixel_point{200 + 80*math.Cos(angle), 120 + 80*math.Sin(angle*1.3)},
			pixel_point{200 + 80*math.Cos(next), 120 + 80*math.Sin(next*1.3)},
		})
	}
	picture := image.NewRGBA(image.Rect(0, 0, shape_tile_side, shape_tile_side))
	mask := make([]uint8, shape_tile_side*shape_tile_side)
	for _, shape := range shapes {
		cover_line(mask, shape, 1.25)
	}
	paint_mask(picture, mask, color.NRGBA{R: 255, A: 255})
	for row := range shape_tile_side {
		for column := range shape_tile_side {
			is_away := row < 37 || row > 203 || column < 117 || column > 283
			if is_away && picture.RGBAAt(column, row) != (color.RGBA{}) {
				t.Fatalf("the pixel at %d, %d is %v", column, row, picture.RGBAAt(column, row))
			}
		}
	}
}

func TestShapeTilesOnlyDrawWhatIsNew(t *testing.T) {
	camera := test_camera()
	tiles := &shape_tiles{}
	looks := []shape_look{{color: color.NRGBA{R: 255, A: 255}, radius: 3}}
	place := camera.center
	var asked []image.Rectangle
	frame := func() {
		gtx := layout.Context{
			Ops:         new(op.Ops),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(int(camera.width), int(camera.height))),
		}
		tiles.layout(gtx, &camera, 0, 0, looks, func(bounds image.Rectangle, add func(int, line_shape)) {
			asked = append(asked, bounds)
			// On the corner of four tiles.
			center := tiles.relative(place)
			add(0, line_shape{center, center})
		})
	}
	filled := func() int {
		count := 0
		for _, picture := range tiles.images {
			if picture != nil {
				count++
			}
		}
		return count
	}
	frame()
	if len(asked) != 1 || filled() != 4 {
		t.Fatalf("asked %d times, and %d tiles have something in them, want 4", len(asked), filled())
	}
	frame()
	camera.pan(f32.Pt(3, 3))
	frame()
	if len(asked) != 1 {
		t.Errorf("asked %d times without anything new to see", len(asked))
	}
	camera.pan(f32.Pt(-shape_tile_side, 0))
	frame()
	if len(asked) != 2 || asked[1].Dx() >= asked[0].Dx() {
		t.Errorf("after panning, asked about %v", asked)
	}
	// Tiles far away are forgotten.
	for range 60 {
		camera.pan(f32.Pt(-shape_tile_side, 0))
		frame()
	}
	if len(tiles.images) > 60 || tiles.reset_count != 1 {
		t.Errorf("%d tiles are kept, after starting again %d times", len(tiles.images), tiles.reset_count)
	}
}
