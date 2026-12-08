package main

import (
	"path/filepath"
	"testing"
)

func TestValidateConfig(t *testing.T) {
	cases := []struct {
		name    string
		cfg     appConfig
		wantErr bool
	}{
		{"bare local dev ok", appConfig{dbPath: "weeb.db"}, false},
		{"half MAL rejected", appConfig{dbPath: "weeb.db", malIDSet: true}, true},
		{"MAL without session secret rejected", appConfig{dbPath: "weeb.db", malIDSet: true, malSecretSet: true}, true},
		{"short secret rejected", appConfig{dbPath: "weeb.db", sessionSecret: "short"}, true},
		{"literal placeholder rejected", appConfig{dbPath: "weeb.db", sessionSecret: "changeme"}, true},
		{"full MAL ok", appConfig{dbPath: "weeb.db", malIDSet: true, malSecretSet: true, sessionSecret: "0123456789abcdef0123456789abcdef"}, false},
		{"unwritable db dir rejected", appConfig{dbPath: "/nonexistent-dir-xyz/weeb.db"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.validate()
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		})
	}
}

// P4.5: WEEB_IMG_CACHE_MAX_MB must be a non-negative integer;
// the cache dir derives from the DB path unless overridden.
func TestImgCacheConfig(t *testing.T) {
	dbDir := t.TempDir()
	cfg := appConfig{dbPath: filepath.Join(dbDir, "weeb.db")}
	for _, tc := range []struct {
		val     string
		wantErr bool
	}{
		{"", false},
		{"0", false},
		{"2048", false},
		{"-1", true},
		{"lots", true},
		{"1.5", true},
	} {
		t.Setenv("WEEB_IMG_CACHE_MAX_MB", tc.val)
		err := cfg.validate()
		if tc.wantErr && err == nil {
			t.Fatalf("WEEB_IMG_CACHE_MAX_MB=%q: expected error, got nil", tc.val)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("WEEB_IMG_CACHE_MAX_MB=%q: expected no error, got %v", tc.val, err)
		}
	}

	t.Setenv("WEEB_IMG_CACHE_MAX_MB", "")
	if got := cfg.imgCacheMaxBytes(); got != 2048<<20 {
		t.Fatalf("default cap = %d, want %d", got, 2048<<20)
	}
	t.Setenv("WEEB_IMG_CACHE_MAX_MB", "0")
	if got := cfg.imgCacheMaxBytes(); got != 0 {
		t.Fatalf("zero cap = %d, want 0 (tier disabled)", got)
	}
	t.Setenv("WEEB_IMG_CACHE_MAX_MB", "512")
	if got := cfg.imgCacheMaxBytes(); got != 512<<20 {
		t.Fatalf("cap = %d, want %d", got, 512<<20)
	}

	t.Setenv("WEEB_IMG_CACHE_DIR", "")
	if got := cfg.imgCacheDir(); got != filepath.Join(dbDir, "imgcache") {
		t.Fatalf("derived dir = %q, want %s", got, filepath.Join(dbDir, "imgcache"))
	}
	t.Setenv("WEEB_IMG_CACHE_DIR", "/srv/cache")
	if got := cfg.imgCacheDir(); got != "/srv/cache" {
		t.Fatalf("explicit dir = %q, want /srv/cache", got)
	}
}
