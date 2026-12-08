package store

// Encryption of OAuth tokens at rest (plan §1.5). When
// WEEB_TOKEN_ENC_KEY is set (base64, 32 bytes), access and refresh
// tokens are stored as AES-256-GCM ciphertext with the prefix
// "enc:v1:" so plaintext rows written before the key existed are
// distinguishable and can be migrated in place. When the key is
// unset, tokens stay plaintext (local-dev simple) and Open logs a
// WARN if any token rows exist.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

const tokenEncPrefix = "enc:v1:"

// tokenKeyFromEnv parses WEEB_TOKEN_ENC_KEY. It returns (nil, nil)
// when unset, and an error when set but malformed — a bad key must
// fail loud at boot rather than silently store plaintext.
func tokenKeyFromEnv() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("WEEB_TOKEN_ENC_KEY"))
	if raw == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		if k2, err2 := base64.RawStdEncoding.DecodeString(raw); err2 == nil {
			key = k2
		} else {
			return nil, fmt.Errorf("WEEB_TOKEN_ENC_KEY is not valid base64: %w", err)
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("WEEB_TOKEN_ENC_KEY must decode to 32 bytes, got %d", len(key))
	}
	return key, nil
}

func (s *Store) encryptToken(plain string) (string, error) {
	if s.tokenKey == nil || plain == "" || strings.HasPrefix(plain, tokenEncPrefix) {
		return plain, nil
	}
	block, err := aes.NewCipher(s.tokenKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return tokenEncPrefix + base64.StdEncoding.EncodeToString(ct), nil
}

func (s *Store) decryptToken(stored string) (string, error) {
	if !strings.HasPrefix(stored, tokenEncPrefix) {
		return stored, nil
	}
	if s.tokenKey == nil {
		return "", fmt.Errorf("stored token is encrypted but WEEB_TOKEN_ENC_KEY is unset")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, tokenEncPrefix))
	if err != nil {
		return "", fmt.Errorf("decoding stored token: %w", err)
	}
	block, err := aes.NewCipher(s.tokenKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("stored token ciphertext too short")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("decrypting stored token (wrong WEEB_TOKEN_ENC_KEY?): %w", err)
	}
	return string(plain), nil
}

// encryptTokensInPlace migrates any plaintext token rows to
// ciphertext. Called from Open when a key is configured.
func (s *Store) encryptTokensInPlace() error {
	rows, err := s.db.Query(`SELECT provider, account, access_token, COALESCE(refresh_token,''), COALESCE(expires_at,0) FROM oauth_tokens`)
	if err != nil {
		return err
	}
	type row struct {
		provider, account, access, refresh string
		exp                                int64
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.provider, &r.account, &r.access, &r.refresh, &r.exp); err != nil {
			rows.Close()
			return err
		}
		if !strings.HasPrefix(r.access, tokenEncPrefix) || (r.refresh != "" && !strings.HasPrefix(r.refresh, tokenEncPrefix)) {
			todo = append(todo, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range todo {
		s.SaveOAuthTokens(r.provider, r.access, r.refresh, r.exp, r.account)
	}
	return nil
}
