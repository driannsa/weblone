package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var version = "dev"

type appConfig struct {
	dbPath        string
	malIDSet      bool
	malSecretSet  bool
	sessionSecret string
	malOwnerSet   bool
	port          string
}

func loadConfig() appConfig {
	dbPath := os.Getenv("WEEB_DB_PATH")
	if dbPath == "" {
		dbPath = "weeb.db"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8078"
	}
	return appConfig{
		dbPath:        dbPath,
		malIDSet:      os.Getenv("MAL_CLIENT_ID") != "",
		malSecretSet:  os.Getenv("MAL_CLIENT_SECRET") != "",
		sessionSecret: os.Getenv("WEEB_SESSION_SECRET"),
		malOwnerSet:   os.Getenv("WEEB_MAL_OWNER") != "",
		port:          port,
	}
}

func (c appConfig) malConfigured() bool { return c.malIDSet && c.malSecretSet }

func (c appConfig) validate() error {
	if c.malIDSet != c.malSecretSet {
		return fmt.Errorf("MAL_CLIENT_ID and MAL_CLIENT_SECRET must be set together (only one is set)")
	}
	if c.malConfigured() && c.sessionSecret == "" {
		return fmt.Errorf("WEEB_SESSION_SECRET is required when MAL is configured: without it no session can be issued and every MAL-gated route fails")
	}
	if c.sessionSecret != "" {
		if len(c.sessionSecret) < 32 {
			return fmt.Errorf("WEEB_SESSION_SECRET is too short: %d bytes, need at least 32", len(c.sessionSecret))
		}
		switch strings.ToLower(c.sessionSecret) {
		case "changeme", "secret", "password", "letmein":
			return fmt.Errorf("WEEB_SESSION_SECRET is a known placeholder value; set a real random secret")
		}
	}
	if raw := os.Getenv("WEEB_TOKEN_ENC_KEY"); raw != "" {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
		if err != nil {
			if k2, err2 := base64.RawStdEncoding.DecodeString(strings.TrimSpace(raw)); err2 == nil {
				key = k2
			} else {
				return fmt.Errorf("WEEB_TOKEN_ENC_KEY is not valid base64")
			}
		}
		if len(key) != 32 {
			return fmt.Errorf("WEEB_TOKEN_ENC_KEY must decode to 32 bytes, got %d", len(key))
		}
	}
	if u := os.Getenv("WEEB_PUBLIC_URL"); u != "" {
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return fmt.Errorf("WEEB_PUBLIC_URL must start with http:// or https://")
		}
	}
	dir := filepath.Dir(c.dbPath)
	if dir != "." && dir != "" {
		probe, err := os.CreateTemp(dir, ".weeb-writetest-*")
		if err != nil {
			return fmt.Errorf("WEEB_DB_PATH directory %s is not writable: %w", dir, err)
		}
		name := probe.Name()
		probe.Close()
		os.Remove(name)
	}
	return nil
}

func (c appConfig) summary(disabled map[string]bool) string {
	yn := func(b bool) string {
		if b {
			return "y"
		}
		return "n"
	}
	var off []string
	for id := range disabled {
		off = append(off, id)
	}
	return fmt.Sprintf("config: db=%s port=%s mal_configured=%s session_secret_set=%s mal_owner_set=%s disabled_sources=%s",
		c.dbPath, c.port, yn(c.malConfigured()), yn(c.sessionSecret != ""), yn(c.malOwnerSet), strings.Join(off, ","))
}
