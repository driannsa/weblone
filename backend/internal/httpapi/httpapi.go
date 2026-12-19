// Package httpapi is weebclone's HTTP layer: the route handlers and
// the service layer that assembles API responses (svc.go). All
// dependencies arrive through New — no globals.
package httpapi

import (
	"context"
	_ "embed"
	"errors"
	json "github.com/goccy/go-json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"weebclone/internal/mal"
	"weebclone/internal/merge"
	"weebclone/internal/ratelimit"
	"weebclone/internal/resilience"
	"weebclone/internal/source"
	"weebclone/internal/sources/weebcentral"
	"weebclone/internal/store"
)

// Build info, set by main from its -ldflags variables and served
// at /api/version (plan §4.1).
var (
	Version   = "dev"
	Commit    = ""
	BuildDate = ""
)

// Server carries the HTTP layer's dependencies.
type Server struct {
	store  *store.Store
	engine *merge.Engine
	wc     *weebcentral.Source
	img    http.HandlerFunc
	mal    *mal.Client

	logger  *slog.Logger
	origins []string
	metrics *metricsRegistry

	limRead  *ratelimit.Limiter
	limWrite *ratelimit.Limiter
	limImg   *ratelimit.Limiter
	// limSource caps outbound upstream calls per source (§1.3):
	// 10 req/s sustained, burst 20.
	limSource *ratelimit.Limiter

	// pagesCache memoizes variant page lists for 10 minutes
	// (silent-merge plan A4): the alternates endpoint and the
	// nightly probe would otherwise refetch lists constantly.
	pagesMu    sync.Mutex
	pagesCache map[string]pagesEntry

	// probeCache memoizes per-URL page probe results (validity +
	// dimensions) for 5 minutes, shared by variant validation and
	// the page-dims pass so a page is not fetched twice
	// (pagedims.go). Lazily initialized: some tests build Server
	// literals directly.
	probeMu    sync.Mutex
	probeCache map[string]probeCacheEntry

	// latestSyncInFlight dedupes background detail syncs kicked
	// by the Atsumaru Latest merge. Lazily initialized.
	latestSyncMu       sync.Mutex
	latestSyncInFlight map[string]bool

	// detailSyncInFlight dedupes background detail syncs kicked
	// by stale-while-revalidate detail opens. Lazily initialized.
	detailSyncMu       sync.Mutex
	detailSyncInFlight map[string]bool
}

func New(st *store.Store, engine *merge.Engine, wc *weebcentral.Source, img http.HandlerFunc, malClient *mal.Client) *Server {
	return &Server{
		store:      st,
		engine:     engine,
		wc:         wc,
		img:        img,
		mal:        malClient,
		logger:     slog.Default(),
		origins:    allowedOrigins(),
		metrics:    newMetrics(),
		limRead:    ratelimit.New(envInt("WEEB_RATE_READ_PER_MIN", 120), 40),
		limWrite:   ratelimit.New(envInt("WEEB_RATE_WRITE_PER_MIN", 30), 10),
		limImg:     ratelimit.New(envInt("WEEB_RATE_IMG_PER_MIN", 1200), 300),
		limSource:  ratelimit.New(600, 20),
		pagesCache: map[string]pagesEntry{},
		probeCache: map[string]probeCacheEntry{},
	}
}

// upstreamAllow gates one outbound call to a source adapter.
func (s *Server) upstreamAllow(sourceID string) bool {
	ok, _ := s.limSource.Allow("src:" + sourceID)
	return ok
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	json.NewEncoder(w).Encode(v)
}

// writeErrR writes the stable error shape (plan §1.4):
// {"error": string, "request_id": string}.
func writeErrR(w http.ResponseWriter, r *http.Request, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg, "request_id": RequestID(r)})
}

// apiCache: short-TTL cache for upstream scrapes so restarts and
// repeat visits don't hammer weebcentral on every request.
type apiCacheEntry struct {
	data []byte
	exp  time.Time
}

var apiCache = struct {
	sync.RWMutex
	m         map[string]apiCacheEntry
	refreshin map[string]bool
}{m: make(map[string]apiCacheEntry), refreshin: map[string]bool{}}

// cachedJSON serves the cached payload when fresh. When the entry
// is stale but younger than 2×TTL it serves the stale payload
// immediately and refreshes in the background
// (stale-while-revalidate, plan §2.3), so a repeat visitor never
// waits on an upstream scrape.
func (s *Server) cachedJSON(key string, ttl time.Duration, fetch func() (any, error)) ([]byte, error) {
	now := time.Now()
	apiCache.RLock()
	e, ok := apiCache.m[key]
	apiCache.RUnlock()
	if ok && now.Before(e.exp) {
		s.metrics.cache(true)
		return e.data, nil
	}
	if ok && now.Before(e.exp.Add(ttl)) {
		s.metrics.cache(true)
		apiCache.Lock()
		if !apiCache.refreshin[key] {
			apiCache.refreshin[key] = true
			go func() {
				defer func() {
					apiCache.Lock()
					delete(apiCache.refreshin, key)
					apiCache.Unlock()
				}()
				if v, err := fetch(); err == nil {
					if data, err := json.Marshal(v); err == nil {
						apiCache.Lock()
						apiCache.m[key] = apiCacheEntry{data: data, exp: time.Now().Add(ttl)}
						apiCache.Unlock()
						s.store.ResponseCacheSet(key, data, ttl)
					}
				}
			}()
		}
		apiCache.Unlock()
		return e.data, nil
	}
	// L2 (perf plan P3.1): the persistent SQLite response cache
	// survives restarts, so a cold process still serves warm
	// payloads. L1 above remains the hot path.
	if data, ok := s.store.ResponseCacheGet(key); ok {
		s.metrics.cache(true)
		apiCache.Lock()
		apiCache.m[key] = apiCacheEntry{data: data, exp: now.Add(ttl)}
		apiCache.Unlock()
		return data, nil
	}
	s.metrics.cache(false)
	v, err := fetch()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	apiCache.Lock()
	apiCache.m[key] = apiCacheEntry{data: data, exp: now.Add(ttl)}
	apiCache.Unlock()
	s.store.ResponseCacheSet(key, data, ttl)
	s.store.PruneResponseCache(responseCacheCapBytes)
	return data, nil
}

// responseCacheCapBytes caps the persistent L2 response cache
// (perf plan P3.1: 50 MB, pruned opportunistically on write).
const responseCacheCapBytes = 50 << 20

// ownerOK gates a catalog-curation route behind a MAL login,
// the same session MAL sync uses; it writes the refusal itself
// and reports whether the handler may proceed.
func (s *Server) ownerOK(w http.ResponseWriter, r *http.Request) bool {
	if s.mal != nil && !s.mal.Unlocked(r) {
		writeErrR(w, r, http.StatusForbidden, "login required: log in with MyAnimeList")
		return false
	}
	return true
}

// Handler returns the full routed handler, CORS wrapper included.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.mal != nil {
		s.mal.Register(mux)
	}

	mux.HandleFunc("GET /api/hot", func(w http.ResponseWriter, r *http.Request) {
		sort := r.URL.Query().Get("sort")
		data, err := s.cachedJSON("hot3:"+sort, 5*time.Minute, func() (any, error) {
			return s.svcHot(r.Context(), sort)
		})
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	mux.HandleFunc("GET /api/latest/{page}", func(w http.ResponseWriter, r *http.Request) {
		page := r.PathValue("page")
		p, _ := strconv.Atoi(page)
		if p < 1 {
			p = 1
		}
		data, err := s.cachedJSON("latest2:"+page, 5*time.Minute, func() (any, error) {
			return s.svcLatest(r.Context(), p)
		})
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		if q == "" {
			writeJSON(w, []any{})
			return
		}
		if len(q) > 200 {
			writeErrR(w, r, 400, "query too long (max 200 chars)")
			return
		}
		// Cost budget (§1.3): the cold path fans out to every
		// source; cap the whole search so one request cannot hold
		// upstreams open indefinitely. svcSearch falls back to
		// whatever the DB has when the budget expires.
		wait := r.URL.Query().Get("wait")
		if wait != "" && wait != "db" && wait != "all" && wait != "live" {
			writeErrR(w, r, 400, "wait must be db, all or live")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		s, err := s.svcSearch(ctx, q, wait)
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		if s == nil {
			s = []listItem{}
		}
		writeJSON(w, s)
	})

	mux.HandleFunc("GET /api/genres", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"genres": weebcentral.Genres, "sorts": weebcentral.Sorts, "statuses": weebcentral.Statuses, "types": weebcentral.Types,
		})
	})

	mux.HandleFunc("GET /api/browse", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if !oneOf(q.Get("sort"), weebcentral.Sorts...) {
			writeErrR(w, r, 400, "unknown sort")
			return
		}
		if !oneOf(q.Get("order"), "Ascending", "Descending") {
			writeErrR(w, r, 400, "unknown order")
			return
		}
		if len(q.Get("text")) > 200 {
			writeErrR(w, r, 400, "text too long (max 200 chars)")
			return
		}
		key := "browse2:" + q.Encode() // v2: PrettyTitle casing (1.0.26)
		data, err := s.cachedJSON(key, 5*time.Minute, func() (any, error) {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			return s.svcBrowse(ctx, source.BrowseFilter{
				Text: q.Get("text"), Tags: q["tag"], ExTags: q["extag"],
				Statuses: q["status"], Types: q["type"], Sort: q.Get("sort"),
				Order: q.Get("order"), Official: q.Get("official"),
				Anime: q.Get("anime"), Adult: q.Get("adult"),
			})
		})
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	// Chapter pagination (perf plan P5.1): the chapter list is
	// paged server-side — ?offset= (default 0) and ?limit=
	// (default 100, max 500) slice it, ?order=asc|desc picks the
	// direction (default desc = newest first, the canonical list
	// order). The detail payload always carries chapter_total.
	mux.HandleFunc("GET /api/series/{id}", func(w http.ResponseWriter, r *http.Request) {
		order := r.URL.Query().Get("order")
		if !oneOf(order, "asc", "desc") {
			writeErrR(w, r, 400, "unknown order")
			return
		}
		if order == "" {
			order = "desc"
		}
		offset := limitInt(r, "offset", 0, 1<<30, 0)
		limit := limitInt(r, "limit", 1, 500, 100)
		d, err := s.svcSeriesDetailPaged(r.Context(), r.PathValue("id"), offset, limit, order)
		if err == weebcentral.ErrNotFound {
			writeErrR(w, r, 404, "series not found")
			return
		}
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		writeJSON(w, d)
	})

	mux.HandleFunc("GET /api/series/{id}/chapters", func(w http.ResponseWriter, r *http.Request) {
		order := r.URL.Query().Get("order")
		if !oneOf(order, "asc", "desc") {
			writeErrR(w, r, 400, "unknown order")
			return
		}
		if order == "" {
			order = "desc"
		}
		offset := limitInt(r, "offset", 0, 1<<30, 0)
		limit := limitInt(r, "limit", 1, 500, 100)
		page, err := s.svcSeriesChapters(r.Context(), r.PathValue("id"), offset, limit, order)
		if err == weebcentral.ErrNotFound {
			writeErrR(w, r, 404, "series not found")
			return
		}
		if err != nil {
			writeErrR(w, r, 502, "upstream failed")
			return
		}
		writeJSON(w, page)
	})

	// Library availability: one batch call reports the chapter
	// list the catalog already holds for up to 200 series, so
	// the Library can caption every card with last-read / next /
	// unread counts without a per-series detail fetch. Unknown
	// ids are omitted from the result map; ids may be canonical
	// or source-native. The optional after parameter is a csv
	// parallel to ids naming each series' last-read chapter.
	mux.HandleFunc("GET /api/library-availability", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var ids []string
		seen := map[string]bool{}
		for _, id := range strings.Split(q.Get("ids"), ",") {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
			if len(ids) >= 200 {
				break
			}
		}
		after := map[string]string{}
		if raw := q.Get("after"); raw != "" {
			parts := strings.Split(raw, ",")
			for i, id := range ids {
				if i < len(parts) {
					after[id] = strings.TrimSpace(parts[i])
				}
			}
		}
		writeJSON(w, s.svcLibraryAvailability(ids, after))
	})

	// Page alternates (silent-merge plan A4 step 1): when a page
	// image fails in the Reader, it asks here for the same page
	// from the chapter's other variants and swaps silently.
	mux.HandleFunc("GET /api/chapter/{id}/page/{n}/alternates", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 0 {
			writeErrR(w, r, 400, "invalid page index")
			return
		}
		alts, err := s.svcPageAlternates(r.Context(), r.PathValue("id"), n)
		if err != nil {
			writeErrR(w, r, 404, "chapter not found")
			return
		}
		writeJSON(w, map[string]any{"alternates": alts})
	})

	mux.HandleFunc("GET /api/chapter/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := s.svcChapter(r.Context(), r.PathValue("id"))
		if err != nil {
			// Error sanitization (§1.4): a source's own explanation
			// is user-facing when it is a not-found or carries a
			// link-out URL (the Reader renders those as "open the
			// source"); anything else may leak internal hostnames
			// or stack context, so it is logged and replaced with
			// a generic message.
			if errors.Is(err, weebcentral.ErrNotFound) {
				writeErrR(w, r, 404, "chapter not found")
				return
			}
			if errors.Is(err, errChapterUnavailable) {
				// Silent-merge A5: every variant failed; the
				// response names nothing internal.
				writeErrR(w, r, 502, "chapter unavailable")
				return
			}
			if msg := err.Error(); strings.Contains(msg, "http://") || strings.Contains(msg, "https://") {
				writeErrR(w, r, 502, msg)
				return
			}
			s.logger.Warn("chapter adapter error", "request_id", RequestID(r), "error", err.Error())
			writeErrR(w, r, 502, "source could not serve this chapter")
			return
		}
		writeJSON(w, c)
	})

	// ---- merge management (§9, §10) ----

	mux.HandleFunc("GET /api/resolve", func(w http.ResponseWriter, r *http.Request) {
		src, id := r.URL.Query().Get("source"), r.URL.Query().Get("id")
		row, err := s.store.GetSourceSeriesByNative(src, id)
		if err != nil || row.SeriesID == "" {
			writeErrR(w, r, 404, "not found")
			return
		}
		writeJSON(w, map[string]string{"canonical_id": row.SeriesID})
	})

	mux.HandleFunc("GET /api/matches/pending", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		cands, err := s.store.ListPendingCandidates()
		if err != nil {
			writeErrR(w, r, 500, "db failed")
			return
		}
		out := []map[string]any{}
		for _, c := range cands {
			out = append(out, map[string]any{
				"id": c.ID, "score": c.Score, "breakdown": c.Breakdown,
				"a": s.candidateSide(c.ASeries), "b": s.candidateSide(c.BSeries),
			})
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("POST /api/matches/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		c, err := s.store.GetCandidate(r.PathValue("id"))
		if err != nil {
			writeErrR(w, r, 404, "candidate not found")
			return
		}
		if err := s.engine.AcceptCandidate(c); err != nil {
			s.logger.Warn("accept candidate failed", "request_id", RequestID(r), "error", err.Error())
			writeErrR(w, r, 500, "could not accept candidate")
			return
		}
		target := c.BCanonical
		if target == "" {
			target = c.ACanonical
		}
		if target != "" {
			go s.engine.SyncSeriesDetail(context.Background(), target, true)
		}
		writeJSON(w, map[string]string{"status": "accepted"})
	})

	mux.HandleFunc("POST /api/matches/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		if err := s.store.DecideCandidate(r.PathValue("id"), "rejected"); err != nil {
			writeErrR(w, r, 500, "db failed")
			return
		}
		writeJSON(w, map[string]string{"status": "rejected"})
	})

	mux.HandleFunc("PUT /api/series/{id}/source-policy", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		var body struct {
			Source string `json:"source"`
			Mode   string `json:"mode"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if body.Mode != "prefer" && body.Mode != "fill" && body.Mode != "ignore" {
			writeErrR(w, r, 400, "bad policy")
			return
		}
		if body.Source == "" || source.Get(body.Source) == nil {
			writeErrR(w, r, 400, "unknown source")
			return
		}
		cid := s.resolveCanonicalID(r.PathValue("id"))
		if cid == "" {
			writeErrR(w, r, 404, "series not found")
			return
		}
		if err := s.store.SetSeriesPolicy(cid, body.Source, body.Mode); err != nil {
			writeErrR(w, r, 500, "db failed")
			return
		}
		writeJSON(w, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("PUT /api/chapters/{id}/choice", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		var body struct {
			VariantID string `json:"variant_id"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		chID := r.PathValue("id")
		if body.VariantID == "" {
			s.store.ClearChoice(chID)
		} else {
			v, err := s.store.GetVariant(body.VariantID)
			if err != nil || v.ChapterID != chID {
				writeErrR(w, r, 400, "variant does not belong to chapter")
				return
			}
			if err := s.store.SetChoice(chID, body.VariantID); err != nil {
				writeErrR(w, r, 500, "db failed")
				return
			}
		}
		writeJSON(w, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /api/series/{id}/link", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		var body struct {
			Source         string `json:"source"`
			SourceSeriesID string `json:"source_series_id"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if body.Source == "" || source.Get(body.Source) == nil {
			writeErrR(w, r, 400, "unknown source")
			return
		}
		cid := s.resolveCanonicalID(r.PathValue("id"))
		if cid == "" {
			writeErrR(w, r, 404, "series not found")
			return
		}
		row, err := s.store.GetSourceSeriesByNative(body.Source, body.SourceSeriesID)
		if err != nil {
			writeErrR(w, r, 404, "source series not ingested yet")
			return
		}
		oldCanonical := row.SeriesID
		if err := s.store.LinkSourceSeries(row.ID, cid, "manual", 100); err != nil {
			writeErrR(w, r, 500, "db failed")
			return
		}
		if oldCanonical != "" && oldCanonical != cid {
			s.engine.PruneCanonicalIfEmpty(oldCanonical)
		}
		go s.engine.SyncSeriesDetail(context.Background(), cid, true)
		writeJSON(w, map[string]string{"status": "ok"})
	})

	// ---- ops surface (§3.3, §3.7, §4.1, §4.3) ----

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		checks := map[string]string{}
		ready := true
		if err := s.store.Ping(); err != nil {
			checks["store"] = "fail: " + err.Error()
			ready = false
		} else {
			checks["store"] = "ok"
		}
		if len(source.All()) == 0 {
			checks["sources_registered"] = "fail: none registered"
			ready = false
		} else {
			checks["sources_registered"] = "ok"
		}
		if n, err := s.store.SourceCount(); err != nil || n == 0 {
			checks["sources_seeded"] = "fail: sources table empty"
			ready = false
		} else {
			checks["sources_seeded"] = "ok"
		}
		// A circuit-broken source is reported but does NOT fail
		// readiness: fail-soft means it just contributes nothing.
		// (Silent-merge C1: breaker state is informational here.)
		var openBreakers []string
		for _, host := range []string{"weebcentral.com", "atsu.moe", "mangapill.com", "projectsuki.com"} {
			if resilience.BreakerOpen(host) {
				openBreakers = append(openBreakers, host)
			}
		}
		if len(openBreakers) > 0 {
			checks["circuit_breakers_open"] = strings.Join(openBreakers, ",")
		} else {
			checks["circuit_breakers_open"] = "none"
		}
		w.Header().Set("Content-Type", "application/json")
		if !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		json.NewEncoder(w).Encode(map[string]any{"ready": ready, "checks": checks})
	})

	s.registerAdvanced(mux)

	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"version": Version, "commit": Commit, "build_date": BuildDate})
	})

	mux.HandleFunc("GET /metrics", s.handleMetrics)

	// Web-vitals beacon (perf plan P6.2): the frontend posts
	// {name, value} for LCP/CLS/INP/FCP/TTFB; reports are logged
	// and counted (weeb_web_vitals_total). Sentry is not
	// integrated (see §4.3 notes), so this beacon is the vitals
	// pipeline for now. Accepts sendBeacon's text/plain JSON too.
	mux.HandleFunc("POST /api/vitals", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Name  string  `json:"name"`
			Value float64 `json:"value"`
			Route string  `json:"route"`
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err := json.Unmarshal(body, &v); err != nil || v.Name == "" {
			writeErrR(w, r, 400, "invalid vitals report")
			return
		}
		s.metrics.vital(v.Name)
		slog.Debug("web_vital", "name", v.Name, "value", v.Value, "route", v.Route,
			"request_id", RequestID(r))
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Write(openapiSpec)
	})

	mux.HandleFunc("GET /api/docs", func(w http.ResponseWriter, r *http.Request) {
		// The docs page is a tiny self-contained index over the
		// OpenAPI spec; it needs inline script, so it relaxes its
		// own CSP (this path only).
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(docsHTML))
	})

	mux.HandleFunc("GET /img", s.img)
	// Opaque image URLs (/i/<base64url>) hide upstream hostnames
	// from URL filters; see imgproxy.Handler.
	mux.HandleFunc("GET /i/{token}", s.img)

	// frontend SPA (built by bun/vite into ./frontend/dist)
	dist := "./frontend/dist"

	// Mihon extension APK download
	mux.HandleFunc("GET /weebclone-mihon-v2.apk", func(w http.ResponseWriter, r *http.Request) {
		// Fixed filename, changing bytes on extension releases:
		// short freshness + revalidation (ServeFile answers
		// If-Modified-Since), never a day of stale APK.
		w.Header().Set("Cache-Control", "public, max-age=300, must-revalidate")
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="weebclone-mihon-v2.apk"`)
		http.ServeFile(w, r, dist+"/weebclone-mihon-v2.apk")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if f, err := os.Stat(dist + r.URL.Path); err == nil && !f.IsDir() {
				// Hashed build assets are immutable; everything
				// else revalidates (§2.3).
				if strings.HasPrefix(r.URL.Path, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFile(w, r, dist+r.URL.Path)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, dist+"/index.html")
	})

	// Middleware chain (§1.1, §1.2, §1.3, §3.2): request IDs and
	// access logging outermost, then security headers, the CORS
	// allowlist, and per-IP rate limiting.
	return s.requestContext(s.securityHeaders(s.cors(s.rateLimit(s.etagMiddleware(s.gzipMiddleware(mux))))))
}
