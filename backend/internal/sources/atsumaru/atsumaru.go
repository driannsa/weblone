package atsumaru

// Package atsumaru is the Atsumaru (atsu.moe) source adapter
// (docs/AGGREGATOR-RECON-2026-12-15.md; Owner opened Phase D
// 2026-12-19, priority 2 — preferred over MangaPill/ProjectSuki,
// below WeebCentral).
//
// Atsumaru is a Comick-descendant aggregator with a real
// unauthenticated JSON API and self-hosted AVIF pages on
// cdn.atsu.moe. Search is a Typesense proxy; series metadata,
// the full chapter list and reader pages are plain JSON GETs.
//
// Quirks (verified 2026-12-19 from sandbox + hermes):
//   - Cloudflare 403s python-urllib on /collections (TLS
//     fingerprint); a Go client with a browser UA passes from
//     hermes, where production runs. Keep the Go client shape.
//   - The chapter list keeps one row per scanlator per number
//     (Solo Leveling: 1,405 rows / 201 distinct numbers / 7
//     scanlators). Chapters dedupes to one variant per number,
//     ranked by scanlator score, then scanlator chapter count,
//     then page count.
//   - Page counts are known up front (allChapters carries
//     pageCount), unlike the scrape sources.
//   - Catalog mixes novels and adult titles; search filters to
//     comics (medium:=Comic, hidden excluded). Adult comics are
//     not filtered, consistent with ProjectSuki.
//   - Latest (/api/home2/recentlyUpdated) carries no chapter
//     info; svcLatest resolves the chapter link from the merged
//     DB and background-syncs unknown series.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"weebclone/internal/source"
)

const (
	atBase = "https://atsu.moe"
	atCDN  = "https://cdn.atsu.moe"
	atUA   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// Source is the Atsumaru adapter.
type Source struct{}

func (Source) ID() string    { return "atsumaru" }
func (Source) Name() string  { return "Atsumaru" }
func (Source) Priority() int { return 2 }

// ---------- fetching ----------

var atTransport = &http.Transport{
	MaxIdleConns:          200,
	MaxIdleConnsPerHost:   32,
	MaxConnsPerHost:       64,
	ForceAttemptHTTP2:     true,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	IdleConnTimeout:       90 * time.Second,
}

var atHTTP = &http.Client{Timeout: 25 * time.Second, Transport: atTransport}

// atBaseURL is swappable in tests.
var atBaseURL = atBase

func atGetJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, atBaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", atUA)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", atBase+"/")
	resp, err := atHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("atsumaru: GET %s: %s", path, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("atsumaru: GET %s: %w", path, err)
	}
	return nil
}

// atCoverURL normalizes the API's poster path shapes
// ("/static/posters/x.jpg" from search, "posters/x.jpg" from the
// series page) onto the CDN.
func atCoverURL(poster string) string {
	poster = strings.TrimSpace(poster)
	if poster == "" {
		return ""
	}
	if strings.HasPrefix(poster, "http://") || strings.HasPrefix(poster, "https://") {
		return poster
	}
	poster = strings.TrimPrefix(poster, "/")
	if !strings.HasPrefix(poster, "static/") {
		poster = "static/" + poster
	}
	return atCDN + "/" + poster
}

func atAltTitles(title string, names []string) []string {
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(title)): true}
	out := []string{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		k := strings.ToLower(n)
		if n == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, n)
		if len(out) >= 20 {
			break
		}
	}
	return out
}

// ---------- search (Typesense proxy) ----------

type atSearchDoc struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	OtherNames []string `json:"otherNames"`
	Authors    []string `json:"authors"`
	Poster     string   `json:"poster"`
	Status     string   `json:"status"`
	Type       string   `json:"type"`
	Year       int      `json:"year"`
	Tags       []string `json:"tags"`
	Synopsis   string   `json:"synopsis"`
}

type atSearchResp struct {
	Hits []struct {
		Document atSearchDoc `json:"document"`
	} `json:"hits"`
}

func atParseSearch(resp *atSearchResp) []source.Series {
	out := []source.Series{}
	seen := map[string]bool{}
	for _, h := range resp.Hits {
		d := h.Document
		if d.ID == "" || d.Title == "" || seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		out = append(out, source.Series{
			SourceID:       "atsumaru",
			SourceSeriesID: d.ID,
			URL:            atBase + "/manga/" + d.ID,
			Title:          d.Title,
			AltTitles:      atAltTitles(d.Title, d.OtherNames),
			Author:         strings.Join(d.Authors, ", "),
			Year:           d.Year,
			Status:         d.Status,
			Kind:           d.Type,
			Description:    d.Synopsis,
			CoverURL:       atCoverURL(d.Poster),
			Tags:           d.Tags,
		})
	}
	return out
}

func (Source) Search(ctx context.Context, q string) ([]source.Series, error) {
	params := url.Values{
		"q":                {q},
		"query_by":         {"title,englishTitle,otherNames,authors,acronyms"},
		"query_by_weights": {"4,3,2,2,1"},
		"filter_by":        {"hidden:!=true && medium:=Comic"},
		"page":             {"1"},
		"per_page":         {"24"},
		"infix":            {"off,off,fallback,off,off"},
	}
	var resp atSearchResp
	if err := atGetJSON(ctx, "/collections/manga/documents/search?"+params.Encode(), &resp); err != nil {
		return nil, err
	}
	return atParseSearch(&resp), nil
}

// ---------- series page ----------

type atScanlator struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Score        int    `json:"score"`
	ChapterCount int    `json:"chapterCount"`
}

type atMangaPage struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	EnglishTitle *string  `json:"englishTitle"`
	OtherNames   []string `json:"otherNames"`
	Synopsis     string   `json:"synopsis"`
	AnilistID    string   `json:"anilistId"`
	Status       string   `json:"status"`
	Type         string   `json:"type"`
	Released     int64    `json:"released"` // ms epoch
	Poster       struct {
		Image string `json:"image"`
	} `json:"poster"`
	Authors []struct {
		Name string `json:"name"`
		Type string `json:"type"` // Author | Artist
	} `json:"authors"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Scanlators []atScanlator `json:"scanlators"`
}

type atPageResp struct {
	MangaPage *atMangaPage `json:"mangaPage"`
}

// Series page cache: Series() and Chapters() (scanlator ranking)
// share one fetch, like the ProjectSuki adapter.
type atCacheEntry struct {
	page *atMangaPage
	at   time.Time
}

var (
	atCacheMu sync.Mutex
	atCache   = map[string]atCacheEntry{}
)

func atSeriesPageFetch(ctx context.Context, mangaID string) (*atMangaPage, error) {
	atCacheMu.Lock()
	if e, ok := atCache[mangaID]; ok && time.Since(e.at) < 10*time.Minute {
		atCacheMu.Unlock()
		return e.page, nil
	}
	atCacheMu.Unlock()
	var resp atPageResp
	if err := atGetJSON(ctx, "/api/manga/page?id="+url.QueryEscape(mangaID), &resp); err != nil {
		return nil, err
	}
	if resp.MangaPage == nil || resp.MangaPage.Title == "" {
		return nil, fmt.Errorf("atsumaru: series %s not found", mangaID)
	}
	atCacheMu.Lock()
	atCache[mangaID] = atCacheEntry{page: resp.MangaPage, at: time.Now()}
	atCacheMu.Unlock()
	return resp.MangaPage, nil
}

func atParseSeries(mp *atMangaPage, mangaID string) *source.Series {
	ss := &source.Series{
		SourceID:       "atsumaru",
		SourceSeriesID: mangaID,
		URL:            atBase + "/manga/" + mangaID,
		Title:          mp.Title,
		Status:         mp.Status,
		Kind:           mp.Type,
		Description:    mp.Synopsis,
		CoverURL:       atCoverURL(mp.Poster.Image),
	}
	names := []string{}
	if mp.EnglishTitle != nil && *mp.EnglishTitle != "" {
		names = append(names, *mp.EnglishTitle)
	}
	names = append(names, mp.OtherNames...)
	ss.AltTitles = atAltTitles(mp.Title, names)
	var authors, artists []string
	seenName := map[string]bool{}
	for _, a := range mp.Authors {
		k := a.Type + ":" + a.Name
		if a.Name == "" || seenName[k] {
			continue
		}
		seenName[k] = true
		if strings.EqualFold(a.Type, "Artist") {
			artists = append(artists, a.Name)
		} else {
			authors = append(authors, a.Name)
		}
	}
	ss.Author = strings.Join(authors, ", ")
	ss.Artist = strings.Join(artists, ", ")
	for _, g := range mp.Genres {
		if g.Name != "" {
			ss.Tags = append(ss.Tags, g.Name)
		}
	}
	if mp.Released > 0 {
		ss.Year = time.UnixMilli(mp.Released).UTC().Year()
	}
	if id, err := strconv.ParseInt(strings.TrimSpace(mp.AnilistID), 10, 64); err == nil {
		ss.AnilistID = id
	}
	return ss
}

func (Source) Series(ctx context.Context, mangaID string) (*source.Series, error) {
	mp, err := atSeriesPageFetch(ctx, mangaID)
	if err != nil {
		return nil, err
	}
	return atParseSeries(mp, mangaID), nil
}

// ---------- chapters ----------

type atChapterRow struct {
	ID                string  `json:"id"`
	ScanlationMangaID string  `json:"scanlationMangaId"`
	Title             string  `json:"title"`
	Number            float64 `json:"number"`
	CreatedAt         int64   `json:"createdAt"` // ms epoch
	PageCount         int     `json:"pageCount"`
}

type atAllChaptersResp struct {
	Chapters []atChapterRow `json:"chapters"`
}

func atNumLabel(n float64) string {
	return "Chapter " + strconv.FormatFloat(n, 'f', -1, 64)
}

// atChapterTitle keeps the scanlator credit in the title, like
// ProjectSuki's group suffix. A bare "Chapter N" / "# N" /
// "Episode N" upstream title carries nothing, so only the
// credit remains.
func atChapterTitle(row atChapterRow, scanlator string) string {
	title := strings.TrimSpace(row.Title)
	num := strconv.FormatFloat(row.Number, 'f', -1, 64)
	for _, bare := range []string{"Chapter " + num, "# " + num, "#" + num, "Episode " + num, num} {
		if strings.EqualFold(title, bare) {
			title = ""
			break
		}
	}
	if scanlator != "" {
		if title != "" {
			title += " (" + scanlator + ")"
		} else {
			title = "(" + scanlator + ")"
		}
	}
	return title
}

// atDedupeChapters collapses the per-scanlator rows to one
// variant per chapter number. A substantially thinner copy is
// dropped first (some scanlators renumber side stories into the
// main sequence — Solo Leveling ch.200 is a 15-page side story
// from the top-scored scanlator vs the 49-page main chapter);
// among comparably full copies, highest scanlator score wins,
// then the scanlator with the most chapters, then the fuller
// copy, then the newest upload.
func atDedupeChapters(mangaID string, rows []atChapterRow, scanlators []atScanlator) []source.Chapter {
	rank := map[string]atScanlator{}
	for _, s := range scanlators {
		rank[s.ID] = s
	}
	better := func(a, b atChapterRow) bool {
		sa, sb := rank[a.ScanlationMangaID], rank[b.ScanlationMangaID]
		if sa.Score != sb.Score {
			return sa.Score > sb.Score
		}
		if sa.ChapterCount != sb.ChapterCount {
			return sa.ChapterCount > sb.ChapterCount
		}
		if a.PageCount != b.PageCount {
			return a.PageCount > b.PageCount
		}
		return a.CreatedAt > b.CreatedAt
	}
	maxPages := map[float64]int{}
	for _, row := range rows {
		if row.PageCount > maxPages[row.Number] {
			maxPages[row.Number] = row.PageCount
		}
	}
	best := map[float64]atChapterRow{}
	for _, row := range rows {
		if row.ID == "" {
			continue
		}
		if max := maxPages[row.Number]; max > 0 {
			tolerance := 2
			if t := int(float64(max) * 0.20); t > tolerance {
				tolerance = t
			}
			if row.PageCount < max-tolerance {
				continue
			}
		}
		if cur, ok := best[row.Number]; !ok || better(row, cur) {
			best[row.Number] = row
		}
	}
	out := make([]source.Chapter, 0, len(best))
	for _, row := range best {
		num := row.Number
		var published *time.Time
		if row.CreatedAt > 0 {
			t := time.UnixMilli(row.CreatedAt).UTC()
			published = &t
		}
		out = append(out, source.Chapter{
			SourceID:        "atsumaru",
			SourceChapterID: mangaID + "/" + row.ID,
			SourceSeriesID:  mangaID,
			Label:           atNumLabel(num),
			Number:          &num,
			Title:           atChapterTitle(row, rank[row.ScanlationMangaID].Name),
			PageCount:       row.PageCount,
			PublishedAt:     published,
		})
	}
	sort.Slice(out, func(i, j int) bool { return *out[i].Number > *out[j].Number })
	return out
}

func (Source) Chapters(ctx context.Context, mangaID string) ([]source.Chapter, error) {
	var resp atAllChaptersResp
	if err := atGetJSON(ctx, "/api/manga/allChapters?mangaId="+url.QueryEscape(mangaID), &resp); err != nil {
		return nil, err
	}
	// Scanlator ranking comes from the series page; a failure
	// there only loses the ranking, not the chapter list.
	var scanlators []atScanlator
	if mp, err := atSeriesPageFetch(ctx, mangaID); err == nil {
		scanlators = mp.Scanlators
	}
	return atDedupeChapters(mangaID, resp.Chapters, scanlators), nil
}

// ---------- pages ----------

type atReadResp struct {
	ReadChapter *struct {
		Pages []struct {
			Image  string `json:"image"`
			Number int    `json:"number"`
		} `json:"pages"`
	} `json:"readChapter"`
}

func (Source) Pages(ctx context.Context, sourceChapterID string) ([]string, error) {
	parts := strings.Split(sourceChapterID, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("atsumaru: bad chapter id %q", sourceChapterID)
	}
	mangaID, chapterID := parts[0], parts[1]
	params := url.Values{"mangaId": {mangaID}, "chapterId": {chapterID}}
	var resp atReadResp
	if err := atGetJSON(ctx, "/api/read/chapter?"+params.Encode(), &resp); err != nil {
		return nil, err
	}
	if resp.ReadChapter == nil || len(resp.ReadChapter.Pages) == 0 {
		return nil, fmt.Errorf("atsumaru: no pages found for chapter %s", sourceChapterID)
	}
	pages := resp.ReadChapter.Pages
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Number < pages[j].Number })
	out := make([]string, 0, len(pages))
	for _, p := range pages {
		if p.Image == "" {
			continue
		}
		if strings.HasPrefix(p.Image, "http://") || strings.HasPrefix(p.Image, "https://") {
			out = append(out, p.Image)
		} else {
			out = append(out, atCDN+"/"+strings.TrimPrefix(p.Image, "/"))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("atsumaru: no pages found for chapter %s", sourceChapterID)
	}
	return out, nil
}

// ---------- latest / hot (home2 feeds) ----------

type atHomeItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Image  string `json:"image"`
	Type   string `json:"type"`
	Medium string `json:"medium"`
}

type atHomeResp struct {
	Items []atHomeItem `json:"items"`
}

func atParseHome(resp *atHomeResp) []source.Series {
	out := []source.Series{}
	seen := map[string]bool{}
	for _, it := range resp.Items {
		if it.ID == "" || it.Title == "" || seen[it.ID] {
			continue
		}
		if it.Medium != "" && it.Medium != "Comic" {
			continue
		}
		seen[it.ID] = true
		out = append(out, source.Series{
			SourceID:       "atsumaru",
			SourceSeriesID: it.ID,
			URL:            atBase + "/manga/" + it.ID,
			Title:          it.Title,
			Kind:           it.Type,
			CoverURL:       atCoverURL(it.Image),
		})
	}
	return out
}

// Latest serves /api/home2/recentlyUpdated (page 1 only). The
// feed carries no chapter info, so Update.Chapter is empty and
// the caller resolves the newest merged chapter from the DB
// (svcLatest); series not yet synced are skipped there and
// kicked to background sync. Cached 5 minutes: the home feed is
// the most-hit page and the list changes slowly.
var (
	atLatestMu    sync.Mutex
	atLatestCache []source.Update
	atLatestAt    time.Time
)

func (Source) Latest(ctx context.Context, page int) ([]source.Update, error) {
	if page > 1 {
		return []source.Update{}, nil
	}
	atLatestMu.Lock()
	if atLatestCache != nil && time.Since(atLatestAt) < 5*time.Minute {
		out := atLatestCache
		atLatestMu.Unlock()
		return out, nil
	}
	atLatestMu.Unlock()
	var resp atHomeResp
	if err := atGetJSON(ctx, "/api/home2/recentlyUpdated", &resp); err != nil {
		return nil, err
	}
	out := []source.Update{}
	for _, ss := range atParseHome(&resp) {
		out = append(out, source.Update{Series: ss})
	}
	atLatestMu.Lock()
	atLatestCache, atLatestAt = out, time.Now()
	atLatestMu.Unlock()
	return out, nil
}

// Hot serves /api/home2/popular. svcHot is WeebCentral-only
// today; this exists for the ListSource contract.
func (Source) Hot(ctx context.Context, sort string) ([]source.Series, error) {
	var resp atHomeResp
	if err := atGetJSON(ctx, "/api/home2/popular", &resp); err != nil {
		return nil, err
	}
	return atParseHome(&resp), nil
}
