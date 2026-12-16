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
	written []point_change
	// Changes to points that aren't the way they were when they were loaded.
	conflicts   []point_change
	fingerprint file_fingerprint
	err         error
}

// save_changes writes every change in one transaction. If any of the points are
// not the same as when they were loaded, nothing is written, unless
// skip_conflicts is true.
func save_changes(path string, changes []point_change, skip_conflicts bool) save_result {
	result, err := try_save_changes(path, changes, skip_conflicts)
	if err != nil {
		return save_result{err: fmt.Errorf("could not save %s: %w", filepath.Base(path), err)}
	}
	return result
}

func try_save_changes(path string, changes []point_change, skip_conflicts bool) (save_result, error) {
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

	written, conflicts, err := write_changes(ctx, connection, changes)
	if err != nil {
		return save_result{}, err
	}
	if len(conflicts) > 0 && !skip_conflicts {
		return save_result{conflicts: conflicts}, nil
	}
	if _, err := connection.ExecContext(ctx, "COMMIT"); err != nil {
		return save_result{}, err
	}
	finished = true

	// Closing writes everything to the file, so this must come first.
	if err := errors.Join(connection.Close(), database.Close()); err != nil {
		return save_result{}, err
	}
	fingerprint, err := fingerprint_file(path)
	if err != nil {
		return save_result{}, err
	}
	return save_result{written: written, conflicts: conflicts, fingerprint: fingerprint}, nil
}

func write_changes(
	ctx context.Context,
	connection *sql.Conn,
	changes []point_change,
) (written []point_change, conflicts []point_change, err error) {
	// Checking every value here means that a point can't be changed if it isn't
	// the one the user was looking at.
	update, err := connection.PrepareContext(ctx, `
		UPDATE trkpt SET deleted = ?
		WHERE id = ? AND device_id = ? AND time = ? AND lat = ? AND lon = ? AND (deleted != 0) = ?
	`)
	if err != nil {
		return nil, nil, err
	}
	defer update.Close()
	find, err := connection.PrepareContext(ctx, `
		SELECT count(*) FROM trkpt
		WHERE id = ? AND device_id = ? AND time = ? AND lat = ? AND lon = ? AND (deleted != 0) = ?
	`)
	if err != nil {
		return nil, nil, err
	}
	defer find.Close()

	for _, change := range changes {
		point := change.point
		result, err := update.ExecContext(
			ctx, bit(change.deleted),
			point.id, point.device_id, point.time, point.lat, point.lon, bit(change.was_deleted),
		)
		if err != nil {
			return nil, nil, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, nil, err
		}
		if affected == 0 {
			// It's fine if someone else has already made the same change.
			err := find.QueryRowContext(
				ctx, point.id, point.device_id, point.time, point.lat, point.lon, bit(change.deleted),
			).Scan(&affected)
			if err != nil {
				return nil, nil, err
			}
		}
		if affected == 1 {
			written = append(written, change)
		} else {
			conflicts = append(conflicts, change)
		}
	}
	return written, conflicts, nil
}

func bit(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
