package main

import (
	"embed"
	"fmt"

	"gioui.org/widget"
)

// These are made by tools/convert_icons.
//
//go:embed icons/*.ivg
var icon_files embed.FS

func load_icon(name string) (*widget.Icon, error) {
	data, err := icon_files.ReadFile("icons/" + name + ".ivg")
	if err != nil {
		return nil, err
	}
	icon, err := widget.NewIcon(data)
	if err != nil {
		return nil, fmt.Errorf("icon %s: %w", name, err)
	}
	return icon, nil
}

// must_load_icon is for icons that are built into the program, where a failure
// can only be a mistake in the code.
func must_load_icon(name string) *widget.Icon {
	icon, err := load_icon(name)
	if err != nil {
		panic(err)
	}
	return icon
}
