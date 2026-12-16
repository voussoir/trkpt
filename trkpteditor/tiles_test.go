package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type test_tile_server struct {
	*httptest.Server
	mutex       sync.Mutex
	requests    []string
	user_agents []string
	status      int
	hold        chan struct{}
}

func new_test_tile_server(t *testing.T) *test_tile_server {
	server := &test_tile_server{status: http.StatusOK}
	picture := image.NewPaletted(image.Rect(0, 0, 256, 256), color.Palette{color.White, color.Black})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}

	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		server.mutex.Lock()
		server.requests = append(server.requests, request.URL.Path)
		server.user_agents = append(server.user_agents, request.UserAgent())
		status := server.status
		hold := server.hold
		server.mutex.Unlock()
		if hold != nil {
			<-hold
		}
		writer.WriteHeader(status)
		writer.Write(encoded.Bytes())
	}))
	t.Cleanup(server.Close)
	return server
}

func (server *test_tile_server) request_count() int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return len(server.requests)
}

func open_test_store(t *testing.T, server *test_tile_server, folder string) *tile_store {
	store := new_tile_store(server.URL+"/{z}/{x}/{y}.png", folder, func() {})
	t.Cleanup(store.close)
	return store
}

func wait_until(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func has_tile(store *tile_store, key tile_key) func() bool {
	return func() bool {
		_, ok := store.get(key)
		return ok
	}
}

func TestTilesAreDownloadedOnceAndCached(t *testing.T) {
	server := new_test_tile_server(t)
	folder := t.TempDir()
	key := tile_key{zoom: 3, x: 1, y: 2}

	store := open_test_store(t, server, folder)
	store.request([]tile_key{key})
	wait_until(t, "the download", has_tile(store, key))
	store.request([]tile_key{key})

	if server.requests[0] != "/3/1/2.png" {
		t.Errorf("requested %s", server.requests[0])
	}
	if server.user_agents[0] != "voussoir/trkpteditor v"+VERSION {
		t.Errorf("the user agent was %q", server.user_agents[0])
	}

	// A second store, as if the program had been restarted.
	restarted := open_test_store(t, server, folder)
	restarted.request([]tile_key{key})
	wait_until(t, "the cached tile", has_tile(restarted, key))
	if count := server.request_count(); count != 1 {
		t.Errorf("the server received %d requests, want 1", count)
	}
}

func TestExpiredTileIsRefreshed(t *testing.T) {
	server := new_test_tile_server(t)
	folder := t.TempDir()
	key := tile_key{zoom: 3, x: 1, y: 2}

	store := open_test_store(t, server, folder)
	store.request([]tile_key{key})
	wait_until(t, "the download", has_tile(store, key))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(store.cache_path(key), past, past); err != nil {
		t.Fatal(err)
	}

	restarted := open_test_store(t, server, folder)
	restarted.request([]tile_key{key})
	wait_until(t, "the refresh", func() bool { return server.request_count() == 2 })
}

func TestExpiredTileIsKeptWhenOffline(t *testing.T) {
	server := new_test_tile_server(t)
	folder := t.TempDir()
	key := tile_key{zoom: 3, x: 1, y: 2}

	store := open_test_store(t, server, folder)
	store.request([]tile_key{key})
	wait_until(t, "the download", has_tile(store, key))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(store.cache_path(key), past, past); err != nil {
		t.Fatal(err)
	}
	server.mutex.Lock()
	server.status = http.StatusServiceUnavailable
	server.mutex.Unlock()

	restarted := open_test_store(t, server, folder)
	restarted.request([]tile_key{key})
	wait_until(t, "the refresh attempt", func() bool { return server.request_count() == 2 })
	wait_until(t, "the old tile", has_tile(restarted, key))
}

func TestFailuresAreReportedAndNotRepeated(t *testing.T) {
	server := new_test_tile_server(t)
	server.status = http.StatusForbidden
	store := open_test_store(t, server, t.TempDir())
	key := tile_key{zoom: 3, x: 1, y: 2}

	store.request([]tile_key{key})
	wait_until(t, "the failure", func() bool { return store.current_problem() != "" })
	for range 20 {
		store.request([]tile_key{key})
		time.Sleep(2 * time.Millisecond)
	}
	if count := server.request_count(); count != 1 {
		t.Errorf("the server received %d requests, want 1", count)
	}
	if want := "the tile server replied 403 Forbidden"; store.current_problem() != want {
		t.Errorf("the problem was %q, want %q", store.current_problem(), want)
	}
}

func TestTilesNoLongerWantedAreSkipped(t *testing.T) {
	server := new_test_tile_server(t)
	server.hold = make(chan struct{})
	store := open_test_store(t, server, "")

	var passing []tile_key
	for x := range 50 {
		passing = append(passing, tile_key{zoom: 8, x: x})
	}
	store.request(passing)
	wait_until(t, "the workers", func() bool { return server.request_count() == tile_workers })

	final := tile_key{zoom: 8, x: 200}
	store.request([]tile_key{final})
	close(server.hold)
	wait_until(t, "the final tile", has_tile(store, final))
	if count := server.request_count(); count != tile_workers+1 {
		t.Errorf("the server received %d requests, want %d", count, tile_workers+1)
	}
}

func TestMemoryIsLimited(t *testing.T) {
	store := new_tile_store("http://127.0.0.1:0/{z}/{x}/{y}", "", func() {})
	defer store.close()
	picture := image.NewRGBA(image.Rect(0, 0, 1, 1))
	for x := range max_tiles_in_memory + 50 {
		store.begin_frame()
		store.finish(tile_key{zoom: 12, x: x}, picture, nil, false)
	}
	if len(store.tiles) != max_tiles_in_memory {
		t.Errorf("%d tiles are in memory, want %d", len(store.tiles), max_tiles_in_memory)
	}
	if _, ok := store.get(tile_key{zoom: 12, x: 0}); ok {
		t.Error("the oldest tile was kept")
	}
}

func TestDifferentServersHaveSeparateCaches(t *testing.T) {
	first := new_tile_store("http://a.test/{z}/{x}/{y}", "cache", func() {})
	defer first.close()
	second := new_tile_store("http://b.test/{z}/{x}/{y}", "cache", func() {})
	defer second.close()
	if filepath.Dir(first.cache_folder) != "cache" || first.cache_folder == second.cache_folder {
		t.Errorf("the folders were %s and %s", first.cache_folder, second.cache_folder)
	}
}

func TestEveryIconLoads(t *testing.T) {
	entries, err := icon_files.ReadDir("icons")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no icons are built in")
	}
	for _, entry := range entries {
		name := entry.Name()[:len(entry.Name())-len(".ivg")]
		if _, err := load_icon(name); err != nil {
			t.Error(err)
		}
	}
}

func TestDarkTilesAreInvertedOnce(t *testing.T) {
	server := new_test_tile_server(t)
	store := open_test_store(t, server, t.TempDir())
	key := tile_key{zoom: 3, x: 1, y: 2}
	store.request([]tile_key{key})
	wait_until(t, "the download", has_tile(store, key))

	store.set_inverted(true)
	if has_tile(store, key)() {
		t.Error("the light tile is still in memory")
	}
	store.request([]tile_key{key})
	wait_until(t, "the dark tile", has_tile(store, key))
	if count := server.request_count(); count != 1 {
		t.Errorf("the server received %d requests, want 1", count)
	}

	picture := image.NewRGBA(image.Rect(0, 0, 1, 1))
	picture.Set(0, 0, color.NRGBA{R: 10, G: 200, B: 255, A: 255})
	invert_colors(picture)
	if got := picture.RGBAAt(0, 0); got != (color.RGBA{R: 245, G: 55, B: 0, A: 255}) {
		t.Errorf("the inverted color is %v", got)
	}
}
