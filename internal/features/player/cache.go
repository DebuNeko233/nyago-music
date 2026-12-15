/*
按歌曲、音质和实际格式保存完整音频，提供离线读取、容量限制和淘汰。
*/

package player

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/features/netease"
	"netease-music-mygo/internal/utils/audioformat"
)

// Cache keeps the songs played on disk, so that they play again at once,
// and without the network: each as <id>-<level>.<format>, with what
// its stream was beside it in <id>-<level>.json. Once they take more than
// the limit, those played longest ago go first.
type Cache struct {
	dir string

	mu    sync.Mutex
	limit int64                  // in bytes; 0 keeps nothing
	spare int64                  // conservative headroom measured by the last eviction scan
	used  map[string]time.Time   // in-process access times when the filesystem rejects Chtimes
	bad   map[string]os.FileInfo // corrupt audio that could not yet be retired
	// blocked is set while the folder is being moved: nothing is looked up,
	// fetched into it or dropped, and what is in goes when it does.
	blocked bool
	// active counts what is being fetched into the folder, so that a move
	// may stop every one of them first.
	active map[*download]string
}

// NewCache returns a cache in dir of limit bytes.
func NewCache(dir string, limit int64) *Cache {
	return &Cache{dir: dir, limit: limit}
}

// stopped reports whether the folder is being moved, and so takes nothing.
func (c *Cache) stopped() bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.blocked
}

// SetLimit changes how much the cache may take, and drops what is over.
func (c *Cache) SetLimit(limit int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocked {
		return
	}
	c.limit = limit
	c.spare = 0
	c.pruneLocked("", 0)
}

func cacheKey(id int64, level string) string { return fmt.Sprintf("%d-%s", id, level) }

// keptSong is what a kept song's .json holds: where it streams from, at the
// level NetEase served, and the level it was asked for, which may be above
// that one.
type keptSong struct {
	netease.Stream
	Asked string `json:"asked,omitempty"`
	// File is the name it is kept under, when that is not the one its key
	// names: a copy kept beside one another stream still reads, which
	// Windows lets no file replace.
	File string `json:"file,omitempty"`
}

func (s keptSong) audioName(key string) string {
	if s.File == "" {
		return key + "." + s.Type
	}
	stamp, prefixed := strings.CutPrefix(s.File, key+"-")
	stamp, suffixed := strings.CutSuffix(stamp, "."+s.Type)
	if _, err := strconv.ParseInt(stamp, 10, 64); !prefixed || !suffixed || err != nil {
		return ""
	}
	return s.File
}

// keepable reports whether a song of level and type ext may be kept: they
// name its file, so only those known, which keep it in the cache's folder.
func keepable(level, ext string) bool {
	return slices.Contains(netease.Levels, level) && audioformat.Canonical(ext)
}

// lookup returns a song kept at level or a better one, open to read, with
// its stream. One served below the level asked for is kept there, and is
// what asking for that level finds.
func (c *Cache) lookup(id int64, level string) (*download, *netease.Stream, bool) {
	if c == nil || c.stopped() {
		return nil, nil, false
	}
	at := max(slices.Index(netease.Levels, level), 0)
	for _, lv := range netease.Levels[at:] {
		if dl, info := c.openKept(id, lv, ""); dl != nil {
			return dl, info, true
		}
	}
	for _, lv := range slices.Backward(netease.Levels[:at]) {
		if dl, info := c.openKept(id, lv, level); dl != nil {
			return dl, info, true
		}
	}
	return nil, nil, false
}

// lookupOffline prefers the selected quality, then the best complete copy.
func (c *Cache) lookupOffline(id int64, level string) (*download, *netease.Stream, error) {
	if !c.stopped() {
		if slices.Contains(netease.Levels, level) {
			if dl, info := c.openKept(id, level, ""); dl != nil {
				return dl, info, nil
			}
		}
		for _, lv := range slices.Backward(netease.Levels) {
			if lv == level {
				continue
			}
			if dl, info := c.openKept(id, lv, ""); dl != nil {
				return dl, info, nil
			}
		}
	}
	return nil, nil, netease.ErrOffline
}

// openKept opens a complete file at level, requiring a request for asked if set.
func (c *Cache) openKept(id int64, level, asked string) (*download, *netease.Stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocked || c.limit <= 0 {
		return nil, nil
	}
	key := cacheKey(id, level)
	kept, err := readKept(c.dir, key, level)
	if err != nil || (asked != "" && kept.Asked != asked) {
		return nil, nil
	}
	st := kept.Stream
	name := kept.audioName(key)
	if name == "" {
		return nil, nil
	}
	path := filepath.Join(c.dir, name)
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	if info, err := f.Stat(); err != nil || info.Size() != st.Size || os.SameFile(c.bad[path], info) {
		f.Close()
		return nil, nil
	}
	// Played now: the last to go.
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		if c.used == nil {
			c.used = make(map[string]time.Time)
		}
		c.used[path] = now
	} else {
		delete(c.used, path)
	}
	d := opened(f, st.Size)
	c.trackLocked(d)
	return d, &st
}

// download fetches the song of the stream st, asked for at level, into a
// cache file, to keep once it has all come in. Uncached downloads use a
// bounded memory buffer and spill larger responses into a temporary file.
func (c *Cache) download(id int64, level string, st *netease.Stream) *download {
	if c == nil {
		return startDownload(st.URL, st.Size, nil, nil)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var d *download
	d = newDownload(st.URL, st.Size, c.part(st), func(path string, n int64) (*os.File, string, error) {
		resolved := *st
		if d.format != "" {
			resolved.Type = d.format
		}
		return c.publish(id, level, &resolved, path, n)
	})
	c.trackLocked(d)
	d.start()
	return d
}

// part makes a file for a song of the stream st to come into, or returns
// nil if the cache would not keep it. Each has a name of its own: the same
// song played again while it still comes in has another. The caller holds mu.
func (c *Cache) part(st *netease.Stream) *os.File {
	if c.blocked || c.limit <= 0 || st.Size > c.limit/4 {
		return nil
	}
	if os.MkdirAll(c.dir, 0o700) != nil {
		return nil
	}
	f, err := os.CreateTemp(c.dir, "nyago-*.part")
	if err != nil {
		return nil
	}
	return f
}

// Keep the cache locked until the reader owns its handle. Otherwise a clear
// or replacement could remove the published path before playback reopened it.
func (c *Cache) publish(id int64, asked string, st *netease.Stream, part string, n int64) (*os.File, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, kept := c.keepLocked(id, asked, st, part, n)
	f, err := os.Open(path)
	if kept {
		return f, "", err
	}
	return f, path, err
}

// keepLocked keeps the song of the stream st, n bytes, from the file part, which
// is closed, and drops what is over the limit then. It returns where the
// song is: kept, or still at part. asked is the level it was asked for,
// kept beside the one served so that asking for it again finds it.
func (c *Cache) keepLocked(id int64, asked string, st *netease.Stream, part string, n int64) (string, bool) {
	if id <= 0 || c.blocked || c.limit <= 0 || n > c.limit/4 {
		return part, false
	}
	kept := keptSong{Stream: *st, Asked: asked}
	if kept.Type == "" {
		kept.Type = "mp3"
	} else {
		kept.Type = audioformat.Normalize(kept.Type)
		if kept.Type == "" {
			return part, false
		}
	}
	kept.Size = n
	if !keepable(kept.Level, kept.Type) {
		return part, false
	}
	key := cacheKey(id, kept.Level)
	metaPath := filepath.Join(c.dir, key+".json")
	old, readErr := readKept(c.dir, key, kept.Level)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return part, false // never replace unrelated metadata
	}
	path := filepath.Join(c.dir, key+"."+kept.Type)
	if info, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil || !info.Mode().IsRegular() ||
			(old.Type != kept.Type && !os.SameFile(c.bad[path], info)) {
			return part, false // unregistered file with a colliding name
		}
		// Keep the old audio readable until its metadata is replaced. This
		// also works when Windows has an active reader of the original file.
		kept.File = fmt.Sprintf("%s-%d.%s", key, time.Now().UnixNano(), kept.Type)
		path = filepath.Join(c.dir, kept.File)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return part, false
		}
	}
	meta, err := json.Marshal(kept)
	if err != nil {
		log.Printf("song cache: encode metadata: %v", err)
		return part, false
	}
	tmp, err := os.CreateTemp(c.dir, ".song-meta-*")
	if err != nil {
		log.Printf("song cache: stage metadata: %v", err)
		return part, false
	}
	defer removeCacheFile(tmp.Name())
	_, err = tmp.Write(meta)
	if err = errors.Join(err, tmp.Close()); err != nil {
		log.Printf("song cache: write metadata: %v", err)
		return part, false
	}
	if err := os.Rename(part, path); err != nil {
		return part, false
	}
	if err := os.Rename(tmp.Name(), metaPath); err != nil {
		log.Printf("song cache: publish metadata: %v", err)
		if err := os.Rename(path, part); err != nil {
			// Playback can still use this copy and remove it when closed.
			return path, false
		}
		return part, false
	}
	delete(c.used, path)
	delete(c.bad, path)
	if readErr == nil {
		if name := old.audioName(key); name != "" && name != filepath.Base(path) {
			c.remove(filepath.Join(c.dir, name))
		}
	}
	c.pruneLocked(path, n)
	return path, true
}

// Size returns how many bytes the songs kept take.
func (c *Cache) Size() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocked {
		return 0
	}
	var n int64
	songs, _ := c.songs()
	for _, f := range songs {
		n += f.size
	}
	return n
}

// Clear drops every song kept.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.blocked {
		return
	}
	c.spare = 0
	c.dropParts()
	songs, _ := c.songs()
	for _, f := range songs {
		c.remove(f.path)
	}
}

type cachedSong struct {
	path string
	size int64
	used time.Time
	bad  bool
}

// readKept accepts only a regular sidecar for this exact cache key.
func readKept(dir, key, level string) (keptSong, error) {
	path := filepath.Join(dir, key+".json")
	info, err := os.Lstat(path)
	if err != nil {
		return keptSong{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return keptSong{}, os.ErrInvalid
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return keptSong{}, err
	}
	var kept keptSong
	if json.Unmarshal(data, &kept) != nil || kept.Size < 0 || kept.Level != level ||
		!keepable(level, kept.Type) || kept.audioName(key) == "" {
		return keptSong{}, os.ErrInvalid
	}
	return kept, nil
}

// A replaced copy may still exist under the same key while Windows has
// an open reader. Only accept the exact base name or our numbered variant.
func songKey(base string) (key, level string, ok bool) {
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	id, rest, ok := strings.Cut(stem, "-")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
		return "", "", false
	}
	level, stamp, numbered := strings.Cut(rest, "-")
	if numbered {
		v, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || v <= 0 || strconv.FormatInt(v, 10) != stamp {
			return "", "", false
		}
	}
	return id + "-" + level, level, keepable(level, strings.TrimPrefix(filepath.Ext(base), "."))
}

func (c *Cache) songs() ([]cachedSong, error) {
	entries, err := os.ReadDir(c.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []cachedSong
	for _, e := range entries {
		key, level, ok := songKey(e.Name())
		if !e.Type().IsRegular() || !ok {
			continue
		}
		info, statErr := e.Info()
		if statErr != nil {
			if !errors.Is(statErr, os.ErrNotExist) {
				err = errors.Join(err, statErr)
			}
			continue
		}
		path := filepath.Join(c.dir, e.Name())
		bad := os.SameFile(c.bad[path], info)
		if !bad {
			kept, readErr := readKept(c.dir, key, level)
			if readErr != nil || filepath.Ext(e.Name()) != "."+kept.Type {
				if readErr != nil && !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, os.ErrInvalid) {
					err = errors.Join(err, readErr)
				}
				continue
			}
		}
		used := info.ModTime()
		if recent := c.used[path]; recent.After(used) {
			used = recent
		}
		out = append(out, cachedSong{path, info.Size(), used, bad})
	}
	return out, err
}

func (c *Cache) remove(path string) bool {
	// The previous sidecar can point to a path replaced by a directory or link.
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return false
	}
	if !removeCacheFile(path) {
		return false
	}
	delete(c.used, path)
	delete(c.bad, path)
	removeSongMetadata(path)
	return true
}

// Copies of the same quality share a sidecar. Only its current audio file
// may invalidate it. Cache callers hold mu through this check and removal.
func removeSongMetadata(path string) {
	base := filepath.Base(path)
	key, level, ok := songKey(base)
	if !ok {
		return
	}
	dir := filepath.Dir(path)
	if kept, err := readKept(dir, key, level); err == nil && kept.audioName(key) == base {
		removeCacheFile(filepath.Join(dir, key+".json"))
	}
}

func removeCacheFile(path string) bool {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("song cache: remove: %v", err)
		return false
	}
	return true
}

func (c *Cache) pruneLocked(keep string, added int64) {
	if c.blocked {
		return
	}
	if c.spare > 0 && added <= c.spare {
		c.spare -= added
		return
	}
	c.dropParts()
	songs, scanErr := c.songs()
	var total int64
	songs = slices.DeleteFunc(songs, func(f cachedSong) bool {
		if f.bad && f.path != keep && c.remove(f.path) {
			return true
		}
		total += f.size
		return false
	})
	defer func() {
		if scanErr == nil {
			c.spare = max(0, c.limit-total)
		}
	}()
	if total <= c.limit {
		return
	}
	slices.SortFunc(songs, func(a, b cachedSong) int { return a.used.Compare(b.used) })
	for _, f := range songs {
		if total <= c.limit {
			return
		}
		if f.path != keep && c.remove(f.path) {
			total -= f.size
		}
	}
}

// Only retire abandoned app downloads. A stalled active download can be
// older than the grace period. Directory names must never become glob patterns.
func (c *Cache) dropParts() {
	entries, _ := os.ReadDir(c.dir)
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), "nyago-")
		if !ok || !e.Type().IsRegular() {
			continue
		}
		number, ok := strings.CutSuffix(rest, ".part")
		if _, err := strconv.ParseUint(number, 10, 32); !ok || err != nil {
			continue
		}
		path := filepath.Join(c.dir, e.Name())
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Hour && !c.activePart(path) {
			removeCacheFile(path)
		}
	}
}

func (c *Cache) activePart(path string) bool {
	for _, part := range c.active {
		if path == part {
			return true
		}
	}
	return false
}
