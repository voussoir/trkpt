package main

import "time"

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

// time_range returns the start of this day and the start of the next one, in
// milliseconds. The next day is found by date rather than by adding 24 hours,
// because days are 23 or 25 hours long when daylight saving time changes.
func (value day) time_range(location *time.Location) (start int64, end int64) {
	start_time := time.Date(value.year, value.month, value.date, 0, 0, 0, 0, location)
	end_time := time.Date(value.year, value.month, value.date+1, 0, 0, 0, 0, location)
	return start_time.UnixMilli(), end_time.UnixMilli()
}

func (value day) String() string {
	return time.Date(value.year, value.month, value.date, 0, 0, 0, 0, time.UTC).Format("Mon 2 Jan 2006")
}
