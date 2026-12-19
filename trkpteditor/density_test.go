package main

import (
	"reflect"
	"testing"
	"time"
)

func count_points(t *testing.T, path string) density_snapshot {
	t.Helper()
	index := new_density_index(func() {})
	t.Cleanup(index.close)
	index.start(path, default_max_accuracy)
	wait_until(t, "the count", func() bool { return !index.snapshot().loading })
	return index.snapshot()
}

func TestDaysFollowTheTimeZone(t *testing.T) {
	// These are on different days in some of these zones. Nepal is 5:45 ahead.
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2026, 6, 10, 18, 10, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 6, 10, 18, 20, 0, 0, time.UTC), 5, 0},
		{"tablet", time.Date(2026, 6, 11, 6, 59, 59, 0, time.UTC), 5, 0},
	})
	snapshot := count_points(t, path)
	for _, example := range []struct {
		zone string
		want []day_summary
	}{
		{"UTC", []day_summary{
			{day{2026, time.June, 11}, 1, []int{0, 1}},
			{day{2026, time.June, 10}, 2, []int{2, 0}},
		}},
		{"America/Los_Angeles", []day_summary{
			{day{2026, time.June, 10}, 3, []int{2, 1}},
		}},
		{"Asia/Kathmandu", []day_summary{
			{day{2026, time.June, 11}, 2, []int{1, 1}},
			{day{2026, time.June, 10}, 1, []int{1, 0}},
		}},
	} {
		if got := snapshot.days(must_location(t, example.zone), nil); !reflect.DeepEqual(got, example.want) {
			t.Errorf("%s: got %+v, want %+v", example.zone, got, example.want)
		}
	}
}

func TestCountingSkipsHiddenPointsAndLongGaps(t *testing.T) {
	path := database_with_points(t, []test_point{
		{"phone", time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 1, 1, 0, 4, 59, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC), 5, 0},
		{"phone", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), 5, 1},
		{"phone", time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC), 99, 0},
	})
	snapshot := count_points(t, path)
	if len(snapshot.counts[0]) != 3 {
		t.Errorf("there are %d buckets, want 3", len(snapshot.counts[0]))
	}
	days := snapshot.days(time.UTC, nil)
	if len(days) != 2 || days[0].total != 2 || days[1].day.year != 2001 {
		t.Errorf("the days are %+v", days)
	}
	times, ok := snapshot.times(nil)
	if !ok || times.end-times.start < 24*365*86400*1000 {
		t.Errorf("the range is %+v", times)
	}
}

func TestLookingUpDeviceCounts(t *testing.T) {
	phone := []density_count{{number: 1, count: 2}}
	tablet := []density_count{{number: 2, count: 3}}
	snapshot := density_snapshot{
		device_ids: []string{"phone", "tablet"},
		counts:     [][]density_count{phone, tablet},
	}

	if got := snapshot.counts_of("phone"); !reflect.DeepEqual(got, phone) {
		t.Errorf("the phone has %v, want %v", got, phone)
	}
	if got := snapshot.counts_of("tablet"); !reflect.DeepEqual(got, tablet) {
		t.Errorf("the tablet has %v, want %v", got, tablet)
	}
	if got := snapshot.counts_of("laptop"); got != nil {
		t.Errorf("the laptop has %v, want nothing", got)
	}
}
