// trkpteditor is a desktop viewer and editor for trkpt databases.
//
// It can be given the path of a database to open.
package main

import (
	"errors"
	"log"
	"os"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/x/explorer"
)

func main() {
	log.SetFlags(0)
	path := ""
	if len(os.Args) > 1 {
		path = os.Args[1]
	}

	go func() {
		if err := run(path); err != nil {
			log.Printf("%s: %v", program_name, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

func run(path string) error {
	window := new(app.Window)
	window.Option(
		app.Title(program_name),
		app.Size(1200, 800),
		app.MinSize(480, 320),
	)

	tiles := new_tile_store(default_tile_url, default_tile_cache_folder(), window.Invalidate)
	defer tiles.close()
	source := new_loader(window.Invalidate)
	defer source.close()
	density := new_density_index(window.Invalidate)
	defer density.close()
	shaper := text.NewShaper(text.WithCollection(gofont.Collection()))

	gui := new_editor(new_map_view(tiles, shaper), source, density, shaper)
	gui.quit = func() { window.Perform(system.ActionClose) }
	menu_bar := new_native_menu(window)
	gui.set_title = menu_bar.set_title
	gui.set_menu_enabled = menu_bar.set_enabled
	gui.set_menu_checked = menu_bar.set_checked
	gui.handle_shortcuts = !menus_handle_shortcuts

	chooser := new_file_chooser(window)
	gui.choose_file = chooser.choose

	if path != "" {
		gui.open(path)
	}

	var operations op.Ops
	for {
		event := window.Event()
		chooser.dialogs.ListenEvents(event)
		menu_bar.handle_event(event)
		switch event := event.(type) {
		case app.FrameEvent:
			if chosen := chooser.take_path(); chosen != "" {
				gui.open(chosen)
			}
			for _, action := range menu_bar.take() {
				gui.handle_menu(action)
			}
			gtx := app.NewContext(&operations, event)
			gui.layout(gtx)
			event.Frame(gtx.Ops)
		case app.DestroyEvent:
			return event.Err
		}
	}
}

// A file_chooser shows the system's file dialog without stopping the window
// from being drawn.
type file_chooser struct {
	window  *app.Window
	dialogs *explorer.Explorer
	is_open atomic.Bool
	chosen  chan string
}

func new_file_chooser(window *app.Window) *file_chooser {
	return &file_chooser{
		window:  window,
		dialogs: explorer.NewExplorer(window),
		chosen:  make(chan string, 1),
	}
}

func (chooser *file_chooser) choose() {
	if !chooser.is_open.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer chooser.is_open.Store(false)
		file, err := chooser.dialogs.ChooseFile(".db")
		if errors.Is(err, explorer.ErrUserDecline) {
			return
		}
		if err != nil {
			log.Printf("Choosing a file: %v", err)
			return
		}
		defer file.Close()

		// SQLite needs the path rather than the contents.
		named, ok := file.(interface{ Name() string })
		if !ok {
			log.Printf("Choosing a file: the dialog did not provide a path")
			return
		}
		chooser.chosen <- named.Name()
		chooser.window.Invalidate()
	}()
}

// take_path returns each chosen path once, or "" if there is nothing new.
func (chooser *file_chooser) take_path() string {
	select {
	case path := <-chooser.chosen:
		return path
	default:
		return ""
	}
}
