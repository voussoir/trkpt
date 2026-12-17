package main

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const gpx_header = `<?xml version="1.0" encoding="UTF-8" standalone="no" ?>
<gpx
    version="1.1" creator="%s"
    xmlns="http://www.topografix.com/GPX/1/1"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
    xsi:schemaLocation="http://www.topografix.com/GPX/1/1 http://www.topografix.com/GPX/1/1/gpx.xsd"
>
`

// write_gpx writes the same format as export_gpx in trkpt's Track.kt, except that
// each device has a track of its own.
//
// Some of these elements are not part of GPX. They are kept because trkpt writes
// them, and import_gpx.py reads them.
func write_gpx(destination io.Writer, name string, tracks []device_track) error {
	writer := bufio.NewWriter(destination)
	write := func(format string, arguments ...any) {
		// The first error is kept by the writer, and returned by Flush.
		fmt.Fprintf(writer, format, arguments...)
	}
	application := escape_xml(program_name + " " + VERSION)

	write(gpx_header, application)
	write("\t<metadata>\n")
	write("\t\t<name>%s</name>\n", escape_xml(name))
	write("\t\t<application>%s</application>\n", application)
	if len(tracks) == 1 {
		// There is only room for one device here.
		write("\t\t<device>%s</device>\n", escape_xml(tracks[0].device_id))
	}
	write("\t</metadata>\n")

	for _, track := range tracks {
		write("\t<trk>\n")
		write("\t\t<name>%s</name>\n", escape_xml(track.device_id))
		write("\t\t<trkseg>\n")
		for index, point := range track.points {
			if index > 0 && point.time-track.points[index-1].time > stop_over_threshold {
				write("\t\t</trkseg>\n")
				write("\t\t<trkseg>\n")
			}
			write("\t\t\t<trkpt lat=\"%s\" lon=\"%s\">\n", format_float(point.lat), format_float(point.lon))
			write("\t\t\t\t<time>%s</time>\n", time.UnixMilli(point.time).UTC().Format("2006-01-02T15:04:05.000Z"))
			write("\t\t\t\t<unix>%d</unix>\n", point.time)
			if point.ele.Valid {
				write("\t\t\t\t<ele>%s</ele>\n", format_float(point.ele.Float64))
			}
			if point.accuracy != any_accuracy {
				write("\t\t\t\t<accuracy>%s</accuracy>\n", format_float(point.accuracy))
			}
			if point.sat.Valid {
				write("\t\t\t\t<sat>%d</sat>\n", point.sat.Int64)
			}
			write("\t\t\t</trkpt>\n")
		}
		write("\t\t</trkseg>\n")
		write("\t</trk>\n")
	}
	write("</gpx>\n")
	return writer.Flush()
}

// format_float keeps every digit, without using exponents.
func format_float(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func escape_xml(text string) string {
	var escaped strings.Builder
	// This can only fail if the writer does.
	xml.EscapeText(&escaped, []byte(text))
	return escaped.String()
}

// suggest_gpx_name is like suggested_name in trkpt's Track.kt.
func suggest_gpx_name(tracks []device_track, location *time.Location) string {
	times := times_of_tracks(tracks)
	first := time.UnixMilli(times.start).In(location).Format("2006-01-02")
	last := time.UnixMilli(times.end - 1).In(location).Format("2006-01-02")
	name := first
	if first != last {
		name += "--" + last
	}
	for _, track := range tracks {
		name += " " + track.device_id
	}
	return safe_filename(name) + ".gpx"
}

// safe_filename replaces characters that Windows or macOS don't allow.
func safe_filename(name string) string {
	return strings.TrimSpace(strings.Map(func(character rune) rune {
		if character < ' ' || strings.ContainsRune(`<>:"/\|?*`, character) {
			return '_'
		}
		return character
	}, name))
}

// export_gpx writes to a file that was chosen in the save dialog. The name inside
// the file is the filename, as in trkpt.
func export_gpx(file io.WriteCloser, path string, tracks []device_track) error {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	write_error := write_gpx(file, name, tracks)
	close_error := file.Close()
	if write_error != nil {
		return fmt.Errorf("could not write %s: %w", base, write_error)
	}
	if close_error != nil {
		return fmt.Errorf("could not write %s: %w", base, close_error)
	}
	return nil
}
