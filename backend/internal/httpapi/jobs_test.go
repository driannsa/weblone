package httpapi

// Background-job plumbing (silent-merge B6): the batch-size env
// parsing and a full batch run against a seeded catalog.

import (
	"context"
	"testing"
)

func TestDiscoveryBatchSize(t *testing.T) {
	t.Setenv("WEEB_DISCOVERY_BATCH", "")
	if got := discoveryBatchSize(); got != 50 {
		t.Fatalf("default = %d, want 50", got)
	}
	t.Setenv("WEEB_DISCOVERY_BATCH", "7")
	if got := discoveryBatchSize(); got != 7 {
		t.Fatalf("env = %d, want 7", got)
	}
	t.Setenv("WEEB_DISCOVERY_BATCH", "99999")
	if got := discoveryBatchSize(); got != 50 {
		t.Fatalf("oversized env = %d, want default 50", got)
	}
	t.Setenv("WEEB_DISCOVERY_BATCH", "abc")
	if got := discoveryBatchSize(); got != 50 {
		t.Fatalf("junk env = %d, want default 50", got)
	}
}

func TestRunDiscoveryBatch(t *testing.T) {
	srv, h := handlerTestServer(t)
	// Seed one series through the public search path.
	if rec := hget(t, h, "/api/search?q=HTTP+Series"); rec.Code != 200 {
		t.Fatalf("seed search = %d", rec.Code)
	}
	srv.runDiscoveryBatch(context.Background())
	// The rotating offset row exists after a batch.
	if _, ok := srv.store.SyncFetchedAt("discovery_job", "offset"); !ok {
		t.Fatal("discovery offset not persisted")
	}
	// A second batch wraps without error.
	srv.runDiscoveryBatch(context.Background())
}
