package main

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func gpx_point(minute int64, lat float64, lon float64) trkpt {
	return trkpt{
		time: 1796115600123 + minute*minute_milliseconds, lat: lat, lon: lon, accuracy: 4.5,
		ele: sql.NullFloat64{Float64: 120.25, Valid: true},
		sat: sql.NullInt64{Int64: 9, Valid: true},
	}
}

func TestGPXMatchesTrkpt(t *testing.T) {
	var written bytes.Buffer
	err := write_gpx(&written, "A & B", []device_track{{
		device_id: "phone<1>",
		points:    []trkpt{gpx_point(0, 34.1234567, -117.7654321), gpx_point(5, 0.0000001, 20), gpx_point(11, 1, 2)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// This was written by following export_gpx in Track.kt by hand.
	want := `<?xml version="1.0" encoding="UTF-8" standalone="no" ?>
<gpx
    version="1.1" creator="trkpteditor VERSION"
    xmlns="http://www.topografix.com/GPX/1/1"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
    xsi:schemaLocation="http://www.topografix.com/GPX/1/1 http://www.topografix.com/GPX/1/1/gpx.xsd"
>
	<metadata>
		<name>A &amp; B</name>
		<application>trkpteditor VERSION</application>
		<device>phone&lt;1&gt;</device>
	</metadata>
	<trk>
		<name>phone&lt;1&gt;</name>
		<trkseg>
			<trkpt lat="34.1234567" lon="-117.7654321">
				<time>2026-12-01T09:00:00.123Z</time>
				<unix>1796115600123</unix>
				<ele>120.25</ele>
				<accuracy>4.5</accuracy>
				<sat>9</sat>
			</trkpt>
			<trkpt lat="0.0000001" lon="20">
				<time>2026-12-01T09:05:00.123Z</time>
				<unix>1796115900123</unix>
				<ele>120.25</ele>
				<accuracy>4.5</accuracy>
				<sat>9</sat>
			</trkpt>
		</trkseg>
		<trkseg>
			<trkpt lat="1" lon="2">
				<time>2026-12-01T09:11:00.123Z</time>
				<unix>1796116260123</unix>
				<ele>120.25</ele>
				<accuracy>4.5</accuracy>
				<sat>9</sat>
			</trkpt>
		</trkseg>
	</trk>
</gpx>
`
	want = strings.ReplaceAll(want, "VERSION", VERSION)
	if written.String() != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", written.String(), want)
	}
}

type parsed_gpx struct {
	Device []string `xml:"metadata>device"`
	Tracks []struct {
		Name     string `xml:"name"`
		Segments []struct {
			Points []struct {
				Ele *float64 `xml:"ele"`
				Sat *int     `xml:"sat"`
			} `xml:"trkpt"`
		} `xml:"trkseg"`
	} `xml:"trk"`
}

func TestGPXWithSeveralDevices(t *testing.T) {
	unknown := gpx_point(0, 1, 2)
	unknown.ele = sql.NullFloat64{}
	unknown.sat = sql.NullInt64{}
	var written bytes.Buffer
	err := write_gpx(&written, "both", []device_track{
		{device_id: "phone", points: []trkpt{gpx_point(0, 1, 2), gpx_point(1, 1, 2)}},
		{device_id: "tablet", points: []trkpt{unknown}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsed parsed_gpx
	if err := xml.Unmarshal(written.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Device) != 0 {
		t.Errorf("the metadata names %v", parsed.Device)
	}
	if len(parsed.Tracks) != 2 || parsed.Tracks[0].Name != "phone" || parsed.Tracks[1].Name != "tablet" {
		t.Fatalf("the tracks are %+v", parsed.Tracks)
	}
	if count := len(parsed.Tracks[0].Segments[0].Points); count != 2 {
		t.Errorf("the phone has %d points, want 2", count)
	}
	if point := parsed.Tracks[1].Segments[0].Points[0]; point.Ele != nil || point.Sat != nil {
		t.Error("values that aren't known were written")
	}
}

func TestSuggestedGPXName(t *testing.T) {
	location := must_location(t, "America/Los_Angeles")
	at := func(date int) trkpt {
		return trkpt{time: time.Date(2026, 12, date, 23, 0, 0, 0, location).UnixMilli()}
	}
	for _, example := range []struct {
		tracks []device_track
		want   string
	}{
		{[]device_track{{device_id: "phone", points: []trkpt{at(11)}}}, "2026-12-11 phone.gpx"},
		{[]device_track{{device_id: "a/b:c", points: []trkpt{at(11), at(13)}}}, "2026-12-11--2026-12-13 a_b_c.gpx"},
		{[]device_track{{device_id: "a", points: []trkpt{at(12)}}, {device_id: "b", points: []trkpt{at(11)}}}, "2026-12-11--2026-12-12 a b.gpx"},
	} {
		if got := suggest_gpx_name(example.tracks, location); got != example.want {
			t.Errorf("got %q, want %q", got, example.want)
		}
	}
}

type failing_file struct{}

func (failing_file) Write([]byte) (int, error) { return 0, errors.New("disk full") }
func (failing_file) Close() error              { return nil }

func TestExportReportsFailure(t *testing.T) {
	err := export_gpx(failing_file{}, "/folder/trip.gpx", []device_track{{device_id: "phone", points: []trkpt{gpx_point(0, 1, 2)}}})
	if err == nil || err.Error() != "could not write trip.gpx: disk full" {
		t.Errorf("the error was %v", err)
	}
}

func TestExportWritesWhatIsShowing(t *testing.T) {
	tester := here_tester(t)
	gui := tester.gui
	var name string
	var exported map[string]int
	gui.save_gpx = func(suggested string, tracks []device_track) {
		name = suggested
		exported = make(map[string]int)
		for _, track := range tracks {
			exported[track.device_id] = len(track.points)
		}
	}
	// A locked device is still exported, but a hidden visit is not.
	gui.devices[1].is_locked = true
	gui.visits.visits[1].is_hidden = true
	gui.refresh_shown()
	gui.handle_menu(menu_export)
	if want := map[string]int{"phone": 2, "tablet": 2}; !reflect.DeepEqual(exported, want) {
		t.Errorf("exported %v, want %v", exported, want)
	}
	if name != "2026-12-01--2026-12-05 phone tablet.gpx" {
		t.Errorf("the name is %q", name)
	}
	gui.finish_export("/folder/trip.gpx", nil)
	if gui.notice != "Exported trip.gpx" {
		t.Errorf("the notice is %q", gui.notice)
	}

	gui.set_all_visits_hidden(true)
	tester.frame()
	if tester.enabled[menu_export] {
		t.Error("Export is enabled with nothing to export")
	}
}
