package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// required_schema_version must match DATABASE_VERSION in trkpt's Keys.kt.
// trkpt itself is responsible for upgrading older databases.
const required_schema_version = 3

type trkpt struct {
	id        int64
	device_id string
	time      int64
	lat       float64
	lon       float64
}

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

// select_trkpts_in_area finds every point inside the area, from any date.
//
// The R-tree stores 32-bit floats, so it can only narrow down the candidates.
// The exact columns are checked as well.
func select_trkpts_in_area(connection *sql.DB, bounds area, max_accuracy float64) ([]trkpt, error) {
	rows, err := connection.Query(
		`
		SELECT trkpt.id, trkpt.device_id, trkpt.time, trkpt.lat, trkpt.lon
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
			AND trkpt.deleted = 0
		ORDER BY trkpt.device_id ASC, trkpt.time ASC
		`,
		bounds.west, bounds.east, bounds.south, bounds.north, max_accuracy,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var found []trkpt
	for rows.Next() {
		var point trkpt
		err := rows.Scan(&point.id, &point.device_id, &point.time, &point.lat, &point.lon)
		if err != nil {
			return nil, err
		}
		found = append(found, point)
	}
	return found, rows.Err()
}
