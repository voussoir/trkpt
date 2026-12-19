package main

import (
	"cmp"
	"time"
)

// A day is a calendar date. It only becomes a range of times once a time zone
// is chosen.
type day struct {
	year  int
	month time.Month
	date  int
}

func day_from_time(moment time.Time) day {
	year, month, date := moment.Date()
	return day{year: year, month: month, date: date}
}

func day_from_milliseconds(milliseconds int64, location *time.Location) day {
	return day_from_time(time.UnixMilli(milliseconds).In(location))
}

// times returns the whole of the day. The next day is found by date rather than
// by adding 24 hours, because days are 23 or 25 hours long when daylight saving
// time changes.
func (value day) times(location *time.Location) time_range {
	start := time.Date(value.year, value.month, value.date, 0, 0, 0, 0, location)
	end := time.Date(value.year, value.month, value.date+1, 0, 0, 0, 0, location)
	return time_range{start: start.UnixMilli(), end: end.UnixMilli()}
}

func (value day) compare(other day) int {
	return cmp.Or(
		cmp.Compare(value.year, other.year),
		cmp.Compare(value.month, other.month),
		cmp.Compare(value.date, other.date),
	)
}

func (value day) before(other day) bool {
	return value.compare(other) < 0
}

func (value day) format(layout string) string {
	return time.Date(value.year, value.month, value.date, 0, 0, 0, 0, time.UTC).Format(layout)
}

// The numbers come first, so that dates line up in lists.
const (
	date_format       = "2006-01-02 Mon"
	date_time_format  = date_format + " 15:04"
	time_format       = date_format + " 15:04:05"
	exact_time_format = date_format + " 15:04:05.000"
)
