package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

// required_schema_version must match DATABASE_VERSION in trkpt's Keys.kt.
// trkpt itself is responsible for upgrading older databases.
const required_schema_version = 3

// split returns areas that are within the usual range of longitudes. The map can
// show an area that crosses the 180th meridian, which is two areas in the
// database.
func (bounds area) split() []area {
	if bounds.east-bounds.west >= 360 {
		bounds.west, bounds.east = -180, 180
		return []area{bounds}
	}
	if bounds.west >= -180 && bounds.east <= 180 {
		return []area{bounds}
	}
	if bounds.west < -180 {
		bounds.west += 360
		bounds.east += 360
	}
	if bounds.west >= 180 {
		bounds.west -= 360
		bounds.east -= 360
		return []area{bounds}
	}
	first, second := bounds, bounds
	first.east = 180
	second.west = -180
	second.east = bounds.east - 360
	return []area{first, second}
}

// default_max_accuracy matches DEFAULT_MAX_ACCURACY in trkpt's Keys.kt. Points
// with a larger accuracy radius than this are not shown.
const default_max_accuracy = 30.0

type trkpt struct {
	id        int64
	device_id string
	// Milliseconds since the Unix epoch.
	time     int64
	lat      float64
	lon      float64
	provider sql.NullString
	accuracy float64
	ele      sql.NullFloat64
	sat      sql.NullInt64
	// The value in the database. There may also be an unsaved edit, so use
	// edit_log.is_deleted to find out whether to show this point.
	deleted int64
}

const trkpt_columns = "trkpt.id, trkpt.device_id, trkpt.time, trkpt.lat, trkpt.lon, " +
	"trkpt.provider, trkpt.accuracy, trkpt.ele, trkpt.sat, trkpt.deleted"

type area struct {
	north float64
	south float64
	east  float64
	west  float64
}

// database_uri builds an SQLite URI. Building it with net/url means that paths
// containing characters like ? and # are not mistaken for URI parameters.
func database_uri(path string, mode string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	slashed := filepath.ToSlash(absolute)
	if !strings.HasPrefix(slashed, "/") {
		// Windows drive letters: file:///C:/folder/file.db
		slashed = "/" + slashed
	}

	uri := url.URL{
		Scheme:   "file",
		Path:     slashed,
		RawQuery: url.Values{"mode": {mode}}.Encode(),
	}
	return uri.String(), nil
}

// open_database opens an existing trkpt database. The mode is an SQLite URI
// mode: "ro" to read, or "rw" to read and write. Neither creates a new file.
func open_database(path string, mode string) (*sql.DB, error) {
	uri, err := database_uri(path, mode)
	if err != nil {
		return nil, err
	}

	connection, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}

	var version int
	err = connection.QueryRow("PRAGMA user_version").Scan(&version)
	if err != nil {
		connection.Close()
		return nil, fmt.Errorf("could not open %s: %w", path, err)
	}

	if version != required_schema_version {
		connection.Close()
		return nil, fmt.Errorf(
			"%s has schema version %d, but %s requires version %d",
			path, version, program_name, required_schema_version,
		)
	}

	return connection, nil
}

func scan_trkpts(rows *sql.Rows) ([]trkpt, error) {
	defer rows.Close()
	var found []trkpt
	// There are only a few different devices and providers. Sharing their names
	// between points saves a lot of memory.
	names := make(map[string]string)
	share := func(name string) string {
		shared, ok := names[name]
		if !ok {
			shared = name
			names[name] = name
		}
		return shared
	}
	for rows.Next() {
		var point trkpt
		err := rows.Scan(
			&point.id, &point.device_id, &point.time, &point.lat, &point.lon,
			&point.provider, &point.accuracy, &point.ele, &point.sat, &point.deleted,
		)
		if err != nil {
			return nil, err
		}
		point.device_id = share(point.device_id)
		point.provider.String = share(point.provider.String)
		found = append(found, point)
	}
	return found, rows.Err()
}

// select_trkpts_in_area finds every point inside the area, from any date. This
// includes deleted points, so that they can be restored.
//
// The R-tree stores 32-bit floats, so it can only narrow down the candidates.
// The exact columns are checked as well.
func select_trkpts_in_area(
	ctx context.Context,
	connection *sql.DB,
	bounds area,
	max_accuracy float64,
) ([]trkpt, error) {
	rows, err := connection.QueryContext(
		ctx,
		`
		SELECT `+trkpt_columns+`
		FROM trkpt
		JOIN trkpt_rtree ON trkpt.id = trkpt_rtree.id
		WHERE   trkpt_rtree.max_lon >= ?1
			AND trkpt_rtree.min_lon <= ?2
			AND trkpt_rtree.max_lat >= ?3
			AND trkpt_rtree.min_lat <= ?4
			AND trkpt.lon >= ?1
			AND trkpt.lon <= ?2
			AND trkpt.lat >= ?3
			AND trkpt.lat <= ?4
			AND trkpt.accuracy <= ?5
			AND trkpt.deleted IS NOT NULL
		ORDER BY trkpt.device_id ASC, trkpt.time ASC
		`,
		bounds.west, bounds.east, bounds.south, bounds.north, max_accuracy,
	)
	if err != nil {
		return nil, err
	}
	return scan_trkpts(rows)
}

// select_trkpts_between finds one device's points from start_time up to but not
// including end_time. This includes deleted points too.
func select_trkpts_between(
	ctx context.Context,
	connection *sql.DB,
	device_id string,
	start_time int64,
	end_time int64,
	max_accuracy float64,
) ([]trkpt, error) {
	rows, err := connection.QueryContext(
		ctx,
		`
		SELECT `+trkpt_columns+`
		FROM trkpt
		WHERE device_id = ? AND time >= ? AND time < ? AND accuracy <= ? AND deleted IS NOT NULL
		ORDER BY time ASC
		`,
		device_id, start_time, end_time, max_accuracy,
	)
	if err != nil {
		return nil, err
	}
	return scan_trkpts(rows)
}

// select_device_ids lists every device. SELECT DISTINCT would read the whole
// index, which is slow for a large database. Asking for the next ID after each
// one jumps straight from device to device.
func select_device_ids(ctx context.Context, connection *sql.DB) ([]string, error) {
	var device_ids []string
	query := "SELECT device_id FROM trkpt ORDER BY device_id ASC LIMIT 1"
	var arguments []any
	for {
		var device_id string
		err := connection.QueryRowContext(ctx, query, arguments...).Scan(&device_id)
		if errors.Is(err, sql.ErrNoRows) {
			return device_ids, nil
		}
		if err != nil {
			return nil, err
		}
		device_ids = append(device_ids, device_id)
		query = "SELECT device_id FROM trkpt WHERE device_id > ? ORDER BY device_id ASC LIMIT 1"
		arguments = []any{device_id}
	}
}

// select_time_before finds the latest visible point before the given time, from
// any of the devices. found is false if there isn't one.
func select_time_before(
	ctx context.Context,
	connection *sql.DB,
	device_ids []string,
	before int64,
	max_accuracy float64,
) (latest int64, found bool, err error) {
	const query = `
		SELECT time FROM trkpt
		WHERE device_id = ? AND time < ? AND accuracy <= ? AND deleted = 0
		ORDER BY time DESC LIMIT 1
	`
	for _, device_id := range device_ids {
		var time int64
		err := connection.QueryRowContext(ctx, query, device_id, before, max_accuracy).Scan(&time)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if !found || time > latest {
			latest = time
			found = true
		}
	}
	return latest, found, nil
}

// select_time_from finds the earliest visible point at or after the given time.
func select_time_from(
	ctx context.Context,
	connection *sql.DB,
	device_ids []string,
	from int64,
	max_accuracy float64,
) (earliest int64, found bool, err error) {
	const query = `
		SELECT time FROM trkpt
		WHERE device_id = ? AND time >= ? AND accuracy <= ? AND deleted = 0
		ORDER BY time ASC LIMIT 1
	`
	for _, device_id := range device_ids {
		var time int64
		err := connection.QueryRowContext(ctx, query, device_id, from, max_accuracy).Scan(&time)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, false, err
		}
		if !found || time < earliest {
			earliest = time
			found = true
		}
	}
	return earliest, found, nil
}

// select_trip_bounds extends a range of one device's points in both directions,
// until there is a gap longer than stop_over_threshold. This is the same as
// expand_to_trkseg_bounds in trkpt's Track.kt.
func select_trip_bounds(
	ctx context.Context,
	connection *sql.DB,
	device_id string,
	start_time int64,
	end_time int64,
	max_accuracy float64,
) (int64, int64, error) {
	follow := func(query string, from int64) (int64, error) {
		rows, err := connection.QueryContext(ctx, query, device_id, from, max_accuracy)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		reached := from
		for rows.Next() {
			var time int64
			if err := rows.Scan(&time); err != nil {
				return 0, err
			}
			if max(time-reached, reached-time) > stop_over_threshold {
				break
			}
			reached = time
		}
		return reached, rows.Err()
	}

	first, err := follow(`
		SELECT time FROM trkpt
		WHERE device_id = ? AND time < ? AND accuracy <= ? AND deleted = 0
		ORDER BY time DESC
	`, start_time)
	if err != nil {
		return 0, 0, err
	}
	last, err := follow(`
		SELECT time FROM trkpt
		WHERE device_id = ? AND time > ? AND accuracy <= ? AND deleted = 0
		ORDER BY time ASC
	`, end_time)
	return first, last, err
}

type homepoint struct {
	id          int64
	lat         float64
	lon         float64
	radius      float64
	name        string
	prune_level int
}

// prune_level_names are from homepoint_pruning_levels in trkpt's arrays.xml.
var prune_level_names = []string{
	"Keep all, no sleep",
	"Prune stays, can sleep",
	"Prune all, can sleep",
}

func select_homepoints(ctx context.Context, connection *sql.DB) ([]homepoint, error) {
	rows, err := connection.QueryContext(
		ctx,
		"SELECT id, lat, lon, radius, name, prune_level FROM homepoints ORDER BY name COLLATE NOCASE ASC, id ASC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []homepoint
	for rows.Next() {
		var home homepoint
		err := rows.Scan(&home.id, &home.lat, &home.lon, &home.radius, &home.name, &home.prune_level)
		if err != nil {
			return nil, err
		}
		found = append(found, home)
	}
	return found, rows.Err()
}

// sort_homepoints uses the same order as select_homepoints.
func sort_homepoints(homepoints []homepoint) {
	sort.Slice(homepoints, func(a int, b int) bool {
		left, right := strings.ToLower(homepoints[a].name), strings.ToLower(homepoints[b].name)
		if left != right {
			return left < right
		}
		return homepoints[a].id < homepoints[b].id
	})
}
