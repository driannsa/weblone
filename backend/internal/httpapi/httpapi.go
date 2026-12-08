// Package httpapi is weebclone's HTTP layer: the route handlers and
// the service layer that assembles API responses (svc.go). All
// dependencies arrive through New — no globals.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"weebclone/internal/mal"
	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/sources/weebcentral"
	"weebclone/internal/store"
)

// Server carries the HTTP layer's dependencies.
type Server struct {
	store  *store.Store
	engine *merge.Engine
	wc     *weebcentral.Source
	img    http.HandlerFunc
	mal    *mal.Client
}

func New(st *store.Store, engine *merge.Engine, wc *weebcentral.Source, img http.HandlerFunc, malClient *mal.Client) *Server {
	return &Server{store: st, engine: engine, wc: wc, img: img, mal: malClient}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// apiCache: short-TTL cache for upstream scrapes so restarts and
// repeat visits don't hammer weebcentral on every request.
type apiCacheEntry struct {
	data []byte
	exp  time.Time
}

var apiCache = struct {
	sync.RWMutex
	m map[string]apiCacheEntry
}{m: make(map[string]apiCacheEntry)}

func cachedJSON(key string, ttl time.Duration, fetch func() (any, error)) ([]byte, error) {
	apiCache.RLock()
	if e, ok := apiCache.m[key]; ok && time.Now().Before(e.exp) {
		apiCache.RUnlock()
		return e.data, nil
	}
	apiCache.RUnlock()

	v, err := fetch()
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	apiCache.Lock()
	apiCache.m[key] = apiCacheEntry{data: data, exp: time.Now().Add(ttl)}
	apiCache.Unlock()
	return data, nil
}

// ownerOK gates a catalog-curation route behind a MAL login,
// the same session MAL sync uses; it writes the refusal itself
// and reports whether the handler may proceed.
func (s *Server) ownerOK(w http.ResponseWriter, r *http.Request) bool {
	if s.mal != nil && !s.mal.Unlocked(r) {
		writeErr(w, http.StatusForbidden, "login required: log in with MyAnimeList in the Library")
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
		data, err := cachedJSON("hot:"+sort, 5*time.Minute, func() (any, error) {
			return s.svcHot(r.Context(), sort)
		})
		if err != nil {
			writeErr(w, 502, "upstream failed")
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
		data, err := cachedJSON("latest:"+page, 5*time.Minute, func() (any, error) {
			return s.svcLatest(r.Context(), p)
		})
		if err != nil {
			writeErr(w, 502, "upstream failed")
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
		s, err := s.svcSearch(r.Context(), q)
		if err != nil {
			writeErr(w, 502, "upstream failed")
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
		key := "browse:" + q.Encode()
		data, err := cachedJSON(key, 5*time.Minute, func() (any, error) {
			return s.svcBrowse(r.Context(), source.BrowseFilter{
				Text: q.Get("text"), Tags: q["tag"], ExTags: q["extag"],
				Statuses: q["status"], Types: q["type"], Sort: q.Get("sort"),
				Order: q.Get("order"), Official: q.Get("official"),
				Anime: q.Get("anime"), Adult: q.Get("adult"),
			})
		})
		if err != nil {
			writeErr(w, 502, "upstream failed")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})

	mux.HandleFunc("GET /api/series/{id}", func(w http.ResponseWriter, r *http.Request) {
		d, err := s.svcSeriesDetail(r.Context(), r.PathValue("id"))
		if err == weebcentral.ErrNotFound {
			writeErr(w, 404, "series not found")
			return
		}
		if err != nil {
			writeErr(w, 502, "upstream failed")
			return
		}
		writeJSON(w, d)
	})

	mux.HandleFunc("GET /api/chapter/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := s.svcChapter(r.Context(), r.PathValue("id"))
		if err != nil {
			// Adapter errors are user-facing (a source that cannot
			// serve pages explains itself); pass them through.
			writeErr(w, 502, err.Error())
			return
		}
		writeJSON(w, c)
	})

	// ---- merge management (§9, §10) ----

	mux.HandleFunc("GET /api/resolve", func(w http.ResponseWriter, r *http.Request) {
		src, id := r.URL.Query().Get("source"), r.URL.Query().Get("id")
		row, err := s.store.GetSourceSeriesByNative(src, id)
		if err != nil || row.SeriesID == "" {
			writeErr(w, 404, "not found")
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
			writeErr(w, 500, "db failed")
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
			writeErr(w, 404, "candidate not found")
			return
		}
		if err := s.engine.AcceptCandidate(c); err != nil {
			writeErr(w, 500, err.Error())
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
			writeErr(w, 500, "db failed")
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
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
			(body.Mode != "prefer" && body.Mode != "fill" && body.Mode != "ignore") {
			writeErr(w, 400, "bad policy")
			return
		}
		cid := s.resolveCanonicalID(r.PathValue("id"))
		if cid == "" {
			writeErr(w, 404, "series not found")
			return
		}
		if err := s.store.SetSeriesPolicy(cid, body.Source, body.Mode); err != nil {
			writeErr(w, 500, "db failed")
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
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "bad body")
			return
		}
		chID := r.PathValue("id")
		if body.VariantID == "" {
			s.store.ClearChoice(chID)
		} else {
			v, err := s.store.GetVariant(body.VariantID)
			if err != nil || v.ChapterID != chID {
				writeErr(w, 400, "variant does not belong to chapter")
				return
			}
			if err := s.store.SetChoice(chID, body.VariantID); err != nil {
				writeErr(w, 500, "db failed")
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
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "bad body")
			return
		}
		cid := s.resolveCanonicalID(r.PathValue("id"))
		if cid == "" {
			writeErr(w, 404, "series not found")
			return
		}
		row, err := s.store.GetSourceSeriesByNative(body.Source, body.SourceSeriesID)
		if err != nil {
			writeErr(w, 404, "source series not ingested yet")
			return
		}
		oldCanonical := row.SeriesID
		if err := s.store.LinkSourceSeries(row.ID, cid, "manual", 100); err != nil {
			writeErr(w, 500, "db failed")
			return
		}
		if oldCanonical != "" && oldCanonical != cid {
			s.engine.PruneCanonicalIfEmpty(oldCanonical)
		}
		go s.engine.SyncSeriesDetail(context.Background(), cid, true)
		writeJSON(w, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /img", s.img)

	// frontend SPA (built by bun/vite into ./frontend/dist)
	dist := "./frontend/dist"

	// Mihon extension APK download
	mux.HandleFunc("GET /weebclone-mihon-v2.apk", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="weebclone-mihon-v2.apk"`)
		http.ServeFile(w, r, dist+"/weebclone-mihon-v2.apk")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if f, err := os.Stat(dist + r.URL.Path); err == nil && !f.IsDir() {
				http.ServeFile(w, r, dist+r.URL.Path)
				return
			}
		}
		http.ServeFile(w, r, dist+"/index.html")
	})

	// permissive CORS for good measure
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			return
		}
		mux.ServeHTTP(w, r)
	})

	return handler
}
