package imgproxy

// Perf plan P4.5: disk tier behind the in-memory LRU. Stores the
// same final resized bytes under the same cache key, so a restart
// (or a cold memory LRU) does not refetch from upstream. Layout:
// <root>/<first 2 hex chars of sha256(key)>/<sha256(key)>.<ext>,
// where <ext> encodes the content type — no sidecar or index
// files; file mtime is the LRU clock. Everything here is
// fail-soft: a broken disk tier degrades to memory-only caching,
// it never fails an image request.

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// EnableDiskCache turns on the disk tier (perf plan P4.5)
// rooted at dir, capped at maxBytes total. Fail-soft: a setup
// failure logs one warning and leaves the tier disabled — the
// disk cache must never block boot or fail an image request.
// maxBytes <= 0 leaves the tier disabled silently.
func (p *Proxy) EnableDiskCache(dir string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	dc, err := newDiskCache(dir, maxBytes)
	if err != nil {
		slog.Warn("imgproxy: disk cache disabled", "dir", dir, "err", err)
		return
	}
	p.disk = dc
}

// diskGet / diskPut keep the Handler readable when the tier is
// off (the common case in tests and when disabled by config).
func (p *Proxy) diskGet(key string) ([]byte, string, bool) {
	if p.disk == nil {
		return nil, "", false
	}
	return p.disk.get(key)
}

func (p *Proxy) diskPut(key string, body []byte, ctype string) {
	if p.disk != nil {
		p.disk.put(key, body, ctype)
	}
}

// diskItemMax caps a single cached item (mirrors the memory
// LRU's "no item larger than the budget" rule, scaled for disk).
const diskItemMax = 8 << 20

var extByType = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
	"image/gif":  "gif",
	"image/avif": "avif",
}

var typeByExt = map[string]string{
	"jpg":  "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
	"gif":  "image/gif",
	"avif": "image/avif",
}

// diskExts is the probe order for reads: a key's content type is
// unknown until its file is found, so get tries each extension.
var diskExts = []string{"jpg", "png", "webp", "gif", "avif"}

type diskFileMeta struct {
	size  int64
	mtime time.Time
}

type diskCache struct {
	dir string
	max int64

	mu    sync.Mutex
	files map[string]diskFileMeta // full path -> meta
	total int64
}

// newDiskCache creates dir if needed, probes writability, and
// indexes what is already on disk. maxBytes <= 0 disables the
// tier (returns nil, nil). Any setup failure returns an error;
// the caller logs one warning and runs without the tier.
func newDiskCache(dir string, maxBytes int64) (*diskCache, error) {
	if maxBytes <= 0 {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	probe, err := os.CreateTemp(dir, ".weeb-writetest-*")
	if err != nil {
		return nil, err
	}
	name := probe.Name()
	probe.Close()
	os.Remove(name)
	d := &diskCache{dir: dir, max: maxBytes, files: map[string]diskFileMeta{}}
	d.scan()
	slog.Info("imgproxy: disk cache ready", "dir", dir, "files", len(d.files), "bytes", d.total, "max_bytes", d.max)
	return d, nil
}

// scan indexes existing cache files once at startup. Anything
// that does not match the naming scheme is ignored (leftover
// .tmp-* files from crashed writes are removed).
func (d *diskCache) scan() {
	filepath.WalkDir(d.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		base := e.Name()
		if strings.HasPrefix(base, ".tmp-") {
			os.Remove(path) // crashed write leftover; never a valid entry
			return nil
		}
		ext := strings.TrimPrefix(filepath.Ext(base), ".")
		if _, ok := typeByExt[ext]; !ok || len(base) != 64+1+len(ext) {
			return nil
		}
		if _, err := hex.DecodeString(base[:64]); err != nil {
			return nil
		}
		info, err := e.Info()
		if err != nil || info.Size() == 0 {
			return nil
		}
		d.files[path] = diskFileMeta{size: info.Size(), mtime: info.ModTime()}
		d.total += info.Size()
		return nil
	})
}

func (d *diskCache) pathFor(key, ext string) string {
	sum := sha256.Sum256([]byte(key))
	h := hex.EncodeToString(sum[:])
	return filepath.Join(d.dir, h[:2], h+"."+ext)
}

// get returns the cached bytes and content type for key. Any
// failure — unknown key, raced eviction, zero-size or unreadable
// file — is a miss, never an error.
func (d *diskCache) get(key string) ([]byte, string, bool) {
	for _, ext := range diskExts {
		path := d.pathFor(key, ext)
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if len(body) == 0 {
			d.forget(path) // corrupt stub; drop it opportunistically
			os.Remove(path)
			continue
		}
		now := time.Now()
		os.Chtimes(path, now, now) // best-effort LRU clock refresh
		d.mu.Lock()
		if m, ok := d.files[path]; ok {
			m.mtime = now
			d.files[path] = m
		}
		d.mu.Unlock()
		recordDiskHit()
		return body, typeByExt[ext], true
	}
	recordDiskMiss()
	return nil, "", false
}

// put stores body under key. Unknown content types and oversized
// items are silently memory-only. Writes go to a temp file in
// the same shard dir and are renamed into place, so readers
// never see a partial file; concurrent puts of one key carry
// identical content, last rename wins.
func (d *diskCache) put(key string, body []byte, ctype string) {
	ext, ok := extByType[ctype]
	if !ok || len(body) == 0 || int64(len(body)) > diskItemMax || int64(len(body)) > d.max {
		return
	}
	path := d.pathFor(key, ext)
	shard := filepath.Dir(path)
	if err := os.MkdirAll(shard, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(shard, ".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return
	}
	recordDiskWrite()
	d.mu.Lock()
	// One key, one file: an earlier put under a different
	// extension (upstream changed its content type) is stale.
	for _, other := range diskExts {
		if other == ext {
			continue
		}
		stale := d.pathFor(key, other)
		if m, ok := d.files[stale]; ok {
			delete(d.files, stale)
			d.total -= m.size
			os.Remove(stale)
		}
	}
	if m, ok := d.files[path]; ok {
		d.total -= m.size
	}
	d.files[path] = diskFileMeta{size: int64(len(body)), mtime: time.Now()}
	d.total += int64(len(body))
	d.evictLocked()
	d.mu.Unlock()
}

// forget drops path from the index (used when the file on disk
// turns out to be gone or corrupt).
func (d *diskCache) forget(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m, ok := d.files[path]; ok {
		delete(d.files, path)
		d.total -= m.size
	}
}

// evictLocked removes oldest-mtime files until the tree is back
// under the cap. Best-effort: removal errors are ignored and the
// loop always terminates. Caller holds d.mu.
func (d *diskCache) evictLocked() {
	for d.total > d.max {
		var oldest string
		var oldestTime time.Time
		for path, m := range d.files {
			if oldest == "" || m.mtime.Before(oldestTime) {
				oldest, oldestTime = path, m.mtime
			}
		}
		if oldest == "" {
			break
		}
		m := d.files[oldest]
		delete(d.files, oldest)
		d.total -= m.size
		os.Remove(oldest)
		recordDiskEviction()
	}
}
