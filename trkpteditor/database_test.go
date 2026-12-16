package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// test_schema is a copy of initialize_tables in trkpt's Database.kt.
const test_schema = `
CREATE TABLE meta(name TEXT PRIMARY KEY, value TEXT);

CREATE TABLE trkpt(
	id INTEGER PRIMARY KEY,
	device_id TEXT NOT NULL,
	time INTEGER NOT NULL,
	lat REAL NOT NULL,
	lon REAL NOT NULL,
	provider TEXT,
	accuracy REAL,
	ele INTEGER,
	sat INTEGER,
	deleted INTEGER DEFAULT 0,
	UNIQUE (device_id, time)
);
CREATE INDEX index_trkpt_device_id_time on trkpt(device_id, time);

CREATE TABLE homepoints(
	id INTEGER PRIMARY KEY,
	lat REAL NOT NULL,
	lon REAL NOT NULL,
	radius REAL NOT NULL,
	name TEXT NOT NULL CHECK (length(trim(name)) > 0),
	prune_level INTEGER NOT NULL CHECK (prune_level IN (0, 1, 2))
);

CREATE VIRTUAL TABLE trkpt_rtree USING rtree(
	id,
	min_lon, max_lon,
	min_lat, max_lat,
	min_time, max_time
);

CREATE TRIGGER trkpt_rtree_insert AFTER INSERT ON trkpt BEGIN
	INSERT INTO trkpt_rtree(id, min_lon, max_lon, min_lat, max_lat, min_time, max_time)
	VALUES (new.id, new.lon, new.lon, new.lat, new.lat, new.time, new.time);
END;

CREATE TRIGGER trkpt_rtree_update AFTER UPDATE ON trkpt BEGIN
UPDATE trkpt_rtree SET
	min_lon=new.lon,
	max_lon=new.lon,
	min_lat=new.lat,
	max_lat=new.lat,
	min_time=new.time,
	max_time=new.time
WHERE id = old.id;
END;

CREATE TRIGGER trkpt_rtree_delete AFTER DELETE ON trkpt BEGIN
	DELETE FROM trkpt_rtree WHERE id = old.id;
END;
`

const test_time = 1765843200000

// create_test_database makes a new database in a temporary folder. Tests must
// never be pointed at a real database.
func create_test_database(t *testing.T, filename string, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), filename)

	uri, err := database_uri(path, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	connection, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	_, err = connection.Exec(test_schema + "PRAGMA user_version = " + version + ";")
	if err != nil {
		t.Fatalf("creating the schema: %v", err)
	}
	return path
}

func open_test_database(t *testing.T) *sql.DB {
	t.Helper()
	path := create_test_database(t, "trkpt_test.db", "3")
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	return connection
}

func must_exec(t *testing.T, connection *sql.DB, query string, arguments ...any) {
	t.Helper()
	if _, err := connection.Exec(query, arguments...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func count_in_area(t *testing.T, connection *sql.DB, bounds area) int {
	t.Helper()
	found, err := select_trkpts_in_area(t.Context(), connection, bounds, default_max_accuracy)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, point := range found {
		if point.deleted == 0 {
			count++
		}
	}
	return count
}

func TestTriggersMaintainRtree(t *testing.T) {
	connection := open_test_database(t)
	here := area{north: 34.2, south: 34.1, east: -117.7, west: -117.8}
	there := area{north: 50.1, south: 50.0, east: 10.1, west: 10.0}

	must_exec(t, connection,
		"INSERT INTO trkpt(id, device_id, time, lat, lon, accuracy) VALUES(1, 'phone', ?, 34.15, -117.75, 5)",
		test_time,
	)
	if count := count_in_area(t, connection, here); count != 1 {
		t.Fatalf("after insert: found %d points, want 1", count)
	}

	must_exec(t, connection, "UPDATE trkpt SET lat = 50.05, lon = 10.05 WHERE id = 1")
	if count := count_in_area(t, connection, here); count != 0 {
		t.Fatalf("after moving away: found %d points, want 0", count)
	}
	if count := count_in_area(t, connection, there); count != 1 {
		t.Fatalf("after moving here: found %d points, want 1", count)
	}

	must_exec(t, connection, "UPDATE trkpt SET deleted = 1 WHERE id = 1")
	if count := count_in_area(t, connection, there); count != 0 {
		t.Fatalf("after marking deleted: found %d points, want 0", count)
	}
	must_exec(t, connection, "UPDATE trkpt SET deleted = 0 WHERE id = 1")
	if count := count_in_area(t, connection, there); count != 1 {
		t.Fatalf("after restoring: found %d points, want 1", count)
	}

	must_exec(t, connection, "DELETE FROM trkpt WHERE id = 1")
	var remaining int
	err := connection.QueryRow("SELECT count(*) FROM trkpt_rtree").Scan(&remaining)
	if err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("after removing the row: %d R-tree entries remain, want 0", remaining)
	}
}

// The R-tree rounds outward by about a meter. A point just outside the area
// must not be returned just because its rounded box overlaps.
func TestAreaIsExact(t *testing.T) {
	connection := open_test_database(t)
	const edge = -117.7654321
	must_exec(t, connection,
		"INSERT INTO trkpt(device_id, time, lat, lon, accuracy) VALUES('phone', ?, 34.15, ?, 5)",
		test_time, edge,
	)

	var overlapping int
	err := connection.QueryRow(
		"SELECT count(*) FROM trkpt_rtree WHERE max_lon >= ?", edge+0.000001,
	).Scan(&overlapping)
	if err != nil {
		t.Fatal(err)
	}
	if overlapping != 1 {
		t.Fatalf("this test needs a point whose rounded box overlaps the area")
	}

	outside := area{north: 34.2, south: 34.1, east: -117.7, west: edge + 0.000001}
	if count := count_in_area(t, connection, outside); count != 0 {
		t.Fatalf("found %d points just outside the area, want 0", count)
	}
	inside := area{north: 34.2, south: 34.1, east: -117.7, west: edge}
	if count := count_in_area(t, connection, inside); count != 1 {
		t.Fatalf("found %d points on the edge of the area, want 1", count)
	}
}

func TestAreaUsesRtree(t *testing.T) {
	connection := open_test_database(t)
	rows, err := connection.Query(`
		EXPLAIN QUERY PLAN
		SELECT trkpt.id FROM trkpt JOIN trkpt_rtree ON trkpt.id = trkpt_rtree.id
		WHERE trkpt_rtree.max_lon >= 1 AND trkpt_rtree.min_lon <= 2
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	joined := strings.Join(plan, "\n")
	if !strings.Contains(joined, "trkpt_rtree VIRTUAL TABLE INDEX") {
		t.Fatalf("the query does not use the R-tree:\n%s", joined)
	}
}

func TestOpenRejectsOtherSchemaVersions(t *testing.T) {
	for _, version := range []string{"0", "2", "4"} {
		path := create_test_database(t, "trkpt_test.db", version)
		connection, err := open_database(path, "ro")
		if err == nil {
			connection.Close()
			t.Errorf("opened a database with schema version %s", version)
		}
	}
}

func TestOpenDoesNotCreateFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	for _, mode := range []string{"ro", "rw"} {
		connection, err := open_database(path, mode)
		if err == nil {
			connection.Close()
			t.Errorf("mode %s opened a file that does not exist", mode)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("opening a missing database created it")
	}
}

func TestReadOnlyModeCannotWrite(t *testing.T) {
	path := create_test_database(t, "trkpt_test.db", "3")
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()

	_, err = connection.Exec("INSERT INTO meta VALUES('a', 'b')")
	if err == nil {
		t.Error("wrote to a database opened as read-only")
	}
}

func TestOpenPathWithSpecialCharacters(t *testing.T) {
	path := create_test_database(t, "my track #1 100%.db", "3")
	connection, err := open_database(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
}
