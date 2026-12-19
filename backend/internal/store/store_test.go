package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// The oauth_tokens table started out keyed by provider alone.
// Opening a database in that shape must migrate it to the
// per-account key without losing the existing link.
func TestOAuthTokensMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE oauth_tokens (
		provider TEXT PRIMARY KEY, access_token TEXT NOT NULL,
		refresh_token TEXT, expires_at INTEGER, account TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO oauth_tokens(provider, access_token, refresh_token, expires_at, account)
		VALUES('myanimelist', 'acc-old', 'ref-old', 123, 'gotthea')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	acc, ref, exp, ok := st.GetOAuthTokens("myanimelist", "gotthea")
	if !ok || acc != "acc-old" || ref != "ref-old" || exp != 123 {
		t.Fatalf("migrated tokens = %q %q %d ok=%v", acc, ref, exp, ok)
	}
	// A second account can now be stored alongside the first.
	st.SaveOAuthTokens("myanimelist", "acc-2", "ref-2", 456, "someoneelse")
	if acc, _, _, ok := st.GetOAuthTokens("myanimelist", "someoneelse"); !ok || acc != "acc-2" {
		t.Fatalf("second account tokens: %q ok=%v", acc, ok)
	}
	if acc, _, _, ok := st.GetOAuthTokens("myanimelist", "gotthea"); !ok || acc != "acc-old" {
		t.Fatalf("first account clobbered: %q ok=%v", acc, ok)
	}
	// Deleting one account leaves the other.
	st.DeleteOAuthTokens("myanimelist", "someoneelse")
	if _, _, _, ok := st.GetOAuthTokens("myanimelist", "someoneelse"); ok {
		t.Fatal("deleted account still present")
	}
	if _, _, _, ok := st.GetOAuthTokens("myanimelist", "gotthea"); !ok {
		t.Fatal("gotthea lost after deleting someoneelse")
	}
	// Reopening runs the migration check again without harm.
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := st2.GetOAuthTokens("myanimelist", "gotthea"); !ok {
		t.Fatal("gotthea lost after reopen")
	}
}

// Perf plan P3.1: the persistent L2 response cache round-trips,
// expires, and prunes to its size cap.
func TestResponseCache(t *testing.T) {
	st := openTestStore(t)
	st.ResponseCacheSet("k1", []byte(`{"a":1}`), time.Minute)
	if data, ok := st.ResponseCacheGet("k1"); !ok || string(data) != `{"a":1}` {
		t.Fatalf("get = %q, %v", data, ok)
	}
	st.ResponseCacheSet("k2", []byte("x"), -time.Second) // already expired
	if _, ok := st.ResponseCacheGet("k2"); ok {
		t.Fatal("expired entry served")
	}
	st.ResponseCacheSet("big1", make([]byte, 3000), time.Minute)
	st.ResponseCacheSet("big2", make([]byte, 3000), 2*time.Minute)
	st.PruneResponseCache(4000)
	var total int64
	st.DB().QueryRow(`SELECT COALESCE(SUM(size),0) FROM response_cache`).Scan(&total)
	if total > 4000 {
		t.Fatalf("total after prune = %d, want <= 4000", total)
	}
}

func TestTitleMayOverwrite(t *testing.T) {
	cases := []struct {
		existing, incoming string
		want               bool
	}{
		{"", "(Asura)", true},
		{"The Gate", "The Gate (Asura)", false},
		{"The Gate", "(Asura)", false},
		{"The Gate (Asura)", "The Gate", true},
		{"The Gate (Asura)", "The Gate (Flame)", true},
		{"The Gate", "The Door", true},
	}
	for _, c := range cases {
		if got := titleMayOverwrite(c.existing, c.incoming); got != c.want {
			t.Errorf("titleMayOverwrite(%q,%q) = %v, want %v", c.existing, c.incoming, got, c.want)
		}
	}
}
