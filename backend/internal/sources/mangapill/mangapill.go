package mangapill

// Package mangapill is the MangaPill source adapter
// (docs/MERGE-SOURCE-DESIGN.md; second source,
// added 2026-11-04 from theindex.moe's manga library).
//
// MangaPill (mangapill.com) is a plain server-rendered site: search,
// series pages (metadata + full chapter list) and chapter pages
// (page images as <img class="js-page" data-src>) all come back as
// ordinary HTML with no Cloudflare Turnstile, no JS challenge and no
// account gate — so unlike the removed Toonkotsu, its chapters are
// actually readable in-app. It merges exactly like WeebCentral:
// catalog and chapters fill the canonical catalog, duplicates become
// user-selectable variants.
//
// Two quirks:
//   - Page/cover images live on cdn.readdetectiveconan.com, which
//     403s without a Referer. The /img proxy sets
//     "Referer: https://mangapill.com/" for that host (imgproxy.go),
//     so clients never talk to the CDN directly.
//   - Series pages carry no author/artist or alt titles, so matching
//     leans on the (exact) title plus year/kind/tags.
//
// Coverage note: manga-deep (flagship shounen runs are complete),
// thinner on manhwa than WeebCentral — a filler, not the base.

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

const mpBase = "https://mangapill.com"
const mpCDN = "https://cdn.readdetectiveconan.com"
const mpUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Source is the MangaPill adapter.
type Source struct{}

func (Source) ID() string    { return "mangapill" }
func (Source) Name() string  { return "MangaPill" }
func (Source) Priority() int { return 2 }

// ---------- fetching ----------

// Perf plan P1.1: same transport tuning as the shared client
// (this adapter keeps a private client because it must not
// inherit the shared client's proxy/retry behaviour verbatim).
var mpHTTP = &http.Client{
	Timeout: 25 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   32,
		MaxConnsPerHost:       64,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	},
}

func mpGet(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mpBase+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", mpUA)
	req.Header.Set("Accept", "text/html")
	resp, err := mpHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mangapill: GET %s: %s", path, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// ---------- parsing (pure functions over page HTML; unit-tested) ----------

var (
	// Search result cards: the title anchor wraps a styled div.
	mpReSearchCard = regexp.MustCompile(`href="/manga/(\d+)/([a-z0-9.-]+)" class="mb-2">\s*<div class="mt-3 font-black leading-tight line-clamp-2">([^<]+)</div>`)
	mpReH1         = regexp.MustCompile(`<h1 class="font-bold text-lg md:text-2xl">([^<]+)</h1>`)
	mpReOGImage    = regexp.MustCompile(`<meta property="og:image" content="([^"]+)"`)
	// Synopsis is the <p> right before the Type/Status/Year grid.
	mpReDesc  = regexp.MustCompile(`(?s)<p>(.*?)</p>\s*</div>\s*<div class="grid grid-cols-1 md:grid-cols-3 gap-3 mb-3">`)
	mpReField = regexp.MustCompile(`<label class="text-secondary">(Type|Status|Year)</label>\s*<div>([^<]*)</div>`)
	mpReGenre = regexp.MustCompile(`href="/search\?genre=[^"]*"[^>]*>([^<]+)</a>`)
	// Chapter grid anchors (newest first on the page).
	mpReChapter = regexp.MustCompile(`<a [^>]*href="/chapters/(\d+-\d+)/([a-z0-9.-]+)"[^>]*>([^<]*)</a>`)
	mpReChapNum = regexp.MustCompile(`-chapter-([\d.]+)$`)
	mpReChapTxt = regexp.MustCompile(`^Chapter\s+([\d.]+)`)
	// Reader pages: data-src under /file/mangap/ (covers live under
	// /file/mangapill/i/ and are deliberately not matched).
	mpRePageImg = regexp.MustCompile(`<img[^>]*\bdata-src="(https://cdn\.readdetectiveconan\.com/file/mangap/[^"]+)"`)
	mpReTags    = regexp.MustCompile(`<[^>]+>`)
)

func mpCoverURL(numericID string) string {
	return mpCDN + "/file/mangapill/i/" + numericID + ".jpeg"
}

func mpParseSearch(htmlBody string) []source.Series {
	out := []source.Series{}
	seen := map[string]bool{}
	for _, m := range mpReSearchCard.FindAllStringSubmatch(htmlBody, -1) {
		idSlug := m[1] + "/" + m[2]
		if seen[idSlug] {
			continue
		}
		seen[idSlug] = true
		out = append(out, source.Series{
			SourceID:       "mangapill",
			SourceSeriesID: idSlug,
			URL:            mpBase + "/manga/" + idSlug,
			Title:          textutil.Un(m[3]),
			CoverURL:       mpCoverURL(m[1]),
		})
		if len(out) >= 30 {
			break
		}
	}
	return out
}

func mpStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "finished", "completed":
		return "Completed"
	case "ongoing", "publishing":
		return "Ongoing"
	case "hiatus":
		return "Hiatus"
	}
	return strings.TrimSpace(s)
}

func mpKind(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
}

type mpSeriesPage struct {
	Series   source.Series
	Chapters []source.Chapter
}

func mpParseSeriesPage(htmlBody, idSlug string) (*mpSeriesPage, error) {
	numericID := idSlug
	if i := strings.Index(idSlug, "/"); i >= 0 {
		numericID = idSlug[:i]
	}
	ss := source.Series{
		SourceID:       "mangapill",
		SourceSeriesID: idSlug,
		URL:            mpBase + "/manga/" + idSlug,
		CoverURL:       mpCoverURL(numericID),
	}
	if m := mpReH1.FindStringSubmatch(htmlBody); m != nil {
		ss.Title = textutil.Un(m[1])
	}
	if ss.Title == "" {
		return nil, fmt.Errorf("mangapill: series %s not found", idSlug)
	}
	if m := mpReOGImage.FindStringSubmatch(htmlBody); m != nil {
		ss.CoverURL = textutil.Un(m[1])
	}
	if m := mpReDesc.FindStringSubmatch(htmlBody); m != nil {
		desc := mpReTags.ReplaceAllString(m[1], " ")
		ss.Description = strings.Join(strings.Fields(textutil.Un(desc)), " ")
	}
	for _, m := range mpReField.FindAllStringSubmatch(htmlBody, -1) {
		switch m[1] {
		case "Type":
			ss.Kind = mpKind(m[2])
		case "Status":
			ss.Status = mpStatus(m[2])
		case "Year":
			ss.Year, _ = strconv.Atoi(strings.TrimSpace(m[2]))
		}
	}
	seenTag := map[string]bool{}
	for _, m := range mpReGenre.FindAllStringSubmatch(htmlBody, -1) {
		t := textutil.Un(m[1])
		if t != "" && !seenTag[t] {
			seenTag[t] = true
			ss.Tags = append(ss.Tags, t)
		}
	}

	chapters := []source.Chapter{}
	seenCh := map[string]bool{}
	for _, m := range mpReChapter.FindAllStringSubmatch(htmlBody, -1) {
		path := m[1] + "/" + m[2]
		if seenCh[path] {
			continue
		}
		seenCh[path] = true
		label := strings.TrimSpace(textutil.Un(m[3]))
		var num *float64
		if nm := mpReChapNum.FindStringSubmatch(m[2]); nm != nil {
			if v, err := strconv.ParseFloat(nm[1], 64); err == nil {
				num = &v
			}
		} else if nm := mpReChapTxt.FindStringSubmatch(label); nm != nil {
			if v, err := strconv.ParseFloat(nm[1], 64); err == nil {
				num = &v
			}
		}
		if label == "" && num != nil {
			label = "Chapter " + strconv.FormatFloat(*num, 'f', -1, 64)
		}
		if label == "" {
			label = "Chapter"
		}
		chapters = append(chapters, source.Chapter{
			SourceID:        "mangapill",
			SourceChapterID: path,
			SourceSeriesID:  idSlug,
			Label:           label,
			Number:          num,
		})
	}
	return &mpSeriesPage{Series: ss, Chapters: chapters}, nil
}

func mpParsePages(htmlBody string) []string {
	out := []string{}
	for _, m := range mpRePageImg.FindAllStringSubmatch(htmlBody, -1) {
		out = append(out, textutil.Un(m[1]))
	}
	return out
}

// ---------- series page cache (Series and Chapters share one fetch) ----------

type mpCacheEntry struct {
	page *mpSeriesPage
	at   time.Time
}

var (
	mpCacheMu sync.Mutex
	mpCache   = map[string]mpCacheEntry{}
)

func mpSeriesPageFetch(ctx context.Context, idSlug string) (*mpSeriesPage, error) {
	mpCacheMu.Lock()
	if e, ok := mpCache[idSlug]; ok && time.Since(e.at) < 10*time.Minute {
		mpCacheMu.Unlock()
		return e.page, nil
	}
	mpCacheMu.Unlock()
	htmlBody, err := mpGet(ctx, "/manga/"+idSlug)
	if err != nil {
		return nil, err
	}
	page, err := mpParseSeriesPage(htmlBody, idSlug)
	if err != nil {
		return nil, err
	}
	mpCacheMu.Lock()
	mpCache[idSlug] = mpCacheEntry{page: page, at: time.Now()}
	mpCacheMu.Unlock()
	return page, nil
}

// ---------- Source ----------

func (Source) Search(ctx context.Context, q string) ([]source.Series, error) {
	htmlBody, err := mpGet(ctx, "/search?q="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	return mpParseSearch(htmlBody), nil
}

func (Source) Series(ctx context.Context, idSlug string) (*source.Series, error) {
	page, err := mpSeriesPageFetch(ctx, idSlug)
	if err != nil {
		return nil, err
	}
	ss := page.Series
	return &ss, nil
}

func (Source) Chapters(ctx context.Context, idSlug string) ([]source.Chapter, error) {
	page, err := mpSeriesPageFetch(ctx, idSlug)
	if err != nil {
		return nil, err
	}
	return page.Chapters, nil
}

func (Source) Pages(ctx context.Context, sourceChapterID string) ([]string, error) {
	htmlBody, err := mpGet(ctx, "/chapters/"+sourceChapterID)
	if err != nil {
		return nil, err
	}
	pages := mpParsePages(htmlBody)
	if len(pages) == 0 {
		return nil, fmt.Errorf("mangapill: no pages found for chapter %s", sourceChapterID)
	}
	return pages, nil
}
