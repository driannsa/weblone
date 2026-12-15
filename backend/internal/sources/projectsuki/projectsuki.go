package projectsuki

// Package projectsuki is the Project Suki source adapter
// (docs/AGGREGATOR-RECON-2026-12-15.md, Phase A addendum;
// Owner gate pick 2026-12-15: scanlator-direct first).
//
// Project Suki (projectsuki.com) is a scanlator upload hub:
// chapters carry the scanlation group per chapter, uploads are
// same-day fresh, and everything is plain server-rendered HTML
// with no Turnstile or account gate. Search, series metadata +
// chapter list, and reader pages all fetch with a browser UA.
//
// Quirks (verified 2026-12-15 from hermes):
//   - Metadata-only books exist (a series page with zero
//     chapters); Chapters returns empty for those, merge copes.
//   - No MAL/AniList IDs; matching leans on title/alt titles.
//   - Reader shows one page per URL /read/<book>/<chapter>/<n>;
//     page count comes from the overflow redirect
//     (/read/<book>/<chapter>/999 -> 302 to the last page).
//   - Page images: /images/gallery/<book>/<hash>/NNN with a
//     naming quirk — 001..009, then 0011, 0015, 0022 ("00"+n).
//   - Chapters are multi-language; only English rows are kept.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"weebclone/internal/source"
	"weebclone/internal/textutil"
)

const psBase = "https://projectsuki.com"
const psUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Source is the Project Suki adapter.
type Source struct{}

func (Source) ID() string    { return "projectsuki" }
func (Source) Name() string  { return "Project Suki" }
func (Source) Priority() int { return 3 }

// ---------- fetching ----------

var psTransport = &http.Transport{
	MaxIdleConns:          200,
	MaxIdleConnsPerHost:   32,
	MaxConnsPerHost:       64,
	ForceAttemptHTTP2:     true,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	IdleConnTimeout:       90 * time.Second,
}

var psHTTP = &http.Client{Timeout: 25 * time.Second, Transport: psTransport}

// psHTTPNoRedirect surfaces the reader overflow redirect that
// reveals a chapter's last page number.
var psHTTPNoRedirect = &http.Client{
	Timeout:   25 * time.Second,
	Transport: psTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func psGet(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, psBase+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", psUA)
	req.Header.Set("Accept", "text/html")
	resp, err := psHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("projectsuki: GET %s: %s", path, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// ---------- parsing (pure functions over page HTML; unit-tested) ----------

var (
	// Search result cards: <h4><a ... href="/book/387">Vagabond</a></h4>
	psReSearchCard = regexp.MustCompile(`<h4><a class="inherit-color" href="/book/(\d+)">([^<]+)</a></h4>`)
	psReTitleTag   = regexp.MustCompile(`<title>([^<]+) \| Project Suki</title>`)
	psReOGImage    = regexp.MustCompile(`<meta property="og:image" content="([^"]+)"`)
	psReAltTitles  = regexp.MustCompile(`(?s)Alternative titles:</div>\s*<div class="col-8 col-md-9">([^<]+)</div>`)
	psReAuthor     = regexp.MustCompile(`(?s)Author:</div>\s*<div class="col-8 col-md-9 comma-sep">(.*?)</div>`)
	psReArtist     = regexp.MustCompile(`(?s)Artist:</div>\s*<div class="col-8 col-md-9 comma-sep">(.*?)</div>`)
	psReStatus     = regexp.MustCompile(`Status:</div>\s*<div class="col-8 col-md-9"><a [^>]*>([^<]+)</a>`)
	psReYear       = regexp.MustCompile(`Release Year:</div>\s*<div class="col-8 col-md-9">(\d{4})</div>`)
	psReOrigin     = regexp.MustCompile(`Origin:</div>\s*<div class="col-8 col-md-9"><a [^>]*>([^<]+)</a>`)
	psReGenre      = regexp.MustCompile(`<a href="/genre/[^"]*" class="inherit-color">([^<]+)</a>`)
	psReDesc       = regexp.MustCompile(`(?s)id="descriptionCollapse">(.*?)</div>`)
	psReLinkText   = regexp.MustCompile(`<a [^>]*>([^<]+)</a>`)
	psReTags       = regexp.MustCompile(`<[^>]+>`)
	// Chapter table rows: read link, language, group, added date.
	psReChapterRow = regexp.MustCompile(`(?s)<a href="/read/(\d+)/(\d+)/1" class="inherit-color d-flex" title="([^"]*)">\s*Chapter\s+([\d.]+).*?itemtype="https://schema.org/language">([^<]+)</span>(.*?)itemtype="https://schema.org/dateCreated" title='(\d{2}-\d{2}-\d{4})'`)
	psReGroup      = regexp.MustCompile(`<a href="/group/\d+" class="inherit-color">([^<]+)</a>`)
	// Reader page image: /images/gallery/<book>/<hash>/001
	psRePageImg = regexp.MustCompile(`images/gallery/(\d+)/([0-9a-f]{16,})/0+\d+`)
)

func psCoverURL(bookID string) string {
	return psBase + "/images/gallery/" + bookID + "/thumb.png"
}

func psParseSearch(htmlBody string) []source.Series {
	out := []source.Series{}
	seen := map[string]bool{}
	for _, m := range psReSearchCard.FindAllStringSubmatch(htmlBody, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, source.Series{
			SourceID:       "projectsuki",
			SourceSeriesID: m[1],
			URL:            psBase + "/book/" + m[1],
			Title:          textutil.Un(m[2]),
			CoverURL:       psCoverURL(m[1]),
		})
		if len(out) >= 30 {
			break
		}
	}
	return out
}

func psStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "completed", "finished":
		return "Completed"
	case "ongoing", "publishing":
		return "Ongoing"
	case "hiatus":
		return "Hiatus"
	}
	return strings.TrimSpace(s)
}

func psKind(origin string) string {
	switch strings.ToLower(strings.TrimSpace(origin)) {
	case "japan":
		return "Manga"
	case "korea (south)", "korea", "south korea":
		return "Manhwa"
	case "china":
		return "Manhua"
	}
	return ""
}

func psNames(fragment string) string {
	names := []string{}
	for _, m := range psReLinkText.FindAllStringSubmatch(fragment, -1) {
		if n := textutil.Un(m[1]); n != "" {
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

type psSeriesPage struct {
	Series   source.Series
	Chapters []source.Chapter
}

func psParseSeriesPage(htmlBody, bookID string) (*psSeriesPage, error) {
	ss := source.Series{
		SourceID:       "projectsuki",
		SourceSeriesID: bookID,
		URL:            psBase + "/book/" + bookID,
		CoverURL:       psCoverURL(bookID),
	}
	if m := psReTitleTag.FindStringSubmatch(htmlBody); m != nil {
		ss.Title = textutil.Un(m[1])
	}
	if ss.Title == "" {
		return nil, fmt.Errorf("projectsuki: series %s not found", bookID)
	}
	if m := psReOGImage.FindStringSubmatch(htmlBody); m != nil {
		ss.CoverURL = textutil.Un(m[1])
	}
	if m := psReAltTitles.FindStringSubmatch(htmlBody); m != nil {
		for _, alt := range strings.Split(m[1], ",") {
			if a := textutil.Un(alt); a != "" && a != ss.Title {
				ss.AltTitles = append(ss.AltTitles, a)
			}
		}
	}
	if m := psReAuthor.FindStringSubmatch(htmlBody); m != nil {
		ss.Author = psNames(m[1])
	}
	if m := psReArtist.FindStringSubmatch(htmlBody); m != nil {
		ss.Artist = psNames(m[1])
	}
	if m := psReStatus.FindStringSubmatch(htmlBody); m != nil {
		ss.Status = psStatus(m[1])
	}
	if m := psReYear.FindStringSubmatch(htmlBody); m != nil {
		ss.Year, _ = strconv.Atoi(m[1])
	}
	if m := psReOrigin.FindStringSubmatch(htmlBody); m != nil {
		ss.Kind = psKind(m[1])
	}
	if m := psReDesc.FindStringSubmatch(htmlBody); m != nil {
		desc := psReTags.ReplaceAllString(m[1], " ")
		ss.Description = strings.Join(strings.Fields(textutil.Un(desc)), " ")
	}
	seenTag := map[string]bool{}
	for _, m := range psReGenre.FindAllStringSubmatch(htmlBody, -1) {
		t := textutil.Un(m[1])
		if t != "" && !seenTag[t] {
			seenTag[t] = true
			ss.Tags = append(ss.Tags, t)
		}
	}

	chapters := []source.Chapter{}
	seenCh := map[string]bool{}
	for _, m := range psReChapterRow.FindAllStringSubmatch(htmlBody, -1) {
		chapID, chapTitle, numStr, lang, rowTail, dateStr := m[2], textutil.Un(m[3]), m[4], m[5], m[6], m[7]
		group := ""
		if gm := psReGroup.FindStringSubmatch(rowTail); gm != nil {
			group = textutil.Un(gm[1])
		}
		if !strings.EqualFold(strings.TrimSpace(lang), "English") {
			continue
		}
		if seenCh[chapID] {
			continue
		}
		seenCh[chapID] = true
		var num *float64
		if v, err := strconv.ParseFloat(numStr, 64); err == nil {
			num = &v
		}
		label := "Chapter " + numStr
		title := chapTitle
		if group != "" {
			if title != "" {
				title += " (" + group + ")"
			} else {
				title = group
			}
		}
		var published *time.Time
		if t, err := time.Parse("02-01-2006", dateStr); err == nil {
			published = &t
		}
		chapters = append(chapters, source.Chapter{
			SourceID:        "projectsuki",
			SourceChapterID: bookID + "/" + chapID,
			SourceSeriesID:  bookID,
			Label:           label,
			Number:          num,
			Title:           title,
			PublishedAt:     published,
		})
	}
	return &psSeriesPage{Series: ss, Chapters: chapters}, nil
}

// psPageImageName reproduces the gallery naming quirk:
// 001..009, then 0011, 0015, 0022 ("00" prefix + number).
func psPageImageName(n int) string {
	if n < 10 {
		return fmt.Sprintf("%03d", n)
	}
	return "00" + strconv.Itoa(n)
}

func psPageURLs(bookID, hash string, count int) []string {
	out := make([]string, 0, count)
	for n := 1; n <= count; n++ {
		out = append(out, psBase+"/images/gallery/"+bookID+"/"+hash+"/"+psPageImageName(n))
	}
	return out
}

// ---------- series page cache (Series and Chapters share one fetch) ----------

type psCacheEntry struct {
	page *psSeriesPage
	at   time.Time
}

var (
	psCacheMu sync.Mutex
	psCache   = map[string]psCacheEntry{}
)

func psSeriesPageFetch(ctx context.Context, bookID string) (*psSeriesPage, error) {
	psCacheMu.Lock()
	if e, ok := psCache[bookID]; ok && time.Since(e.at) < 10*time.Minute {
		psCacheMu.Unlock()
		return e.page, nil
	}
	psCacheMu.Unlock()
	htmlBody, err := psGet(ctx, "/book/"+bookID)
	if err != nil {
		return nil, err
	}
	page, err := psParseSeriesPage(htmlBody, bookID)
	if err != nil {
		return nil, err
	}
	psCacheMu.Lock()
	psCache[bookID] = psCacheEntry{page: page, at: time.Now()}
	psCacheMu.Unlock()
	return page, nil
}

// ---------- Source ----------

func (Source) Search(ctx context.Context, q string) ([]source.Series, error) {
	htmlBody, err := psGet(ctx, "/search?q="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	return psParseSearch(htmlBody), nil
}

func (Source) Series(ctx context.Context, bookID string) (*source.Series, error) {
	page, err := psSeriesPageFetch(ctx, bookID)
	if err != nil {
		return nil, err
	}
	ss := page.Series
	return &ss, nil
}

func (Source) Chapters(ctx context.Context, bookID string) ([]source.Chapter, error) {
	page, err := psSeriesPageFetch(ctx, bookID)
	if err != nil {
		return nil, err
	}
	return page.Chapters, nil
}

func (Source) Pages(ctx context.Context, sourceChapterID string) ([]string, error) {
	parts := strings.Split(sourceChapterID, "/")
	if len(parts) != 2 {
		return nil, fmt.Errorf("projectsuki: bad chapter id %q", sourceChapterID)
	}
	bookID, chapID := parts[0], parts[1]

	// Page count: overflow page redirects to the last page.
	count := 0
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		psBase+"/read/"+bookID+"/"+chapID+"/9999", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", psUA)
	resp, err := psHTTPNoRedirect.Do(req)
	if err != nil {
		return nil, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "" {
		if i := strings.LastIndex(loc, "/"); i >= 0 {
			count, _ = strconv.Atoi(loc[i+1:])
		}
	}

	// Gallery hash from the first reader page.
	htmlBody, err := psGet(ctx, "/read/"+bookID+"/"+chapID+"/1")
	if err != nil {
		return nil, err
	}
	m := psRePageImg.FindStringSubmatch(htmlBody)
	if m == nil {
		return nil, fmt.Errorf("projectsuki: no pages found for chapter %s", sourceChapterID)
	}
	if count <= 0 {
		count = 1
	}
	return psPageURLs(bookID, m[2], count), nil
}

// ---------- latest feed (homepage Latest Chapters, SSR) ----------

var (
	psReLatestCover = regexp.MustCompile(`<a href="/book/(\d+)"><img[^>]*src="([^"]+)" title="([^"]*)"`)
	psReLatestRead  = regexp.MustCompile(`<a class="inherit-color" href="/read/(\d+)/(\d+)/1"[^>]*>\s*Chapter\s+([\d.]+)</a>`)
	psReLatestGroup = regexp.MustCompile(`<a class="inherit-color" href="/group/\d+">([^<]+)</a>`)
)

func psParseLatest(htmlBody string) []source.Update {
	out := []source.Update{}
	for _, chunk := range strings.Split(htmlBody, `<div class="item `) {
		cov := psReLatestCover.FindStringSubmatch(chunk)
		read := psReLatestRead.FindStringSubmatch(chunk)
		if cov == nil || read == nil || cov[1] != read[1] {
			continue
		}
		if !strings.Contains(chunk, " English") {
			continue
		}
		bookID, cover, title, chapterID, num := cov[1], cov[2], cov[3], read[2], read[3]
		chTitle := ""
		if g := psReLatestGroup.FindStringSubmatch(chunk); g != nil {
			chTitle = "(" + strings.TrimSpace(textutil.Un(g[1])) + ")"
		}
		out = append(out, source.Update{
			Series: source.Series{
				SourceID: "projectsuki", SourceSeriesID: bookID,
				URL: psBase + "/book/" + bookID, Title: textutil.Un(title),
				CoverURL: cover,
			},
			Chapter: source.Chapter{
				SourceID: "projectsuki", SourceSeriesID: bookID,
				SourceChapterID: bookID + "/" + chapterID,
				Label:           "Chapter " + num, Title: chTitle,
			},
		})
	}
	return out
}

// Latest serves the homepage Latest Chapters feed (page 1 only;
// the homepage has no pagination, later pages return empty).
func (Source) Latest(ctx context.Context, page int) ([]source.Update, error) {
	if page > 1 {
		return []source.Update{}, nil
	}
	body, err := psGet(ctx, "/")
	if err != nil {
		return nil, err
	}
	return psParseLatest(body), nil
}

// Hot has no dedicated Suki list; latest-feed series stand in.
// svcHot does not call this today (WeebCentral-only).
func (s Source) Hot(ctx context.Context, sort string) ([]source.Series, error) {
	ups, err := s.Latest(ctx, 1)
	if err != nil {
		return nil, err
	}
	out := []source.Series{}
	seen := map[string]bool{}
	for _, u := range ups {
		if seen[u.Series.SourceSeriesID] {
			continue
		}
		seen[u.Series.SourceSeriesID] = true
		out = append(out, u.Series)
	}
	return out, nil
}
