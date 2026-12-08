package weebcentral

// Scraping layer: normalizes weebcentral.com's server-rendered htmx
// fragments into plain structs. Reverse-engineered 2026-10-12 from the
// site's shipped HTML/JS (no public API; dynamic parts are fragments).
// The fetchers are methods on Source so the HTTP client and the
// image-host learner are injected, not global.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"weebclone/internal/textutil"
)

const base = "https://weebcentral.com"

// ErrNotFound is returned when weebcentral has no such series/chapter.
var ErrNotFound = errors.New("not found")

func coverURL(id string) string {
	return "https://temp.compsci88.com/cover/small/" + id + ".webp"
}

func (s *Source) fetch(path string, params url.Values) (string, int, error) {
	u := base + path
	if params != nil {
		u += "?" + params.Encode()
	}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", 0, err
	}
	return string(b), resp.StatusCode, nil
}

func (s *Source) postForm(path string, params url.Values, form url.Values) (string, error) {
	u := base + path
	if params != nil {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	return string(b), nil
}

// ---------- shared types ----------

type Series struct {
	ID    string `json:"id"`
	Slug  string `json:"slug,omitempty"`
	Title string `json:"title"`
	Cover string `json:"cover"`
}

type BrowseItem struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Cover  string   `json:"cover"`
	Kind   string   `json:"kind"`
	Year   string   `json:"year"`
	Status string   `json:"status"`
	Author string   `json:"author,omitempty"`
	Tags   []string `json:"tags"`
}

type Update struct {
	SeriesID    string `json:"series_id"`
	SeriesSlug  string `json:"series_slug"`
	SeriesTitle string `json:"series_title"`
	Cover       string `json:"cover"`
	ChapterID   string `json:"chapter_id"`
}

type ChapterRef struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type SeriesDetail struct {
	ID          string       `json:"id"`
	Slug        string       `json:"slug"`
	Title       string       `json:"title"`
	Cover       string       `json:"cover"`
	Description string       `json:"description"`
	Author      string       `json:"author"`
	Tags        []string     `json:"tags"`
	Chapters    []ChapterRef `json:"chapters"`
}

type Chapter struct {
	ID         string   `json:"id"`
	Pages      []string `json:"pages"`
	SeriesID   string   `json:"series_id,omitempty"`
	SeriesSlug string   `json:"series_slug,omitempty"`
	PrevID     string   `json:"prev_id,omitempty"`
	NextID     string   `json:"next_id,omitempty"`
	Label      string   `json:"label,omitempty"`
}

var Genres = []string{"Action", "Adult", "Adventure", "Comedy", "Doujinshi",
	"Drama", "Ecchi", "Fantasy", "Harem", "Hentai", "Historical", "Horror",
	"Isekai", "Josei", "Lolicon", "Mature", "Mecha", "Mystery", "Other",
	"Psychological", "Romance", "Sci-fi", "Seinen", "Shotacon", "Shoujo",
	"Shounen", "Smut", "Sports", "Supernatural", "Tragedy", "Yaoi", "Yuri"}

var Sorts = []string{"Best Match", "Alphabet", "Popularity", "Subscribers",
	"Recently Added", "Latest Updates"}

var Statuses = []string{"Ongoing", "Complete", "Hiatus", "Cancelled"}

var Types = []string{"Manga", "Manhwa", "Manhua", "OEL"}

var validStatus = map[string]bool{"Ongoing": true, "Complete": true, "Hiatus": true, "Cancelled": true}
var validType = map[string]bool{"Manga": true, "Manhwa": true, "Manhua": true, "OEL": true}

var (
	reSeriesLink   = regexp.MustCompile(`href="/series/([A-Z0-9]+)/([^"]+)"[^>]*>([^<]{1,120})`)
	reSeriesHref   = regexp.MustCompile(`href="(?:https://weebcentral\.com)?(/series/([A-Z0-9]+)/[^"]+)"`)
	reChapterHref  = regexp.MustCompile(`href="(?:https://weebcentral\.com)?(/chapters/([A-Z0-9]+))"`)
	reArticle      = regexp.MustCompile(`(?s)<article[^>]*>(.*?)</article>`)
	reDataTip      = regexp.MustCompile(`data-tip="([^"]+)"`)
	reAltCover     = regexp.MustCompile(`alt="([^"]{1,120}) cover"`)
	reFullCard     = regexp.MustCompile(`(?s)<article class="bg-base-300.*?</section>\s*<section.*?</section>\s*</article>`)
	reFullSeriesID = regexp.MustCompile(`https://weebcentral\.com/series/([A-Z0-9]+)/`)
	reFullTitle    = regexp.MustCompile(`data-tip="([^"]{1,120})"[^>]*>\s*<a`)
	reFullYear     = regexp.MustCompile(`<strong>Year:</strong>\s*<span>([^<]{1,10})</span>`)
	reFullStatus   = regexp.MustCompile(`<strong>Status:</strong>\s*<span>([^<]{1,20})</span>`)
	reFullType     = regexp.MustCompile(`<strong>Type:</strong>\s*<span>([^<]{1,20})</span>`)
	reFullAuthor   = regexp.MustCompile(`Author\(s\):\s*</strong>\s*<span><a[^>]*>([^<]{1,80})</a>`)
	reFullTags     = regexp.MustCompile(`(?s)<strong>Tag\(s\):\s*</strong>(.*?)</div>`)
	reFullTagSpan  = regexp.MustCompile(`<span>([^<]{1,40})</span>`)
	reImgSrc       = regexp.MustCompile(`src="(https://[^"]+)"`)
	reTitle        = regexp.MustCompile(`<title>([^<|]+)`)
	reOGDesc       = regexp.MustCompile(`property="og:description" content="([^"]+)"`)
	reAuthor       = regexp.MustCompile(`(?s)Author\(s\):.*?search\?author=([^"&]+)`)
	reInclTag      = regexp.MustCompile(`included_tag=([^"&]+)`)
	reCanonical    = regexp.MustCompile(`link rel="canonical" href="[^"]*/series/[A-Z0-9]+/([^\"?/]+)`)
	reSeriesSlug   = regexp.MustCompile(`/series/([A-Z0-9]+)/([^\"?/]+)`)
	reEpLabel      = regexp.MustCompile(`<span[^>]*>\s*(Episode\s+\d+[^<]{0,40}|Chapter\s+\d+[^<]{0,40})`)
	reTextNode     = regexp.MustCompile(`>\s*([^<>\s][^<>]{1,50})\s*<`)
	reLocHref      = regexp.MustCompile(`window\.location\.href = "https://weebcentral\.com/chapters/([A-Z0-9]+)(\?is_prev=True)?"`)
	reIsLastChap   = regexp.MustCompile(`is_last_chapter: '(True|False)'`)
	reIsFirstChap  = regexp.MustCompile(`is_first_chapter: '(True|False)'`)
	reWeebCentral  = regexp.MustCompile(`(?i)\s+at\s+Weeb\s*Central\.?`)
)

func seriesIDSlug(href string) (string, string) {
	m := reSeriesSlug.FindStringSubmatch(href)
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

func dedupeSeries(in []Series) []Series {
	seen := map[string]bool{}
	out := make([]Series, 0, len(in))
	for _, s := range in {
		if !seen[s.ID] {
			seen[s.ID] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------- endpoints ----------

func (s *Source) hotSeries(sort string) ([]Series, error) {
	if sort != "weekly_views" && sort != "monthly_views" && sort != "total_views" {
		sort = "weekly_views"
	}
	body, _, err := s.fetch("/hot-series", url.Values{"sort": {sort}})
	if err != nil {
		return nil, err
	}
	out := []Series{}
	for _, m := range reSeriesLink.FindAllStringSubmatch(body, -1) {
		if t := textutil.Un(m[3]); t != "" {
			out = append(out, Series{ID: m[1], Slug: m[2], Title: t, Cover: coverURL(m[1])})
		}
	}
	return dedupeSeries(out), nil
}

func (s *Source) latestUpdates(page string) ([]Update, error) {
	if page == "" {
		page = "1"
	}
	// Fetch 3 upstream pages in parallel for deeper coverage (96 items).
	// Upstream /latest-updates/{p} paginates with zero overlap.
	p, _ := strconv.Atoi(page)
	if p < 1 {
		p = 1
	}
	type res struct {
		idx   int
		items []Update
		err   error
	}
	ch := make(chan res, 3)
	for i := 0; i < 3; i++ {
		go func(i int) {
			items, err := s.latestUpdatesPage(strconv.Itoa(p + i))
			ch <- res{i, items, err}
		}(i)
	}
	pages := make([][]Update, 3)
	for i := 0; i < 3; i++ {
		r := <-ch
		if r.err != nil {
			if i == 0 && len(pages[0]) == 0 {
				return nil, r.err
			}
			continue
		}
		pages[r.idx] = r.items
	}
	out := []Update{}
	seen := map[string]bool{}
	for _, items := range pages {
		for _, u := range items {
			if !seen[u.ChapterID] {
				seen[u.ChapterID] = true
				out = append(out, u)
			}
		}
	}
	return out, nil
}

func (s *Source) latestUpdatesPage(page string) ([]Update, error) {
	body, _, err := s.fetch("/latest-updates/"+page, nil)
	if err != nil {
		return nil, err
	}
	out := []Update{}
	for _, m := range reArticle.FindAllStringSubmatch(body, -1) {
		b := m[1]
		sm := reSeriesHref.FindStringSubmatch(b)
		cm := reChapterHref.FindStringSubmatch(b)
		if sm == nil || cm == nil {
			continue
		}
		sid, slug := seriesIDSlug(sm[1])
		title := strings.ReplaceAll(slug, "-", " ")
		if idx := strings.Index(body, m[0]); idx >= 0 {
			if tm := reDataTip.FindStringSubmatch(body[max(0, idx-300):idx]); tm != nil {
				title = textutil.Un(tm[1])
			}
		}
		out = append(out, Update{
			SeriesID: sid, SeriesSlug: slug, SeriesTitle: title,
			Cover: coverURL(sid), ChapterID: cm[2],
		})
	}
	return out, nil
}

func (s *Source) search(query string) ([]Series, error) {
	body, err := s.postForm("/search/simple", url.Values{"location": {"main"}},
		url.Values{"text": {query}})
	if err != nil {
		return nil, err
	}
	out := []Series{}
	seen := map[string]bool{}
	for _, m := range reSeriesHref.FindAllStringSubmatchIndex(body, -1) {
		href := body[m[2]:m[3]]
		sid, slug := seriesIDSlug(href)
		if sid == "" || seen[sid] {
			continue
		}
		seen[sid] = true
		title := strings.ReplaceAll(slug, "-", " ")
		win := body[m[0]:min(m[0]+800, len(body))]
		if tm := reAltCover.FindStringSubmatch(win); tm != nil {
			title = textutil.Un(tm[1])
		}
		out = append(out, Series{ID: sid, Slug: slug, Title: title, Cover: coverURL(sid)})
	}
	return out, nil
}

func (s *Source) browse(text string, tags, exTags, statuses, types []string, sort, order, official, anime, adult string) ([]BrowseItem, error) {
	// An explicitly chosen sort is an ordering contract over the whole
	// result list, so serve it from that sort alone, fetched deeply.
	// The fan-out below mixes other sorts' leftovers in after the chosen
	// sort's pages run out, which silently breaks the order (with the
	// default 24-per-page frontend pagination the switch showed up at
	// page 5: 3 upstream pages x 32 = 96 items = exactly 4 pages, then
	// Popularity extras took over). "Best Match" keeps the fan-out:
	// upstream makes no ordering promise there, and the extra coverage
	// is the point.
	if sort != "" && sort != "Best Match" {
		for _, vs := range Sorts {
			if vs == sort {
				return s.browseOnce(text, tags, exTags, statuses, types, sort, order, official, anime, adult, 10)
			}
		}
	}
	// Upstream caps every /search/data query at 32 results with no pagination.
	// Fan out over several sorts with the same filters and dedupe: the sets
	// are nearly disjoint, so this yields ~4x the results.
	sorts := []string{sort}
	for _, s := range []string{"Popularity", "Latest Updates", "Alphabet", "Recently Added"} {
		if s != sort {
			sorts = append(sorts, s)
		}
		if len(sorts) == 4 {
			break
		}
	}
	type res struct {
		idx   int
		items []BrowseItem
		err   error
	}
	ch := make(chan res, len(sorts))
	for i, st := range sorts {
		go func(i int, st string) {
			items, err := s.browseOnce(text, tags, exTags, statuses, types, st, order, official, anime, adult, 3)
			ch <- res{i, items, err}
		}(i, st)
	}
	// Collect per-sort so the selected sort's order is preserved:
	// its 32 go first, then deduped extras from the other sorts.
	bySort := make([][]BrowseItem, len(sorts))
	for range sorts {
		r := <-ch
		if r.err != nil {
			continue
		}
		bySort[r.idx] = r.items
	}
	seen := map[string]bool{}
	out := []BrowseItem{}
	for _, items := range bySort {
		for _, bi := range items {
			if !seen[bi.ID] {
				seen[bi.ID] = true
				out = append(out, bi)
			}
		}
	}
	if len(out) == 0 {
		// all fetches failed: surface an error instead of an empty list
		return nil, fmt.Errorf("upstream failed")
	}
	return out, nil
}

func (s *Source) browseOnce(text string, tags, exTags, statuses, types []string, sort, order, official, anime, adult string, maxPages int) ([]BrowseItem, error) {
	// Full Display: complete tag lists per card (needed for AND filtering
	// and similarity), unlike Minimal Display's truncated tags.
	params := url.Values{"display_mode": {"Full Display"}}
	if text != "" {
		params.Set("text", text)
	}
	allowed := map[string]bool{}
	for _, g := range Genres {
		allowed[g] = true
	}
	inc := map[string]bool{}
	for _, t := range tags {
		if allowed[t] {
			params.Add("included_tag", t)
			inc[t] = true
		}
	}
	for _, t := range exTags {
		if allowed[t] {
			params.Add("excluded_tag", t)
		}
	}
	for _, s := range statuses {
		if validStatus[s] {
			params.Add("included_status", s)
		}
	}
	for _, t := range types {
		if validType[t] {
			params.Add("included_type", t)
		}
	}
	for _, s := range Sorts {
		if s == sort {
			params.Set("sort", sort)
			break
		}
	}
	if order == "Ascending" || order == "Descending" {
		params.Set("order", order)
	}
	for name, v := range map[string]string{"official": official, "anime": anime, "adult": adult} {
		if v == "True" || v == "False" {
			params.Set(name, v)
		}
	}
	// Upstream supports offset pagination (32 per page, zero overlap).
	// Fetch the pages concurrently, then walk them in offset order so
	// the upstream ordering is preserved exactly. A page with no cards
	// marks the end of the result set for this query.
	bodies := make([]string, maxPages)
	errs := make([]error, maxPages)
	var wg sync.WaitGroup
	for p := 0; p < maxPages; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			pp := make(url.Values, len(params))
			for k, v := range params {
				pp[k] = v
			}
			pp.Set("offset", strconv.Itoa(p*32))
			body, _, err := s.fetch("/search/data", pp)
			bodies[p], errs[p] = body, err
		}(p)
	}
	wg.Wait()

	var out []BrowseItem
	seen := map[string]bool{}
	for p := 0; p < maxPages; p++ {
		if errs[p] != nil {
			if len(out) > 0 {
				break // return what we have
			}
			return nil, errs[p]
		}
		cards := reFullCard.FindAllString(bodies[p], -1)
		if len(cards) == 0 {
			break
		}
		for _, card := range cards {
			m := reFullSeriesID.FindStringSubmatch(card)
			if m == nil || seen[m[1]] {
				continue
			}
			sid := m[1]
			seen[sid] = true
			title := ""
			if tm := reFullTitle.FindStringSubmatch(card); tm != nil {
				title = textutil.Un(tm[1])
			}
			bi := BrowseItem{ID: sid, Title: title, Cover: coverURL(sid), Tags: []string{}}
			if ym := reFullYear.FindStringSubmatch(card); ym != nil {
				bi.Year = textutil.Un(ym[1])
			}
			if sm := reFullStatus.FindStringSubmatch(card); sm != nil {
				bi.Status = textutil.Un(sm[1])
			}
			if tm := reFullType.FindStringSubmatch(card); tm != nil {
				bi.Kind = textutil.Un(tm[1])
			}
			if am := reFullAuthor.FindStringSubmatch(card); am != nil {
				bi.Author = textutil.Un(am[1])
			}
			if tm := reFullTags.FindStringSubmatch(card); tm != nil {
				for _, ts := range reFullTagSpan.FindAllStringSubmatch(tm[1], -1) {
					if t := strings.Trim(textutil.Un(ts[1]), ", "); t != "" {
						bi.Tags = append(bi.Tags, t)
					}
				}
			}
			// Upstream ORs multiple included_tag params; enforce AND here.
			if len(inc) > 0 {
				have := map[string]bool{}
				for _, t := range bi.Tags {
					have[t] = true
				}
				ok := true
				for t := range inc {
					if !have[t] {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
			}
			out = append(out, bi)
		}
	}
	return out, nil
}

func (s *Source) seriesDetail(id string) (*SeriesDetail, error) {
	htmlBody, code, err := s.fetch("/series/"+id+"/x", nil)
	if err != nil {
		return nil, err
	}
	if code == 404 {
		return nil, ErrNotFound
	}
	clBody, _, err := s.fetch("/series/"+id+"/full-chapter-list", nil)
	if err != nil {
		return nil, err
	}
	slug := ""
	if m := reCanonical.FindStringSubmatch(htmlBody); m != nil {
		slug = m[1]
	} else if m := reSeriesSlug.FindStringSubmatch(htmlBody); m != nil {
		slug = m[2]
	}
	title := id
	if m := reTitle.FindStringSubmatch(htmlBody); m != nil {
		title = textutil.Un(m[1])
	}
	desc := ""
	if m := reOGDesc.FindStringSubmatch(htmlBody); m != nil {
		desc = strings.TrimSpace(reWeebCentral.ReplaceAllString(textutil.Un(m[1]), ""))
	}
	author := ""
	if m := reAuthor.FindStringSubmatch(htmlBody); m != nil {
		if u, err := url.QueryUnescape(strings.ReplaceAll(m[1], "+", " ")); err == nil {
			author = textutil.Un(u)
		} else {
			author = textutil.Un(m[1])
		}
	}
	tagSet := map[string]bool{}
	var tags []string
	for _, m := range reInclTag.FindAllStringSubmatch(htmlBody, -1) {
		t := textutil.Un(strings.ReplaceAll(m[1], "+", " "))
		if u, err := url.QueryUnescape(m[1]); err == nil {
			t = textutil.Un(u)
		}
		if !tagSet[t] {
			tagSet[t] = true
			tags = append(tags, t)
		}
	}

	var chapters []ChapterRef
	seen := map[string]bool{}
	for _, idx := range reChapterHref.FindAllStringSubmatchIndex(clBody, -1) {
		cid := reChapterHref.FindStringSubmatch(clBody[idx[0]:idx[1]])[2]
		if seen[cid] {
			continue
		}
		seen[cid] = true
		seg := clBody[idx[1]:min(idx[1]+600, len(clBody))]
		label := ""
		if m := reEpLabel.FindStringSubmatch(seg); m != nil {
			label = textutil.Un(m[1])
		} else if m := reTextNode.FindStringSubmatch(seg); m != nil {
			label = textutil.Un(m[1])
		}
		chapters = append(chapters, ChapterRef{ID: cid, Label: label})
	}
	return &SeriesDetail{
		ID: id, Slug: slug, Title: title, Cover: coverURL(id),
		Description: desc, Author: author, Tags: tags, Chapters: chapters,
	}, nil
}

func (s *Source) ChapterPages(id string) (*Chapter, error) {
	imgBody, _, err := s.fetch("/chapters/"+id+"/images", url.Values{"is_prev": {"False"}})
	if err != nil {
		return nil, err
	}
	rdBody, _, err := s.fetch("/chapters/"+id, nil)
	if err != nil {
		return nil, err
	}
	var pages []string
	seen := map[string]bool{}
	for _, m := range reImgSrc.FindAllStringSubmatch(imgBody, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			pages = append(pages, m[1])
		}
	}
	s.learnHosts(pages)
	ch := &Chapter{ID: id, Pages: pages}
	if m := reSeriesSlug.FindStringSubmatch(rdBody); m != nil {
		ch.SeriesID, ch.SeriesSlug = m[1], m[2]
	}
	// Chapter nav lives in Alpine.js (window.location.href), not anchors.
	// The target carrying ?is_prev=True is prev; the bare one is next.
	// is_first/is_last_chapter flags are ground truth when present.
	for _, m := range reLocHref.FindAllStringSubmatch(rdBody, -1) {
		if m[2] != "" {
			ch.PrevID = m[1]
		} else {
			ch.NextID = m[1]
		}
	}
	if m := reIsLastChap.FindStringSubmatch(rdBody); m != nil && m[1] == "True" {
		ch.NextID = ""
	}
	if m := reIsFirstChap.FindStringSubmatch(rdBody); m != nil && m[1] == "True" {
		ch.PrevID = ""
	}
	if m := reTitle.FindStringSubmatch(rdBody); m != nil {
		ch.Label = textutil.Un(m[1])
	}
	return ch, nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
