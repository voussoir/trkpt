// trkpteditor is a desktop viewer and editor for trkpt databases.
package main

import (
	"log"
	"os"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/op"
	"gioui.org/text"
)

func main() {
	log.SetFlags(0)
	go func() {
		if err := run(); err != nil {
			log.Printf("%s: %v", program_name, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

func run() error {
	window := new(app.Window)
	window.Option(
		app.Title(program_name),
		app.Size(1200, 800),
		app.MinSize(480, 320),
	)

	tiles := new_tile_store(default_tile_url, default_tile_cache_folder(), window.Invalidate)
	defer tiles.close()
	shaper := text.NewShaper(text.WithCollection(gofont.Collection()))
	view := new_map_view(tiles, shaper)

	var operations op.Ops
	for {
		switch event := window.Event().(type) {
		case app.FrameEvent:
			gtx := app.NewContext(&operations, event)
			view.layout(gtx)
			event.Frame(gtx.Ops)
		case app.DestroyEvent:
			return event.Err
		}
	}
}
