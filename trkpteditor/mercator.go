package main

import "math"

const tile_size_dp = 256

// A world_point is a position in Web Mercator, scaled so that the whole world
// is 1 wide and 1 tall. x increases eastward from 180 degrees west, and y
// increases southward from about 85 degrees north.
type world_point struct {
	x float64
	y float64
}

func world_from_lat_lon(lat float64, lon float64) world_point {
	radians := lat * math.Pi / 180
	return world_point{
		x: (lon + 180) / 360,
		y: (1 - math.Asinh(math.Tan(radians))/math.Pi) / 2,
	}
}

func lat_lon_from_world(point world_point) (lat float64, lon float64) {
	lat = math.Atan(math.Sinh(math.Pi*(1-2*point.y))) * 180 / math.Pi
	lon = point.x*360 - 180
	return lat, lon
}

// wrap_unit brings an x coordinate back into the range 0 to 1, for when the map
// has been panned across the 180th meridian.
func wrap_unit(value float64) float64 {
	return value - math.Floor(value)
}

// wrap_tile does the same for a tile number.
func wrap_tile(value int, count int) int {
	return ((value % count) + count) % count
}
