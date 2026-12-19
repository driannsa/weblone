// Package imgproxy fetches covers/pages from upstream CDNs so
// clients never touch them directly (FortiGuard-filtered networks).
// Features:
//   - byte-capped LRU cache (default 96MB), backed by an
//     optional disk tier (P4.5, see diskcache.go)
//   - singleflight: concurrent requests for the same image share one fetch
//   - optional downscale (?w=px) via Lanczos, re-encoded as JPEG q82
//   - week-long cache headers with ETag revalidation (not immutable:
//     served bytes for a URL can change when a bug is fixed)
package imgproxy

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"golang.org/x/sync/singleflight"
)

var errSaturated = fmt.Errorf("image proxy saturated")

type Proxy struct {
	client *http.Client
	cache  *lruCache
	disk   *diskCache // nil = disk tier off (P4.5)
	flight singleflight.Group
	// sem caps in-flight upstream fetches (§1.3), separate from
	// singleflight: singleflight dedupes identical URLs, this
	// bounds total upstream load.
	sem chan struct{}

	hostsMu sync.RWMutex
	hosts   map[string]bool
}

func New(client *http.Client) *Proxy {
	return &Proxy{
		client: client,
		cache:  newLRU(96 << 20), // 96MB
		sem:    make(chan struct{}, 16),
		hosts: map[string]bool{
			"temp.compsci88.com":      true,
			"hot.planeptune.us":       true,
			"scans-hot.planeptune.us": true,
			"scans.lastation.us":      true,
			"official.lowee.us":       true,
			// Legacy: covers stored on canonical rows from the removed
			// Toonkotsu source (removed 2026-11-04) still point here; the
			// entry stays so those covers keep loading.
			"toonkotsu.com": true,
			// MangaPill serves covers and pages from this CDN; it 403s
			// without a mangapill.com Referer (see fetchAndResize).
			"cdn.readdetectiveconan.com": true,
			// Project Suki serves covers and pages from its own
			// host (webp gallery images, plain fetch).
			"projectsuki.com": true,
			// Atsumaru serves covers and AVIF pages from its own
			// CDN (plain fetch, no Referer needed).
			"cdn.atsu.moe": true,
			// MyAnimeList's image CDN: library entries whose series
			// is missing from our sources fall back to the MAL
			// cover art (main_picture), which lives here.
			"cdn.myanimelist.net": true,
		},
	}
}

// LearnHosts allowlists CDN hosts we actually observed in weebcentral's
// own chapter image fragments. weebcentral rotates CDN hosts per series
// (hot.planeptune.us, scans.lastation.us, official.lowee.us, ...), so a
// hardcoded list is whack-a-mole. Hosts can only enter this set via our
// own scrape of weebcentral HTML, never from user input, so the proxy
// still refuses arbitrary third-party hosts.
func (p *Proxy) LearnHosts(urls []string) {
	p.hostsMu.Lock()
	defer p.hostsMu.Unlock()
	for _, raw := range urls {
		if u, err := url.Parse(raw); err == nil && u.Scheme == "https" && u.Host != "" {
			p.hosts[u.Host] = true
		}
	}
}

func (p *Proxy) hostAllowed(host string) bool {
	p.hostsMu.RLock()
	defer p.hostsMu.RUnlock()
	return p.hosts[host]
}

type cacheEntry struct {
	key   string
	body  []byte
	ctype string
	size  int
}

type lruCache struct {
	mu      sync.Mutex
	maxByte int
	used    int
	ll      *list.List
	items   map[string]*list.Element
}

func newLRU(maxByte int) *lruCache {
	return &lruCache{maxByte: maxByte, ll: list.New(), items: map[string]*list.Element{}}
}

func (c *lruCache) get(key string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.ll.MoveToFront(el)
		e := el.Value.(*cacheEntry)
		return e.body, e.ctype, true
	}
	return nil, "", false
}

func (c *lruCache) add(key string, body []byte, ctype string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.ll.MoveToFront(el)
		return
	}
	e := &cacheEntry{key: key, body: body, ctype: ctype, size: len(body)}
	// don't cache single items larger than the whole budget
	if e.size > c.maxByte {
		return
	}
	for c.used+e.size > c.maxByte && c.ll.Len() > 0 {
		old := c.ll.Back()
		oe := old.Value.(*cacheEntry)
		c.used -= oe.size
		delete(c.items, oe.key)
		c.ll.Remove(old)
	}
	c.ll.PushFront(e)
	c.items[key] = c.ll.Front()
	c.used += e.size
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (p *Proxy) Handler(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("u")
	if raw == "" && strings.HasPrefix(r.URL.Path, "/i/") {
		// Opaque form: /i/<base64url(target)> — the upstream
		// hostname never appears in the URL, so URL filters on
		// filtered networks (college FortiGuard, 2026-12-15)
		// have no blocked name to match. Same allowlist below.
		decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(r.URL.Path, "/i/"))
		if err != nil {
			writeErr(w, 400, "bad image token")
			return
		}
		raw = string(decoded)
	}
	if raw == "" {
		writeErr(w, 400, "missing u")
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !p.hostAllowed(u.Host) {
		writeErr(w, 400, "not a proxied host")
		return
	}
	width := 0
	if ws := r.URL.Query().Get("w"); ws != "" {
		if n, err := strconv.Atoi(ws); err == nil && n > 0 && n <= 1600 {
			width = n
		}
	}
	key := fmt.Sprintf("%s|w=%d", raw, width)

	if body, ctype, ok := p.cache.get(key); ok {
		serveImg(w, r, body, ctype, "HIT")
		return
	}

	v, err, _ := p.flight.Do(key, func() (any, error) {
		if body, ctype, ok := p.cache.get(key); ok {
			return [3]any{body, ctype, "HIT"}, nil
		}
		// Disk tier (P4.5): a hit promotes the bytes into the
		// memory LRU, so repeat requests take the fast path.
		if body, ctype, ok := p.diskGet(key); ok {
			p.cache.add(key, body, ctype)
			return [3]any{body, ctype, "DISK"}, nil
		}
		select {
		case p.sem <- struct{}{}:
			defer func() { <-p.sem }()
		default:
			return nil, errSaturated
		}
		body, ctype, err := p.fetchAndResize(raw, width)
		if err != nil {
			return nil, err
		}
		p.cache.add(key, body, ctype)
		p.diskPut(key, body, ctype)
		return [3]any{body, ctype, "MISS"}, nil
	})
	if err == errSaturated {
		w.Header().Set("Retry-After", "1")
		writeErr(w, 503, "image proxy busy, retry")
		return
	}
	if err != nil {
		// C3: one stable JSON shape for a dead image.
		writeErr(w, 502, "image unavailable")
		return
	}
	pair := v.([3]any)
	serveImg(w, r, pair[0].([]byte), pair[1].(string), pair[2].(string))
}

func serveImg(w http.ResponseWriter, r *http.Request, body []byte, ctype string, cacheStatus string) {
	// NOT immutable (2026-12-15): the URL is content-addressed
	// only as long as our bytes for it never change — the ETag
	// truncation bug proved they can, and immutable year-long
	// caching pinned the broken copies in browsers. A week of
	// freshness plus ETag revalidation keeps repeat reads fast
	// and lets fixed bytes replace bad ones.
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=604800, stale-while-revalidate=86400")
	w.Header().Set("X-Cache", cacheStatus)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

// fetchAndResize fetches with ONE retry (silent-merge plan C3):
// a 5xx or transport failure waits 500ms and tries once more —
// CDN blips should not become broken pages. Outcomes feed the
// per-host failure tracker used to order page alternates.
func (p *Proxy) fetchAndResize(raw string, width int) ([]byte, string, error) {
	body, ctype, err := p.fetchOnce(raw, width)
	if err == nil {
		recordHostResult(hostOf(raw), true)
		return body, ctype, nil
	}
	if !retryableFetchErr(err) {
		recordHostResult(hostOf(raw), false)
		return nil, "", err
	}
	time.Sleep(500 * time.Millisecond)
	body, ctype, err = p.fetchOnce(raw, width)
	recordHostResult(hostOf(raw), err == nil)
	return body, ctype, err
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// retryableFetchErr: 5xx statuses and transport errors retry;
// 4xx (gone, forbidden) does not — retrying cannot help.
func retryableFetchErr(err error) bool {
	if err == nil {
		return false
	}
	if strings.HasPrefix(err.Error(), "status ") {
		code, _ := strconv.Atoi(strings.TrimPrefix(err.Error(), "status "))
		return code >= 500
	}
	return true
}

func (p *Proxy) fetchOnce(raw string, width int) ([]byte, string, error) {
	req, _ := http.NewRequest("GET", raw, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	// MangaPill's CDN hotlink-protects its images: no Referer, no image.
	if pu, err := url.Parse(raw); err == nil && pu.Host == "cdn.readdetectiveconan.com" {
		req.Header.Set("Referer", "https://mangapill.com/")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	ctype := resp.Header.Get("Content-Type")
	if ctype == "" {
		ctype = http.DetectContentType(body)
	}

	if width > 0 {
		if out, ok := tryResize(body, width); ok {
			return out, "image/jpeg", nil
		}
		// fall through to original on resize failure
	}
	return body, ctype, nil
}

// jpegQuality tiers the encode quality by target width (perf
// plan P4.3): small thumbs hide artifacts, big pages keep detail.
func jpegQuality(width int) int {
	switch {
	case width <= 600:
		return 75
	case width <= 1200:
		return 82
	default:
		return 85
	}
}

// resizeFilter picks the resampling filter by downscale ratio
// (perf plan P4.2): Lanczos for gentle downscales (<=2x, quality
// matters), CatmullRom for aggressive ones (>2x, much cheaper
// for visually equivalent thumbs).
func resizeFilter(origW, width int) imaging.ResampleFilter {
	if origW > 2*width {
		return imaging.CatmullRom
	}
	return imaging.Lanczos
}

func tryResize(body []byte, width int) ([]byte, bool) {
	start := time.Now()
	img, ok := decodeCached(body)
	if !ok {
		return nil, false
	}
	if img.Bounds().Dx() <= width {
		return nil, false // no upscaling; serve original
	}
	resized := imaging.Resize(img, width, 0, resizeFilter(img.Bounds().Dx(), width))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: jpegQuality(width)}); err != nil {
		return nil, false
	}
	observeResize(width, time.Since(start))
	return buf.Bytes(), true
}
