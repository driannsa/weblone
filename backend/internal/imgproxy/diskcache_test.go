package imgproxy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testDiskCache(t *testing.T, maxBytes int64) *diskCache {
	t.Helper()
	dc, err := newDiskCache(filepath.Join(t.TempDir(), "imgcache"), maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if dc == nil {
		t.Fatal("disk cache unexpectedly disabled")
	}
	return dc
}

func TestDiskCacheRoundtrip(t *testing.T) {
	dc := testDiskCache(t, 1<<20)
	for ctype, ext := range extByType {
		key := "https://cdn.example.test/pic." + ext + "|w=0"
		body := []byte("bytes-for-" + ctype)
		dc.put(key, body, ctype)
		got, gotType, ok := dc.get(key)
		if !ok {
			t.Fatalf("%s: put then get missed", ctype)
		}
		if string(got) != string(body) || gotType != ctype {
			t.Fatalf("%s: got (%q, %q), want (%q, %q)", ctype, got, gotType, body, ctype)
		}
		// The file lives at the sharded sha256 path with the
		// extension encoding the content type.
		if _, err := os.Stat(dc.pathFor(key, ext)); err != nil {
			t.Fatalf("%s: expected cache file: %v", ctype, err)
		}
	}
	if _, _, ok := dc.get("https://cdn.example.test/never-stored.jpg|w=0"); ok {
		t.Fatal("unknown key hit the disk cache")
	}
}

func TestDiskCacheUnknownTypeNotStored(t *testing.T) {
	dc := testDiskCache(t, 1<<20)
	dc.put("k1", []byte("data"), "image/bmp")
	dc.put("k2", []byte("data"), "text/html")
	if _, _, ok := dc.get("k1"); ok {
		t.Fatal("image/bmp was disk-cached; only mapped types may be stored")
	}
	var files int
	filepath.WalkDir(dc.dir, func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			files++
		}
		return nil
	})
	if files != 0 {
		t.Fatalf("%d files on disk, want 0 for unmapped content types", files)
	}
}

func TestDiskCacheEvictsOldestFirst(t *testing.T) {
	dc := testDiskCache(t, 100) // 100-byte cap
	dc.put("old", []byte(strings.Repeat("a", 60)), "image/jpeg")
	// Age the first entry so it is unambiguously the oldest.
	old := dc.pathFor("old", "jpg")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	dc.mu.Lock()
	m := dc.files[old]
	m.mtime = past
	dc.files[old] = m
	dc.mu.Unlock()

	dc.put("new", []byte(strings.Repeat("b", 60)), "image/jpeg")
	if _, _, ok := dc.get("old"); ok {
		t.Fatal("oldest entry survived eviction over a 100-byte cap")
	}
	if _, _, ok := dc.get("new"); !ok {
		t.Fatal("newest entry was evicted instead of the oldest")
	}
	if dc.total > dc.max {
		t.Fatalf("total %d still over cap %d after eviction", dc.total, dc.max)
	}
}

func TestDiskCacheZeroFileIsMiss(t *testing.T) {
	dc := testDiskCache(t, 1<<20)
	dc.put("k", []byte("real bytes"), "image/png")
	path := dc.pathFor("k", "png")
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := dc.get("k"); ok {
		t.Fatal("zero-size cache file was served as a hit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("zero-size cache file was not dropped opportunistically")
	}
}

func TestDiskCacheUnwritableDirDisables(t *testing.T) {
	// A cache dir under a regular file can never be created.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	badDir := filepath.Join(blocker, "imgcache")
	if dc, err := newDiskCache(badDir, 1<<20); err == nil || dc != nil {
		t.Fatalf("newDiskCache under a file = (%v, %v), want (nil, error)", dc, err)
	}
	// Through the Proxy the failure stays invisible: tier off,
	// no panic, handler unaffected.
	p := New(http.DefaultClient)
	p.EnableDiskCache(badDir, 1<<20)
	if p.disk != nil {
		t.Fatal("proxy kept a disk tier that failed setup")
	}
	// And a zero cap disables silently.
	p2 := New(http.DefaultClient)
	p2.EnableDiskCache(t.TempDir(), 0)
	if p2.disk != nil {
		t.Fatal("zero cap left the disk tier enabled")
	}
}

// Handler-level (P4.5): a second Proxy with a cold memory LRU
// but the same disk dir serves from disk — the restart case.
func TestHandlerServesFromDiskAfterColdMemory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "imgcache")
	var hits atomic.Int32
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes(t, 16, 16))
	})
	ts := httptest.NewServer(upstream)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	mkProxy := func() *Proxy {
		p := New(&http.Client{Transport: rewriteTransport{u, http.DefaultTransport}})
		p.hosts["cdn.example.test"] = true
		p.EnableDiskCache(dir, 1<<20)
		if p.disk == nil {
			t.Fatal("disk tier failed to enable on a writable dir")
		}
		return p
	}
	const reqURL = "/img?u=https://cdn.example.test/cold.png"

	rec := httptest.NewRecorder()
	mkProxy().Handler(rec, httptest.NewRequest("GET", reqURL, nil))
	if rec.Code != 200 || rec.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("first serve = %d X-Cache %q, want 200 MISS", rec.Code, rec.Header().Get("X-Cache"))
	}
	// Fresh proxy: memory LRU is cold, disk has the entry.
	rec2 := httptest.NewRecorder()
	mkProxy().Handler(rec2, httptest.NewRequest("GET", reqURL, nil))
	if rec2.Code != 200 || rec2.Header().Get("X-Cache") != "DISK" {
		t.Fatalf("second serve = %d X-Cache %q, want 200 DISK", rec2.Code, rec2.Header().Get("X-Cache"))
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1 (second serve came from disk)", hits.Load())
	}
	// The disk hit promoted into memory: a third serve on the
	// same proxy is a plain HIT.
	p3 := mkProxy()
	rec3 := httptest.NewRecorder()
	p3.Handler(rec3, httptest.NewRequest("GET", reqURL, nil))
	rec4 := httptest.NewRecorder()
	p3.Handler(rec4, httptest.NewRequest("GET", reqURL, nil))
	if rec3.Header().Get("X-Cache") != "DISK" || rec4.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("promotion sequence = %q then %q, want DISK then HIT",
			rec3.Header().Get("X-Cache"), rec4.Header().Get("X-Cache"))
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d after promotion, want 1", hits.Load())
	}
}
