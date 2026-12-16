package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/op/paint"
)

const (
	default_tile_url = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

	// The highest zoom that OSM provides. Past this, tiles are enlarged.
	max_tile_zoom = 19

	// OSM asks programs not to load the tile server heavily.
	tile_workers = 2

	// Each tile uses 256 KiB, so this is up to 128 MiB.
	max_tiles_in_memory = 512

	max_tile_bytes         = 4 * 1024 * 1024
	tile_retry_delay       = 30 * time.Second
	default_tile_freshness = 7 * 24 * time.Hour
)

type tile_key struct {
	zoom int
	x    int
	y    int
}

// parent returns the tile one zoom level out that contains this one.
func (key tile_key) parent() tile_key {
	return tile_key{zoom: key.zoom - 1, x: key.x / 2, y: key.y / 2}
}

type tile struct {
	image     paint.ImageOp
	last_used uint64
}

// A tile_store loads map tiles in the background, from the disk cache where
// possible. It only ever fetches tiles that the map is currently asking for.
type tile_store struct {
	url_template string
	cache_folder string
	client       *http.Client
	// changed is called from a worker whenever there is something new to draw.
	changed func()

	mutex     sync.Mutex
	condition *sync.Cond
	closed    bool
	tiles     map[tile_key]*tile
	loading   map[tile_key]bool
	retry_at  map[tile_key]time.Time
	wanted    []tile_key
	frame     uint64
	problem   string
	inverted  bool

	context context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
}

func new_tile_store(url_template string, cache_folder string, changed func()) *tile_store {
	store := &tile_store{
		url_template: url_template,
		client:       &http.Client{Timeout: 30 * time.Second},
		changed:      changed,
		tiles:        make(map[tile_key]*tile),
		loading:      make(map[tile_key]bool),
		retry_at:     make(map[tile_key]time.Time),
	}
	if cache_folder != "" {
		// Tiles from different servers must not be mixed up.
		hash := sha256.Sum256([]byte(url_template))
		store.cache_folder = filepath.Join(cache_folder, hex.EncodeToString(hash[:8]))
	}
	store.condition = sync.NewCond(&store.mutex)
	store.context, store.cancel = context.WithCancel(context.Background())

	for range tile_workers {
		store.workers.Add(1)
		go store.work()
	}
	return store
}

// default_tile_cache_folder returns "" if there is nowhere to keep a cache.
func default_tile_cache_folder() string {
	folder, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(folder, program_name, "tiles")
}

func (store *tile_store) close() {
	store.mutex.Lock()
	store.closed = true
	store.condition.Broadcast()
	store.mutex.Unlock()
	store.cancel()
	store.workers.Wait()
}

// set_inverted swaps between light and dark tiles. They are read again from the
// disk cache.
func (store *tile_store) set_inverted(inverted bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.inverted == inverted {
		return
	}
	store.inverted = inverted
	clear(store.tiles)
	store.condition.Broadcast()
}

// begin_frame must be called before the get calls for each frame.
func (store *tile_store) begin_frame() {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.frame++
}

// get returns a tile if it is in memory. It never waits for one to load.
func (store *tile_store) get(key tile_key) (paint.ImageOp, bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	found, ok := store.tiles[key]
	if !ok {
		return paint.ImageOp{}, false
	}
	found.last_used = store.frame
	return found.image, true
}

// request replaces the list of tiles to load, most important first. Tiles from
// earlier requests that have not been started are forgotten, so panning quickly
// across the map does not fetch everything along the way.
func (store *tile_store) request(keys []tile_key) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.wanted = keys
	store.condition.Broadcast()
}

// current_problem describes why tiles can't be loaded, or is "" if they can.
func (store *tile_store) current_problem() string {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return store.problem
}

// next_key waits for a tile to load. It returns false when the store closes.
func (store *tile_store) next_key() (tile_key, bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for {
		if store.closed {
			return tile_key{}, false
		}
		for _, key := range store.wanted {
			if store.tiles[key] != nil || store.loading[key] {
				continue
			}
			if time.Now().Before(store.retry_at[key]) {
				continue
			}
			store.loading[key] = true
			return key, true
		}
		store.condition.Wait()
	}
}

func (store *tile_store) work() {
	defer store.workers.Done()
	for {
		key, ok := store.next_key()
		if !ok {
			return
		}
		store.load(key)
	}
}

func (store *tile_store) load(key tile_key) {
	cached, fresh := store.read_cache(key)
	if cached != nil {
		store.finish(key, cached, nil, !fresh)
		if fresh {
			return
		}
	}

	downloaded, err := store.download(key)
	if err != nil && cached != nil {
		// An old tile is better than none. It will be refreshed another time.
		store.stop_loading(key)
		return
	}
	store.finish(key, downloaded, err, false)
}

// finish records the result of loading a tile. still_loading means that a newer
// copy is on its way.
func (store *tile_store) finish(key tile_key, decoded *image.RGBA, err error, still_loading bool) {
	store.mutex.Lock()
	if err == nil && store.inverted {
		invert_colors(decoded)
	}
	if !still_loading {
		delete(store.loading, key)
	}
	if err != nil {
		if !store.closed {
			store.problem = err.Error()
			store.retry_at[key] = time.Now().Add(tile_retry_delay)
			time.AfterFunc(tile_retry_delay, store.retry)
		}
	} else {
		store.tiles[key] = &tile{image: paint.NewImageOp(decoded), last_used: store.frame}
		store.evict()
		delete(store.retry_at, key)
	}
	closed := store.closed
	store.mutex.Unlock()

	if !closed {
		store.changed()
	}
}

func (store *tile_store) stop_loading(key tile_key) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	delete(store.loading, key)
}

func (store *tile_store) retry() {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.condition.Broadcast()
}

// evict forgets the tiles that were drawn longest ago. Tiles in the current
// frame are kept even if there are too many. The mutex must be held.
func (store *tile_store) evict() {
	for len(store.tiles) > max_tiles_in_memory {
		var oldest tile_key
		oldest_used := store.frame
		for key, candidate := range store.tiles {
			if candidate.last_used < oldest_used {
				oldest = key
				oldest_used = candidate.last_used
			}
		}
		if oldest_used == store.frame {
			return
		}
		delete(store.tiles, oldest)
	}
}

func (store *tile_store) url(key tile_key) string {
	return strings.NewReplacer(
		"{z}", strconv.Itoa(key.zoom),
		"{x}", strconv.Itoa(key.x),
		"{y}", strconv.Itoa(key.y),
	).Replace(store.url_template)
}

func (store *tile_store) cache_path(key tile_key) string {
	return filepath.Join(
		store.cache_folder,
		strconv.Itoa(key.zoom),
		strconv.Itoa(key.x),
		strconv.Itoa(key.y)+".tile",
	)
}

// read_cache returns nil if the tile is not cached. A cached file's modified
// time is set to the moment it expires.
func (store *tile_store) read_cache(key tile_key) (decoded *image.RGBA, fresh bool) {
	if store.cache_folder == "" {
		return nil, false
	}
	path := store.cache_path(key)
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	decoded, err = decode_tile(data)
	if err != nil {
		return nil, false
	}
	return decoded, time.Now().Before(info.ModTime())
}

// write_cache ignores errors, since the map still works without a cache.
func (store *tile_store) write_cache(key tile_key, data []byte, expires time.Time) {
	if store.cache_folder == "" {
		return
	}
	path := store.cache_path(key)
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return
	}

	// Renaming a finished file means a crash can't leave half of a tile.
	temporary, err := os.CreateTemp(folder, "*.partial")
	if err != nil {
		return
	}
	defer os.Remove(temporary.Name())
	_, write_error := temporary.Write(data)
	close_error := temporary.Close()
	if write_error != nil || close_error != nil {
		return
	}
	if err := os.Chtimes(temporary.Name(), expires, expires); err != nil {
		return
	}
	os.Rename(temporary.Name(), path)
}

func (store *tile_store) download(key tile_key) (*image.RGBA, error) {
	request, err := http.NewRequestWithContext(store.context, http.MethodGet, store.url(key), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", user_agent)

	response, err := store.client.Do(request)
	if err != nil {
		return nil, simplify_network_error(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the tile server replied %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, max_tile_bytes))
	if err != nil {
		return nil, simplify_network_error(err)
	}
	decoded, err := decode_tile(data)
	if err != nil {
		return nil, fmt.Errorf("the tile server sent something that isn't an image")
	}

	store.mutex.Lock()
	store.problem = ""
	store.mutex.Unlock()
	store.write_cache(key, data, time.Now().Add(tile_freshness(response.Header)))
	return decoded, nil
}

// simplify_network_error removes the method and URL, which are too long to show
// on the map.
func simplify_network_error(err error) error {
	var wrapped interface{ Unwrap() error }
	for errors.As(err, &wrapped) {
		inner := wrapped.Unwrap()
		if inner == nil {
			break
		}
		err = inner
	}
	return err
}

func tile_freshness(header http.Header) time.Duration {
	for _, directive := range strings.Split(header.Get("Cache-Control"), ",") {
		value, found := strings.CutPrefix(strings.TrimSpace(directive), "max-age=")
		if !found {
			continue
		}
		seconds, err := strconv.ParseInt(value, 10, 32)
		if err == nil && seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
	}
	return default_tile_freshness
}

func invert_colors(picture *image.RGBA) {
	for index := range picture.Pix {
		if index%4 != 3 {
			picture.Pix[index] = 0xff - picture.Pix[index]
		}
	}
}

func decode_tile(data []byte) (*image.RGBA, error) {
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if already, ok := decoded.(*image.RGBA); ok {
		return already, nil
	}
	converted := image.NewRGBA(image.Rectangle{Max: decoded.Bounds().Size()})
	draw.Draw(converted, converted.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	return converted, nil
}
