package main

import "sort"

// A visit is a run of one device's points inside the area that was searched,
// with no gap longer than stop_over_threshold. Erased points still count towards
// this, so that erasing the middle of a long stay doesn't turn it into two visits.
type visit struct {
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

// contains is whether a time is during the visit.
func (value *visit) contains(moment int64) bool {
	return moment >= value.start_time && moment <= value.end_time
}

func has_time(points []trkpt, moment int64) bool {
	return len(filter_times(points, time_range{start: moment, end: moment + 1})) > 0
}

// find_visits lists the latest visits first.
func find_visits(tracks []device_track) []visit {
	var visits []visit
	for index, track := range tracks {
		first := 0
		for position := 1; position <= len(track.points); position++ {
			if position < len(track.points) &&
				track.points[position].time-track.points[position-1].time <= stop_over_threshold {
				continue
			}
			visits = append(visits, visit{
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
	sort.SliceStable(visits, func(a int, b int) bool {
		return visits[a].start_time > visits[b].start_time
	})
	return visits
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
