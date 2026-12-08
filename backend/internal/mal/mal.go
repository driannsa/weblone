// Package mal is weebclone's MyAnimeList integration: OAuth2
// (authorization code + PKCE — MAL supports only the "plain"
// challenge method) with tokens held server-side, and a thin proxy
// over the MAL v2 list endpoints the frontend sync engine uses.
// Configuration comes from MAL_CLIENT_ID / MAL_CLIENT_SECRET;
// unconfigured is a normal state (status reports it, login refuses).
package mal

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	json "github.com/goccy/go-json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/store"
	"weebclone/internal/textutil"
)

const provider = "myanimelist"

// Endpoint URLs are vars so tests can point them at a local server.
var (
	authorizeURL = "https://myanimelist.net/v1/oauth2/authorize"
	tokenURL     = "https://myanimelist.net/v1/oauth2/token"
	apiBase      = "https://api.myanimelist.net/v2"
)

var errNotLinked = errors.New("myanimelist account not linked")

type Client struct {
	store  *store.Store
	engine *merge.Engine
	http   *http.Client
	id     string
	secret string

	sessionSecret string
	// sessionSecretPrev is the previous session secret during a
	// rotation (§4.4): tokens signed with it still verify, new
	// tokens are always issued with sessionSecret.
	sessionSecretPrev string
	// publicURL (WEEB_PUBLIC_URL) is the authoritative public base
	// for the OAuth redirect URI (§1.2).
	publicURL string

	mu       sync.Mutex
	pendings map[string]*pendingAuth
	// profiles caches each linked account's MAL profile (name +
	// picture) after the first successful @me fetch, so /status
	// can show the avatar without an upstream call per request.
	// Failures are not cached; the next status call retries.
	profiles map[string]malProfile
}

type malProfile struct {
	name    string
	picture string
}

type pendingAuth struct {
	verifier string
	state    string
	exp      time.Time
}

func New(st *store.Store, hc *http.Client, engine *merge.Engine) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{
		store:             st,
		engine:            engine,
		http:              hc,
		sessionSecret:     os.Getenv("WEEB_SESSION_SECRET"),
		sessionSecretPrev: os.Getenv("WEEB_SESSION_SECRET_PREV"),
		publicURL:         strings.TrimSuffix(os.Getenv("WEEB_PUBLIC_URL"), "/"),
		id:                os.Getenv("MAL_CLIENT_ID"),
		secret:            os.Getenv("MAL_CLIENT_SECRET"),
	}
}

func (c *Client) Configured() bool { return c.id != "" && c.secret != "" }

// ---------- tokens ----------

type tokens struct {
	access    string
	refresh   string
	expiresAt int64
	account   string
}

func (c *Client) load(account string) (*tokens, bool) {
	a, r, exp, ok := c.store.GetOAuthTokens(provider, account)
	if !ok {
		return nil, false
	}
	return &tokens{access: a, refresh: r, expiresAt: exp, account: account}, true
}

func (c *Client) save(t *tokens) {
	c.store.SaveOAuthTokens(provider, t.access, t.refresh, t.expiresAt, t.account)
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

func (c *Client) tokenRequest(ctx context.Context, form url.Values) (*tokens, error) {
	form.Set("client_id", c.id)
	form.Set("client_secret", c.secret)
	req, err := http.NewRequestWithContext(ctx, "POST", tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil || tr.AccessToken == "" {
		return nil, fmt.Errorf("mal token exchange failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return &tokens{
		access:    tr.AccessToken,
		refresh:   tr.RefreshToken,
		expiresAt: time.Now().Unix() + tr.ExpiresIn,
	}, nil
}

func (c *Client) refreshLocked(ctx context.Context, t *tokens) (*tokens, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.refresh}}
	nt, err := c.tokenRequest(ctx, form)
	if err != nil {
		return nil, err
	}
	nt.account = t.account
	if nt.refresh == "" {
		nt.refresh = t.refresh
	}
	c.save(nt)
	return nt, nil
}

// accessToken returns a usable access token, refreshing first when
// the stored one is expired or close to it.
func (c *Client) accessToken(ctx context.Context, account string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.load(account)
	if !ok {
		return "", errNotLinked
	}
	if t.expiresAt-time.Now().Unix() < 300 {
		nt, err := c.refreshLocked(ctx, t)
		if err != nil {
			return "", fmt.Errorf("mal session refresh failed, reconnect the account: %w", err)
		}
		t = nt
	}
	return t.access, nil
}

// doAPI performs an authenticated MAL API call; on 401 it refreshes
// once and retries. It returns the response status and body.
func (c *Client) doAPI(ctx context.Context, account, method, rawurl string, form url.Values) (int, []byte, error) {
	attempt := func() (int, []byte, error) {
		tok, err := c.accessToken(ctx, account)
		if err != nil {
			return 0, nil, err
		}
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, rawurl, body)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return resp.StatusCode, b, err
	}
	status, body, err := attempt()
	if err != nil || status != http.StatusUnauthorized {
		return status, body, err
	}
	// One forced refresh + retry.
	c.mu.Lock()
	t, ok := c.load(account)
	if ok {
		_, rerr := c.refreshLocked(ctx, t)
		if rerr != nil {
			c.mu.Unlock()
			return status, body, nil
		}
	}
	c.mu.Unlock()
	return attempt()
}

// ---------- MAL data types (subset the sync engine needs) ----------

type ListEntry struct {
	Node struct {
		ID          int64  `json:"id"`
		Title       string `json:"title"`
		NumChapters int    `json:"num_chapters"`
		MainPicture struct {
			Medium string `json:"medium"`
			Large  string `json:"large"`
		} `json:"main_picture"`
		AlternativeTitles struct {
			En       string   `json:"en"`
			Ja       string   `json:"ja"`
			Synonyms []string `json:"synonyms"`
		} `json:"alternative_titles"`
	} `json:"node"`
	ListStatus struct {
		Status          string `json:"status"`
		NumChaptersRead int    `json:"num_chapters_read"`
	} `json:"list_status"`
}

// listAll fetches the viewer's whole manga list, following paging.
func (c *Client) listAll(ctx context.Context, account string) ([]ListEntry, error) {
	var out []ListEntry
	next := apiBase + "/users/@me/mangalist?fields=list_status,num_chapters,alternative_titles,main_picture&limit=1000&nsfw=true"
	for page := 0; next != "" && page < 10; page++ {
		status, body, err := c.doAPI(ctx, account, "GET", next, nil)
		if err != nil {
			return nil, err
		}
		if status != 200 {
			return nil, fmt.Errorf("mal list failed (%d): %s", status, strings.TrimSpace(string(body)))
		}
		var parsed struct {
			Data   []ListEntry `json:"data"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		out = append(out, parsed.Data...)
		next = parsed.Paging.Next
	}
	return out, nil
}

// updateStatus PATCHes one list entry; only non-nil fields are sent.
// MAL creates the entry when it is absent.
func (c *Client) updateStatus(ctx context.Context, account string, malID int64, status *string, chapters *int) (json.RawMessage, error) {
	form := url.Values{}
	if status != nil {
		form.Set("status", *status)
	}
	if chapters != nil {
		form.Set("num_chapters_read", fmt.Sprint(*chapters))
	}
	if len(form) == 0 {
		return nil, errors.New("nothing to update")
	}
	code, body, err := c.doAPI(ctx, account, "PATCH", fmt.Sprintf("%s/manga/%d/my_list_status", apiBase, malID), form)
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("mal update failed (%d): %s", code, strings.TrimSpace(string(body)))
	}
	return json.RawMessage(body), nil
}

// resolveByTitles finds the canonical series for one MAL entry via
// its title set (MAL's main title + alternative titles, which the
// owner matches against our sources' titles and aliases). Candidates
// come from canonicals already in the DB, then from live source
// search + ingest. A candidate only counts when its MAL id — already
// stored, or stamped by a forced AniList bridge — EQUALS the entry's
// id: titles find, the id proves. bridgeBudget caps AniList lookups
// per request; unresolved entries simply retry on a later sync.
func (c *Client) resolveByTitles(ctx context.Context, malID int64, titles []string, bridgeBudget *int) (string, bool) {
	norms := map[string]bool{}
	var clean []string
	for _, t := range titles {
		if n := textutil.NormalizeTitle(t); n != "" && !norms[n] {
			norms[n] = true
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return "", false
	}
	seen := map[string]bool{}
	var candidates []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			candidates = append(candidates, id)
		}
	}
	for _, t := range clean {
		if rows, err := c.store.SearchSeries(t); err == nil {
			for _, r := range rows {
				add(r.ID)
			}
		}
	}
	if c.engine != nil {
		for _, t := range clean {
			for _, src := range source.ByPriority() {
				hits, err := src.Search(ctx, t)
				if err != nil {
					continue
				}
				n := 0
				for _, h := range hits {
					if norms[textutil.NormalizeTitle(h.Title)] {
						if cid, err := c.engine.IngestSeries(ctx, h); err == nil {
							add(cid)
							n++
						}
					}
					if n >= 2 {
						break
					}
				}
			}
		}
	}
	if len(candidates) > 6 {
		candidates = candidates[:6]
	}
	for _, cid := range candidates {
		row, err := c.store.GetSeries(cid)
		if err != nil || row == nil {
			continue
		}
		if row.MalID.Int64 == malID {
			return cid, true
		}
		if row.MalID.Int64 != 0 {
			continue // proven to be a different work
		}
		if c.engine == nil || *bridgeBudget <= 0 {
			continue
		}
		*bridgeBudget--
		if c.engine.Bridge(ctx, cid) == malID {
			return cid, true
		}
		// The bridge may have merged this canonical into the one
		// that actually carries the entry's id.
		if row2, err := c.store.SeriesByMalID(malID); err == nil && row2 != nil {
			return row2.ID, true
		}
	}
	return "", false
}

// ---------- small helpers ----------

// MAL's authorization dialog is pickier than RFC 7636 and has
// been seen rejecting PKCE challenges (and states) containing
// non-alphanumeric characters with a plain 400 when the user
// presses Allow, which made logins fail at random depending on
// the drawn characters. Alphanumerics only: the intersection of
// every charset MAL is known to accept.
const pkceChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

func randString(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = pkceChars[int(b[i])%len(pkceChars)]
	}
	return string(b)
}

// allowedOriginHosts is the set of hosts a redirect URI may be
// derived from: WEEB_ALLOWED_ORIGINS when set, else the known
// deployment + local dev origins.
func allowedOriginHosts() map[string]string {
	raw := os.Getenv("WEEB_ALLOWED_ORIGINS")
	origins := []string{"https://cloned.up.railway.app", "http://localhost:5173", "http://localhost:8078"}
	if raw != "" {
		origins = strings.Split(raw, ",")
	}
	out := map[string]string{}
	for _, o := range origins {
		o = strings.TrimSpace(o)
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			out[u.Host] = o
		}
	}
	return out
}

// redirectURI builds the OAuth callback URL (§1.2). When
// WEEB_PUBLIC_URL is set it is authoritative and forwarded headers
// are ignored entirely. Otherwise the URI is derived from the
// request (honouring Railway's proxy headers) ONLY when the host
// is in the allowlist; an unrecognized Host falls back to the
// first allowlisted origin instead of being trusted — a
// Host-header injection must not be able to steer the OAuth flow.
func (c *Client) redirectURI(r *http.Request) string {
	if c.publicURL != "" {
		return c.publicURL + "/api/mal/callback"
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	allowed := allowedOriginHosts()
	if _, ok := allowed[host]; !ok {
		for _, origin := range allowed {
			return origin + "/api/mal/callback"
		}
	}
	return proto + "://" + host + "/api/mal/callback"
}

// ---------- MAL sessions ----------
//
// The site has no accounts of its own; MyAnimeList is both the
// identity and the sync target. Logging in IS the MAL OAuth flow:
// a successful callback stores that visitor's tokens under their
// own account (links are per-account) and issues a signed
// session cookie (HMAC over the account name and an expiry, keyed
// by the server-only WEEB_SESSION_SECRET). Sync routes act on the
// session account's link only, so nobody is ever silently
// operating someone else's MAL — cross-account isolation is the
// hard invariant (see isolation_test.go). With no secret
// configured no session can be issued or verified, and the gate
// fails closed.

const sessionCookieName = "wc_session"
const sessionTTL = 90 * 24 * time.Hour

func (c *Client) sessionToken(account string, now time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(account)) + "." +
		strconv.FormatInt(now.Add(sessionTTL).Unix(), 10)
	mac := hmac.New(sha256.New, []byte(c.sessionSecret))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (c *Client) sessionAccount(r *http.Request) (string, bool) {
	if c.sessionSecret == "" {
		return "", false
	}
	ck, err := r.Cookie(sessionCookieName)
	if err != nil {
		return "", false
	}
	parts := strings.Split(ck.Value, ".")
	if len(parts) != 3 {
		return "", false
	}
	// Verify against the current secret, then the previous one
	// (rotation window, §4.4). Issuance always uses the current.
	verified := false
	for _, secret := range []string{c.sessionSecret, c.sessionSecretPrev} {
		if secret == "" {
			continue
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(parts[0] + "." + parts[1]))
		if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(parts[2])) == 1 {
			verified = true
			break
		}
	}
	if !verified {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	acc, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(acc) == 0 {
		return "", false
	}
	return string(acc), true
}

// unlocked reports whether this request carries a MAL session:
// the visitor has logged in with some MyAnimeList account. Sync
// then operates on THAT account's link; there is no site-wide
// account anymore.
func (c *Client) unlocked(r *http.Request) bool {
	_, ok := c.sessionAccount(r)
	return ok
}

// Unlocked exposes unlocked() to the httpapi package, which gates
// the catalog curation routes with the same owner session.
func (c *Client) Unlocked(r *http.Request) bool { return c.unlocked(r) }

func (c *Client) setSessionCookie(w http.ResponseWriter, r *http.Request, account string) {
	secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    c.sessionToken(account, time.Now()),
		Path:     "/",
		MaxAge:   int(sessionTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

func (c *Client) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// fetchAccountName reads the account name for a fresh access
// token. The OAuth callback uses it BEFORE storing anything, so a
// login for the wrong account can be refused without touching the
// owner's stored link.
func (c *Client) fetchAccountName(ctx context.Context, access string) (string, error) {
	name, _, err := c.fetchProfile(ctx, access)
	return name, err
}

// fetchProfile reads the @me profile (name + picture) for an
// access token.
func (c *Client) fetchProfile(ctx context.Context, access string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", apiBase+"/users/@me", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode != 200 {
		return "", "", fmt.Errorf("mal @me failed (%s)", resp.Status)
	}
	var me struct {
		Name    string `json:"name"`
		Picture string `json:"picture"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		return "", "", err
	}
	return me.Name, me.Picture, nil
}

// profileFor returns the account's MAL profile, fetching @me with
// the stored token on first use and serving the in-memory cache
// after that. Any failure yields the zero profile (callers fall
// back to the username alone) and is retried on the next call.
func (c *Client) profileFor(ctx context.Context, account string) malProfile {
	c.mu.Lock()
	p, ok := c.profiles[account]
	c.mu.Unlock()
	if ok {
		return p
	}
	tok, err := c.accessToken(ctx, account)
	if err != nil {
		return malProfile{}
	}
	name, picture, err := c.fetchProfile(ctx, tok)
	if err != nil {
		return malProfile{}
	}
	p = malProfile{name: name, picture: picture}
	c.mu.Lock()
	if c.profiles == nil {
		c.profiles = map[string]malProfile{}
	}
	c.profiles[account] = p
	c.mu.Unlock()
	return p
}
