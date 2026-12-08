package httpapi

// Background jobs (silent-merge plan B6 + C4): periodic
// re-discovery so duplicates merge even when nobody opens the
// series, and a nightly health probe that keeps the variant
// health table (A3) fresh for series nobody read that day.
// Everything here is fail-soft: a failed batch logs and waits
// for the next tick.

import (
	"context"
	"os"
	"strconv"
	"time"
)

// discoveryBatchSize is WEEB_DISCOVERY_BATCH (default 50).
func discoveryBatchSize() int {
	if v := os.Getenv("WEEB_DISCOVERY_BATCH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			return n
		}
	}
	return 50
}

// StartBackgroundJobs runs the 6h re-discovery ticker and the
// hourly check for the nightly (~03:00 local) health probe until
// ctx is cancelled. Call once at boot, in a goroutine.
func (s *Server) StartBackgroundJobs(ctx context.Context) {
	discovery := time.NewTicker(6 * time.Hour)
	nightly := time.NewTicker(time.Hour)
	defer discovery.Stop()
	defer nightly.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-discovery.C:
			s.runDiscoveryBatch(ctx)
		case <-nightly.C:
			s.maybeNightlyProbe(ctx)
		}
	}
}

// runDiscoveryBatch syncs the next batch of series (rotating
// through the catalog via a stored offset). Per-(series, source)
// throttling lives inside discovery itself (24h counterpart TTL),
// so a series synced recently costs almost nothing here.
func (s *Server) runDiscoveryBatch(ctx context.Context) {
	all, err := s.store.ListAllSeriesLight()
	if err != nil || len(all) == 0 {
		return
	}
	batch := discoveryBatchSize()
	offset := 0
	if v, ok := s.store.SyncFetchedAt("discovery_job", "offset"); ok {
		offset = int(v) % len(all)
	}
	synced := 0
	for i := 0; i < batch && i < len(all); i++ {
		row := all[(offset+i)%len(all)]
		s.engine.SyncSeriesDetail(ctx, row.ID, false)
		synced++
	}
	s.store.SetSync("discovery_job", "offset", nil)
	// Persist the next offset in the fetched_at of a dedicated
	// row via a direct update: SetSync stamps time, so store the
	// offset as a unix-ish counter in a second row instead.
	s.store.DB().Exec(`UPDATE sync_state SET fetched_at=? WHERE entity='discovery_job' AND entity_id='offset'`,
		int64((offset+batch)%len(all)))
	// B7: stale, chapter-proven candidates merge silently.
	auto := s.engine.AutoAcceptStale(ctx)
	s.logger.Info("discovery batch done", "synced", synced, "catalog", len(all), "next_offset", (offset+batch)%len(all), "auto_accepted", auto)
}

// maybeNightlyProbe runs the C4 health probe once per night:
// after 03:00 local, if the last probe is >20h old, read-probe
// the first chapter of up to 200 series through the normal read
// path (which records variant health and exercises fallbacks).
func (s *Server) maybeNightlyProbe(ctx context.Context) {
	now := time.Now()
	if now.Hour() < 3 {
		return
	}
	if s.store.Fresh("nightly_probe", "global", 20*time.Hour) {
		return
	}
	s.store.SetSync("nightly_probe", "global", nil)
	all, err := s.store.ListAllSeriesLight()
	if err != nil {
		return
	}
	probed, failed := 0, 0
	for _, row := range all {
		if probed >= 200 {
			break
		}
		chs, err := s.store.GetChapters(row.ID)
		if err != nil || len(chs) == 0 {
			continue
		}
		probed++
		if _, err := s.readChapterVariants(ctx, chs[len(chs)-1]); err != nil {
			failed++
		}
	}
	s.logger.Info("nightly variant probe done", "probed", probed, "failed", failed)
}
