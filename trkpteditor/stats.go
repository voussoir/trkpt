package main

import (
	"fmt"
	"math"
	"time"
)

const earth_radius = 6371008.8

// distance_between returns meters.
func distance_between(a trkpt, b trkpt) float64 {
	const radians = math.Pi / 180
	half_lat := math.Sin((b.lat - a.lat) * radians / 2)
	half_lon := math.Sin((b.lon - a.lon) * radians / 2)
	root := half_lat*half_lat + math.Cos(a.lat*radians)*math.Cos(b.lat*radians)*half_lon*half_lon
	return 2 * earth_radius * math.Asin(math.Min(1, math.Sqrt(root)))
}

// track_stats are the same as TrackStatistics in trkpt's Track.kt. Gaps longer
// than stop_over_threshold count as pauses instead of movement.
type track_stats struct {
	count    int
	distance float64
	moving   time.Duration
	paused   time.Duration
}

func measure_track(points []trkpt) track_stats {
	stats := track_stats{count: len(points)}
	for index := 1; index < len(points); index++ {
		gap := time.Duration(points[index].time-points[index-1].time) * time.Millisecond
		if gap > stop_over_threshold*time.Millisecond {
			stats.paused += gap
			continue
		}
		stats.moving += gap
		stats.distance += distance_between(points[index-1], points[index])
	}
	return stats
}

// speed is in meters per second.
func (stats track_stats) speed() float64 {
	if stats.moving <= 0 {
		return 0
	}
	return stats.distance / stats.moving.Seconds()
}

func format_distance(meters float64) string {
	if meters < 1000 {
		return fmt.Sprintf("%.0f m", meters)
	}
	return fmt.Sprintf("%.2f km", meters/1000)
}

func format_speed(meters_per_second float64) string {
	return fmt.Sprintf("%.1f km/h", meters_per_second*3.6)
}

func format_duration(duration time.Duration) string {
	seconds := int64(duration.Round(time.Second) / time.Second)
	days := seconds / 86400
	hours := seconds / 3600 % 24
	minutes := seconds / 60 % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds%60)
	}
	return fmt.Sprintf("%ds", seconds)
}
