package main

import "testing"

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
		{"owner set without MAL is a no-op warning, not an error", appConfig{dbPath: "weeb.db", malOwnerSet: true}, false},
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
