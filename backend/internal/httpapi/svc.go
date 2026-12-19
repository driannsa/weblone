package httpapi

// Service layer: assembles API responses from the metadata DB with
// lazy sync (docs/MERGE-SOURCE-DESIGN.md §6.4, §10). Existing
// response shapes are preserved; merge data arrives as additive
// fields. The functions are Server methods: the store, merge engine
// and WeebCentral adapter arrive by injection, not globals.

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"weebclone/internal/imgproxy"
	"weebclone/internal/source"
	"weebclone/internal/sources/weebcentral"
	"weebclone/internal/store"
	"weebclone/internal/textutil"

	"golang.org/x/sync/errgroup"
)

type listItem struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug,omitempty"`
	Title        string   `json:"title"`
	Cover        string   `json:"cover"`
	Sources      []string `json:"sources,omitempty"`
	MatchedAlias string   `json:"matched_alias,omitempty"`
}

type browseItemOut struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Cover   string   `json:"cover"`
	Kind    string   `json:"kind"`
	Year    string   `json:"year"`
	Status  string   `json:"status"`
	Author  string   `json:"author,omitempty"`
	Tags    []string `json:"tags"`
	Sources []string `json:"sources,omitempty"`
}

type updateOut struct {
	SeriesID    string `json:"series_id"`
	SeriesSlug  string `json:"series_slug"`
	SeriesTitle string `json:"series_title"`
	Cover       string `json:"cover"`
	ChapterID   string `json:"chapter_id"`
	Source      string `json:"source,omitempty"`
}

type variantOut struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	SourceName string `json:"source_name"`
	Label      string `json:"label"`
	PageCount  int    `json:"page_count"`
}

type chapterOut struct {
	ID              string       `json:"id"`
	Label           string       `json:"label"`
	Number          *float64     `json:"number,omitempty"`
	Origin          string       `json:"origin"` // primary | fill
	ChosenVariantID string       `json:"chosen_variant_id"`
	Variants        []variantOut `json:"variants"`
}

type seriesSourceInfo struct {
	Source         string `json:"source"`
	Name           string `json:"name"`
	SourceSeriesID string `json:"source_series_id"`
	ChapterCount   int    `json:"chapter_count"`
	Policy         string `json:"policy"` // prefer | fill | ignore
}

type seriesDetailOut struct {
	ID          string             `json:"id"`
	Slug        string             `json:"slug"`
	Title       string             `json:"title"`
	Cover       string             `json:"cover"`
	Description string             `json:"description"`
	Author      string             `json:"author"`
	Tags        []string           `json:"tags"`
	Aliases     []string           `json:"aliases"`
	AnilistID   int64              `json:"anilist_id,omitempty"`
	MalID       int64              `json:"mal_id,omitempty"`
	Sources     []seriesSourceInfo `json:"sources"`
	Chapters    []chapterOut       `json:"chapters"`
	// Chapter pagination (perf plan P5.1): Chapters is one page
	// of the full list; the totals describe the whole list, and
	// FirstChapterID always names the oldest chapter so clients
	// can offer "start reading" without fetching every page.
	ChapterTotal   int    `json:"chapter_total"`
	ChapterOffset  int    `json:"chapter_offset"`
	ChapterLimit   int    `json:"chapter_limit"`
	FirstChapterID string `json:"first_chapter_id,omitempty"`
	// Refreshing: a background sync is running; the client
	// silently refetches once to pick up fresh chapters.
	Refreshing bool `json:"refreshing,omitempty"`
}

// chapterPageOut is the /api/series/{id}/chapters response
// (perf plan P5.1).
type chapterPageOut struct {
	SeriesID string       `json:"series_id"`
	Total    int          `json:"total"`
	Offset   int          `json:"offset"`
	Limit    int          `json:"limit"`
	Chapters []chapterOut `json:"chapters"`
}

type chapterReadOut struct {
	ID        string       `json:"id"` // variant id actually being read
	ChapterID string       `json:"chapter_id"`
	Pages     []string     `json:"pages"`
	// PageDims is parallel to Pages: a [width, height] entry per
	// page, or nil (JSON null) where the dimensions are unknown.
	// The reader reserves each strip page's box from its entry so
	// the strip does not shift while pages load.
	PageDims []*[2]int    `json:"pageDims"`
	SeriesID string       `json:"series_id,omitempty"`
	PrevID   string       `json:"prev_id,omitempty"`
	NextID   string       `json:"next_id,omitempty"`
	Label    string       `json:"label,omitempty"`
	Variants []variantOut `json:"variants,omitempty"`
}

// pageDimsFor builds the all-unknown PageDims array for a page
// list (every entry nil). Server.pageDims (pagedims.go) is the
// resolving version used on the read path: it fills entries from
// the probe cache / persistent dims cache / a bounded probe pass.
func pageDimsFor(pages []string) []*[2]int {
	return make([]*[2]int, len(pages))
}

// ---------- helpers ----------

func (s *Server) sourceIDsOf(canonicalID string) []string {
	copies, err := s.store.ListSourceSeriesForCanonical(canonicalID)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range copies {
		if !seen[c.SourceID] {
			seen[c.SourceID] = true
			out = append(out, c.SourceID)
		}
	}
	return out
}

func (s *Server) listItemOf(row *store.SeriesRow) listItem {
	return listItem{
		ID: row.ID, Title: textutil.PrettyTitle(row.DisplayTitle), Cover: row.CoverURL,
		Sources: s.sourceIDsOf(row.ID),
	}
}

// resolveCanonicalID accepts a canonical id or any source-native series id.
func (s *Server) resolveCanonicalID(id string) string {
	if _, err := s.store.GetSeries(id); err == nil {
		return id
	}
	for _, src := range source.ByPriority() {
		if row, err := s.store.GetSourceSeriesByNative(src.ID(), id); err == nil && row.SeriesID != "" {
			return row.SeriesID
		}
	}
	return ""
}

// ---------- list endpoints ----------

func (s *Server) svcHot(ctx context.Context, sort string) ([]listItem, error) {
	src := source.Get("weebcentral")
	ls, ok := src.(source.ListSource)
	if !ok {
		return nil, fmt.Errorf("weebcentral has no lists")
	}
	items, err := ls.Hot(ctx, sort)
	if err != nil {
		return nil, err
	}
	wc := s.hotItems(ctx, items)
	// Weekly tab merges Atsumaru popular interleaved by rank
	// (Owner pick 2026-12-19); Atsu has no weekly/monthly split,
	// so Monthly/All-time stay pure WeebCentral. Fail-soft.
	if sort != "" && sort != "weekly_views" {
		return wc, nil
	}
	at, ok := source.Get("atsumaru").(source.ListSource)
	if !ok {
		return wc, nil
	}
	atItems, err := at.Hot(ctx, sort)
	if err != nil {
		return wc, nil
	}
	if len(atItems) > 24 {
		atItems = atItems[:24]
	}
	return interleaveHot(wc, s.hotItems(ctx, atItems)), nil
}

func (s *Server) hotItems(ctx context.Context, items []source.Series) []listItem {
	out := make([]listItem, 0, len(items))
	for _, it := range items {
		cid, err := s.engine.IngestSeries(ctx, it)
		if err != nil {
			out = append(out, listItem{ID: it.SourceSeriesID, Title: it.Title, Cover: it.CoverURL})
			continue
		}
		if row, err := s.store.GetSeries(cid); err == nil {
			out = append(out, s.listItemOf(row))
		}
	}
	return out
}

// interleaveHot alternates WeebCentral/Atsu by rank, deduped by
// canonical id (first occurrence wins, so a series on both lists
// keeps its earlier slot).
func interleaveHot(wc, at []listItem) []listItem {
	out := make([]listItem, 0, len(wc)+len(at))
	seen := map[string]bool{}
	for i := 0; i < len(wc) || i < len(at); i++ {
		for _, list := range [][]listItem{wc, at} {
			if i < len(list) && !seen[list[i].ID] {
				seen[list[i].ID] = true
				out = append(out, list[i])
			}
		}
	}
	return out
}

func (s *Server) svcLatest(ctx context.Context, page int) ([]updateOut, error) {
	src := source.Get("weebcentral")
	ls, ok := src.(source.ListSource)
	if !ok {
		return nil, fmt.Errorf("weebcentral has no lists")
	}
	ups, err := ls.Latest(ctx, page)
	if err != nil {
		return nil, err
	}
	// Project Suki same-day uploads first on page 1 (Owner pick
	// 2026-12-15: scanlator-direct freshness), then Atsumaru
	// recently-updated (2026-12-19), then WeebCentral. Fail-soft:
	// a down source contributes nothing.
	var atsuUps []source.Update
	if page <= 1 {
		if ps, ok := source.Get("projectsuki").(source.ListSource); ok {
			if psUps, perr := ps.Latest(ctx, 1); perr == nil {
				ups = append(psUps, ups...)
			}
		}
		if at, ok := source.Get("atsumaru").(source.ListSource); ok {
			if aUps, aerr := at.Latest(ctx, 1); aerr == nil {
				atsuUps = aUps
			}
		}
	}
	out := make([]updateOut, 0, len(ups)+len(atsuUps))
	seenSeries := map[string]bool{}
	// Atsu items emit after Suki, ahead of the first
	// WeebCentral item, deduped by canonical series.
	atsuOut := s.resolveAtsuLatest(ctx, atsuUps)
	flushedAtsu := false
	flushAtsu := func() {
		if flushedAtsu {
			return
		}
		flushedAtsu = true
		for _, ao := range atsuOut {
			if seenSeries[ao.SeriesID] {
				continue
			}
			seenSeries[ao.SeriesID] = true
			out = append(out, ao)
		}
	}
	for _, u := range ups {
		if u.Series.SourceID == "weebcentral" {
			flushAtsu()
		}
		cid, err := s.engine.IngestSeries(ctx, u.Series)
		title, cover := textutil.PrettyTitle(u.Series.Title), u.Series.CoverURL
		if err == nil {
			if row, err := s.store.GetSeries(cid); err == nil {
				title, cover = textutil.PrettyTitle(row.DisplayTitle), row.CoverURL
			}
		} else {
			cid = u.Series.SourceID + ":" + u.Series.SourceSeriesID
		}
		if seenSeries[cid] {
			continue
		}
		seenSeries[cid] = true
		out = append(out, updateOut{
			SeriesID: cid, SeriesTitle: title, Cover: cover,
			ChapterID: u.Chapter.SourceChapterID, Source: u.Series.SourceID,
		})
	}
	flushAtsu()
	return out, nil
}

// resolveAtsuLatest turns Atsumaru recently-updated items into
// feed entries. The feed has no chapter info, so the chapter
// link is the newest merged chapter already in the DB; series
// with no synced chapters yet are kicked to background sync
// (bounded) and skipped until a later load can link them.
func (s *Server) resolveAtsuLatest(ctx context.Context, ups []source.Update) []updateOut {
	out := []updateOut{}
	var kick []string
	for _, u := range ups {
		cid, err := s.engine.IngestSeries(ctx, u.Series)
		if err != nil {
			continue
		}
		chapterID := s.store.NewestChapterID(cid)
		if chapterID == "" {
			kick = append(kick, cid)
			continue
		}
		title, cover := textutil.PrettyTitle(u.Series.Title), u.Series.CoverURL
		if row, err := s.store.GetSeries(cid); err == nil {
			title, cover = textutil.PrettyTitle(row.DisplayTitle), row.CoverURL
		}
		out = append(out, updateOut{
			SeriesID: cid, SeriesTitle: title, Cover: cover,
			ChapterID: chapterID, Source: "atsumaru",
		})
	}
	s.kickLatestSync(kick)
	return out
}

// kickLatestSync background-syncs up to 5 series per call,
// deduped against syncs already in flight, so Latest loads
// gradually fill in Atsu series without hammering upstreams.
func (s *Server) kickLatestSync(ids []string) {
	s.latestSyncMu.Lock()
	if s.latestSyncInFlight == nil {
		s.latestSyncInFlight = map[string]bool{}
	}
	var todo []string
	for _, id := range ids {
		if len(todo) >= 5 {
			break
		}
		if id == "" || s.latestSyncInFlight[id] {
			continue
		}
		s.latestSyncInFlight[id] = true
		todo = append(todo, id)
	}
	s.latestSyncMu.Unlock()
	for _, id := range todo {
		go func(id string) {
			s.engine.SyncSeriesDetail(context.WithoutCancel(context.Background()), id, false)
			s.latestSyncMu.Lock()
			delete(s.latestSyncInFlight, id)
			s.latestSyncMu.Unlock()
		}(id)
	}
}

// ---------- search ----------

// svcSearch serves ?wait=db|all|live (perf plan P2.1). wait=db
// returns whatever the local index already has — possibly
// nothing — and never touches an upstream; the frontend search
// box uses it for an instant first paint. wait=all (the default)
// grows the index on a miss: every source is live-searched
// concurrently under a 5s budget, gated by the per-source
// upstream limiter (§1.3); a source that is over budget or fails
// contributes nothing (fail-soft). wait=live is phase 2 of the
// suggestion box (2026-12-19): Atsumaru-only live search,
// returning just the ingested canonicals in Typesense order for
// the frontend to append to the phase-1 list — a series only
// Atsu has must not stay invisible behind a weaker local match.
func (s *Server) svcSearch(ctx context.Context, q string, wait string) ([]listItem, error) {
	if wait == "live" {
		return s.svcSearchLive(ctx, q)
	}
	rows, err := s.store.SearchSeries(q)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && wait != "db" {
		liveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var g errgroup.Group
		for _, src := range source.ByPriority() {
			if !s.upstreamAllow(src.ID()) {
				continue
			}
			g.Go(func() error {
				hits, err := src.Search(liveCtx, q)
				if err != nil {
					return nil // fail-soft: this source contributes nothing
				}
				for _, h := range hits {
					s.engine.IngestSeries(liveCtx, h)
				}
				return nil
			})
		}
		_ = g.Wait()
		cancel()
		rows, err = s.store.SearchSeries(q)
		if err != nil {
			return nil, err
		}
	}
	{
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		s.kickDiscovery(ids)
	}
	return s.searchItems(rows, q), nil
}

func (s *Server) searchItems(rows []*store.SeriesRow, q string) []listItem {
	nq := textutil.NormalizeTitle(q)
	out := make([]listItem, 0, len(rows))
	for _, row := range rows {
		li := s.listItemOf(row)
		if !strings.Contains(textutil.NormalizeTitle(row.DisplayTitle), nq) {
			for _, a := range s.store.AliasesOf(row.ID) {
				if strings.Contains(textutil.NormalizeTitle(a), nq) && textutil.NormalizeTitle(a) != textutil.NormalizeTitle(row.DisplayTitle) {
					li.MatchedAlias = a
					break
				}
			}
		}
		out = append(out, li)
	}
	return out
}

// svcSearchLive is wait=live: one Atsumaru Typesense call behind
// the per-source limiter, first 10 hits ingested, canonicals
// returned in Typesense order. Fail-soft: limiter exhausted or
// Atsu down returns empty, phase-1 suggestions stand.
func (s *Server) svcSearchLive(ctx context.Context, q string) ([]listItem, error) {
	if len([]rune(q)) < 3 {
		return []listItem{}, nil
	}
	src := source.Get("atsumaru")
	if src == nil || !s.upstreamAllow("atsumaru") {
		return []listItem{}, nil
	}
	liveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	hits, err := src.Search(liveCtx, q)
	if err != nil {
		return []listItem{}, nil
	}
	if len(hits) > 10 {
		hits = hits[:10]
	}
	var rows []*store.SeriesRow
	seen := map[string]bool{}
	for _, h := range hits {
		cid, err := s.engine.IngestSeries(liveCtx, h)
		if err != nil || cid == "" || seen[cid] {
			continue
		}
		seen[cid] = true
		if row, err := s.store.GetSeries(cid); err == nil {
			rows = append(rows, row)
		}
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	s.kickDiscovery(ids)
	return s.searchItems(rows, q), nil
}

// kickDiscovery triggers background counterpart discovery +
// detail sync for up to 2 canonical series per request
// (silent-merge plan B1): search/browse appearances are the
// moment a series is known to be wanted, so that is when missing
// counterparts should be hunted. The rest sync on open.
func (s *Server) kickDiscovery(ids []string) {
	seen := map[string]bool{}
	n := 0
	for _, id := range ids {
		if id == "" || seen[id] || n >= 2 {
			continue
		}
		seen[id] = true
		n++
		go s.engine.SyncSeriesDetail(context.WithoutCancel(context.Background()), id, false)
	}
}

// ---------- browse (WeebCentral-driven filters, merged identity) ----------

func (s *Server) svcBrowse(ctx context.Context, f source.BrowseFilter) ([]browseItemOut, error) {
	src := source.Get("weebcentral")
	bs, ok := src.(source.BrowseSource)
	if !ok {
		return nil, fmt.Errorf("weebcentral has no browse")
	}
	items, err := bs.Browse(ctx, f)
	if err != nil {
		return nil, err
	}
	out := make([]browseItemOut, 0, len(items))
	for _, it := range items {
		o := browseItemOut{
			Title: it.Title, Cover: it.CoverURL, Kind: it.Kind,
			Status: it.Status, Author: it.Author, Tags: it.Tags,
		}
		if it.Year != 0 {
			o.Year = strconv.Itoa(it.Year)
		}
		cid, err := s.engine.IngestSeries(ctx, it)
		if err != nil {
			o.ID = it.SourceSeriesID
			out = append(out, o)
			continue
		}
		o.ID = cid
		if row, err := s.store.GetSeries(cid); err == nil {
			if row.DisplayTitle != "" {
				o.Title = textutil.PrettyTitle(row.DisplayTitle)
			}
			if row.CoverURL != "" {
				o.Cover = row.CoverURL
			}
			if row.Kind != "" {
				o.Kind = row.Kind
			}
			if row.Status != "" {
				o.Status = row.Status
			}
			if row.Author != "" {
				o.Author = row.Author
			}
			if row.Year != 0 {
				o.Year = strconv.Itoa(row.Year)
			}
		}
		o.Sources = s.sourceIDsOf(cid)
		out = append(out, o)
	}
	{
		ids := make([]string, 0, len(out))
		for _, o := range out {
			ids = append(ids, o.ID)
		}
		s.kickDiscovery(ids)
	}
	return out, nil
}

// ---------- series detail ----------

// ---------- description choice ----------

// readOnlineRe matches the "Read X online …" lead-in scrapers
// put in meta descriptions.
var readOnlineRe = regexp.MustCompile(`(?i)^read\b.*\bonline\b`)

// isBoilerplateDesc reports whether a description is scraper
// boilerplate or a stub rather than a synopsis: a "Read … online
// for free" style line, or a fragment under ~60 chars with no
// sentence in it. Empty counts as boilerplate (missing), so the
// caller fills it from an alternate when one exists.
func isBoilerplateDesc(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return true
	}
	if strings.Contains(strings.ToLower(t), "online for free") {
		return true
	}
	if readOnlineRe.MatchString(t) {
		return true
	}
	return len(t) < 60 && !strings.ContainsAny(t, ".!?")
}

var (
	brTagRe        = regexp.MustCompile(`(?i)<br\s*/?>`)
	anyTagRe       = regexp.MustCompile(`<[^>]+>`)
	sourceCreditRe = regexp.MustCompile(`(?i)\s*\(source:[^)]*\)\s*$`)
)

// cleanSynopsis normalizes a filled-in synopsis (AniList-style
// text especially): <br> becomes a newline, remaining HTML tags
// are stripped, entities are unescaped, and a trailing
// "(Source: …)" credit is trimmed.
func cleanSynopsis(s string) string {
	s = brTagRe.ReplaceAllString(s, "\n")
	s = anyTagRe.ReplaceAllString(s, "")
	s = textutil.Un(s)
	s = sourceCreditRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// pickDescription returns the primary description when it is a
// real synopsis. When it is boilerplate or missing, the longest
// real synopsis among the alternates wins (cleaned); when no
// source has a real one, the result is empty — the detail page
// hides an empty description rather than showing boilerplate.
func pickDescription(primary string, alternates []string) string {
	if !isBoilerplateDesc(primary) {
		return primary
	}
	best := ""
	for _, alt := range alternates {
		if isBoilerplateDesc(alt) {
			continue
		}
		if len(alt) > len(best) {
			best = alt
		}
	}
	if best == "" {
		return ""
	}
	return cleanSynopsis(best)
}

func (s *Server) svcSeriesDetail(ctx context.Context, id string) (*seriesDetailOut, error) {
	canonicalID := s.resolveCanonicalID(id)
	if canonicalID == "" {
		return nil, weebcentral.ErrNotFound
	}
	// Stale-while-revalidate: with chapters already in the DB,
	// serve them now and sync in the background — blocking on
	// the slowest source made detail opens take ~2s whenever a
	// copy was stale or newly linked. A true first open (no
	// chapters yet) still syncs inline so the page is not empty.
	refreshing := false
	if existing, _ := s.store.GetChapters(canonicalID); len(existing) > 0 {
		if s.engine.SyncNeeded(canonicalID) {
			refreshing = s.kickDetailSync(canonicalID)
		}
	} else {
		s.engine.SyncSeriesDetail(ctx, canonicalID, false)
	}

	row, err := s.store.GetSeries(canonicalID)
	if err != nil {
		return nil, weebcentral.ErrNotFound
	}
	copies, _ := s.store.ListSourceSeriesForCanonical(canonicalID)
	policies := s.store.GetSeriesPolicy(canonicalID)
	chapters, _ := s.store.GetChapters(canonicalID)

	// per-source chapter counts from variants
	counts := map[string]int{}
	for _, ch := range chapters {
		seenSrc := map[string]bool{}
		for _, v := range ch.Variants {
			if !seenSrc[v.SourceID] {
				seenSrc[v.SourceID] = true
				counts[v.SourceID]++
			}
		}
	}
	// One entry per source: duplicate copies of one source
	// (duplicate listings, editions) collapse to the best copy.
	bestBySource := s.engine.BestCopyBySource(canonicalID, copies)
	var srcInfos []seriesSourceInfo
	for _, cp := range copies {
		if bestBySource[cp.SourceID] != cp {
			continue
		}
		name := cp.SourceID
		if s := source.Get(cp.SourceID); s != nil {
			name = s.Name()
		}
		mode := policies[cp.SourceID]
		if mode == "" {
			mode = "fill"
		}
		srcInfos = append(srcInfos, seriesSourceInfo{
			Source: cp.SourceID, Name: name, SourceSeriesID: cp.SourceSeriesID,
			ChapterCount: counts[cp.SourceID], Policy: mode,
		})
	}

	pref := s.engine.PreferredCopy(canonicalID, copies, policies)
	prefSource := ""
	if pref != nil {
		prefSource = pref.SourceID
	}

	var tags []string
	if pref != nil {
		if prow, err := s.store.GetSourceSeries(pref.ID); err == nil {
			tags = prow.Tags
		}
	}

	// The canonical description comes from the preferred copy,
	// and some sources fill it with SEO boilerplate ("Read One
	// Piece Manga online for free") instead of a synopsis. When
	// the primary text is boilerplate, fill from the best real
	// synopsis among the other copies (see pickDescription).
	var altDescs []string
	for _, cp := range copies {
		if policies[cp.SourceID] == "ignore" {
			continue // an ignored source contributes nothing, text included
		}
		altDescs = append(altDescs, cp.Description)
	}

	out := &seriesDetailOut{
		ID: row.ID, Title: textutil.PrettyTitle(row.DisplayTitle), Cover: row.CoverURL,
		Description: pickDescription(row.Description, altDescs), Author: row.Author, Tags: tags,
		Aliases:   s.store.AliasesOf(canonicalID),
		AnilistID: row.AnilistID.Int64, MalID: row.MalID.Int64,
		Sources: srcInfos,
	}
	for _, ch := range chapters {
		co := chapterOut{ID: ch.ID, Origin: "fill"}
		chosen := s.engine.ChooseVariant(ch, policies)
		hasPref := false
		visible := 0
		for _, v := range ch.Variants {
			if policies[v.SourceID] == "ignore" {
				continue // §9.2: an ignored source is invisible for this series
			}
			visible++
			name := v.SourceID
			if s := source.Get(v.SourceID); s != nil {
				name = s.Name()
			}
			co.Variants = append(co.Variants, variantOut{
				ID: v.ID, Source: v.SourceID, SourceName: name,
				Label: v.Label, PageCount: v.PageCount,
			})
			if v.SourceID == prefSource {
				hasPref = true
			}
		}
		if visible == 0 {
			continue // chapter exists only in ignored sources: hidden
		}
		if hasPref {
			co.Origin = "primary"
		}
		if chosen != nil {
			co.ChosenVariantID = chosen.ID
			co.Label = chosen.Label
		}
		if co.Label == "" && ch.Number.Valid {
			co.Label = "Chapter " + strconv.FormatFloat(ch.Number.Float64, 'f', -1, 64)
		}
		if ch.Number.Valid {
			n := ch.Number.Float64
			co.Number = &n
		}
		out.Chapters = append(out.Chapters, co)
	}
	if out.Chapters == nil {
		out.Chapters = []chapterOut{}
	}
	if out.Tags == nil {
		out.Tags = []string{}
	}
	if out.Aliases == nil {
		out.Aliases = []string{}
	}
	out.ChapterTotal = len(out.Chapters)
	out.ChapterOffset = 0
	out.ChapterLimit = len(out.Chapters)
	if len(out.Chapters) > 0 {
		// The list is newest-first; the oldest chapter is last.
		out.FirstChapterID = out.Chapters[len(out.Chapters)-1].ID
	}
	if out.Sources == nil {
		out.Sources = []seriesSourceInfo{}
	}
	out.Refreshing = refreshing
	return out, nil
}

// kickDetailSync starts one background SyncSeriesDetail per
// canonical; reports whether a sync is running (started now or
// already in flight) so the client knows to refetch.
func (s *Server) kickDetailSync(canonicalID string) bool {
	s.detailSyncMu.Lock()
	if s.detailSyncInFlight == nil {
		s.detailSyncInFlight = map[string]bool{}
	}
	if s.detailSyncInFlight[canonicalID] {
		s.detailSyncMu.Unlock()
		return true
	}
	s.detailSyncInFlight[canonicalID] = true
	s.detailSyncMu.Unlock()
	go func() {
		defer func() {
			s.detailSyncMu.Lock()
			delete(s.detailSyncInFlight, canonicalID)
			s.detailSyncMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		s.engine.SyncSeriesDetail(ctx, canonicalID, false)
	}()
	return true
}

// svcSeriesDetailPaged returns the series detail with the
// chapter list sliced to one page (perf plan P5.1). order is
// "desc" (newest first — the canonical list order) or "asc"
// (oldest first). offset/limit are pre-validated by the handler
// (limit in [1,500]).
func (s *Server) svcSeriesDetailPaged(ctx context.Context, id string, offset, limit int, order string) (*seriesDetailOut, error) {
	full, err := s.svcSeriesDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	chs := full.Chapters
	if order == "asc" {
		rev := make([]chapterOut, len(chs))
		for i, c := range chs {
			rev[len(chs)-1-i] = c
		}
		chs = rev
	}
	total := len(chs)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	full.Chapters = append([]chapterOut{}, chs[offset:end]...)
	full.ChapterTotal = total
	full.ChapterOffset = offset
	full.ChapterLimit = limit
	return full, nil
}

// svcSeriesChapters serves one page of a series' chapter list
// without the detail payload (perf plan P5.1).
func (s *Server) svcSeriesChapters(ctx context.Context, id string, offset, limit int, order string) (*chapterPageOut, error) {
	d, err := s.svcSeriesDetailPaged(ctx, id, offset, limit, order)
	if err != nil {
		return nil, err
	}
	return &chapterPageOut{
		SeriesID: d.ID, Total: d.ChapterTotal,
		Offset: d.ChapterOffset, Limit: d.ChapterLimit,
		Chapters: d.Chapters,
	}, nil
}

// ---------- library availability ----------

type availabilityChapterOut struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Number          *float64 `json:"number,omitempty"`
	ChosenVariantID string   `json:"chosen_variant_id"`
}

type availabilityNextOut struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// availabilityOut is one series' entry in the
// /api/library-availability response. Chapters is the visible
// chapter list (newest first, the catalog order) in the compact
// shape the Library needs to place its local read set and
// resume pointer against the catalog: the client's read set is
// a flat chapter-id set with no series grouping, so exact
// unread counts are only computable against this list.
type availabilityOut struct {
	Total       int                      `json:"total"`
	LatestLabel string                   `json:"latestLabel"`
	Cover       string                   `json:"cover"`
	NextAfter   *availabilityNextOut     `json:"nextAfter,omitempty"`
	Chapters    []availabilityChapterOut `json:"chapters"`
}

// svcLibraryAvailability reports, per requested series id, the
// chapters the catalog already holds — store-only, no upstream
// sync: a series the catalog has never seen is omitted from the
// result and the caller degrades to progress-only captions.
// Visibility and labels follow svcSeriesDetail (a chapter whose
// variants all sit in ignored sources is hidden; the label is
// the chosen variant's, falling back to the chapter number).
// after optionally maps a requested id to a chapter the caller
// read last (canonical or chosen-variant id); nextAfter then
// names the visible chapter that follows it in reading order.
func (s *Server) svcLibraryAvailability(ids []string, after map[string]string) map[string]*availabilityOut {
	out := map[string]*availabilityOut{}
	for _, id := range ids {
		canonicalID := s.resolveCanonicalID(id)
		if canonicalID == "" {
			continue
		}
		chapters, err := s.store.GetChapters(canonicalID)
		if err != nil {
			continue
		}
		policies := s.store.GetSeriesPolicy(canonicalID)
		entry := &availabilityOut{Chapters: []availabilityChapterOut{}}
		// The catalog's current cover rides along: library
		// entries saved at import time can hold a stale (or
		// empty) URL, and the client refreshes its stored
		// cover from this field.
		if row, err := s.store.GetSeries(canonicalID); err == nil {
			entry.Cover = row.CoverURL
		}
		for _, ch := range chapters {
			visible := false
			for _, v := range ch.Variants {
				if policies[v.SourceID] != "ignore" {
					visible = true
					break
				}
			}
			if !visible {
				continue
			}
			co := availabilityChapterOut{ID: ch.ID}
			if chosen := s.engine.ChooseVariant(ch, policies); chosen != nil {
				co.ChosenVariantID = chosen.ID
				co.Label = chosen.Label
			}
			if co.Label == "" && ch.Number.Valid {
				co.Label = "Chapter " + strconv.FormatFloat(ch.Number.Float64, 'f', -1, 64)
			}
			if ch.Number.Valid {
				n := ch.Number.Float64
				co.Number = &n
			}
			entry.Chapters = append(entry.Chapters, co)
		}
		entry.Total = len(entry.Chapters)
		if entry.Total > 0 {
			entry.LatestLabel = entry.Chapters[0].Label
		}
		if anchor := after[id]; anchor != "" {
			// The list is newest-first, so the chapter that
			// follows the anchor in reading order sits one
			// slot earlier in the slice.
			for i, co := range entry.Chapters {
				if co.ID == anchor || co.ChosenVariantID == anchor {
					if i > 0 {
						next := entry.Chapters[i-1]
						entry.NextAfter = &availabilityNextOut{ID: next.ID, Label: next.Label}
					}
					break
				}
			}
		}
		out[id] = entry
	}
	return out
}

// ---------- chapter reading ----------

// readChapterVariants reads a chapter trying its variants in
// preference order (see orderedVariants) and returns the first read
// that succeeds. A variant whose source cannot serve pages right now
// must not wall off the whole chapter when another source has it. If every
// variant fails, the first error wins, so a single-source chapter
// still surfaces its own source's explanation.
// errChapterUnavailable is the ONLY error the chapter read path
// surfaces when every variant failed (silent-merge plan A5): the
// handler maps it to a clean 502 {"error":"chapter unavailable"}
// with no source names, hostnames, or internal detail. The full
// failure chain is logged at WARN server-side.
var errChapterUnavailable = fmt.Errorf("chapter unavailable")

func (s *Server) readChapterVariants(ctx context.Context, ch *store.ChapterRow) (*chapterReadOut, error) {
	policies := s.store.GetSeriesPolicy(ch.SeriesID)
	var chain []string
	var firstErr error
	for _, v := range s.engine.OrderedVariants(ch, policies) {
		out, err := s.readVariant(ctx, v)
		if err == nil {
			// A2 pre-flight: with alternatives available, verify
			// this variant's pages actually load before serving
			// it — a variant whose Pages() answers but whose CDN
			// is dead must fall through silently too.
			if len(ch.Variants) > 1 && !s.probeVariant(ctx, v, out.Pages) {
				s.store.RecordVariantResult(v.ID, false)
				chain = append(chain, fmt.Sprintf("%s: page probe failed", v.ID))
				continue
			}
			s.store.RecordVariantResult(v.ID, true)
			return out, nil
		}
		s.store.RecordVariantResult(v.ID, false)
		chain = append(chain, fmt.Sprintf("%s: %v", v.ID, err))
		if firstErr == nil {
			firstErr = err
		}
	}
	if len(chain) > 0 {
		s.logger.Warn("chapter: all variants failed",
			"chapter_id", ch.ID, "series_id", ch.SeriesID,
			"chain", strings.Join(chain, " | "))
	}
	if len(ch.Variants) == 1 && firstErr != nil {
		// Single-variant chapters keep the historical passthrough:
		// the Reader's "open it there" link-out rides on the
		// variant's own error (C2 — link-outs survive ONLY here).
		return nil, firstErr
	}
	return nil, errChapterUnavailable
}

// probeClient bounds every page probe (A2): 3s per request.
var probeClient = &http.Client{Timeout: 3 * time.Second}

// probeVariant checks the first, middle and last page URLs of a
// variant (probePage: a ranged GET for the page's first chunk,
// falling back to HEAD / a 1-byte ranged GET when that fails —
// see pagedims.go). Two or more failures out of three condemn the
// variant. Results are cached for 5 minutes in sync_state under
// entity "variant_probe", so a hot chapter does not re-probe on
// every read. A single-page chapter probes that page once and
// needs it to pass.
func (s *Server) probeVariant(ctx context.Context, v *store.VariantRow, pages []string) bool {
	if len(pages) == 0 {
		return false
	}
	if s.store.Fresh("variant_probe", v.ID, 5*time.Minute) {
		return s.store.SyncOK("variant_probe", v.ID)
	}
	idx := []int{0, len(pages) / 2, len(pages) - 1}
	seen := map[int]bool{}
	var targets []string
	for _, i := range idx {
		if !seen[i] {
			seen[i] = true
			targets = append(targets, pages[i])
		}
	}
	fails := 0
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, u := range targets {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			if ok, _ := s.probePageCached(ctx, u); !ok {
				mu.Lock()
				fails++
				mu.Unlock()
			}
		}(u)
	}
	wg.Wait()
	need := 2 // 2-of-3 failures condemn; a lone target must pass
	if len(targets) == 1 {
		need = 1
	}
	ok := fails < need
	if ok {
		s.store.SetSync("variant_probe", v.ID, nil)
	} else {
		s.store.SetSync("variant_probe", v.ID, fmt.Errorf("page probe failed (%d/%d)", fails, len(targets)))
	}
	return ok
}

func (s *Server) svcChapter(ctx context.Context, id string) (*chapterReadOut, error) {
	// 1) variant id
	if v, err := s.store.GetVariant(id); err == nil {
		out, err := s.readVariant(ctx, v)
		if err == nil {
			return out, nil
		}
		// The requested variant can't serve pages; fall back to the
		// chapter's other variants before giving up.
		if ch, cerr := s.store.GetChapter(v.ChapterID); cerr == nil && len(ch.Variants) > 1 {
			if out2, err2 := s.readChapterVariants(ctx, ch); err2 == nil {
				return out2, nil
			} else {
				return nil, err2
			}
		}
		return nil, err
	}
	// 2) canonical chapter id -> variants in preference order
	if ch, err := s.store.GetChapter(id); err == nil && len(ch.Variants) > 0 {
		return s.readChapterVariants(ctx, ch)
	}
	// 3) source-native chapter id known as a variant
	for _, src := range source.ByPriority() {
		if v, err := s.store.GetVariantByNative(src.ID(), id); err == nil {
			out, err := s.readVariant(ctx, v)
			if err == nil {
				return out, nil
			}
			if ch, cerr := s.store.GetChapter(v.ChapterID); cerr == nil && len(ch.Variants) > 1 {
				if out2, err2 := s.readChapterVariants(ctx, ch); err2 == nil {
					return out2, nil
				} else {
					return nil, err2
				}
			}
			return nil, err
		}
	}
	// 4) legacy fallback: WeebCentral native id, series not yet synced.
	//    Preserves the exact pre-merge behavior (incl. prev/next semantics).
	if s.wc == nil {
		// WeebCentral disabled via WEEB_DISABLE_SOURCES: there is
		// no legacy fallback to fall back to (§3.1 item 1 — this
		// used to nil-pointer panic).
		return nil, weebcentral.ErrNotFound
	}
	ch, err := s.wc.ChapterPages(id)
	if err != nil {
		return nil, err
	}
	return &chapterReadOut{
		ID: ch.ID, Pages: ch.Pages, PageDims: s.pageDims(ctx, ch.ID, ch.Pages), SeriesID: ch.SeriesID,
		PrevID: ch.PrevID, NextID: ch.NextID, Label: ch.Label,
	}, nil
}

func (s *Server) readVariant(ctx context.Context, v *store.VariantRow) (out *chapterReadOut, err error) {
	// A5: a panicking adapter must degrade to "this variant
	// failed", never crash the read — the fallback chain decides
	// what the user sees.
	defer func() {
		if r := recover(); r != nil {
			s.logger.Warn("chapter: variant panicked", "variant_id", v.ID, "panic", fmt.Sprint(r))
			out, err = nil, fmt.Errorf("variant panicked: %v", r)
		}
	}()
	src := source.Get(v.SourceID)
	if src == nil {
		return nil, fmt.Errorf("unknown source %s", v.SourceID)
	}
	pages, err := src.Pages(ctx, v.SourceChapterID)
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		// An empty page list is a failed variant, not a chapter
		// with no pages (A5).
		return nil, fmt.Errorf("variant returned no pages")
	}
	if v.PageCount == 0 && len(pages) > 0 {
		s.store.SetVariantPageCount(v.ID, len(pages))
	}
	ch, err := s.store.GetChapter(v.ChapterID)
	if err != nil {
		return &chapterReadOut{ID: v.ID, ChapterID: v.ChapterID, Pages: pages, PageDims: s.pageDims(ctx, v.ID, pages), Label: v.Label}, nil
	}
	out = &chapterReadOut{
		ID: v.ID, ChapterID: ch.ID, Pages: pages, PageDims: s.pageDims(ctx, v.ID, pages), SeriesID: ch.SeriesID, Label: v.Label,
	}
	// neighbors in reading order by sort_key (list order is newest-first):
	// prev = greatest sort_key below current, next = smallest above.
	all, err := s.store.GetChapters(ch.SeriesID)
	if err == nil {
		policies := s.store.GetSeriesPolicy(ch.SeriesID)
		var prevCh, nextCh *store.ChapterRow
		for _, c := range all {
			if c.ID == ch.ID {
				continue
			}
			if c.SortKey < ch.SortKey && (prevCh == nil || c.SortKey > prevCh.SortKey) {
				cc := c
				prevCh = cc
			}
			if c.SortKey > ch.SortKey && (nextCh == nil || c.SortKey < nextCh.SortKey) {
				cc := c
				nextCh = cc
			}
		}
		if prevCh != nil {
			if nv := s.engine.ChooseVariant(prevCh, policies); nv != nil {
				out.PrevID = nv.ID
			}
		}
		if nextCh != nil {
			if nv := s.engine.ChooseVariant(nextCh, policies); nv != nil {
				out.NextID = nv.ID
			}
		}
		for _, vv := range ch.Variants {
			name := vv.SourceID
			if s := source.Get(vv.SourceID); s != nil {
				name = s.Name()
			}
			out.Variants = append(out.Variants, variantOut{
				ID: vv.ID, Source: vv.SourceID, SourceName: name,
				Label: vv.Label, PageCount: vv.PageCount,
			})
		}
	}
	if out.Label == "" && ch.Number.Valid {
		out.Label = "Chapter " + strconv.FormatFloat(ch.Number.Float64, 'f', -1, 64)
	}
	return out, nil
}

// candidateSide renders one side of a match candidate for the review UI.
func (s *Server) candidateSide(r *store.SourceSeriesRow) map[string]any {
	if r == nil {
		return map[string]any{}
	}
	name := r.SourceID
	if s := source.Get(r.SourceID); s != nil {
		name = s.Name()
	}
	out := map[string]any{
		"row_id":           r.ID,
		"source":           r.SourceID,
		"source_name":      name,
		"source_series_id": r.SourceSeriesID,
		"title":            r.Title,
		"author":           r.Author,
		"year":             r.Year,
		"cover":            r.CoverURL,
		"canonical_id":     r.SeriesID,
	}
	if r.SeriesID != "" {
		if cs, err := s.store.GetSeries(r.SeriesID); err == nil {
			out["canonical_title"] = cs.DisplayTitle
			out["aliases"] = s.store.AliasesOf(r.SeriesID)
		}
	}
	return out
}

// ---------- page alternates (silent-merge plan A4 step 1) ----------

type pagesEntry struct {
	pages []string
	at    time.Time
}

// variantPages returns a variant's page list, memoized for 10
// minutes.
func (s *Server) variantPages(ctx context.Context, v *store.VariantRow) ([]string, error) {
	s.pagesMu.Lock()
	if e, ok := s.pagesCache[v.ID]; ok && time.Since(e.at) < 10*time.Minute {
		s.pagesMu.Unlock()
		return e.pages, nil
	}
	s.pagesMu.Unlock()
	src := source.Get(v.SourceID)
	if src == nil {
		return nil, fmt.Errorf("unknown source %s", v.SourceID)
	}
	pages, err := src.Pages(ctx, v.SourceChapterID)
	if err != nil {
		return nil, err
	}
	s.pagesMu.Lock()
	s.pagesCache[v.ID] = pagesEntry{pages: pages, at: time.Now()}
	s.pagesMu.Unlock()
	return pages, nil
}

// svcPageAlternates returns up to 3 alternate upstream URLs for
// page n (0-based) of a chapter, across its variants in read
// order — with hosts currently deprioritized by the image proxy's
// failure tracker (C3) sorted last. Step 1 returns raw upstream
// URLs; the Reader wraps them in /img like any other page.
func (s *Server) svcPageAlternates(ctx context.Context, id string, n int) ([]string, error) {
	var ch *store.ChapterRow
	if v, err := s.store.GetVariant(id); err == nil {
		c, err := s.store.GetChapter(v.ChapterID)
		if err != nil {
			return nil, err
		}
		ch = c
	} else if c, err := s.store.GetChapter(id); err == nil {
		ch = c
	} else {
		return nil, fmt.Errorf("chapter not found")
	}
	policies := s.store.GetSeriesPolicy(ch.SeriesID)
	var urls []string
	for _, v := range s.engine.OrderedVariants(ch, policies) {
		pages, err := s.variantPages(ctx, v)
		if err != nil || n >= len(pages) {
			continue
		}
		urls = append(urls, pages[n])
	}
	// Deprioritized hosts last (stable), then cap at 3.
	var good, bad []string
	for _, u := range urls {
		host := ""
		if pu, err := neturl.Parse(u); err == nil {
			host = pu.Host
		}
		if imgproxy.HostDeprioritized(host) {
			bad = append(bad, u)
		} else {
			good = append(good, u)
		}
	}
	urls = append(good, bad...)
	if len(urls) > 3 {
		urls = urls[:3]
	}
	if urls == nil {
		urls = []string{}
	}
	return urls, nil
}
