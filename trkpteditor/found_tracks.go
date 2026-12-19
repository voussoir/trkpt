package main

import (
	"cmp"
	"slices"
	"sort"
)

// A found_track is a run of one device's points from what was loaded, with no gap
// longer than stop_over_threshold. Erased points still count towards this, so that
// erasing the middle of a long stay doesn't turn it into two tracks. During "When was
// I here", it is only the part inside the area.
type found_track struct {
	// The position of the track in loaded_view.tracks, and the range of its
	// points: from first up to but not including last.
	track int
	first int
	last  int

	device_id    string
	device_index int
	start_time   int64
	end_time     int64

	// The number of points that haven't been erased.
	count int

	is_hidden bool
	// Whether every point that is showing is selected.
	is_selected bool
}

func (value *found_track) times() time_range {
	return time_range{start: value.start_time, end: value.end_time + 1}
}

// contains is whether a time is during the track.
func (value *found_track) contains(moment int64) bool {
	return moment >= value.start_time && moment <= value.end_time
}

func has_time(points []trkpt, moment int64) bool {
	_, found := slices.BinarySearchFunc(points, moment, func(point trkpt, moment int64) int {
		return cmp.Compare(point.time, moment)
	})
	return found
}

// find_tracks lists the latest first.
func find_tracks(tracks []device_track) []found_track {
	var found []found_track
	for index, track := range tracks {
		first := 0
		for position := 1; position <= len(track.points); position++ {
			if position < len(track.points) &&
				track.points[position].time-track.points[position-1].time <= stop_over_threshold {
				continue
			}
			found = append(found, found_track{
				track:        index,
				first:        first,
				last:         position,
				device_id:    track.device_id,
				device_index: track.device_index,
				start_time:   track.points[first].time,
				end_time:     track.points[position-1].time,
			})
			first = position
		}
	}
	slices.SortStableFunc(found, func(a found_track, b found_track) int {
		return cmp.Compare(b.start_time, a.start_time)
	})
	return found
}

// filter_times keeps only the points within a range. The points are in order of
// time, so this doesn't need to copy them.
func filter_times(points []trkpt, times time_range) []trkpt {
	start := sort.Search(len(points), func(index int) bool { return points[index].time >= times.start })
	end := sort.Search(len(points), func(index int) bool { return points[index].time >= times.end })
	if start >= end {
		return nil
	}
	return points[start:end]
}
