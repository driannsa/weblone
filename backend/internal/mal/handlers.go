package mal

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// Register mounts the MAL routes on the app mux. Login and
// callback are open (they ARE the login); everything else sits
// behind the owner's MAL session. This is a single-user site
// (owner directive 2026-12-08): MAL sync serves the site owner
// only, the callback rejects any other MAL account, and gated
// routes act on the owner's link only.
func (c *Client) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/mal/status", c.handleStatus)
	mux.HandleFunc("GET /api/mal/login", c.handleLogin)
	mux.HandleFunc("GET /api/mal/callback", c.handleCallback)
	mux.HandleFunc("POST /api/mal/logout", c.handleLogout)
	mux.HandleFunc("POST /api/mal/unlink", c.Gate(c.handleUnlink))
	mux.HandleFunc("GET /api/mal/list", c.Gate(c.handleList))
	mux.HandleFunc("POST /api/mal/update", c.Gate(c.handleUpdate))
	mux.HandleFunc("POST /api/mal/resolve", c.Gate(c.handleResolve))
	mux.HandleFunc("POST /api/mal/resolve-titles", c.Gate(c.handleResolveTitles))
}

// Gate refuses requests that do not carry a MAL session. The
// httpapi package uses it for the catalog curation routes too:
// reading the site is public, changing it takes a login.
func (c *Client) Gate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !c.unlocked(r) {
			writeErr(w, http.StatusForbidden, "login required: log in with MyAnimeList in the Library")
			return
		}
		next(w, r)
	}
}

func (c *Client) handleStatus(w http.ResponseWriter, r *http.Request) {
	acc, hasSession := c.sessionAccount(r)
	out := map[string]any{"configured": c.Configured(), "unlocked": hasSession, "linked": false, "account": ""}
	if hasSession {
		out["account"] = acc
		if _, ok := c.load(acc); ok {
			out["linked"] = true
		}
	}
	writeJSON(w, out)
}

// handleLogout ends this device's owner session. The MAL link
// itself stays on the server; only the session cookie is cleared.
func (c *Client) handleLogout(w http.ResponseWriter, r *http.Request) {
	c.clearSessionCookie(w)
	writeJSON(w, map[string]any{"ok": true})
}

func (c *Client) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !c.Configured() {
		writeErr(w, http.StatusNotImplemented, "MAL sync is not configured on the server (MAL_CLIENT_ID / MAL_CLIENT_SECRET are unset)")
		return
	}
	c.mu.Lock()
	if c.pendings == nil {
		c.pendings = map[string]*pendingAuth{}
	}
	// Opportunistic cleanup so abandoned logins do not pile up.
	for st, old := range c.pendings {
		if time.Now().After(old.exp) {
			delete(c.pendings, st)
		}
	}
	p := &pendingAuth{verifier: randString(64), state: randString(32), exp: time.Now().Add(10 * time.Minute)}
	c.pendings[p.state] = p
	c.mu.Unlock()
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.id},
		"code_challenge":        {p.verifier}, // MAL: plain method, challenge == verifier
		"code_challenge_method": {"plain"},
		"state":                 {p.state},
		"redirect_uri":          {c.redirectURI(r)},
	}
	http.Redirect(w, r, authorizeURL+"?"+q.Encode(), http.StatusFound)
}

func (c *Client) handleCallback(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		http.Redirect(w, r, "/library?mal=error&reason="+url.QueryEscape(msg), http.StatusFound)
	}
	if !c.Configured() {
		fail("not configured")
		return
	}
	q := r.URL.Query()
	c.mu.Lock()
	p := c.pendings[q.Get("state")]
	delete(c.pendings, q.Get("state"))
	c.mu.Unlock()
	if p == nil || time.Now().After(p.exp) || q.Get("code") == "" {
		fail("login session expired or state mismatch, try again")
		return
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {q.Get("code")},
		"code_verifier": {p.verifier},
		"redirect_uri":  {c.redirectURI(r)},
	}
	t, err := c.tokenRequest(r.Context(), form)
	if err != nil {
		// Log the exact MAL error body server-side (plan §0.2):
		// the redirect reason stays generic so internals do not
		// leak into a URL the browser history keeps.
		log.Printf("mal callback: token exchange failed: %v", err)
		fail("MyAnimeList rejected the login, try again")
		return
	}
	name, err := c.fetchAccountName(r.Context(), t.access)
	if err != nil || name == "" {
		fail("could not verify the MyAnimeList account, try again")
		return
	}
	// Owner gate (owner directive 2026-12-08): this deployment
	// syncs ONLY the owner's MAL account. A login by anyone else
	// is refused here — no tokens are stored and no session is
	// issued — so a stranger who finds the site can never link
	// their account or reach the owner's library through it.
	if !c.isOwner(name) {
		log.Printf("mal callback: rejected non-owner login for account %q (owner-only site)", name)
		fail("owner only: MAL sync on this site is restricted to the site owner's account")
		return
	}
	t.account = name
	c.save(t)
	c.setSessionCookie(w, r, name)
	http.Redirect(w, r, "/library?mal=connected", http.StatusFound)
}

func (c *Client) handleUnlink(w http.ResponseWriter, r *http.Request) {
	acc, _ := c.sessionAccount(r)
	c.store.DeleteOAuthTokens(provider, acc)
	c.clearSessionCookie(w)
	writeJSON(w, map[string]any{"linked": false})
}

func (c *Client) handleList(w http.ResponseWriter, r *http.Request) {
	acc, _ := c.sessionAccount(r)
	entries, err := c.listAll(r.Context(), acc)
	if err != nil {
		if err == errNotLinked {
			writeErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"data": entries})
}

type updateRequest struct {
	MalID           int64   `json:"mal_id"`
	Status          *string `json:"status"`
	NumChaptersRead *int    `json:"num_chapters_read"`
}

func (c *Client) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req updateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MalID <= 0 {
		writeErr(w, http.StatusBadRequest, "mal_id required")
		return
	}
	acc, _ := c.sessionAccount(r)
	out, err := c.updateStatus(r.Context(), acc, req.MalID, req.Status, req.NumChaptersRead)
	if err != nil {
		if err == errNotLinked {
			writeErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(out)
}

type resolveTitlesRequest struct {
	Entries []struct {
		MalID  int64    `json:"mal_id"`
		Titles []string `json:"titles"`
	} `json:"entries"`
}

// handleResolveTitles is the title fallback for tracker entries the
// id map doesn't know: each entry's MAL title set (main + JP + EN +
// synonyms) is matched against the catalog, and a match is accepted
// only when the candidate's MAL id verifies equal. Batched at 15
// entries per call; the bridge budget is shared across the batch.
func (c *Client) handleResolveTitles(w http.ResponseWriter, r *http.Request) {
	var req resolveTitlesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request body")
		return
	}
	if len(req.Entries) > 15 {
		req.Entries = req.Entries[:15]
	}
	budget := 24
	matches := map[string]any{}
	for _, e := range req.Entries {
		if e.MalID <= 0 {
			continue
		}
		if cid, ok := c.resolveByTitles(r.Context(), e.MalID, e.Titles, &budget); ok {
			if row, err := c.store.GetSeries(cid); err == nil && row != nil {
				matches[fmt.Sprint(e.MalID)] = map[string]any{
					"series_id": cid, "title": row.DisplayTitle, "cover": row.CoverURL,
				}
			}
		}
	}
	writeJSON(w, map[string]any{"matches": matches})
}

type resolveRequest struct {
	SeriesIDs []string `json:"series_ids"`
	MalIDs    []int64  `json:"mal_ids"`
}

// handleResolve maps between canonical series and MAL ids, in both
// directions: library series -> mal id (for pushing), and mal id ->
// canonical series (for importing tracker-only entries).
func (c *Client) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req resolveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request body")
		return
	}
	series := map[string]any{}
	for _, id := range req.SeriesIDs {
		row, err := c.store.GetSeries(id)
		if err != nil || row == nil {
			continue
		}
		series[id] = map[string]any{
			"mal_id": row.MalID.Int64, "anilist_id": row.AnilistID.Int64,
			"title": row.DisplayTitle, "cover": row.CoverURL,
		}
	}
	byMal := map[string]any{}
	for _, mid := range req.MalIDs {
		row, err := c.store.SeriesByMalID(mid)
		if err != nil || row == nil {
			continue
		}
		byMal[fmt.Sprint(mid)] = map[string]any{
			"series_id": row.ID, "title": row.DisplayTitle, "cover": row.CoverURL,
		}
	}
	writeJSON(w, map[string]any{"series": series, "by_mal": byMal})
}
