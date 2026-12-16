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

// times returns the whole of the day. The next day is found by date rather than
// by adding 24 hours, because days are 23 or 25 hours long when daylight saving
// time changes.
func (value day) times(location *time.Location) time_range {
	start := time.Date(value.year, value.month, value.date, 0, 0, 0, 0, location)
	end := time.Date(value.year, value.month, value.date+1, 0, 0, 0, 0, location)
	return time_range{start: start.UnixMilli(), end: end.UnixMilli()}
}

func (value day) before(other day) bool {
	if value.year != other.year {
		return value.year < other.year
	}
	if value.month != other.month {
		return value.month < other.month
	}
	return value.date < other.date
}

func (value day) format(layout string) string {
	return time.Date(value.year, value.month, value.date, 0, 0, 0, 0, time.UTC).Format(layout)
}

func (value day) String() string {
	return value.format(date_format)
}

const (
	date_format      = "Mon 2 Jan 2006"
	date_time_format = "Mon 2 Jan 2006 15:04"
	// The list of days lines up better with the numbers first.
	day_list_format = "2006-01-02 Mon"
)

// describe_times names whole days by their dates, and other ranges by their
// first and last times.
func describe_times(times time_range, location *time.Location) string {
	start := time.UnixMilli(times.start).In(location)
	end := time.UnixMilli(times.end).In(location)
	first := day_from_time(start)
	// The range doesn't include its end, so midnight belongs to the day before.
	last := day_from_milliseconds(times.end-1, location)

	if first.times(location).start == times.start && last.times(location).end == times.end {
		if first == last {
			return first.String()
		}
		return first.String() + " to " + last.String()
	}
	if first == last {
		return start.Format(date_time_format) + " to " + end.Format("15:04")
	}
	return start.Format(date_time_format) + " to " + end.Format(date_time_format)
}
