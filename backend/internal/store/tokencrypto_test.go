package store

import (
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

func testEncKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

func rawToken(t *testing.T, st *Store, provider, account string) string {
	t.Helper()
	var raw string
	err := st.DB().QueryRow(`SELECT access_token FROM oauth_tokens WHERE provider=? AND account=?`, provider, account).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// With WEEB_TOKEN_ENC_KEY set, tokens land in the DB as ciphertext
// and read back as plaintext (§1.5).
func TestTokenEncryptionRoundTrip(t *testing.T) {
	t.Setenv("WEEB_TOKEN_ENC_KEY", testEncKey(t))
	st, err := Open(filepath.Join(t.TempDir(), "enc.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.SaveOAuthTokens("myanimelist", "acc-secret", "ref-secret", 999, "gotthea")
	if raw := rawToken(t, st, "myanimelist", "gotthea"); !strings.HasPrefix(raw, "enc:v1:") {
		t.Fatalf("stored token is not ciphertext: %q", raw[:min(20, len(raw))])
	}
	acc, ref, exp, ok := st.GetOAuthTokens("myanimelist", "gotthea")
	if !ok || acc != "acc-secret" || ref != "ref-secret" || exp != 999 {
		t.Fatalf("round trip = %q %q %d ok=%v", acc, ref, exp, ok)
	}
}

// Tokens saved plaintext before the key existed are migrated in
// place on the next Open (§1.5 migration path).
func TestTokenPlaintextMigrationOnOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mig.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.SaveOAuthTokens("myanimelist", "plain-acc", "plain-ref", 111, "gotthea")
	if raw := rawToken(t, st, "myanimelist", "gotthea"); strings.HasPrefix(raw, "enc:v1:") {
		t.Fatal("token encrypted without a key configured")
	}
	st.Close()

	t.Setenv("WEEB_TOKEN_ENC_KEY", testEncKey(t))
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if raw := rawToken(t, st2, "myanimelist", "gotthea"); !strings.HasPrefix(raw, "enc:v1:") {
		t.Fatal("plaintext token was not migrated to ciphertext on Open")
	}
	if acc, _, _, ok := st2.GetOAuthTokens("myanimelist", "gotthea"); !ok || acc != "plain-acc" {
		t.Fatalf("migrated token reads back as %q ok=%v", acc, ok)
	}
}

// A malformed key fails Open loudly instead of silently storing
// plaintext.
func TestTokenBadKeyFailsOpen(t *testing.T) {
	t.Setenv("WEEB_TOKEN_ENC_KEY", "not-base64!!")
	if _, err := Open(filepath.Join(t.TempDir(), "bad.db")); err == nil {
		t.Fatal("Open succeeded with a malformed WEEB_TOKEN_ENC_KEY")
	}
}

// Migration v2: schema_migrations records both migrations, the FK
// check is clean, deleting a series cascades to its chapters, and
// inserting a chapter for a nonexistent series is refused (§3.1,
// §3.5).
func TestForeignKeyMigration(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "fk.db"))
	if err != nil {
		t.Fatal(err)
	}
	var versions int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions < 2 {
		t.Fatalf("schema_migrations has %d rows, want >= 2", versions)
	}
	rows, err := st.DB().Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign_key_check reports violations on a fresh DB")
	}
	rows.Close()

	// A chapter pointing at a nonexistent series must be refused.
	if _, err := st.DB().Exec(`INSERT INTO chapters(id, series_id, number_key, sort_key)
		VALUES('ch-x', 'no-such-series', 'n:1', 1)`); err == nil {
		t.Fatal("orphan chapter insert succeeded; FKs not enforced")
	}

	// Cascade: deleting the series removes its chapters.
	if _, err := st.DB().Exec(`INSERT INTO series(id, display_title, created_at, updated_at)
		VALUES('s1', 'Test Series', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO chapters(id, series_id, number_key, sort_key)
		VALUES('ch-1', 's1', 'n:1', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`DELETE FROM series WHERE id='s1'`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM chapters WHERE id='ch-1'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("chapter survived its series; ON DELETE CASCADE not in effect")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
