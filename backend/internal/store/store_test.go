package store

import (
	"database/sql"
	"path/filepath"
	"testing"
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
