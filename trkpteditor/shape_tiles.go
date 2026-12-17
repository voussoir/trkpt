package main

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

const (
	// In pixels.
	shape_tile_side = 512
	// How many tiles to keep for each one that can be seen.
	shape_tiles_kept = 4
)

// A shape_look is how some of the shapes in shape_tiles are drawn.
type shape_look struct {
	color  color.NRGBA
	radius float64
}

// A pixel_point is a position relative to shape_tiles.center.
type pixel_point struct {
	x float64
	y float64
}

// A line has round ends. If both are in the same place, it's a circle.
type line_shape struct {
	from pixel_point
	to   pixel_point
}

// shape_tiles draws any number of lines and circles into images, which Gio then shows.
// Giving Gio so many shapes would be slower, and each one leaves a tiny error below it.
// With hundreds of them in the same place, those add up to visible streaks.
//
// The images are kept while the map is panned. They are relative to center.
type shape_tiles struct {
	center  world_point
	scale   float64
	density float64
	// Nil for tiles without anything in them.
	images map[image.Point]*paint.ImageOp
	// How many times everything had to be drawn again.
	reset_count int
}

// clear must be called when the shapes have changed.
func (tiles *shape_tiles) clear() {
	tiles.images = nil
}

func (tiles *shape_tiles) is_drawn() bool {
	return tiles.images != nil
}

func (tiles *shape_tiles) relative(point world_point) pixel_point {
	return pixel_point{
		x: (point.x - tiles.center.x) * tiles.scale,
		y: (point.y - tiles.center.y) * tiles.scale,
	}
}

// layout draws every look in order, for copies of the world from first to last. The
// function adds the shapes, and is only called if something new can be seen. It can
// leave out any that don't touch the bounds.
func (tiles *shape_tiles) layout(
	gtx layout.Context,
	camera *map_camera,
	first int,
	last int,
	looks []shape_look,
	collect func(bounds image.Rectangle, add func(look int, shape line_shape)),
) {
	if tiles.images == nil || tiles.scale != camera.world_size() || tiles.density != camera.density {
		tiles.images = make(map[image.Point]*paint.ImageOp)
		tiles.center = world_point{x: camera.center.x - float64((first+last)/2), y: camera.center.y}
		tiles.scale = camera.world_size()
		tiles.density = camera.density
		tiles.reset_count++
	}

	type placed struct{ tile, position image.Point }
	var visible []placed
	var missing []image.Point
	wanted := make(map[image.Point]bool)
	for copy := first; copy <= last; copy++ {
		x, y := camera.screen_from_world(world_point{x: tiles.center.x + float64(copy), y: tiles.center.y})
		// Whole pixels keep the images sharp.
		origin := image.Pt(int(math.Round(x)), int(math.Round(y)))
		from := tile_at(image.Pt(0, 0).Sub(origin))
		to := tile_at(image.Pt(int(camera.width)-1, int(camera.height)-1).Sub(origin))
		for row := from.Y; row <= to.Y; row++ {
			for column := from.X; column <= to.X; column++ {
				tile := image.Pt(column, row)
				visible = append(visible, placed{tile, origin.Add(tile.Mul(shape_tile_side))})
				if _, ok := tiles.images[tile]; !ok && !wanted[tile] {
					missing = append(missing, tile)
				}
				wanted[tile] = true
			}
		}
	}
	if len(missing) > 0 {
		tiles.draw(missing, looks, collect)
	}
	if len(tiles.images) > shape_tiles_kept*len(wanted) {
		for tile := range tiles.images {
			if !wanted[tile] {
				delete(tiles.images, tile)
			}
		}
	}

	for _, current := range visible {
		picture := tiles.images[current.tile]
		if picture == nil {
			continue
		}
		offset := op.Offset(current.position).Push(gtx.Ops)
		area := clip.Rect{Max: image.Pt(shape_tile_side, shape_tile_side)}.Push(gtx.Ops)
		picture.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		area.Pop()
		offset.Pop()
	}
}

// tile_at returns the tile that has a pixel.
func tile_at(pixel image.Point) image.Point {
	return image.Pt(floor_divide(pixel.X, shape_tile_side), floor_divide(pixel.Y, shape_tile_side))
}

func floor_divide(value int, divisor int) int {
	return int(math.Floor(float64(value) / float64(divisor)))
}

func (tiles *shape_tiles) draw(
	missing []image.Point,
	looks []shape_look,
	collect func(bounds image.Rectangle, add func(look int, shape line_shape)),
) {
	bounds := image.Rectangle{}
	// The shapes with each look, for each tile.
	shapes := make(map[image.Point][][]line_shape, len(missing))
	for _, tile := range missing {
		corner := tile.Mul(shape_tile_side)
		bounds = bounds.Union(image.Rectangle{Min: corner, Max: corner.Add(image.Pt(shape_tile_side, shape_tile_side))})
		shapes[tile] = make([][]line_shape, len(looks))
	}
	largest := 0.0
	for _, look := range looks {
		largest = max(largest, look.radius+1)
	}
	margin := int(math.Ceil(largest))
	// The edges can be too far away for an integer.
	limit := func(value float64, low int, high int) int {
		return int(math.Floor(max(float64(low), min(float64(high), value))))
	}
	collect(bounds.Inset(-margin), func(look int, shape line_shape) {
		reach := looks[look].radius + 1
		from := tile_at(image.Pt(
			limit(min(shape.from.x, shape.to.x)-reach, bounds.Min.X, bounds.Max.X),
			limit(min(shape.from.y, shape.to.y)-reach, bounds.Min.Y, bounds.Max.Y),
		))
		to := tile_at(image.Pt(
			limit(max(shape.from.x, shape.to.x)+reach, bounds.Min.X-1, bounds.Max.X-1),
			limit(max(shape.from.y, shape.to.y)+reach, bounds.Min.Y-1, bounds.Max.Y-1),
		))
		for row := from.Y; row <= to.Y; row++ {
			for column := from.X; column <= to.X; column++ {
				if list, ok := shapes[image.Pt(column, row)]; ok {
					list[look] = append(list[look], shape)
				}
			}
		}
	})

	pictures := make([]*paint.ImageOp, len(missing))
	var workers sync.WaitGroup
	next := make(chan int, len(missing))
	for index := range missing {
		next <- index
	}
	close(next)
	for range min(len(missing), runtime.GOMAXPROCS(0)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range next {
				pictures[index] = draw_tile(missing[index].Mul(shape_tile_side), looks, shapes[missing[index]])
			}
		}()
	}
	workers.Wait()
	for index, tile := range missing {
		tiles.images[tile] = pictures[index]
	}
}

// draw_tile returns nil if there is nothing to draw.
func draw_tile(corner image.Point, looks []shape_look, shapes [][]line_shape) *paint.ImageOp {
	var picture *image.RGBA
	var mask []uint8
	for index, look := range looks {
		if len(shapes[index]) == 0 {
			continue
		}
		if picture == nil {
			picture = image.NewRGBA(image.Rect(0, 0, shape_tile_side, shape_tile_side))
			mask = make([]uint8, shape_tile_side*shape_tile_side)
		} else {
			clear(mask)
		}
		for _, shape := range shapes[index] {
			shape.from.x -= float64(corner.X)
			shape.from.y -= float64(corner.Y)
			shape.to.x -= float64(corner.X)
			shape.to.y -= float64(corner.Y)
			cover_line(mask, shape, look.radius)
		}
		paint_mask(picture, mask, look.color)
	}
	if picture == nil {
		return nil
	}
	operation := paint.NewImageOp(picture)
	operation.Filter = paint.FilterNearest
	return &operation
}

// cover_line adds a line to a mask that says how much of each pixel is covered. Where
// lines overlap, the most that any of them covers is used.
func cover_line(mask []uint8, shape line_shape, radius float64) {
	const side = shape_tile_side
	outside := radius + 0.5
	inside := max(0, radius-0.5)
	outside_squared, inside_squared := outside*outside, inside*inside
	from, to := shape.from, shape.to
	length_x, length_y := to.x-from.x, to.y-from.y
	length_squared := length_x*length_x + length_y*length_y

	limit := func(value float64) int { return int(max(0, min(side, value))) }
	top := limit(math.Floor(min(from.y, to.y) - outside))
	bottom := limit(math.Ceil(max(from.y, to.y) + outside))
	for row := top; row < bottom; row++ {
		y := float64(row) + 0.5
		// Only a part of the line is near enough to this row.
		first, last := 0.0, 1.0
		if length_y != 0 {
			a, b := (y-outside-from.y)/length_y, (y+outside-from.y)/length_y
			first, last = max(0, min(1, min(a, b))), max(0, min(1, max(a, b)))
		}
		x_first, x_last := from.x+first*length_x, from.x+last*length_x
		left := limit(math.Floor(min(x_first, x_last) - outside))
		right := limit(math.Ceil(max(x_first, x_last) + outside))
		pixels := mask[row*side : row*side+side]
		for column := left; column < right; column++ {
			if pixels[column] == 255 {
				continue
			}
			x := float64(column) + 0.5
			distance_x, distance_y := x-from.x, y-from.y
			if length_squared > 0 {
				along := max(0, min(1, (distance_x*length_x+distance_y*length_y)/length_squared))
				distance_x -= along * length_x
				distance_y -= along * length_y
			}
			squared := distance_x*distance_x + distance_y*distance_y
			switch {
			case squared <= inside_squared:
				pixels[column] = 255
			case squared < outside_squared:
				pixels[column] = max(pixels[column], uint8((outside-math.Sqrt(squared))*255+0.5))
			}
		}
	}
}

// Colors are mixed by how much light they are, which isn't what the numbers in an
// image are. These convert between the two.
var (
	light_levels = func() (levels [256]float32) {
		for index := range levels {
			value := float64(index) / 255
			if value <= 0.04045 {
				value /= 12.92
			} else {
				value = math.Pow((value+0.055)/1.055, 2.4)
			}
			levels[index] = float32(value)
		}
		return levels
	}()
	light_numbers = func() (numbers [4096]uint8) {
		for index := range numbers {
			value := float64(index) / float64(len(numbers)-1)
			if value <= 0.0031308 {
				value *= 12.92
			} else {
				value = 1.055*math.Pow(value, 1/2.4) - 0.055
			}
			numbers[index] = uint8(value*255 + 0.5)
		}
		return numbers
	}()
)

// paint_mask paints a color over the picture wherever the mask is.
func paint_mask(picture *image.RGBA, mask []uint8, value color.NRGBA) {
	opacity := float32(value.A) / 255
	red, green, blue := light_levels[value.R], light_levels[value.G], light_levels[value.B]
	for index, covered := range mask {
		if covered == 0 {
			continue
		}
		pixel := picture.Pix[index*4 : index*4+4 : index*4+4]
		amount := float32(covered) / 255 * opacity
		if amount >= 1 {
			pixel[0], pixel[1], pixel[2], pixel[3] = value.R, value.G, value.B, 255
			continue
		}
		mix := func(below uint8, light float32) uint8 {
			light = light*amount + light_levels[below]*(1-amount)
			return light_numbers[int(light*float32(len(light_numbers)-1)+0.5)]
		}
		pixel[0] = mix(pixel[0], red)
		pixel[1] = mix(pixel[1], green)
		pixel[2] = mix(pixel[2], blue)
		pixel[3] = uint8((amount+float32(pixel[3])/255*(1-amount))*255 + 0.5)
	}
}
