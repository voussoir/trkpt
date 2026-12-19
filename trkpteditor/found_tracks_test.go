package main

import "testing"

func TestHasTimeLooksForAnExactMoment(t *testing.T) {
	points := []trkpt{{time: 10}, {time: 20}, {time: 20}, {time: 30}}
	for _, example := range []struct {
		moment int64
		want   bool
	}{
		{0, false},
		{10, true},
		{11, false},
		{20, true},
		{21, false},
		{29, false},
		{30, true},
		{31, false},
	} {
		if got := has_time(points, example.moment); got != example.want {
			t.Errorf("has_time at %d is %t, want %t", example.moment, got, example.want)
		}
	}
	if has_time(nil, 10) {
		t.Error("an empty track has a point")
	}
}
