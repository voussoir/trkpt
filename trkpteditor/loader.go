package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"time"
)

// A day_view is everything needed to show one day of a database.
type day_view struct {
	path   string
	day    day
	tracks []device_track

	previous_day day
	has_previous bool
	next_day     day
	has_next     bool
}

// A device_track is the points from one device, in order of time.
type device_track struct {
	device_id string
	// The device's position in the database's list of devices, which decides its
	// color. This way a device keeps its color on days when others are missing.
	device_index int
	points       []trkpt
}

var err_no_points = errors.New("this database has no points to show")

// A loader reads from databases in the background. The database is only open
// while something is being read, so that other programs can replace the file.
type loader struct {
	location *time.Location
	// now is replaced during tests.
	now func() time.Time
	// changed is called from another goroutine when loading finishes.
	changed func()

	mutex   sync.Mutex
	cancel  context.CancelFunc
	loading bool
	result  *load_result
}

type load_result struct {
	view *day_view
	err  error
}

func new_loader(location *time.Location, changed func()) *loader {
	return &loader{location: location, now: time.Now, changed: changed}
}

// open_latest loads today, or the latest day with points if today has none.
func (source *loader) open_latest(path string) {
	source.start(path, func(ctx context.Context, connection *sql.DB, device_ids []string) (day, error) {
		today := day_from_time(source.now().In(source.location))
		start, end := today.time_range(source.location)
		first, found, err := select_time_from(ctx, connection, device_ids, start, default_max_accuracy)
		if err != nil {
			return day{}, err
		}
		if found && first < end {
			return today, nil
		}

		latest, found, err := select_time_before(ctx, connection, device_ids, start, default_max_accuracy)
		if err != nil {
			return day{}, err
		}
		if !found {
			// A phone with the wrong date could have only recorded points that
			// appear to be in the future.
			latest, found, err = select_time_before(ctx, connection, device_ids, math.MaxInt64, default_max_accuracy)
			if err != nil {
				return day{}, err
			}
		}
		if !found {
			return day{}, err_no_points
		}
		return day_from_milliseconds(latest, source.location), nil
	})
}

func (source *loader) open_day(path string, chosen day) {
	source.start(path, func(context.Context, *sql.DB, []string) (day, error) {
		return chosen, nil
	})
}

// close stops anything still loading.
func (source *loader) close() {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	if source.cancel != nil {
		source.cancel()
	}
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

type day_chooser func(ctx context.Context, connection *sql.DB, device_ids []string) (day, error)

// start begins loading, and abandons anything that was loading before.
func (source *loader) start(path string, choose day_chooser) {
	ctx, cancel := context.WithCancel(context.Background())
	source.mutex.Lock()
	if source.cancel != nil {
		source.cancel()
	}
	source.cancel = cancel
	source.loading = true
	source.result = nil
	source.mutex.Unlock()

	go func() {
		defer cancel()
		view, err := source.load(ctx, path, choose)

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

func (source *loader) load(ctx context.Context, path string, choose day_chooser) (*day_view, error) {
	connection, err := open_database(path, "ro")
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	view, err := source.read_day(ctx, connection, choose)
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	view.path = path
	return view, nil
}

func (source *loader) read_day(
	ctx context.Context,
	connection *sql.DB,
	choose day_chooser,
) (*day_view, error) {
	device_ids, err := select_device_ids(ctx, connection)
	if err != nil {
		return nil, err
	}
	chosen, err := choose(ctx, connection, device_ids)
	if err != nil {
		return nil, err
	}

	view := &day_view{day: chosen}
	start, end := chosen.time_range(source.location)
	for index, device_id := range device_ids {
		points, err := select_trkpts_between(ctx, connection, device_id, start, end, default_max_accuracy)
		if err != nil {
			return nil, err
		}
		if len(points) > 0 {
			view.tracks = append(view.tracks, device_track{
				device_id:    device_id,
				device_index: index,
				points:       points,
			})
		}
	}

	previous, found, err := select_time_before(ctx, connection, device_ids, start, default_max_accuracy)
	if err != nil {
		return nil, err
	}
	if found {
		view.has_previous = true
		view.previous_day = day_from_milliseconds(previous, source.location)
	}
	next, found, err := select_time_from(ctx, connection, device_ids, end, default_max_accuracy)
	if err != nil {
		return nil, err
	}
	if found {
		view.has_next = true
		view.next_day = day_from_milliseconds(next, source.location)
	}
	return view, nil
}
