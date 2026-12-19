package main

import (
	"testing"
	"time"
)

func TestDescribingZones(t *testing.T) {
	for _, example := range []struct {
		name   string
		zone   string
		moment time.Time
		want   string
	}{
		{"UTC", "UTC", time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC), "UTC (UTC+00:00)"},
		{"New York winter", "America/New_York", time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC), "America/New_York (UTC-05:00)"},
		{"New York summer", "America/New_York", time.Date(2026, time.July, 19, 12, 0, 0, 0, time.UTC), "America/New_York (UTC-04:00)"},
		{"India", "Asia/Kolkata", time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC), "Asia/Kolkata (UTC+05:30)"},
		{"Chatham", "Pacific/Chatham", time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC), "Pacific/Chatham (UTC+13:45)"},
	} {
		location := must_location(t, example.zone)
		got := describe_zone(location, example.moment.UnixMilli())
		if got != example.want {
			t.Errorf("%s: got %q, want %q", example.name, got, example.want)
		}
	}
}
