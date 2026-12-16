// convert_icons converts icons from trkpt's Android app into IconVG, the format
// used by Gio. The results are kept in the icons folder, so this only needs to
// be run when an icon changes:
//
//	go run ./tools/convert_icons
//
// The icons keep only their shapes. The program chooses the color when drawing.
package main

import (
	"encoding/xml"
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/exp/shiny/iconvg"
	"golang.org/x/image/math/f32"
)

const destination_folder = "icons"

// The second folder is for icons that the Android app doesn't have.
var source_folders = []string{
	"../app/src/main/res/drawable",
	"tools/convert_icons/new_icons",
}

var icon_names = map[string]string{
	"cursor":          "ic_cursor_24dp",
	"delete":          "ic_delete_24dp",
	"end_here":        "ic_end_here_24dp",
	"eraser":          "ic_eraser_24dp",
	"export":          "ic_save_to_storage_24dp",
	"homepoint":       "ic_homepoint_24dp",
	"interpolate":     "ic_interpolate_24dp",
	"isolate_segment": "ic_timeline_24dp",
	"lasso":           "ic_lasso_24dp",
	"lock":            "ic_lock_24dp",
	"rectangle":       "ic_rectangle_24dp",
	"selected_point":  "ic_marker_location_fuchsia_24dp",
	"smartphone":      "ic_smartphone_24dp",
	"start_here":      "ic_start_here_24dp",
	"straighten":      "ic_straighten_24dp",
	"track_end":       "ic_marker_track_end_48dp",
	"track_start":     "ic_marker_track_start_48dp",
	"undo":            "ic_undo_24dp",
	"when_was_i_here": "ic_gps_24dp",
	"zoom_in":         "ic_zoom_in_24dp",
	"zoom_out":        "ic_zoom_out_24dp",
}

type android_path struct {
	Data  string     `xml:"pathData,attr"`
	Color string     `xml:"fillColor,attr"`
	Attrs []xml.Attr `xml:",any,attr"`
}

type android_group struct {
	Attrs []xml.Attr     `xml:",any,attr"`
	Paths []android_path `xml:"path"`
}

type android_vector struct {
	Width  float32         `xml:"viewportWidth,attr"`
	Height float32         `xml:"viewportHeight,attr"`
	Paths  []android_path  `xml:"path"`
	Groups []android_group `xml:"group"`
}

func main() {
	log.SetFlags(0)
	for name, source := range icon_names {
		data, err := read_icon(source + ".xml")
		if err != nil {
			log.Fatal(err)
		}
		converted, err := convert_vector(data)
		if err != nil {
			log.Fatalf("%s: %v", source, err)
		}
		err = os.WriteFile(filepath.Join(destination_folder, name+".ivg"), converted, 0o644)
		if err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("Converted %d icons.", len(icon_names))
}

func read_icon(filename string) (data []byte, err error) {
	for _, folder := range source_folders {
		data, err = os.ReadFile(filepath.Join(folder, filename))
		if err == nil {
			return data, nil
		}
	}
	return nil, err
}

// convert_vector fails on any feature it does not support, so that an icon is
// never silently converted into the wrong shape.
func convert_vector(data []byte) ([]byte, error) {
	var vector android_vector
	if err := xml.Unmarshal(data, &vector); err != nil {
		return nil, err
	}

	paths := vector.Paths
	for _, group := range vector.Groups {
		if err := only_names(group.Attrs); err != nil {
			return nil, err
		}
		paths = append(paths, group.Paths...)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no paths")
	}

	var encoder iconvg.Encoder
	encoder.Reset(iconvg.Metadata{
		ViewBox: iconvg.Rectangle{Max: f32.Vec2{vector.Width, vector.Height}},
		Palette: iconvg.Palette{color.RGBA{A: 0xff}},
	})
	encoder.HighResolutionCoordinates = true

	for _, path := range paths {
		if err := only_names(path.Attrs); err != nil {
			return nil, err
		}
		if path.Color != paths[0].Color {
			return nil, fmt.Errorf("more than one color")
		}
		if err := encode_path(&encoder, path.Data); err != nil {
			return nil, err
		}
	}
	return encoder.Bytes()
}

func only_names(attributes []xml.Attr) error {
	for _, attribute := range attributes {
		if attribute.Name.Local != "name" {
			return fmt.Errorf("unsupported attribute %s", attribute.Name.Local)
		}
	}
	return nil
}

type path_reader struct {
	data     string
	position int
}

func (reader *path_reader) skip_separators() {
	for reader.position < len(reader.data) && strings.IndexByte(" ,\t\r\n", reader.data[reader.position]) >= 0 {
		reader.position++
	}
}

// more reports whether another number follows, rather than a command letter.
func (reader *path_reader) more() bool {
	reader.skip_separators()
	return reader.position < len(reader.data) &&
		strings.IndexByte("+-.0123456789", reader.data[reader.position]) >= 0
}

func (reader *path_reader) number() (float32, error) {
	reader.skip_separators()
	start := reader.position
	seen_point := false
	seen_exponent := false
	for ; reader.position < len(reader.data); reader.position++ {
		character := reader.data[reader.position]
		switch {
		case character >= '0' && character <= '9':
			continue
		case character == '.' && !seen_point && !seen_exponent:
			seen_point = true
			continue
		case (character == 'e' || character == 'E') && !seen_exponent && reader.position > start:
			seen_exponent = true
			continue
		case character == '-' || character == '+':
			if reader.position == start || strings.IndexByte("eE", reader.data[reader.position-1]) >= 0 {
				continue
			}
		}
		break
	}
	value, err := strconv.ParseFloat(reader.data[start:reader.position], 32)
	if err != nil {
		return 0, fmt.Errorf("bad number at position %d: %w", start, err)
	}
	return float32(value), nil
}

// flag reads an arc flag, which may be packed against the next number.
func (reader *path_reader) flag() (bool, error) {
	reader.skip_separators()
	if reader.position < len(reader.data) {
		character := reader.data[reader.position]
		if character == '0' || character == '1' {
			reader.position++
			return character == '1', nil
		}
	}
	return false, fmt.Errorf("bad arc flag at position %d", reader.position)
}

func encode_path(encoder *iconvg.Encoder, data string) error {
	reader := path_reader{data: data}
	var x, y, start_x, start_y float32
	// The second control point of the previous cubic curve, for S and s.
	var control_x, control_y float32
	var command byte
	started := false
	// After Z, drawing may continue from the start point without a new M.
	closed := true

	move := func(to_x float32, to_y float32) {
		if started {
			encoder.ClosePathAbsMoveTo(to_x, to_y)
		} else {
			encoder.StartPath(0, to_x, to_y)
			started = true
		}
		x, y, start_x, start_y = to_x, to_y, to_x, to_y
		closed = false
	}

	for {
		reader.skip_separators()
		if reader.position >= len(data) {
			break
		}
		if !reader.more() {
			command = data[reader.position]
			reader.position++
		} else if command == 0 || command == 'Z' || command == 'z' {
			return fmt.Errorf("expected a command at position %d", reader.position)
		}

		relative := command >= 'a'
		upper := command &^ 0x20
		if upper == 'Z' {
			x, y = start_x, start_y
			closed = true
			continue
		}

		count := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'A': 7}[upper]
		if count == 0 {
			return fmt.Errorf("unsupported path command %c", command)
		}
		if closed && upper != 'M' {
			if !started {
				return fmt.Errorf("the path does not begin with a move")
			}
			move(start_x, start_y)
		}

		var values [7]float32
		var large, sweep bool
		for index := 0; index < count; index++ {
			var err error
			switch {
			case upper == 'A' && index == 3:
				large, err = reader.flag()
			case upper == 'A' && index == 4:
				sweep, err = reader.flag()
			default:
				values[index], err = reader.number()
			}
			if err != nil {
				return err
			}
		}
		if relative {
			switch upper {
			case 'M', 'L', 'C', 'S':
				for index := 0; index < count; index += 2 {
					values[index] += x
					values[index+1] += y
				}
			case 'H':
				values[0] += x
			case 'V':
				values[0] += y
			case 'A':
				values[5] += x
				values[6] += y
			}
		}

		previous_x, previous_y := x, y
		is_curve := false
		switch upper {
		case 'M':
			move(values[0], values[1])
			// Further pairs after a move are lines.
			command = 'L' | (command & 0x20)
		case 'L':
			x, y = values[0], values[1]
			encoder.AbsLineTo(x, y)
		case 'H':
			x = values[0]
			encoder.AbsLineTo(x, y)
		case 'V':
			y = values[0]
			encoder.AbsLineTo(x, y)
		case 'C':
			control_x, control_y, x, y = values[2], values[3], values[4], values[5]
			encoder.AbsCubeTo(values[0], values[1], control_x, control_y, x, y)
			is_curve = true
		case 'S':
			first_x := 2*previous_x - control_x
			first_y := 2*previous_y - control_y
			control_x, control_y, x, y = values[0], values[1], values[2], values[3]
			encoder.AbsCubeTo(first_x, first_y, control_x, control_y, x, y)
			is_curve = true
		case 'A':
			x, y = values[5], values[6]
			encoder.AbsArcTo(values[0], values[1], values[2]/360, large, sweep, x, y)
		}
		if !is_curve {
			control_x, control_y = x, y
		}
	}

	if !started {
		return fmt.Errorf("empty path")
	}
	encoder.ClosePathEndPath()
	return nil
}
