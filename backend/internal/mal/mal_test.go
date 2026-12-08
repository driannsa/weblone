package mal

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/store"
)

// mockMAL is a tiny stand-in for myanimelist.net + api.myanimelist.net.
type mockMAL struct {
	t             *testing.T
	meName        string
	tokenForms    []url.Values
	patchForms    []url.Values
	patchAuth     []string
	listCalls     int
	listFields    string
	meCalls       int
	failFirstList bool
}

func (m *mockMAL) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		cp := url.Values{}
		for k, v := range r.Form {
			cp[k] = v
		}
		m.tokenForms = append(m.tokenForms, cp)
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "acc-" + cp.Get("grant_type"),
			"refresh_token": "ref-new",
			"expires_in":    2678400,
		})
	})
	mux.HandleFunc("/v2/users/@me", func(w http.ResponseWriter, r *http.Request) {
		m.meCalls++
		name := m.meName
		if name == "" {
			name = "rooks"
		}
		io.WriteString(w, `{"id":7,"name":"`+name+`","picture":"https://cdn.myanimelist.net/images/useravatars/7.jpg"}`)
	})
	mux.HandleFunc("/v2/users/@me/mangalist", func(w http.ResponseWriter, r *http.Request) {
		m.listCalls++
		// Paging "next" URLs are built by this mock without the
		// fields param; keep the first page's value.
		if f := r.URL.Query().Get("fields"); f != "" {
			m.listFields = f
		}
		if m.failFirstList && m.listCalls == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"invalid_token"}`)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			io.WriteString(w, `{"data":[{"node":{"id":2,"title":"B","num_chapters":10},"list_status":{"status":"reading","num_chapters_read":3}}]}`)
			return
		}
		next := "http://" + r.Host + "/v2/users/@me/mangalist?page=2"
		io.WriteString(w, `{"data":[{"node":{"id":1,"title":"A","num_chapters":0,"main_picture":{"medium":"https://cdn.myanimelist.net/images/manga/1-med.jpg","large":"https://cdn.myanimelist.net/images/manga/1-large.jpg"},"alternative_titles":{"en":"A EN","ja":"A JP","synonyms":["A Syn"]}},"list_status":{"status":"reading","num_chapters_read":5}}],"paging":{"next":"`+next+`"}}`)
	})
	mux.HandleFunc("/v2/manga/9/my_list_status", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		cp := url.Values{}
		for k, v := range r.Form {
			cp[k] = v
		}
		m.patchForms = append(m.patchForms, cp)
		m.patchAuth = append(m.patchAuth, r.Header.Get("Authorization"))
		io.WriteString(w, `{"status":"reading","num_chapters_read":8}`)
	})
	return mux
}

func newTestClient(t *testing.T) (*Client, *mockMAL, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	m := &mockMAL{t: t}
	srv := httptest.NewServer(m.handler())
	// The paging "next" URL must land back on the mock: rewrite the
	// placeholder by pointing listAll at a URL the mock recognizes.
	oldToken, oldAPI, oldAuth := tokenURL, apiBase, authorizeURL
	tokenURL = srv.URL + "/token"
	apiBase = srv.URL + "/v2"
	authorizeURL = srv.URL + "/authorize"
	t.Cleanup(func() { tokenURL, apiBase, authorizeURL = oldToken, oldAPI, oldAuth })
	c := &Client{store: st, http: srv.Client(), id: "cid", secret: "csecret", sessionSecret: "test-secret"}
	return c, m, srv
}

// sessionReq builds a request carrying an owner session cookie
// for the given account, the way a logged-in browser does.
func sessionReq(c *Client, account, method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: c.sessionToken(account, time.Now())})
	return r
}

func TestOAuthFlowAndVerbatimChallenge(t *testing.T) {
	c, m, _ := newTestClient(t)
	mux := http.NewServeMux()
	c.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "http://app.example/api/mal/login", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login: status %d, want 302", rec.Code)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	q := loc.Query()
	if q.Get("client_id") != "cid" || q.Get("code_challenge_method") != "plain" {
		t.Fatalf("login redirect params wrong: %v", q)
	}
	challenge, state := q.Get("code_challenge"), q.Get("state")
	if len(challenge) < 43 || state == "" {
		t.Fatalf("challenge/state malformed: %q %q", challenge, state)
	}
	if !strings.HasSuffix(q.Get("redirect_uri"), "/api/mal/callback") {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET",
		"http://app.example/api/mal/callback?code=abc&state="+state, nil))
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "mal=connected") {
		t.Fatalf("callback: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(m.tokenForms) != 1 {
		t.Fatalf("token calls = %d, want 1", len(m.tokenForms))
	}
	f := m.tokenForms[0]
	if f.Get("grant_type") != "authorization_code" || f.Get("code_verifier") != challenge {
		t.Fatalf("exchange form: grant=%q verifier matches challenge: %v",
			f.Get("grant_type"), f.Get("code_verifier") == challenge)
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok {
		t.Fatalf("stored tokens for rooks: ok=%v", ok)
	}
	// The completed login also issues the session cookie.
	found := false
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName && ck.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("callback set no session cookie")
	}
}

func TestListPagingAndRefreshOn401(t *testing.T) {
	c, m, _ := newTestClient(t)
	c.store.SaveOAuthTokens(provider, "acc-old", "ref-old",
		time.Now().Unix()+86400, "rooks")
	m.failFirstList = true
	entries, err := c.listAll(t.Context(), "rooks")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Node.ID != 1 || entries[1].Node.ID != 2 {
		t.Fatalf("entries = %+v, want pages 1+2 combined", entries)
	}
	at := entries[0].Node.AlternativeTitles
	if at.En != "A EN" || at.Ja != "A JP" || len(at.Synonyms) != 1 || at.Synonyms[0] != "A Syn" {
		t.Fatalf("alternative_titles not parsed: %+v", at)
	}
	// main_picture is requested (cover fallback for series our
	// sources don't carry) and parsed in both sizes.
	if !strings.Contains(m.listFields, "main_picture") {
		t.Fatalf("mangalist fields = %q, want main_picture included", m.listFields)
	}
	mp := entries[0].Node.MainPicture
	if mp.Medium != "https://cdn.myanimelist.net/images/manga/1-med.jpg" ||
		mp.Large != "https://cdn.myanimelist.net/images/manga/1-large.jpg" {
		t.Fatalf("main_picture not parsed: %+v", mp)
	}
	grants := 0
	for _, f := range m.tokenForms {
		if f.Get("grant_type") == "refresh_token" {
			grants++
		}
	}
	if grants != 1 {
		t.Fatalf("refresh grants = %d, want 1 (token forms: %v)", grants, m.tokenForms)
	}
	if acc, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok || acc != "acc-refresh_token" {
		t.Fatalf("stored access after refresh = %q", acc)
	}
}

func TestUpdateSendsOnlyGivenFields(t *testing.T) {
	c, m, _ := newTestClient(t)
	c.store.SaveOAuthTokens(provider, "acc-x", "ref-x", time.Now().Unix()+86400, "rooks")
	status := "reading"
	chapters := 8
	if _, err := c.updateStatus(t.Context(), "rooks", 9, &status, &chapters); err != nil {
		t.Fatal(err)
	}
	if len(m.patchForms) != 1 {
		t.Fatalf("patch calls = %d", len(m.patchForms))
	}
	f := m.patchForms[0]
	if f.Get("status") != "reading" || f.Get("num_chapters_read") != "8" {
		t.Fatalf("patch form = %v", f)
	}
	if m.patchAuth[0] != "Bearer acc-x" {
		t.Fatalf("patch auth = %q", m.patchAuth[0])
	}
	// Chapters-only update must not send a status.
	if _, err := c.updateStatus(t.Context(), "rooks", 9, nil, &chapters); err != nil {
		t.Fatal(err)
	}
	if _, sent := m.patchForms[1]["status"]; sent {
		t.Fatalf("status sent on chapters-only update: %v", m.patchForms[1])
	}
}

// Title fallback: a canonical whose MAL id is already stamped is
// found by title and accepted; the same title with a different MAL
// id is rejected (proven different work), and an unknown title
// matches nothing.
func TestResolveTitlesVerifiesByID(t *testing.T) {
	t.Setenv("WEEB_NO_BRIDGE", "1")
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	eng := merge.New(st, http.DefaultClient)
	cid, err := eng.IngestSeries(t.Context(), source.Series{
		SourceID: "fakebase", SourceSeriesID: "b1",
		Title: "Title A", Author: "Some Author", Year: 2020, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	st.SetSeriesMalID(cid, 4242)

	c := &Client{store: st, engine: eng, http: http.DefaultClient, sessionSecret: "test-secret"}
	mux := http.NewServeMux()
	c.Register(mux)
	st.SaveOAuthTokens(provider, "acc-x", "ref-x", time.Now().Unix()+86400, "rooks")
	body := `{"entries":[
		{"mal_id":4242,"titles":["Title A"]},
		{"mal_id":9999,"titles":["Title A"]},
		{"mal_id":5555,"titles":["No Such Series"]}
	]}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "rooks", "POST", "/api/mal/resolve-titles", bytes.NewReader([]byte(body))))
	if rec.Code != 200 {
		t.Fatalf("resolve-titles: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Matches map[string]struct {
			SeriesID string `json:"series_id"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.Matches["4242"].SeriesID; got != cid {
		t.Fatalf("match for 4242 = %q, want canonical %q", got, cid)
	}
	if _, bad := out.Matches["9999"]; bad {
		t.Fatal("9999 must not match: same title, different MAL id")
	}
	if _, bad := out.Matches["5555"]; bad {
		t.Fatal("5555 must not match an unknown title")
	}
}

func TestUnconfiguredAndUnlinked(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{store: st, http: http.DefaultClient, sessionSecret: "test-secret"}
	if c.Configured() {
		t.Fatal("client with no env should be unconfigured")
	}
	mux := http.NewServeMux()
	c.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mal/status", nil))
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["configured"] != false || body["linked"] != false || body["unlocked"] != false {
		t.Fatalf("status body = %v", body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mal/login", nil))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured login: %d, want 501", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mal/list", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sessionless list: %d, want 403", rec.Code)
	}
}

func TestSessionGate(t *testing.T) {
	c, _, _ := newTestClient(t)
	mux := http.NewServeMux()
	c.Register(mux)
	status := func(req *http.Request) map[string]any {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body)
		return body
	}
	// Logged out: status reveals nothing, gated routes refuse.
	body := status(httptest.NewRequest("GET", "/api/mal/status", nil))
	if body["unlocked"] != false || body["linked"] != false || body["account"] != "" {
		t.Fatalf("logged-out status = %v", body)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mal/list", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sessionless list: %d, want 403", rec.Code)
	}
	// A session for an account with no link: logged in, not
	// linked; the list passes the gate but finds no link (401).
	body = status(sessionReq(c, "ghost", "GET", "/api/mal/status", nil))
	if body["unlocked"] != true || body["linked"] != false || body["account"] != "ghost" {
		t.Fatalf("ghost status = %v", body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "ghost", "GET", "/api/mal/list", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("ghost list: %d, want 401 (past the gate, no link)", rec.Code)
	}
	// Link rooks: the rooks session sees it and lists fine, the
	// ghost session still sees no link of its own.
	c.store.SaveOAuthTokens(provider, "acc-x", "ref-x", time.Now().Unix()+86400, "rooks")
	body = status(sessionReq(c, "rooks", "GET", "/api/mal/status", nil))
	if body["unlocked"] != true || body["linked"] != true || body["account"] != "rooks" {
		t.Fatalf("rooks status = %v", body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "rooks", "GET", "/api/mal/list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("rooks list: %d %s", rec.Code, rec.Body.String())
	}
	body = status(sessionReq(c, "ghost", "GET", "/api/mal/status", nil))
	if body["linked"] != false {
		t.Fatalf("ghost sees a link: %v", body)
	}
	// Logout clears the session cookie.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mal/logout", nil))
	cleared := false
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName && ck.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the session cookie")
	}
}

func TestSecondAccountEnrollsSeparately(t *testing.T) {
	c, m, _ := newTestClient(t)
	mux := http.NewServeMux()
	c.Register(mux)
	login := func() {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "http://app.example/api/mal/login", nil))
		loc, _ := url.Parse(rec.Header().Get("Location"))
		state := loc.Query().Get("state")
		if state == "" {
			t.Fatal("login issued no state")
		}
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET",
			"http://app.example/api/mal/callback?code=abc&state="+state, nil))
		if !strings.Contains(rec.Header().Get("Location"), "mal=connected") {
			t.Fatalf("callback: -> %q, want mal=connected", rec.Header().Get("Location"))
		}
	}
	// First account enrolls (the mock answers as "rooks")...
	login()
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok {
		t.Fatal("rooks not enrolled")
	}
	// ...then a second, different MAL account enrolls the same
	// way, and the first account's link is untouched.
	m.meName = "mallory"
	login()
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "mallory"); !ok {
		t.Fatal("mallory not enrolled")
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok {
		t.Fatal("rooks link lost after mallory enrolled")
	}
	// Unlinking one account leaves the other alone.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "mallory", "POST", "/api/mal/unlink", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("mallory unlink: %d", rec.Code)
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "mallory"); ok {
		t.Fatal("mallory link not deleted")
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok {
		t.Fatal("rooks link deleted by mallory's unlink")
	}
}

// MAL's dialog rejects PKCE material containing non-alphanumeric
// characters at random, so everything randString produces for the
// OAuth flow (the PKCE verifier/challenge and the state) must
// stay strictly alphanumeric.
func TestRandStringCharsetIsMALAccepted(t *testing.T) {
	for i := 0; i < 200; i++ {
		v := randString(64)
		for _, ch := range v {
			ok := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
			if !ok {
				t.Fatalf("randString produced %q in %q", ch, v)
			}
		}
	}
}

// The rail's account row needs the MAL avatar: /status carries
// the @me picture for a linked account, fetched once and then
// served from the per-account cache.
func TestStatusCarriesProfilePicture(t *testing.T) {
	c, m, _ := newTestClient(t)
	mux := http.NewServeMux()
	c.Register(mux)
	c.store.SaveOAuthTokens(provider, "acc-1", "ref-1",
		time.Now().Unix()+86400, "rooks")

	get := func() map[string]any {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, sessionReq(c, "rooks", "GET", "http://app.example/api/mal/status", nil))
		if rec.Code != 200 {
			t.Fatalf("status: %d", rec.Code)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := get()
	if out["linked"] != true || out["account"] != "rooks" {
		t.Fatalf("status = %v, want linked rooks", out)
	}
	if out["picture"] != "https://cdn.myanimelist.net/images/useravatars/7.jpg" {
		t.Fatalf("status picture = %v, want the @me picture", out["picture"])
	}
	get()
	if m.meCalls != 1 {
		t.Fatalf("@me calls = %d, want 1 (profile cached per account)", m.meCalls)
	}
}
