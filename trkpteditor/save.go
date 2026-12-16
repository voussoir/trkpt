package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// A file_fingerprint is for noticing when another program has changed a database.
type file_fingerprint struct {
	size     int64
	modified time.Time
	// SQLite adds one to this number for every transaction.
	change_counter uint32
}

func fingerprint_file(path string) (file_fingerprint, error) {
	file, err := os.Open(path)
	if err != nil {
		var path_error *os.PathError
		if errors.As(err, &path_error) {
			// The path is already part of the message this is used in.
			err = path_error.Err
		}
		return file_fingerprint{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return file_fingerprint{}, err
	}
	fingerprint := file_fingerprint{size: info.Size(), modified: info.ModTime()}
	// See https://www.sqlite.org/fileformat.html#the_database_header
	var counter [4]byte
	_, err = file.ReadAt(counter[:], 24)
	if err != nil && !errors.Is(err, io.EOF) {
		return file_fingerprint{}, err
	}
	fingerprint.change_counter = binary.BigEndian.Uint32(counter[:])
	return fingerprint, nil
}

type save_result struct {
	// What was written. Either everything was, or nothing.
	written    change_set
	new_points []saved_point
	// Changes to things that aren't the way they were when they were loaded.
	conflicts   change_set
	fingerprint file_fingerprint
	err         error
}

// save_changes writes every change in one transaction. If any of the points or
// homepoints are not the same as when they were loaded, nothing is written, unless
// skip_conflicts is true.
func save_changes(path string, changes change_set, skip_conflicts bool) save_result {
	result, err := try_save_changes(path, changes, skip_conflicts)
	if err != nil {
		return save_result{err: fmt.Errorf("could not save %s: %w", filepath.Base(path), err)}
	}
	return result
}

func try_save_changes(path string, changes change_set, skip_conflicts bool) (save_result, error) {
	journal := path + "-journal"
	if _, err := os.Stat(journal); err == nil {
		return save_result{}, fmt.Errorf(
			"%s exists, so another program may be writing to the database", filepath.Base(journal),
		)
	}

	database, err := open_database(path, "rw")
	if err != nil {
		return save_result{}, err
	}
	defer database.Close()

	// A transaction belongs to a single connection.
	ctx := context.Background()
	connection, err := database.Conn(ctx)
	if err != nil {
		return save_result{}, err
	}
	defer connection.Close()
	if _, err := connection.ExecContext(ctx, "PRAGMA busy_timeout = 3000"); err != nil {
		return save_result{}, err
	}
	// Immediate means that nobody else can write after the points are checked.
	if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return save_result{}, err
	}
	finished := false
	defer func() {
		if !finished {
			connection.ExecContext(ctx, "ROLLBACK")
		}
	}()

	result := save_result{}
	if err := result.write_points(ctx, connection, changes.points); err != nil {
		return save_result{}, err
	}
	if err := result.write_homes(ctx, connection, changes.homes); err != nil {
		return save_result{}, err
	}
	if result.conflicts.count() > 0 && !skip_conflicts {
		return save_result{conflicts: result.conflicts}, nil
	}
	if _, err := connection.ExecContext(ctx, "COMMIT"); err != nil {
		return save_result{}, err
	}
	finished = true

	// Closing writes everything to the file, so this must come first.
	if err := errors.Join(connection.Close(), database.Close()); err != nil {
		return save_result{}, err
	}
	result.fingerprint, err = fingerprint_file(path)
	if err != nil {
		return save_result{}, err
	}
	return result, nil
}

// These only match a point if it is still the one that the user was looking at.
const (
	same_point = `
		id = ? AND device_id = ? AND time = ? AND lat = ? AND lon = ? AND ele IS ? AND (deleted != 0) = ?
	`
	same_home = `
		id = ? AND lat = ? AND lon = ? AND radius = ? AND name = ? AND prune_level = ?
	`
)

func same_point_arguments(point trkpt) []any {
	return []any{
		point.id, point.device_id, point.time, point.lat, point.lon, point.ele, bit(point.deleted != 0),
	}
}

func same_home_arguments(home homepoint) []any {
	return []any{home.id, home.lat, home.lon, home.radius, home.name, home.prune_level}
}

func (result *save_result) write_points(ctx context.Context, connection *sql.Conn, changes []point_change) error {
	if len(changes) == 0 {
		return nil
	}
	// Erasing doesn't touch anything else about a point.
	set_deleted, err := connection.PrepareContext(ctx, "UPDATE trkpt SET deleted = ? WHERE "+same_point)
	if err != nil {
		return err
	}
	defer set_deleted.Close()
	set_position, err := connection.PrepareContext(
		ctx, "UPDATE trkpt SET lat = ?, lon = ?, ele = ?, deleted = ? WHERE "+same_point,
	)
	if err != nil {
		return err
	}
	defer set_position.Close()
	find, err := connection.PrepareContext(ctx, "SELECT count(*) FROM trkpt WHERE "+same_point)
	if err != nil {
		return err
	}
	defer find.Close()

	for _, change := range changes {
		if change.was == nil {
			if err := result.add_point(ctx, connection, change); err != nil {
				return err
			}
			continue
		}

		now := change.now
		var updated sql.Result
		if now.lat == change.was.lat && now.lon == change.was.lon && now.ele == change.was.ele {
			arguments := append([]any{bit(now.deleted != 0)}, same_point_arguments(*change.was)...)
			updated, err = set_deleted.ExecContext(ctx, arguments...)
		} else {
			arguments := append([]any{now.lat, now.lon, now.ele, bit(now.deleted != 0)}, same_point_arguments(*change.was)...)
			updated, err = set_position.ExecContext(ctx, arguments...)
		}
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			// It's fine if someone else has already made the same change.
			if err := find.QueryRowContext(ctx, same_point_arguments(now)...).Scan(&affected); err != nil {
				return err
			}
		}
		if affected == 1 {
			result.written.points = append(result.written.points, change)
		} else {
			result.conflicts.points = append(result.conflicts.points, change)
		}
	}
	return nil
}

// add_point finds a time that no other point from the device has. The ones that
// the editor doesn't show, because they aren't accurate enough, count too.
func (result *save_result) add_point(ctx context.Context, connection *sql.Conn, change point_change) error {
	point := change.now
	for attempt := range int64(2000) {
		// Alternate between later and earlier times.
		moment := point.time + (attempt+1)/2
		if attempt%2 == 0 {
			moment = point.time - attempt/2
		}
		inserted, err := connection.ExecContext(
			ctx,
			`
			INSERT OR IGNORE INTO trkpt(device_id, time, lat, lon, provider, accuracy, ele, sat, deleted)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, 0)
			`,
			point.device_id, moment, point.lat, point.lon, point.provider, point.accuracy, point.ele, point.sat,
		)
		if err != nil {
			return err
		}
		affected, err := inserted.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			continue
		}
		id, err := inserted.LastInsertId()
		if err != nil {
			return err
		}
		result.written.points = append(result.written.points, change)
		result.new_points = append(result.new_points, saved_point{old_id: point.id, id: id, time: moment})
		return nil
	}
	result.conflicts.points = append(result.conflicts.points, change)
	return nil
}

func (result *save_result) write_homes(ctx context.Context, connection *sql.Conn, changes []home_change) error {
	for _, change := range changes {
		var query string
		var arguments []any
		switch {
		case change.was == nil:
			query = "INSERT OR IGNORE INTO homepoints(id, lat, lon, radius, name, prune_level) VALUES(?, ?, ?, ?, ?, ?)"
			arguments = same_home_arguments(*change.now)
		case change.now == nil:
			query = "DELETE FROM homepoints WHERE " + same_home
			arguments = same_home_arguments(*change.was)
		default:
			query = "UPDATE homepoints SET lat = ?, lon = ?, radius = ?, name = ?, prune_level = ? WHERE " + same_home
			arguments = append(same_home_arguments(*change.now)[1:], same_home_arguments(*change.was)...)
		}
		updated, err := connection.ExecContext(ctx, query, arguments...)
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			affected, err = is_home_already(ctx, connection, change)
			if err != nil {
				return err
			}
		}
		if affected == 1 {
			result.written.homes = append(result.written.homes, change)
		} else {
			result.conflicts.homes = append(result.conflicts.homes, change)
		}
	}
	return nil
}

// is_home_already returns 1 if someone else has already made the same change.
func is_home_already(ctx context.Context, connection *sql.Conn, change home_change) (int64, error) {
	var count int64
	if change.now == nil {
		err := connection.QueryRowContext(
			ctx, "SELECT count(*) FROM homepoints WHERE id = ?", change.was.id,
		).Scan(&count)
		return 1 - count, err
	}
	err := connection.QueryRowContext(
		ctx, "SELECT count(*) FROM homepoints WHERE "+same_home, same_home_arguments(*change.now)...,
	).Scan(&count)
	return count, err
}

func bit(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
