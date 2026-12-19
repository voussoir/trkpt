package main

import (
	"reflect"
	"testing"
	"time"
)

func TestSortingHomepointsIgnoresCaseThenUsesID(t *testing.T) {
	points := []homepoint{
		{id: 4, name: "beta"},
		{id: 3, name: "Alpha"},
		{id: 1, name: "alpha"},
		{id: 2, name: "Gamma"},
	}
	sort_homepoints(points)

	var ids []int64
	for _, point := range points {
		ids = append(ids, point.id)
	}
	if want := []int64{1, 3, 4, 2}; !reflect.DeepEqual(ids, want) {
		t.Errorf("the IDs are %v, want %v", ids, want)
	}
}

func TestComparingCalendarDays(t *testing.T) {
	for _, example := range []struct {
		left  day
		right day
		want  int
	}{
		{day{2026, time.January, 1}, day{2026, time.January, 1}, 0},
		{day{2025, time.December, 31}, day{2026, time.January, 1}, -1},
		{day{2026, time.January, 31}, day{2026, time.February, 1}, -1},
		{day{2026, time.January, 1}, day{2026, time.January, 2}, -1},
		{day{2026, time.February, 1}, day{2026, time.January, 1}, 1},
	} {
		if got := example.left.compare(example.right); got != example.want {
			t.Errorf("comparing %v with %v gives %d, want %d", example.left, example.right, got, example.want)
		}
	}
}

func TestMergingCountsSortsBuckets(t *testing.T) {
	counts := []density_count{{number: 10, count: 1}, {number: 30, count: 2}}
	got := merge_counts(counts, map[int64]int32{20: 3, 5: 4, 10: 1})
	want := []density_count{{number: 5, count: 4}, {number: 10, count: 2}, {number: 20, count: 3}, {number: 30, count: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the merged counts are %v, want %v", got, want)
	}
}
