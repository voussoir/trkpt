package main

import (
	"context"
	"database/sql"
	"log"
	"sort"
	"sync"
	"time"
)

// Points are counted in buckets of this many milliseconds. Every time zone's days
// begin on a multiple of 15 minutes, so five minute buckets can be added up into
// days in any of them, without reading the database again.
const density_bucket = 5 * 60 * 1000

// How much time to count in each query. The results appear as each one finishes.
const density_step = 60 * 24 * 60 * 60 * 1000

type density_count struct {
	// The start of the bucket is number * density_bucket.
	number int64
	count  int32
}

// A density_index counts the points in a whole database, for the timeline and
// the list of days. It is filled in the background, latest first.
type density_index struct {
	changed func()

	mutex      sync.Mutex
	cancel     context.CancelFunc
	device_ids []string
	// For each device, in order of time. These are from the database.
	counts [][]density_count
	// Changes to those counts from edits, by device and bucket.
	adjustments map[string]map[int64]int32
	loading     bool
	// This goes up every time there is something new.
	version int

	// The counts with the adjustments added, and the version they are for.
	merged         [][]density_count
	merged_version int
}

func new_density_index(changed func()) *density_index {
	return &density_index{changed: changed}
}

func (index *density_index) close() {
	index.mutex.Lock()
	defer index.mutex.Unlock()
	if index.cancel != nil {
		index.cancel()
	}
}

// start forgets the previous database and begins counting another one.
func (index *density_index) start(path string) {
	ctx, cancel := context.WithCancel(context.Background())
	index.mutex.Lock()
	if index.cancel != nil {
		index.cancel()
	}
	index.cancel = cancel
	index.device_ids = nil
	index.counts = nil
	index.adjustments = nil
	index.loading = true
	index.version++
	index.mutex.Unlock()

	go func() {
		defer cancel()
		err := index.load(ctx, path)
		index.update(ctx, func() { index.loading = false })
		if err != nil && ctx.Err() == nil {
			log.Printf("Counting the points in %s: %v", path, err)
		}
	}()
}

// adjust counts points that were restored, or with a negative direction, erased.
func (index *density_index) adjust(points []trkpt, direction int32) {
	index.mutex.Lock()
	defer index.mutex.Unlock()
	if index.adjustments == nil {
		index.adjustments = make(map[string]map[int64]int32)
	}
	for _, point := range points {
		device := index.adjustments[point.device_id]
		if device == nil {
			device = make(map[int64]int32)
			index.adjustments[point.device_id] = device
		}
		device[point.time/density_bucket] += direction
	}
	index.version++
}

// merge_counts adds adjustments to counts. Buckets that become empty are left out.
func merge_counts(counts []density_count, adjustments map[int64]int32) []density_count {
	if len(adjustments) == 0 {
		return counts
	}
	merged := make([]density_count, 0, len(counts)+len(adjustments))
	added := make(map[int64]bool, len(adjustments))
	for _, count := range counts {
		if adjustment, ok := adjustments[count.number]; ok {
			added[count.number] = true
			count.count += adjustment
		}
		if count.count > 0 {
			merged = append(merged, count)
		}
	}
	for number, adjustment := range adjustments {
		if adjustment > 0 && !added[number] {
			merged = append(merged, density_count{number: number, count: adjustment})
		}
	}
	sort.Slice(merged, func(a int, b int) bool { return merged[a].number < merged[b].number })
	return merged
}

// update makes a change unless a newer database has been opened.
func (index *density_index) update(ctx context.Context, change func()) {
	index.mutex.Lock()
	if ctx.Err() != nil {
		index.mutex.Unlock()
		return
	}
	change()
	index.version++
	index.mutex.Unlock()
	index.changed()
}

func (index *density_index) load(ctx context.Context, path string) error {
	connection, err := open_database(path, "ro")
	if err != nil {
		return err
	}
	defer connection.Close()

	device_ids, err := select_device_ids(ctx, connection)
	if err != nil {
		return err
	}
	index.update(ctx, func() {
		index.device_ids = device_ids
		index.counts = make([][]density_count, len(device_ids))
	})

	latest, found, err := select_time_before(ctx, connection, device_ids, 1<<62, default_max_accuracy)
	if err != nil {
		return err
	}
	for found {
		// Buckets must not be split between two queries.
		end := (latest/density_bucket + 1) * density_bucket
		start := end - density_step
		batch := make([][]density_count, len(device_ids))
		for position, device_id := range device_ids {
			batch[position], err = select_density(ctx, connection, device_id, start, end)
			if err != nil {
				return err
			}
		}
		index.update(ctx, func() {
			for position := range batch {
				// A new slice, since the old one may be in use for drawing.
				joined := make([]density_count, 0, len(batch[position])+len(index.counts[position]))
				joined = append(joined, batch[position]...)
				joined = append(joined, index.counts[position]...)
				index.counts[position] = joined
			}
		})
		// This skips over any long period without points.
		latest, found, err = select_time_before(ctx, connection, device_ids, start, default_max_accuracy)
		if err != nil {
			return err
		}
	}
	return nil
}

func select_density(
	ctx context.Context,
	connection *sql.DB,
	device_id string,
	start_time int64,
	end_time int64,
) ([]density_count, error) {
	rows, err := connection.QueryContext(
		ctx,
		`
		SELECT time / ? AS number, count(*)
		FROM trkpt
		WHERE device_id = ? AND time >= ? AND time < ? AND accuracy <= ? AND deleted = 0
		GROUP BY number
		ORDER BY number ASC
		`,
		density_bucket, device_id, start_time, end_time, default_max_accuracy,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var counts []density_count
	for rows.Next() {
		var count density_count
		if err := rows.Scan(&count.number, &count.count); err != nil {
			return nil, err
		}
		counts = append(counts, count)
	}
	return counts, rows.Err()
}

// A density_snapshot can be read without holding the mutex.
type density_snapshot struct {
	device_ids []string
	counts     [][]density_count
	loading    bool
	version    int
}

func (index *density_index) snapshot() density_snapshot {
	index.mutex.Lock()
	defer index.mutex.Unlock()
	if index.merged == nil || index.merged_version != index.version {
		index.merged = make([][]density_count, len(index.counts))
		for device, counts := range index.counts {
			index.merged[device] = merge_counts(counts, index.adjustments[index.device_ids[device]])
		}
		index.merged_version = index.version
	}
	return density_snapshot{
		device_ids: index.device_ids,
		counts:     index.merged,
		loading:    index.loading,
		version:    index.version,
	}
}

// times returns the range that contains every point, except from hidden devices.
func (snapshot density_snapshot) times(hidden map[string]bool) (times time_range, found bool) {
	for device, counts := range snapshot.counts {
		if len(counts) == 0 || hidden[snapshot.device_ids[device]] {
			continue
		}
		start := counts[0].number * density_bucket
		end := (counts[len(counts)-1].number + 1) * density_bucket
		if !found {
			times = time_range{start: start, end: end}
			found = true
			continue
		}
		times.start = min(times.start, start)
		times.end = max(times.end, end)
	}
	return times, found
}

// count_between is approximate, because it includes the whole of each bucket.
func (snapshot density_snapshot) count_between(times time_range, hidden map[string]bool) int {
	total := 0
	for device, counts := range snapshot.counts {
		if hidden[snapshot.device_ids[device]] {
			continue
		}
		first := sort.Search(len(counts), func(index int) bool { return (counts[index].number+1)*density_bucket > times.start })
		for _, count := range counts[first:] {
			if count.number*density_bucket >= times.end {
				break
			}
			total += int(count.count)
		}
	}
	return total
}

// A day_summary is one row in the list of days.
type day_summary struct {
	day   day
	total int
	// The number of points from each device.
	counts []int
}

// counts_of returns nothing for a device that hasn't been counted yet.
func (snapshot density_snapshot) counts_of(device_id string) []density_count {
	for device, candidate := range snapshot.device_ids {
		if candidate == device_id {
			return snapshot.counts[device]
		}
	}
	return nil
}

// add counts one more point. They must be added in order.
func (snapshot *density_snapshot) add(device int, moment int64) {
	counts := snapshot.counts[device]
	number := moment / density_bucket
	if len(counts) == 0 || counts[len(counts)-1].number != number {
		counts = append(counts, density_count{number: number})
	}
	counts[len(counts)-1].count++
	snapshot.counts[device] = counts
}

// days lists every day with points, latest first. Hidden devices don't count.
func (snapshot density_snapshot) days(location *time.Location, hidden map[string]bool) []day_summary {
	found := make(map[day]*day_summary)
	for device, counts := range snapshot.counts {
		if hidden[snapshot.device_ids[device]] {
			continue
		}
		// Working out the date of every bucket would be slow. Most are on the
		// same day as the one before.
		var current *day_summary
		var current_times time_range
		for _, count := range counts {
			moment := count.number * density_bucket
			if current == nil || !current_times.contains(moment) {
				date := day_from_milliseconds(moment, location)
				current_times = date.times(location)
				current = found[date]
				if current == nil {
					current = &day_summary{day: date, counts: make([]int, len(snapshot.counts))}
					found[date] = current
				}
			}
			current.counts[device] += int(count.count)
			current.total += int(count.count)
		}
	}

	days := make([]day_summary, 0, len(found))
	for _, summary := range found {
		days = append(days, *summary)
	}
	sort.Slice(days, func(a int, b int) bool { return days[b].day.before(days[a].day) })
	return days
}
