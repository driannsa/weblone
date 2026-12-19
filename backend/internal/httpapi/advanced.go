package httpapi

// Advanced-mode debug surface (silent-merge plan D5). Everything
// here is MAL-session gated like the other curation routes: the
// default UI never links it, and advanced mode reveals it.

import (
	"context"
	"net/http"
	"time"

	"weebclone/internal/resilience"
)

func (s *Server) registerAdvanced(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/series/{id}/debug", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		id := s.resolveCanonicalID(r.PathValue("id"))
		if id == "" {
			writeErrR(w, r, 404, "series not found")
			return
		}
		row, err := s.store.GetSeries(id)
		if err != nil {
			writeErrR(w, r, 404, "series not found")
			return
		}
		copies, _ := s.store.ListSourceSeriesForCanonical(id)
		type copyOut struct {
			Source         string `json:"source"`
			SourceSeriesID string `json:"source_series_id"`
			State          string `json:"state"`
			SyncOK         bool   `json:"sync_ok"`
		}
		var cs []copyOut
		for _, cp := range copies {
			cs = append(cs, copyOut{cp.SourceID, cp.SourceSeriesID, cp.MatchState,
				s.store.SyncOK("source_series", cp.ID)})
		}
		// Variant health across the series' chapters.
		chs, _ := s.store.GetChapters(id)
		var vids []string
		variantSource := map[string]string{}
		for _, ch := range chs {
			for _, v := range ch.Variants {
				vids = append(vids, v.ID)
				variantSource[v.ID] = v.SourceID
			}
		}
		health := s.store.VariantHealthFor(vids)
		type healthOut struct {
			VariantID string `json:"variant_id"`
			Source    string `json:"source"`
			Failures  int    `json:"consecutive_failures"`
		}
		var hs []healthOut
		for vid, h := range health {
			if h.Failures > 0 {
				hs = append(hs, healthOut{vid, variantSource[vid], h.Failures})
			}
		}
		writeJSON(w, map[string]any{
			"canonical_id":   id,
			"aliases":        s.store.AliasesOf(id),
			"anilist_id":     row.AnilistID.Int64,
			"mal_id":         row.MalID.Int64,
			"copies":         cs,
			"variant_health": hs,
		})
	})

	mux.HandleFunc("POST /api/series/{id}/resync", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		id := s.resolveCanonicalID(r.PathValue("id"))
		if id == "" {
			writeErrR(w, r, 404, "series not found")
			return
		}
		go s.engine.SyncSeriesDetail(context.WithoutCancel(r.Context()), id, true)
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]string{"status": "resync started"})
	})

	mux.HandleFunc("GET /api/advanced/overview", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		recent, _ := s.store.ListCandidates(20)
		type candOut struct {
			ID        string  `json:"id"`
			State     string  `json:"state"`
			Score     float64 `json:"score"`
			CreatedAt int64   `json:"created_at"`
			ATitle    string  `json:"a_title"`
			BTitle    string  `json:"b_title"`
		}
		var ds []candOut
		for _, c := range recent {
			co := candOut{ID: c.ID, State: c.State, Score: c.Score, CreatedAt: c.CreatedAt}
			if c.ASeries != nil {
				co.ATitle = c.ASeries.Title
			}
			if c.BSeries != nil {
				co.BTitle = c.BSeries.Title
			}
			ds = append(ds, co)
		}
		pending, _ := s.store.ListPendingCandidates()
		breakers := map[string]bool{}
		for _, host := range []string{"weebcentral.com", "atsu.moe", "mangapill.com", "projectsuki.com"} {
			breakers[host] = resilience.BreakerOpen(host)
		}
		lastBatch, _ := s.store.SyncFetchedAt("discovery_job", "offset")
		lastProbe, _ := s.store.SyncFetchedAt("nightly_probe", "global")
		writeJSON(w, map[string]any{
			"recent_decisions":   ds,
			"pending_candidates": len(pending),
			"breakers":           breakers,
			"discovery": map[string]any{
				"last_batch_at": lastBatch, "last_probe_at": lastProbe,
				"batch_size": discoveryBatchSize(),
			},
			"now": time.Now().Unix(),
		})
	})

	mux.HandleFunc("POST /api/discovery/run", func(w http.ResponseWriter, r *http.Request) {
		if !s.ownerOK(w, r) {
			return
		}
		go func() {
			ctx := context.WithoutCancel(r.Context())
			s.runDiscoveryBatch(ctx)
			s.engine.RescoreCandidates(ctx)
			s.engine.AutoAcceptStale(ctx)
		}()
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]string{"status": "discovery started"})
	})
}
