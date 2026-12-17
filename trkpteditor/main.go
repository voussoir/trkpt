// trkpteditor is a desktop viewer and editor for trkpt databases.
//
// It can be given the path of a database to open.
package main

import (
	"errors"
	"io"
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
	file := &settings_file{path: default_settings_path()}
	saved := load_settings(file.path)
	if saved != nil {
		file.window = saved.Window
	}

	window := new(app.Window)
	window.Option(
		app.Title(program_name),
		app.Size(1200, 800),
		app.MinSize(480, 320),
	)
	window.Option(window_options(file.window)...)

	tile_url := default_tile_url
	if saved != nil && saved.TileURL != "" {
		tile_url = saved.TileURL
	}
	tiles := new_tile_store(tile_url, default_tile_cache_folder(), window.Invalidate)
	defer tiles.close()
	source := new_loader(window.Invalidate)
	defer source.close()
	density := new_density_index(window.Invalidate)
	defer density.close()
	shaper := text.NewShaper(text.WithCollection(gofont.Collection()))

	gui := new_editor(new_map_view(tiles, shaper), source, density, shaper)
	gui.apply_settings(saved)
	gui.save_settings = file.save
	gui.quit = func() { window.Perform(system.ActionClose) }
	menu_bar := new_native_menu(window)
	menu_bar.saved_window = file.window
	menu_bar.save_window = file.save_window
	// Asking for a frame from the window's own thread could wait forever.
	pad := &touchpad{changed: func() { go window.Invalidate() }}
	menu_bar.touchpad = pad
	gui.view.is_swiping = pad.is_swiping.Load
	gui.set_title = menu_bar.set_title
	gui.set_menu_enabled = menu_bar.set_enabled
	gui.set_menu_checked = menu_bar.set_checked
	gui.set_unsaved = menu_bar.set_unsaved
	gui.set_recent = menu_bar.set_recent
	menu_bar.set_recent(recent_items(gui.recent))
	gui.show_popup = menu_bar.popup
	gui.handle_shortcuts = !menus_handle_shortcuts

	dialogs := new_file_dialogs(window)
	gui.ask = func(question prompt, answered func(prompt_answer)) {
		dialogs.show(func() func() {
			answer := menu_bar.ask(question)
			return func() { answered(answer) }
		})
	}
	gui.run_in_background = dialogs.run
	gui.choose_file = func() { dialogs.open(gui.open) }
	gui.save_gpx = func(name string, tracks []device_track) {
		dialogs.save(name, func(file io.WriteCloser, path string) error {
			return export_gpx(file, path, tracks)
		}, gui.finish_export)
	}

	if path != "" {
		gui.open(path)
	}

	var operations op.Ops
	for {
		event := window.Event()
		dialogs.system.ListenEvents(event)
		menu_bar.handle_event(event)
		switch event := event.(type) {
		case app.FrameEvent:
			dialogs.finish()
			for _, action := range menu_bar.take() {
				gui.handle_menu(action)
			}
			gui.pinch(pad.take())
			gtx := app.NewContext(&operations, event)
			gui.layout(gtx)
			event.Frame(gtx.Ops)
		case *app.ClosingEvent:
			if !gui.can_close && (gui.has_unsaved() || gui.is_saving) {
				event.Abort()
				gui.request_quit()
			}
		case app.DestroyEvent:
			return event.Err
		}
	}
}

// file_dialogs shows the system's dialogs without stopping the window from being
// drawn.
type file_dialogs struct {
	window *app.Window
	system *explorer.Explorer
	// Only one dialog can be open at a time.
	is_open atomic.Bool
	// What to do with the results. These run between frames.
	results chan func()
}

func new_file_dialogs(window *app.Window) *file_dialogs {
	return &file_dialogs{
		window:  window,
		system:  explorer.NewExplorer(window),
		results: make(chan func(), 1),
	}
}

// show runs a dialog in the background. The function it is given returns what to
// do afterwards, or nil if the dialog was cancelled.
func (dialogs *file_dialogs) show(dialog func() func()) {
	if !dialogs.is_open.CompareAndSwap(false, true) {
		return
	}
	dialogs.run(func() func() {
		result := dialog()
		// This comes first, because the result might open another dialog.
		dialogs.is_open.Store(false)
		return result
	})
}

// run does a job in the background. The job returns what to do afterwards, or
// nil if there isn't anything.
func (dialogs *file_dialogs) run(job func() func()) {
	go func() {
		if result := job(); result != nil {
			dialogs.results <- result
			dialogs.window.Invalidate()
		}
	}()
}

// finish must be called for every frame.
func (dialogs *file_dialogs) finish() {
	for {
		select {
		case result := <-dialogs.results:
			result()
		default:
			return
		}
	}
}

func (dialogs *file_dialogs) open(opened func(path string)) {
	dialogs.show(func() func() {
		file, err := dialogs.system.ChooseFile(".db")
		if err != nil {
			log_dialog_error(err)
			return nil
		}
		defer file.Close()
		path, ok := path_of(file)
		if !ok {
			log.Printf("The file dialog did not provide a path.")
			return nil
		}
		return func() { opened(path) }
	})
}

func (dialogs *file_dialogs) save(
	name string,
	write func(file io.WriteCloser, path string) error,
	finished func(path string, err error),
) {
	dialogs.show(func() func() {
		file, err := dialogs.system.CreateFile(name)
		if errors.Is(err, explorer.ErrUserDecline) {
			return nil
		}
		if err != nil {
			return func() { finished(name, err) }
		}
		path, ok := path_of(file)
		if !ok {
			path = name
		}
		err = write(file, path)
		return func() { finished(path, err) }
	})
}

func path_of(file any) (string, bool) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return "", false
	}
	return named.Name(), true
}

func log_dialog_error(err error) {
	if !errors.Is(err, explorer.ErrUserDecline) {
		log.Printf("Choosing a file: %v", err)
	}
}
