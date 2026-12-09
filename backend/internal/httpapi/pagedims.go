package httpapi

// Page dimensions for the chapter payload (reader copy round,
// item 2): the reader reserves each strip page's box from its
// dimensions, so the strip does not shift while pages load. Dims
// come from the chapter pipeline's own probe traffic — a ranged
// GET for the first chunk of each page doubles as the existence
// check, and image.DecodeConfig reads the dimensions out of the
// captured header bytes. Everything here is fail-soft: a page
// whose dimensions cannot be determined gets a nil entry and the
// chapter serves exactly as before.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
)

// probeRangeBytes is the Range header the dims probe asks for:
// image headers (JPEG SOF, PNG IHDR, GIF LSD, WebP VP8X) all live
// in the first kilobytes, so 64 KiB is generous headroom.
const probeRangeBytes = "bytes=0-65535"

// probeReadCap bounds how much of a probe response is read into
// memory. A server that ignores Range answers 200 and streams the
// whole file; the read is capped a little above the requested
// range and the body closed, never drained.
const probeReadCap = 81920 // 80 KiB

// probeUserAgent is the browser identity every probe carries.
// Some page CDNs (WeebCentral's host, MangaPill's image CDN)
// reject the default Go User-Agent with a 403, which made healthy
// chapters fail validation as "page probe failed" — the page-list
// scrapers already sent a browser UA and worked, only the probes
// identified as Go. Verified live: with this exact UA the same
// URLs answer 200.
const probeUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// mangaPillCDNHost hotlink-protects its images (the same rule the
// image proxy applies): no Referer, no image.
const mangaPillCDNHost = "cdn.readdetectiveconan.com"

// setProbeHeaders stamps a probe request with the browser
// identity the page CDNs expect: the full UA everywhere, plus the
// MangaPill Referer when the target lives on its CDN host.
func setProbeHeaders(req *http.Request, u string) {
	req.Header.Set("User-Agent", probeUserAgent)
	if pu, err := url.Parse(u); err == nil && pu.Host == mangaPillCDNHost {
		req.Header.Set("Referer", "https://mangapill.com/")
	}
}

// probePage fetches the first chunk of a page and reports whether
// the page exists plus its dimensions when they could be decoded.
// A ranged GET answered 200 or 206 proves existence on its own;
// any other outcome (transport error, or a status like 405/501
// from a server that dislikes ranged GETs) falls back to the
// historical HEAD / 1-byte ranged GET chain for the verdict, with
// nil dims — validation semantics never change, the ranged GET
// only adds dimensions when it succeeds.
func probePage(ctx context.Context, u string) (bool, *[2]int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err == nil {
		setProbeHeaders(req, u)
		req.Header.Set("Range", probeRangeBytes)
		resp, err := probeClient.Do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
				buf, _ := io.ReadAll(io.LimitReader(resp.Body, probeReadCap))
				resp.Body.Close()
				return true, decodeDims(buf)
			}
			resp.Body.Close()
		}
	}
	return probeLegacy(ctx, u), nil
}

// probeLegacy is the pre-dims validity probe: HEAD, falling back
// to a 1-byte ranged GET when HEAD is unsupported.
func probeLegacy(ctx context.Context, u string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return false
	}
	setProbeHeaders(req, u)
	resp, err := probeClient.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
			// HEAD unsupported: fall through to the ranged GET.
		} else {
			return resp.StatusCode >= 200 && resp.StatusCode < 400
		}
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	setProbeHeaders(req, u)
	req.Header.Set("Range", "bytes=0-0")
	resp, err = probeClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

// decodeDims reads pixel dimensions from the first bytes of an
// image. Any failure — unknown format, truncated header, garbage
// bytes — returns nil, never an error.
func decodeDims(buf []byte) *[2]int {
	if len(buf) == 0 {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil
	}
	return &[2]int{cfg.Width, cfg.Height}
}

// ---------- probe / dims caches ----------

// probeCacheEntry is one page URL's last probe result. The TTL
// mirrors the variant_probe sync_state cache (5 minutes), so the
// validation probe and the dims pass share one fetch per page per
// window instead of fetching twice.
type probeCacheEntry struct {
	ok   bool
	dims *[2]int
	at   time.Time
}

const probeCacheTTL = 5 * time.Minute

// probePageCached is probePage through the in-memory probe cache.
func (s *Server) probePageCached(ctx context.Context, u string) (bool, *[2]int) {
	s.probeMu.Lock()
	if s.probeCache == nil {
		s.probeCache = map[string]probeCacheEntry{}
	}
	e, hit := s.probeCache[u]
	s.probeMu.Unlock()
	if hit && time.Since(e.at) < probeCacheTTL {
		return e.ok, e.dims
	}
	ok, dims := probePage(ctx, u)
	s.probeMu.Lock()
	s.probeCache[u] = probeCacheEntry{ok: ok, dims: dims, at: time.Now()}
	s.probeMu.Unlock()
	return ok, dims
}

// dimsCacheTTL is the persistent lifetime of a variant's dims
// entry. Dims are guarded by a hash of the page list, so a long
// TTL cannot serve stale dimensions for changed pages.
const dimsCacheTTL = 7 * 24 * time.Hour

// dimsCacheEntry is the persistent (SQLite response cache) shape
// stored under "pagedims:<key>": the dims array plus a fingerprint
// of the page list it belongs to. Entries that fail to decode, or
// whose fingerprint does not match the current page list, are
// ignored and the pages are probed fresh — older or foreign
// entries therefore degrade to nulls, never to wrong dimensions.
type dimsCacheEntry struct {
	PagesHash string     `json:"h"`
	Dims      []*[2]int `json:"dims"`
}

func pagesHash(pages []string) string {
	sum := sha256.Sum256([]byte(strings.Join(pages, "\n")))
	return hex.EncodeToString(sum[:])
}

// pageDims resolves the PageDims array for one chapter read: the
// persistent cache first, then a bounded concurrent probe pass
// over the pages that need it. key identifies the page list's
// owner (variant id, or the legacy chapter id); an empty key
// skips the persistent layer. Fail-soft throughout: any layer
// failing leaves nil entries.
func (s *Server) pageDims(ctx context.Context, key string, pages []string) []*[2]int {
	dims := pageDimsFor(pages)
	if len(pages) == 0 {
		return dims
	}
	if key != "" && s.store != nil {
		if raw, ok := s.store.ResponseCacheGet("pagedims:" + key); ok {
			var e dimsCacheEntry
			if json.Unmarshal(raw, &e) == nil && e.PagesHash == pagesHash(pages) && len(e.Dims) == len(pages) {
				return e.Dims
			}
		}
	}
	// Probe pass: at most probeDimsConcurrency requests in flight,
	// each bounded by probeClient's timeout, the whole pass by a
	// hard deadline — a chapter build never waits unboundedly on
	// dimensions, and pages the deadline cuts off stay nil.
	pctx, cancel := context.WithTimeout(ctx, probeDimsDeadline)
	defer cancel()
	sem := make(chan struct{}, probeDimsConcurrency)
	var wg sync.WaitGroup
	for i, u := range pages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-pctx.Done():
				return
			}
			if _, d := s.probePageCached(pctx, u); d != nil {
				dims[i] = d
			}
		}()
	}
	wg.Wait()
	if key != "" && s.store != nil {
		for _, d := range dims {
			if d != nil {
				raw, err := json.Marshal(dimsCacheEntry{PagesHash: pagesHash(pages), Dims: dims})
				if err == nil {
					s.store.ResponseCacheSet("pagedims:"+key, raw, dimsCacheTTL)
				}
				break
			}
		}
	}
	return dims
}

const (
	probeDimsConcurrency = 8
	probeDimsDeadline    = 20 * time.Second
)
