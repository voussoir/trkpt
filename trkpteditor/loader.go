package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// A time_range is in milliseconds. It includes start but not end.
type time_range struct {
	start int64
	end   int64
}

func (value time_range) contains(time int64) bool {
	return time >= value.start && time < value.end
}

// A loaded_view is the result of reading from a database.
type loaded_view struct {
	path       string
	device_ids []string
	homepoints []homepoint
	// Every point that was loaded.
	all_tracks []device_track
	// The points that are accurate enough, and the ones that aren't.
	tracks       []device_track
	inaccurate   []device_track
	max_accuracy float64
	times        time_range
	// What the file was like just before it was read.
	fingerprint file_fingerprint

	// The area is only set for "When was I here".
	area *area
	// The track can leave the area and come back. This has the time of one point
	// from each time that each device did, in order.
	absences map[string][]int64
	// The same, before leaving out the ones that aren't accurate enough.
	all_absences map[string][]absence

	// Whether there are visible points before and after the range.
	has_previous bool
	has_next     bool

	map_move map_move
	// Whether the timeline should show the new range, and the lists begin at the top.
	is_new_range bool
}

// A map_move is whether to move the map to show everything that was loaded. Going
// somewhere new moves it, but narrowing down what is already showing doesn't.
type map_move int

const (
	map_stays map_move = iota
	map_fits
	// Only if none of the points can be seen otherwise.
	map_fits_if_empty
)

// A device_track is the points from one device, in order of time.
type device_track struct {
	device_id string
	// The device's position in the database's list of devices, which decides its
	// color. This way a device keeps its color on days when others are missing.
	device_index int
	points       []trkpt
}

var (
	err_no_points    = errors.New("this database has no points to show")
	err_no_more_days = errors.New("there are no more days in that direction")
)

// A loader reads from databases in the background. The database is only open
// while something is being read, so that other programs can replace the file.
type loader struct {
	// now is replaced during tests.
	now func() time.Time
	// changed is called from another goroutine when loading finishes.
	changed func()

	mutex   sync.Mutex
	cancel  context.CancelFunc
	loading bool
	result  *load_result
	// This is for choosing what to load. Every point is loaded.
	max_accuracy float64
}

type load_result struct {
	view *loaded_view
	err  error
}

func new_loader(changed func()) *loader {
	return &loader{now: time.Now, changed: changed, max_accuracy: default_max_accuracy}
}

// A load_job reads one thing. The view it is given has the devices filled in.
type load_job func(ctx context.Context, connection *sql.DB, view *loaded_view) error

// open_latest loads today, or the latest day with points if today has none.
func (source *loader) open_latest(path string, location *time.Location) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		chosen, err := source.choose_latest(ctx, connection, view.device_ids, view.max_accuracy, location)
		if errors.Is(err, err_no_points) {
			// It's better to open the database anyway, so that the limit can be changed.
			chosen, err = source.choose_latest(ctx, connection, view.device_ids, any_accuracy, location)
		}
		if err != nil {
			return err
		}
		view.map_move = map_fits
		view.is_new_range = true
		return read_times(ctx, connection, view, chosen.times(location))
	})
}

func (source *loader) choose_latest(
	ctx context.Context,
	connection *sql.DB,
	device_ids []string,
	max_accuracy float64,
	location *time.Location,
) (day, error) {
	today := day_from_time(source.now().In(location))
	times := today.times(location)
	first, found, err := select_time_from(ctx, connection, device_ids, times.start, max_accuracy)
	if err != nil {
		return day{}, err
	}
	if found && first < times.end {
		return today, nil
	}

	latest, found, err := select_time_before(ctx, connection, device_ids, times.start, max_accuracy)
	if err != nil {
		return day{}, err
	}
	if !found {
		// A phone with the wrong date could have only recorded points that
		// appear to be in the future.
		latest, found, err = select_time_before(ctx, connection, device_ids, math.MaxInt64, max_accuracy)
		if err != nil {
			return day{}, err
		}
	}
	if !found {
		return day{}, err_no_points
	}
	return day_from_milliseconds(latest, location), nil
}

func (source *loader) open_times(path string, times time_range, move map_move) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		view.map_move = move
		view.is_new_range = move != map_stays
		return read_times(ctx, connection, view, times)
	})
}

// open_previous_day loads the last day with points before the given time. Days
// that only have points from hidden devices are skipped.
func (source *loader) open_previous_day(path string, before int64, hidden map[string]bool, location *time.Location) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		latest, found, err := select_time_before(ctx, connection, without_hidden(view.device_ids, hidden), before, view.max_accuracy)
		return read_day_of(ctx, connection, view, latest, found, err, location)
	})
}

// open_next_day loads the first day with points at or after the given time.
func (source *loader) open_next_day(path string, from int64, hidden map[string]bool, location *time.Location) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		earliest, found, err := select_time_from(ctx, connection, without_hidden(view.device_ids, hidden), from, view.max_accuracy)
		return read_day_of(ctx, connection, view, earliest, found, err, location)
	})
}

func without_hidden(device_ids []string, hidden map[string]bool) []string {
	var visible []string
	for _, device_id := range device_ids {
		if !hidden[device_id] {
			visible = append(visible, device_id)
		}
	}
	return visible
}

func read_day_of(
	ctx context.Context,
	connection *sql.DB,
	view *loaded_view,
	moment int64,
	found bool,
	err error,
	location *time.Location,
) error {
	if err != nil {
		return err
	}
	if !found {
		return err_no_more_days
	}
	view.map_move = map_fits
	view.is_new_range = true
	return read_times(ctx, connection, view, day_from_milliseconds(moment, location).times(location))
}

// open_area is "When was I here". It loads every point in an area.
func (source *loader) open_area(path string, bounds area) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		var points []trkpt
		parts := bounds.split()
		for _, part := range parts {
			found, err := select_trkpts_in_area(ctx, connection, part)
			if err != nil {
				return err
			}
			points = append(points, found...)
		}
		if len(parts) > 1 {
			sort.SliceStable(points, func(a int, b int) bool {
				if points[a].device_id != points[b].device_id {
					return points[a].device_id < points[b].device_id
				}
				return points[a].time < points[b].time
			})
		}
		view.area = &bounds
		view.all_tracks = split_by_device(points, view.device_ids)
		view.all_absences = make(map[string][]absence)
		for _, track := range view.all_tracks {
			absences, err := select_absences(ctx, connection, track)
			if err != nil {
				return err
			}
			view.all_absences[track.device_id] = absences
		}
		return nil
	})
}

// open_trip loads the whole trip that some of a device's points belong to.
func (source *loader) open_trip(path string, device_id string, start_time int64, end_time int64, edits time_edits) {
	source.start(path, func(ctx context.Context, connection *sql.DB, view *loaded_view) error {
		first, last, err := select_trip_bounds(
			ctx, connection, device_id, start_time, end_time, view.max_accuracy, edits,
		)
		if err != nil {
			return err
		}
		view.is_new_range = true
		return read_times(ctx, connection, view, time_range{start: first, end: last + 1})
	})
}

func read_times(ctx context.Context, connection *sql.DB, view *loaded_view, times time_range) error {
	view.times = times
	for index, device_id := range view.device_ids {
		points, err := select_trkpts_between(
			ctx, connection, device_id, times.start, times.end,
		)
		if err != nil {
			return err
		}
		if len(points) > 0 {
			view.all_tracks = append(view.all_tracks, device_track{
				device_id:    device_id,
				device_index: index,
				points:       points,
			})
		}
	}

	var err error
	_, view.has_previous, err = select_time_before(
		ctx, connection, view.device_ids, times.start, view.max_accuracy,
	)
	if err != nil {
		return err
	}
	_, view.has_next, err = select_time_from(
		ctx, connection, view.device_ids, times.end, view.max_accuracy,
	)
	return err
}

// split_by_device separates points that are already in order of device and time.
func split_by_device(points []trkpt, device_ids []string) []device_track {
	var tracks []device_track
	start := 0
	for index, device_id := range device_ids {
		end := start
		for end < len(points) && points[end].device_id == device_id {
			end++
		}
		if end > start {
			tracks = append(tracks, device_track{
				device_id:    device_id,
				device_index: index,
				points:       points[start:end:end],
			})
		}
		start = end
	}
	return tracks
}

// times_of_tracks returns the range from the first point to the last.
func times_of_tracks(tracks []device_track) time_range {
	var times time_range
	for index, track := range tracks {
		first := track.points[0].time
		last := track.points[len(track.points)-1].time
		if index == 0 {
			times = time_range{start: first, end: last + 1}
			continue
		}
		times.start = min(times.start, first)
		times.end = max(times.end, last+1)
	}
	return times
}

// close stops anything still loading.
func (source *loader) close() {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	if source.cancel != nil {
		source.cancel()
	}
}

// abandon stops loading without reporting a result.
func (source *loader) abandon() {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	if source.cancel != nil {
		source.cancel()
	}
	source.loading = false
	source.result = nil
}

func (source *loader) set_max_accuracy(limit float64) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.max_accuracy = limit
}

func (source *loader) is_loading() bool {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	return source.loading
}

// take_result returns each result once, or nil if there is nothing new.
func (source *loader) take_result() *load_result {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	result := source.result
	source.result = nil
	return result
}

// start begins loading, and abandons anything that was loading before.
func (source *loader) start(path string, job load_job) {
	ctx, cancel := context.WithCancel(context.Background())
	source.mutex.Lock()
	if source.cancel != nil {
		source.cancel()
	}
	source.cancel = cancel
	source.loading = true
	source.result = nil
	max_accuracy := source.max_accuracy
	source.mutex.Unlock()

	go func() {
		defer cancel()
		view, err := source.load(ctx, path, max_accuracy, job)

		source.mutex.Lock()
		// Once a newer load has begun, this context is always cancelled.
		abandoned := ctx.Err() != nil
		if !abandoned {
			source.loading = false
			source.result = &load_result{view: view, err: err}
		}
		source.mutex.Unlock()
		if !abandoned {
			source.changed()
		}
	}()
}

func (source *loader) load(
	ctx context.Context, path string, max_accuracy float64, job load_job,
) (*loaded_view, error) {
	fingerprint, err := fingerprint_file(path)
	if err != nil {
		return nil, fmt.Errorf("could not open %s: %w", filepath.Base(path), err)
	}
	connection, err := open_database(path, "ro")
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	view := &loaded_view{path: path, fingerprint: fingerprint, max_accuracy: max_accuracy}
	read := func() error {
		view.device_ids, err = select_device_ids(ctx, connection)
		if err != nil {
			return err
		}
		view.homepoints, err = select_homepoints(ctx, connection)
		if err != nil {
			return err
		}
		return job(ctx, connection, view)
	}
	if err := read(); err != nil {
		if errors.Is(err, err_no_more_days) {
			return nil, err
		}
		return nil, fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	view.filter_accuracy(max_accuracy)
	return view, nil
}
