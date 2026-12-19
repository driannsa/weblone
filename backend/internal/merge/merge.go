package merge

// Package merge is weebclone's merge engine
// (docs/MERGE-SOURCE-DESIGN.md §7–§9): identity resolution, chapter
// keys, scoring, ingest, policy resolution. It sits on the store and
// the source registry; the HTTP layer calls it through Engine.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"weebclone/internal/resilience"
	"weebclone/internal/source"
	"weebclone/internal/store"
	"weebclone/internal/textutil"

	"golang.org/x/sync/errgroup"
)

// Engine carries the merge engine's dependencies. It is stateless
// beyond them, so callers may construct one per call.
type Engine struct {
	store *store.Store
	http  *http.Client
	// bridge overrides the AniList bridge lookup in tests; nil means
	// the real bridgeLookup.
	bridge func(ctx context.Context, ss source.Series, localChapters int) (*bridgeResult, error)
}

// bridgeFn runs the AniList bridge lookup (or its test override).
// localChapters disambiguates sibling entries; 0 = unknown.
func (e *Engine) bridgeFn(ctx context.Context, ss source.Series, localChapters int) (*bridgeResult, error) {
	if e.bridge != nil {
		return e.bridge(ctx, ss, localChapters)
	}
	return e.bridgeLookupHint(ctx, ss, localChapters)
}

// New builds an Engine on the given store and HTTP client (the client
// feeds the AniList bridge).
func New(st *store.Store, client *http.Client) *Engine {
	return &Engine{store: st, http: client}
}

func normalizeName(t string) string { return textutil.NormalizeTitle(t) }

// sameName compares person names order-insensitively: sources disagree on
// name order ("AKUTAMI Gege" on Toonkotsu vs "Gege Akutami" on
// WeebCentral), so the normalized token sets are compared sorted.

func sameName(a, b string) bool {
	tok := func(s string) string {
		f := strings.Fields(textutil.NormalizeTitle(s))
		sort.Strings(f)
		return strings.Join(f, " ")
	}
	return tok(a) != "" && tok(a) == tok(b)
}

func aliasKind(t string) string {
	for _, r := range t {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return "native"
		}
		if r > 127 {
			return "synonym"
		}
	}
	return "synonym"
}

// ---------- chapter keys (§8.1) ----------

var (
	reChapNum  = regexp.MustCompile(`(?i)(?:chapter|chap|ch|episode|ep)\.?\s*(\d+(?:\.\d+)?)`)
	reVolNum   = regexp.MustCompile(`(?i)(?:volume|vol)\.?\s*(\d+)`)
	reBareNum  = regexp.MustCompile(`(\d+(?:\.\d+)?)`)
	reClassKey = regexp.MustCompile(`(?i)\b(oneshot|one shot|extra|special|prologue|epilogue|bonus|side story|interlude|afterword)\b`)
)

// parseChapterNumber and chapterKey delegate to textutil (shared
// with the store, which keys stored variants by the same chapter key).

// ScoreBreakdown is the per-signal score detail for a candidate
// pair; it is stored as JSON on the match_candidates row.
type ScoreBreakdown struct {
	Alias   int `json:"alias"`
	Bridge  int `json:"bridge"`
	Author  int `json:"author"`
	Year    int `json:"year"`
	Chapter int `json:"chapter_set"`
	Latest  int `json:"latest_chapter"`
	Kind    int `json:"kind"`
	// Titles is the chapter-title overlap signal (silent-merge
	// plan B2), added by ScorePairWithChapters: +15 when at least
	// 3 normalized chapter titles match. CountSim is B3: +5 when
	// both chapter counts are >=10 and within 10% of each other.
	Titles   int `json:"chapter_titles"`
	CountSim int `json:"count_similarity"`
	// Cover is the B4 dHash signal: +15 when both covers are the
	// same artwork (Hamming <= 8). Only ever set by the rescore
	// pass, only for candidates in the 30-79 band.
	Cover int `json:"cover_dhash"`
	Total int `json:"total"`
}

func ScorePair(a, b source.Series, aAliases, bAliases map[string]bool, aChapters, bChapters map[float64]bool, aAnilist, bAnilist int64) ScoreBreakdown {
	var s ScoreBreakdown
	// alias overlap (any title of A vs any title of B)
	for _, t := range append([]string{a.Title}, a.AltTitles...) {
		if n := textutil.NormalizeTitle(t); n != "" && bAliases[n] {
			s.Alias = 50
			break
		}
	}
	if s.Alias == 0 {
		for _, t := range append([]string{b.Title}, b.AltTitles...) {
			if n := textutil.NormalizeTitle(t); n != "" && aAliases[n] {
				s.Alias = 50
				break
			}
		}
	}
	if aAnilist != 0 && aAnilist == bAnilist {
		s.Bridge = 60
	}
	if a.Author != "" && b.Author != "" && sameName(a.Author, b.Author) {
		s.Author = 20
		if a.Artist != "" && b.Artist != "" && sameName(a.Artist, b.Artist) {
			s.Author += 10
		}
	}
	if a.Year != 0 && b.Year != 0 && math.Abs(float64(a.Year-b.Year)) <= 1 {
		s.Year = 10
	}
	if len(aChapters) > 0 && len(bChapters) > 0 {
		inter, union := 0, 0
		seen := map[float64]bool{}
		for n := range aChapters {
			seen[n] = true
		}
		for n := range bChapters {
			seen[n] = true
		}
		union = len(seen)
		for n := range aChapters {
			if bChapters[n] {
				inter++
			}
		}
		if union > 0 && float64(inter)/float64(union) >= 0.7 {
			s.Chapter = 20
		}
		la, lb := maxChapter(aChapters), maxChapter(bChapters)
		if la > 0 && lb > 0 && math.Abs(la-lb) <= 2 {
			s.Latest = 10
		}
		// B3: similar chapter counts (both substantial, within
		// 10%) weakly corroborate identity.
		ca, cb := len(aChapters), len(bChapters)
		if ca >= 10 && cb >= 10 {
			hi, lo := ca, cb
			if lo > hi {
				hi, lo = lo, hi
			}
			if float64(hi-lo)/float64(hi) <= 0.10 {
				s.CountSim = 5
			}
		}
	}
	if a.Kind != "" && a.Kind == b.Kind {
		s.Kind = 5
	}
	s.Total = s.Alias + s.Bridge + s.Author + s.Year + s.Chapter + s.Latest + s.Kind + s.Titles + s.CountSim + s.Cover
	return s
}

func maxChapter(m map[float64]bool) float64 {
	max := 0.0
	for n := range m {
		if n > max {
			max = n
		}
	}
	return max
}

// ---------- ingest & matching ----------

const (
	ttlCounterpart = 24 * time.Hour
	ttlBridge      = 30 * 24 * time.Hour
	// ttlChapterList bounds how long a synced copy's chapter list
	// may age before SyncSeriesDetail refreshes it, even when the
	// (longer) series-detail TTL has not expired (perf plan P3.4).
	ttlChapterList = 6 * time.Hour
)

// seriesDetailTTL is the freshness window for a synced series
// detail: 24h by default, 48h only when WEEB_ADAPTIVE_TTL=1
// (perf plan P3.4 — adaptive TTL is opt-in, off by default).
func seriesDetailTTL() time.Duration {
	if os.Getenv("WEEB_ADAPTIVE_TTL") == "1" {
		return 48 * time.Hour
	}
	return 24 * time.Hour
}

// ingestSeries records a source series and resolves its canonical series:
// existing link → alias-exact → bridge → scored candidates → new canonical.
// Returns the canonical series id.

func (e *Engine) IngestSeries(ctx context.Context, ss source.Series) (string, error) {
	rowID, err := e.store.UpsertSourceSeries(ss)
	if err != nil {
		return "", err
	}
	row, err := e.store.GetSourceSeries(rowID)
	if err != nil {
		return "", err
	}
	if row.SeriesID != "" {
		e.addTitlesAsAliases(row.SeriesID, ss, ss.SourceID)
		if ss.AnilistID != 0 {
			e.store.SetSeriesAnilist(row.SeriesID, ss.AnilistID)
		}
		return row.SeriesID, nil
	}

	// 0) decisive bridge-id match: a source that natively carries an
	// AniList id links straight onto the canonical that the bridge or
	// another source already identified.
	if ss.AnilistID != 0 {
		if existing, err := e.store.SeriesByAnilist(ss.AnilistID); err == nil && existing != nil {
			e.store.LinkSourceSeries(rowID, existing.ID, "auto", 100)
			e.addTitlesAsAliases(existing.ID, ss, ss.SourceID)
			return existing.ID, nil
		}
	}

	// 1) exact alias match on any title variant
	for _, t := range append([]string{ss.Title}, ss.AltTitles...) {
		if cid, ok := e.store.SeriesByAliasNorm(textutil.NormalizeTitle(t)); ok {
			e.store.LinkSourceSeries(rowID, cid, "auto", 50)
			e.addTitlesAsAliases(cid, ss, ss.SourceID)
			if ss.AnilistID != 0 {
				e.store.SetSeriesAnilist(cid, ss.AnilistID)
			}
			return cid, nil
		}
	}

	// 2) scored matching against existing canonical series
	myAliases := map[string]bool{}
	for _, t := range append([]string{ss.Title}, ss.AltTitles...) {
		myAliases[textutil.NormalizeTitle(t)] = true
	}
	all, err := e.store.ListAllSeriesLight()
	if err == nil {
		bestScore, bestID := 0, ""
		var bestBreak ScoreBreakdown
		for _, cand := range all {
			candAliases := e.store.AliasNormsOf(cand.ID)
			if len(candAliases) == 0 {
				candAliases = map[string]bool{textutil.NormalizeTitle(cand.DisplayTitle): true}
			}
			bs := ScorePair(ss, source.Series{
				Title: cand.DisplayTitle, Author: cand.Author, Artist: cand.Artist,
				Year: cand.Year, Kind: cand.Kind,
			}, myAliases, candAliases, nil, nil, 0, 0)
			if bs.Total > bestScore {
				bestScore, bestID, bestBreak = bs.Total, cand.ID, bs
			}
		}
		if bestID != "" && bestScore >= autoMergeThreshold() {
			e.store.LinkSourceSeries(rowID, bestID, "auto", float64(bestScore))
			e.addTitlesAsAliases(bestID, ss, ss.SourceID)
			if ss.AnilistID != 0 {
				e.store.SetSeriesAnilist(bestID, ss.AnilistID)
			}
			return bestID, nil
		}
		if bestID != "" && bestScore >= 40 && bestBreak.Author > 0 {
			// Candidate band. At ingest time chapter sets are usually not
			// fetched yet, so metadata-only signals cap at 45 (author 20 +
			// artist 10 + year 10 + kind 5); the band therefore starts at
			// 40 and requires an author match, so year+kind coincidences
			// alone never queue junk. False candidates cost the user one
			// tap and are then remembered as rejected pairs.
			// Queue for human confirmation against the best candidate's
			// highest-priority linked copy
			if copies, err := e.store.ListSourceSeriesForCanonical(bestID); err == nil && len(copies) > 0 {
				other := copies[0]
				if e.store.CandidateState(rowID, other.ID) == "" {
					bd, _ := json.Marshal(bestBreak)
					e.store.CreateCandidate(rowID, other.ID, float64(bestScore), string(bd))
				}
			}
			// fall through: create own canonical for now; accepting the
			// candidate later re-links and merges (see acceptCandidate).
		}
	}

	// 3) new canonical series
	cid, err := e.store.CreateSeries(ss)
	if err != nil {
		return "", err
	}
	e.store.LinkSourceSeries(rowID, cid, "auto", 100)
	e.addTitlesAsAliases(cid, ss, ss.SourceID)
	if ss.AnilistID != 0 {
		e.store.SetSeriesAnilist(cid, ss.AnilistID)
	}
	// The metadata bridge runs in the background (§7.3): it must never
	// block a request, and its result may merge this canonical into an
	// existing one (see bridgeEnrich).
	go e.bridgeEnrich(rowID, cid, ss)
	return cid, nil
}

// bridgeEnrich performs the one-time AniList lookup for a freshly created
// canonical series: imports the full title set as aliases, and merges
// into an existing canonical series when the bridge id already exists.

func (e *Engine) bridgeEnrich(rowID, canonicalID string, ss source.Series) {
	if _, tried := e.store.SyncFetchedAt("bridge", rowID); tried {
		return
	}
	e.store.SetSync("bridge", rowID, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	br, err := e.bridgeFn(ctx, ss, 0)
	if err != nil || br == nil {
		return
	}
	if existing, err := e.store.SeriesByAnilist(br.ID); err == nil && existing != nil && existing.ID != canonicalID {
		// Another canonical already carries this bridge id: same work.
		e.addBridgeAliases(existing.ID, br)
		e.mergeCanonicals(existing.ID, canonicalID)
		return
	}
	e.store.SetSeriesAnilist(canonicalID, br.ID)
	if br.MalID > 0 {
		e.store.SetSeriesMalID(canonicalID, br.MalID)
	}
	e.addBridgeAliases(canonicalID, br)
}

// mergeCanonicals folds srcID into dstID: source copies are re-linked,
// aliases unioned, chapters merged by number_key, policies carried over
// (dst wins conflicts), then srcID is pruned.

func (e *Engine) mergeCanonicals(dstID, srcID string) {
	if dstID == srcID {
		return
	}
	copies, _ := e.store.ListSourceSeriesForCanonical(srcID)
	for _, cp := range copies {
		e.store.LinkSourceSeries(cp.ID, dstID, "manual", 60)
	}
	for _, a := range e.store.AliasesOf(srcID) {
		e.store.AddAlias(dstID, a, aliasKind(a), "merge")
	}
	// move policies (dst wins on conflict)
	for src, mode := range e.store.GetSeriesPolicy(srcID) {
		if _, exists := e.store.GetSeriesPolicy(dstID)[src]; !exists {
			e.store.SetSeriesPolicy(dstID, src, mode)
		}
		e.store.DB().Exec(`DELETE FROM series_source_policy WHERE series_id=? AND source_id=?`, srcID, src)
	}
	// move chapters: fold variants into dst chapters with same number_key
	srcChapters, _ := e.store.GetChapters(srcID)
	for _, sch := range srcChapters {
		var dstChapterID string
		err := e.store.DB().QueryRow(`SELECT id FROM chapters WHERE series_id=? AND number_key=?`,
			dstID, sch.NumberKey).Scan(&dstChapterID)
		if err != nil {
			e.store.DB().Exec(`UPDATE chapters SET series_id=? WHERE id=?`, dstID, sch.ID)
			continue
		}
		for _, v := range sch.Variants {
			e.store.DB().Exec(`UPDATE chapter_variants SET chapter_id=? WHERE id=?`, dstChapterID, v.ID)
		}
		if choice := e.store.GetChoice(sch.ID); choice != "" && e.store.GetChoice(dstChapterID) == "" {
			e.store.SetChoice(dstChapterID, choice)
		}
		e.store.DB().Exec(`DELETE FROM chapter_choice WHERE chapter_id=?`, sch.ID)
		e.store.DB().Exec(`DELETE FROM chapters WHERE id=?`, sch.ID)
	}
	e.PruneCanonicalIfEmpty(srcID)
	// refresh dst chapter union from its sources when next viewed
	e.store.DB().Exec(`DELETE FROM sync_state WHERE entity='series' AND entity_id=?`, dstID)
}

func (e *Engine) addTitlesAsAliases(canonicalID string, ss source.Series, origin string) {
	e.store.AddAlias(canonicalID, ss.Title, aliasKind(ss.Title), origin)
	for _, t := range ss.AltTitles {
		e.store.AddAlias(canonicalID, t, aliasKind(t), origin)
	}
}

func (e *Engine) addBridgeAliases(canonicalID string, br *bridgeResult) {
	if br.Romaji != "" {
		e.store.AddAlias(canonicalID, br.Romaji, "romaji", "anilist")
	}
	if br.English != "" {
		e.store.AddAlias(canonicalID, br.English, "english", "anilist")
	}
	if br.Native != "" {
		e.store.AddAlias(canonicalID, br.Native, "native", "anilist")
	}
	for _, s := range br.Synonyms {
		e.store.AddAlias(canonicalID, s, "synonym", "anilist")
	}
}

// acceptCandidate merges candidate pair: the unlinked (or separately
// canonicalized) copy A is re-linked to B's canonical series, aliases are
// unioned, and A's old canonical (if now empty) is removed.

func (e *Engine) AcceptCandidate(c *store.CandidateRow) error {
	if c.ASeries == nil || c.BSeries == nil {
		return fmt.Errorf("candidate rows missing")
	}
	target := c.BCanonical
	if target == "" {
		target = c.ACanonical
		if target == "" {
			return fmt.Errorf("neither side is linked")
		}
		// link B to A's canonical instead
		if err := e.store.LinkSourceSeries(c.B, target, "manual", c.Score); err != nil {
			return err
		}
	} else {
		if err := e.store.LinkSourceSeries(c.A, target, "manual", c.Score); err != nil {
			return err
		}
	}
	// union aliases from the other canonical if it differs
	other := c.ACanonical
	if target == c.ACanonical {
		other = c.BCanonical
	}
	if other != "" && other != target {
		for _, a := range e.store.AliasesOf(other) {
			e.store.AddAlias(target, a, aliasKind(a), "merge")
		}
		e.PruneCanonicalIfEmpty(other)
	}
	return e.store.DecideCandidate(c.ID, "accepted")
}

func (e *Engine) PruneCanonicalIfEmpty(canonicalID string) {
	copies, err := e.store.ListSourceSeriesForCanonical(canonicalID)
	if err == nil && len(copies) == 0 {
		e.store.DB().Exec(`DELETE FROM series_aliases WHERE series_id=?`, canonicalID)
		e.store.DB().Exec(`DELETE FROM chapters WHERE series_id=?`, canonicalID)
		e.store.DB().Exec(`DELETE FROM series WHERE id=?`, canonicalID)
	}
}

// ---------- detail sync ----------

// syncSeriesDetail refreshes a canonical series' linked copies and chapter
// union when stale. Fail-soft: per-source errors are recorded, never fatal.
// discoverCounterparts joins sources that have no copy of this
// canonical yet. Search-driven ingest only merges sources for titles
// the local index has never seen, so a canonical created before a
// source existed (or before that source carried the work) would never
// gain the extra copy. On series open, each missing source is asked
// for the work by title — throttled to once a week per pair — and any
// hit whose titles overlap the canonical's known titles is ingested;
// ingestSeries makes the actual match decision (alias / AniList id /
// score / candidate queue), so a wrong hit can at worst create its
// own canonical, never a forced merge. Returns true when a new copy
// was linked to this canonical (its chapters have never been synced,
// so the caller must not take the fresh-detail shortcut).

func (e *Engine) discoverCounterparts(ctx context.Context, canonicalID string, force bool) bool {
	row, err := e.store.GetSeries(canonicalID)
	if err != nil || row == nil {
		return false
	}
	copies, err := e.store.ListSourceSeriesForCanonical(canonicalID)
	if err != nil {
		return false
	}
	have := map[string]bool{}
	for _, cp := range copies {
		have[cp.SourceID] = true
	}
	policies := e.store.GetSeriesPolicy(canonicalID)
	known := e.store.AliasNormsOf(canonicalID)
	known[textutil.NormalizeTitle(row.DisplayTitle)] = true
	linked := false
	// ingestMatching ingests the hits whose title (or alt titles)
	// matches a known alias of the canonical.
	ingestMatching := func(src source.Source, hits []source.Series) {
		for _, h := range hits {
			match := known[textutil.NormalizeTitle(h.Title)]
			for _, t := range h.AltTitles {
				if known[textutil.NormalizeTitle(t)] {
					match = true
					break
				}
			}
			if match {
				if cid, err := e.IngestSeries(ctx, h); err == nil && cid == canonicalID {
					linked = true
					have[src.ID()] = true
				}
			}
		}
	}
	// Perf plan P2.4: the missing sources are searched
	// concurrently (independent upstream reads); the ingest of
	// their hits stays serialized below, in priority order, so
	// match decisions and DB writes behave exactly as the old
	// sequential pass did.
	type searchJob struct {
		src  source.Source
		key  string
		hits []source.Series
		err  error
	}
	var jobs []*searchJob
	for _, src := range source.ByPriority() {
		if have[src.ID()] || policies[src.ID()] == "ignore" {
			continue
		}
		key := canonicalID + ":" + src.ID()
		if !force && e.store.Fresh("counterpart", key, ttlCounterpart) {
			continue
		}
		jobs = append(jobs, &searchJob{src: src, key: key})
	}
	var g errgroup.Group
	for _, job := range jobs {
		g.Go(func() error {
			job.hits, job.err = job.src.Search(ctx, row.DisplayTitle)
			return nil // fail-soft: a failed source contributes nothing
		})
	}
	_ = g.Wait()
	attempted := make([]source.Source, 0, len(jobs))
	for _, job := range jobs {
		attempted = append(attempted, job.src)
		e.store.SetSync("counterpart", job.key, job.err)
		if job.err != nil {
			continue
		}
		ingestMatching(job.src, job.hits)
	}
	// Bridge pass: a source that lists this work under a different
	// title (classically the romaji title, on a source whose pages
	// carry no author or alt titles to match against) can never match
	// the title filter above. Ask AniList for the work's other titles,
	// persist them as aliases, and retry the still-missing sources
	// searching by those titles.
	var missing []source.Source
	for _, src := range attempted {
		if !have[src.ID()] {
			missing = append(missing, src)
		}
	}
	if len(missing) > 0 {
		if br := e.bridgeCanonical(ctx, canonicalID, row, false); br != nil {
			known = e.store.AliasNormsOf(canonicalID)
			known[textutil.NormalizeTitle(row.DisplayTitle)] = true
			for _, src := range missing {
				for _, q := range br.AllTitles() {
					if hits, err := src.Search(ctx, q); err == nil {
						ingestMatching(src, hits)
					}
					if have[src.ID()] {
						break
					}
				}
			}
		}
	}
	return linked
}

// bridgeCanonical runs the AniList bridge for the canonical itself
// (bridgeEnrich does the same per source copy at ingest): it sets
// the canonical's AniList id and persists the bridge titles as
// aliases, at most once a month per canonical. If another canonical already
// carries the bridge id the two are merged and nil is returned —
// discovery then continues on the surviving canonical next sync.
// Bridge runs the AniList bridge for a canonical on demand and
// returns its MAL id afterwards (0 when unresolved). With force the
// monthly retry gate is bypassed; a canonical that already carries a
// MAL id keeps it — a proven id is never re-picked on demand.
func (e *Engine) Bridge(ctx context.Context, canonicalID string) int64 {
	row, err := e.store.GetSeries(canonicalID)
	if err != nil || row == nil {
		return 0
	}
	if row.MalID.Int64 > 0 {
		return row.MalID.Int64
	}
	e.bridgeCanonical(ctx, canonicalID, row, true)
	row, err = e.store.GetSeries(canonicalID)
	if err != nil || row == nil {
		return 0
	}
	return row.MalID.Int64
}

func (e *Engine) bridgeCanonical(ctx context.Context, canonicalID string, row *store.SeriesRow, force bool) *bridgeResult {
	key := "canonical:" + canonicalID
	// Retried at most once a month, not once ever: a wrong early
	// match (or AniList fixing its data) should be able to heal.
	if !force && e.store.Fresh("bridge", key, ttlBridge) {
		return nil
	}
	e.store.SetSync("bridge", key, nil)
	seed := source.Series{
		Title:     row.DisplayTitle,
		AltTitles: e.store.AliasesOf(canonicalID),
		AnilistID: row.AnilistID.Int64,
	}
	localChapters := 0
	if chs, err := e.store.GetChapters(canonicalID); err == nil {
		localChapters = len(chs)
	}
	br, err := e.bridgeFn(ctx, seed, localChapters)
	if err != nil || br == nil {
		return nil
	}
	if existing, err := e.store.SeriesByAnilist(br.ID); err == nil && existing != nil && existing.ID != canonicalID {
		e.addBridgeAliases(existing.ID, br)
		e.mergeCanonicals(existing.ID, canonicalID)
		return nil
	}
	e.store.SetSeriesAnilist(canonicalID, br.ID)
	if br.MalID > 0 {
		e.store.SetSeriesMalID(canonicalID, br.MalID)
	}
	e.addBridgeAliases(canonicalID, br)
	return br
}

// ---------- duplicate copies of one source ----------
//
// A canonical series can carry several copies from the same
// source: true duplicate listings (same title), distinct
// editions (Digital Colored / Official / (Volume) — title
// differs), and occasional wrong merges. Cleanup is
// non-destructive (Owner-approved scope 2026-12-19): nothing is
// deleted or unmerged. Display collapses to one entry per
// source, and sync fetches only the best of same-title copies.

// copyRank orders copies of one source: exact canonical-title
// match first, then the copy carrying the most chapter
// variants, then most recently synced. Lower is better.
func (e *Engine) copyRank(canonicalTitle string, cp *store.SourceSeriesRow) (int, int, int64) {
	exact := 1
	if textutil.NormalizeTitle(cp.Title) == textutil.NormalizeTitle(canonicalTitle) {
		exact = 0
	}
	return exact, -e.store.VariantCountForCopy(cp.SourceID, cp.SourceSeriesID), -cp.LastSyncedAt
}

func (e *Engine) betterCopy(canonicalTitle string, a, b *store.SourceSeriesRow) bool {
	ae, av, as := e.copyRank(canonicalTitle, a)
	be, bv, bs := e.copyRank(canonicalTitle, b)
	if ae != be {
		return ae < be
	}
	if av != bv {
		return av < bv
	}
	return as < bs
}

// BestCopyBySource picks the representative copy per source id
// for display (one source entry per source in series detail).
func (e *Engine) BestCopyBySource(canonicalID string, copies []*store.SourceSeriesRow) map[string]*store.SourceSeriesRow {
	title := ""
	if row, err := e.store.GetSeries(canonicalID); err == nil {
		title = row.DisplayTitle
	}
	best := map[string]*store.SourceSeriesRow{}
	for _, cp := range copies {
		if cur, ok := best[cp.SourceID]; !ok || e.betterCopy(title, cp, cur) {
			best[cp.SourceID] = cp
		}
	}
	return best
}

// syncCopies filters copies down to those worth fetching:
// same source + same normalized title = duplicate listing, only
// the best copy syncs. Distinct-title editions keep syncing
// (their chapters fill gaps); skipped copies keep their stored
// variants and stay readable.
func (e *Engine) syncCopies(canonicalID string, copies []*store.SourceSeriesRow) []*store.SourceSeriesRow {
	title := ""
	if row, err := e.store.GetSeries(canonicalID); err == nil {
		title = row.DisplayTitle
	}
	best := map[string]*store.SourceSeriesRow{}
	for _, cp := range copies {
		key := cp.SourceID + "|" + textutil.NormalizeTitle(cp.Title)
		if cur, ok := best[key]; !ok || e.betterCopy(title, cp, cur) {
			best[key] = cp
		}
	}
	out := make([]*store.SourceSeriesRow, 0, len(copies))
	for _, cp := range copies {
		key := cp.SourceID + "|" + textutil.NormalizeTitle(cp.Title)
		if best[key] == cp {
			out = append(out, cp)
		}
	}
	return out
}

// SyncNeeded reports whether SyncSeriesDetail would do upstream
// work for this canonical (stale detail, pending copy, or a
// missing source whose counterpart search is due). Lets the
// detail endpoint serve stale-while-revalidate instead of
// blocking on the slowest source.
func (e *Engine) SyncNeeded(canonicalID string) bool {
	copies, err := e.store.ListSourceSeriesForCanonical(canonicalID)
	if err != nil {
		return false
	}
	policies := e.store.GetSeriesPolicy(canonicalID)
	have := map[string]bool{}
	for _, cp := range copies {
		have[cp.SourceID] = true
	}
	for _, src := range source.ByPriority() {
		if have[src.ID()] || policies[src.ID()] == "ignore" {
			continue
		}
		if !e.store.Fresh("counterpart", canonicalID+":"+src.ID(), ttlCounterpart) {
			return true
		}
	}
	if !e.store.Fresh("series", canonicalID, seriesDetailTTL()) {
		return true
	}
	for _, cp := range e.syncCopies(canonicalID, copies) {
		if policies[cp.SourceID] == "ignore" {
			continue
		}
		if !e.store.SyncOK("source_series", cp.ID) ||
			!e.store.Fresh("source_series", cp.ID, ttlChapterList) {
			return true
		}
	}
	return false
}

func (e *Engine) SyncSeriesDetail(ctx context.Context, canonicalID string, force bool) {
	linked := e.discoverCounterparts(ctx, canonicalID, force)
	copies, err := e.store.ListSourceSeriesForCanonical(canonicalID)
	if err != nil {
		return
	}
	copies = e.syncCopies(canonicalID, copies)
	if !force && !linked && e.store.Fresh("series", canonicalID, seriesDetailTTL()) {
		// A copy that has never synced successfully (e.g. one linked by
		// counterpart discovery while the detail was still fresh, or one
		// whose last fetch errored) must not wait out the TTL.
		pending := false
		for _, cp := range copies {
			// A copy that never synced, or whose chapter list is
			// older than ttlChapterList, refreshes even inside the
			// series-detail TTL (perf plan P3.4).
			if !e.store.SyncOK("source_series", cp.ID) ||
				!e.store.Fresh("source_series", cp.ID, ttlChapterList) {
				pending = true
				break
			}
		}
		if !pending {
			return
		}
	}
	policies := e.store.GetSeriesPolicy(canonicalID)
	// Perf plan P2.3: the upstream fetches (Series + Chapters per
	// copy) run concurrently — they are independent reads — while
	// every DB write below stays serialized in copy order, exactly
	// as the sequential version behaved (including upserting the
	// detail before the chapter fetch's outcome is applied).
	type fetched struct {
		cp     *store.SourceSeriesRow
		detail *source.Series
		chs    []source.Chapter
		err    error // Series fetch failed
		chErr  error // Chapters fetch failed
	}
	results := make([]fetched, len(copies))
	var g errgroup.Group
	for i, cp := range copies {
		if policies[cp.SourceID] == "ignore" {
			continue
		}
		src := source.Get(cp.SourceID)
		if src == nil {
			continue
		}
		g.Go(func() error {
			f := fetched{cp: cp}
			detail, err := src.Series(ctx, cp.SourceSeriesID)
			if err != nil {
				f.err = err
				results[i] = f
				return nil
			}
			detail.SourceID = cp.SourceID
			detail.SourceSeriesID = cp.SourceSeriesID
			f.detail = detail
			f.chs, f.chErr = src.Chapters(ctx, cp.SourceSeriesID)
			results[i] = f
			return nil
		})
	}
	_ = g.Wait()
	refreshed := false
	for _, f := range results {
		if f.cp == nil {
			continue // ignored or unregistered source
		}
		cp := f.cp
		if f.err != nil {
			e.store.SetSync("source_series", cp.ID, f.err)
			continue
		}
		e.store.UpsertSourceSeries(*f.detail)
		e.addTitlesAsAliases(canonicalID, *f.detail, cp.SourceID)
		if f.chErr != nil {
			e.store.SetSync("source_series", cp.ID, f.chErr)
			continue
		}
		if err := e.store.ReplaceSourceVariants(canonicalID, cp.SourceID, cp.SourceSeriesID, f.chs); err != nil {
			e.store.SetSync("source_series", cp.ID, err)
			continue
		}
		e.store.SetSync("source_series", cp.ID, nil)
		refreshed = true
	}
	if refreshed {
		// display fields from the preferred copy
		if pref := e.PreferredCopy(canonicalID, copies, policies); pref != nil {
			if row, err := e.store.GetSourceSeries(pref.ID); err == nil {
				e.store.RefreshSeriesDisplay(canonicalID, source.Series{
					Title: row.Title, Author: row.Author, Artist: row.Artist,
					Year: row.Year, Status: row.Status, Kind: row.Kind,
					Description: row.Description, CoverURL: row.CoverURL,
				})
			}
		}
	}
	e.store.SetSync("series", canonicalID, nil)
	e.maybeRescoreCandidates(ctx)
}

// preferredCopy picks the display/default copy: per-series "prefer" beats
// global source priority; "ignore"d copies are excluded by callers.

func (e *Engine) PreferredCopy(canonicalID string, copies []*store.SourceSeriesRow, policies map[string]string) *store.SourceSeriesRow {
	var best *store.SourceSeriesRow
	bestRank := 1 << 30
	for _, cp := range copies {
		if policies[cp.SourceID] == "ignore" {
			continue
		}
		rank := 1000
		if src := source.Get(cp.SourceID); src != nil {
			rank = src.Priority()
		}
		if policies[cp.SourceID] == "prefer" {
			rank -= 10000
		}
		if rank < bestRank {
			bestRank = rank
			best = cp
		} else if rank == bestRank && best != nil && cp.SourceID == best.SourceID {
			// Duplicate copies of one source: the representative
			// copy (exact title, most variants) provides tags and
			// description, not whichever row came first.
			title := ""
			if row, err := e.store.GetSeries(canonicalID); err == nil {
				title = row.DisplayTitle
			}
			if e.betterCopy(title, cp, best) {
				best = cp
			}
		}
	}
	return best
}

// chooseVariant resolves which variant of a chapter to read (§9):
// explicit choice > per-series prefer > global priority; ignored sources
// are never chosen.

func (e *Engine) ChooseVariant(ch *store.ChapterRow, policies map[string]string) *store.VariantRow {
	if len(ch.Variants) == 0 {
		return nil
	}
	if choice := e.store.GetChoice(ch.ID); choice != "" {
		for _, v := range ch.Variants {
			if v.ID == choice && policies[v.SourceID] != "ignore" {
				// An explicit per-chapter choice is final: the
				// page-count rule below never overrides it (A1).
				return v
			}
		}
	}
	var best *store.VariantRow
	bestRank := 1 << 30
	for _, v := range ch.Variants {
		if policies[v.SourceID] == "ignore" {
			continue
		}
		rank := 1000
		if src := source.Get(v.SourceID); src != nil {
			rank = src.Priority()
		}
		if policies[v.SourceID] == "prefer" {
			rank -= 10000
		}
		if rank < bestRank {
			bestRank = rank
			best = v
		}
	}
	if best == nil { // everything ignored except explicit variants; fall back to first
		return ch.Variants[0]
	}
	// Page-count awareness (silent-merge plan A1): a copy that is
	// substantially fuller than the preference winner is the
	// better read — some sources drop pages. "Substantially" is
	// more than max(2, 20% of the winner's pages) extra; within
	// that tolerance the preference order stands. Counts are the
	// store's recorded page counts (learned on read/sync). An
	// unknown count is 0 and never loses to a known one: Atsumaru
	// reports page counts up front while the scrape sources only
	// learn theirs on read, so "known beats unknown" would hand
	// Atsumaru every chapter over WeebCentral sight unseen
	// (Owner rule 2026-12-19: fuller wins only when both counts
	// are actually known).
	if best.PageCount <= 0 {
		return best
	}
	tolerance := 2
	if t := int(float64(best.PageCount) * 0.20); t > tolerance {
		tolerance = t
	}
	var fuller *store.VariantRow
	for _, v := range ch.Variants {
		if v == best || policies[v.SourceID] == "ignore" {
			continue
		}
		if v.PageCount > best.PageCount+tolerance &&
			(fuller == nil || v.PageCount > fuller.PageCount) {
			fuller = v
		}
	}
	if fuller != nil {
		return fuller
	}
	return best
}

// orderedVariants lists a chapter's variants in the order reads should
// be attempted: the stored per-chapter choice first, then the
// ChooseVariant winner (a substantially fuller copy reads before a
// higher-priority thinner one — Owner rule 2026-12-19), then
// per-series "prefer" and global source priority. The read path
// tries them in this order and the first copy that actually loads
// wins. Ignored sources are skipped (unless every variant is
// ignored — then all are listed as a last resort).

func (e *Engine) OrderedVariants(ch *store.ChapterRow, policies map[string]string) []*store.VariantRow {
	rank := func(v *store.VariantRow) int {
		r := 1000
		if src := source.Get(v.SourceID); src != nil {
			r = src.Priority()
		}
		if policies[v.SourceID] == "prefer" {
			r -= 10000
		}
		return r
	}
	choice := e.store.GetChoice(ch.ID)
	var first, rest []*store.VariantRow
	for _, v := range ch.Variants {
		if policies[v.SourceID] == "ignore" {
			continue
		}
		if choice != "" && v.ID == choice {
			first = append(first, v)
		} else {
			rest = append(rest, v)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rank(rest[i]) < rank(rest[j]) })
	if len(first) == 0 && len(rest) > 1 {
		if winner := e.ChooseVariant(ch, policies); winner != nil {
			for i, v := range rest {
				if v.ID == winner.ID {
					if i > 0 {
						rest = append([]*store.VariantRow{v}, append(rest[:i], rest[i+1:]...)...)
					}
					break
				}
			}
		}
	}
	rest = e.demoteUnhealthy(rest)
	out := append(first, rest...)
	if len(out) == 0 {
		out = append(out, ch.Variants...)
	}
	return out
}

// sourceHosts maps a source id to the host its circuit breaker is
// keyed by (silent-merge plan C1). Sources not listed have no
// breaker demotion.
var sourceHosts = map[string]string{
	"weebcentral": "weebcentral.com",
	"atsumaru":    "atsu.moe",
	"mangapill":   "mangapill.com",
}

// demoteUnhealthy stable-partitions variants so recently-failing
// ones are attempted last (silent-merge plan A3 + C1):
//   - a variant whose source's circuit breaker is open sorts
//     last (unless it is the only source — the caller still gets
//     every variant, so a lone broken source is still tried:
//     fail-open);
//   - a variant with >=3 consecutive failures inside 30 minutes
//     sorts last; after 30 quiet minutes the counter is treated
//     as reset and the variant returns to its natural position.
func (e *Engine) demoteUnhealthy(rest []*store.VariantRow) []*store.VariantRow {
	if len(rest) < 2 {
		return rest
	}
	ids := make([]string, len(rest))
	srcs := map[string]bool{}
	for i, v := range rest {
		ids[i] = v.ID
		srcs[v.SourceID] = true
	}
	health := e.store.VariantHealthFor(ids)
	now := time.Now().Unix()
	bad := func(v *store.VariantRow) bool {
		if host := sourceHosts[v.SourceID]; host != "" && len(srcs) > 1 && resilience.BreakerOpen(host) {
			return true
		}
		h, ok := health[v.ID]
		if !ok {
			return false
		}
		if h.Failures >= 3 && now-h.LastFailure < 30*60 {
			return true
		}
		return false
	}
	var good, badOnes []*store.VariantRow
	for _, v := range rest {
		if bad(v) {
			badOnes = append(badOnes, v)
		} else {
			good = append(good, v)
		}
	}
	return append(good, badOnes...)
}

// autoMergeThreshold is the ScorePair total at or above which an
// ingested copy auto-links to an existing canonical (silent-merge
// plan B5). WEEB_AUTO_MERGE_THRESHOLD overrides it; invalid or
// out-of-range values fall back to the default 80.
func autoMergeThreshold() int {
	v := os.Getenv("WEEB_AUTO_MERGE_THRESHOLD")
	if v == "" {
		return 80
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return 80
	}
	return n
}

// ChapterTitleOverlap counts distinct normalized chapter titles
// present on both sides (silent-merge plan B2). Chapter titles
// ("The Beginning", "vs. Kaido") are far more distinctive than
// numbers alone: two series sharing several are very likely the
// same work in two catalogs.
func ChapterTitleOverlap(aTitles, bTitles []string) int {
	bset := map[string]bool{}
	for _, t := range bTitles {
		if n := textutil.NormalizeTitle(t); n != "" {
			bset[n] = true
		}
	}
	seen := map[string]bool{}
	n := 0
	for _, t := range aTitles {
		nt := textutil.NormalizeTitle(t)
		if nt != "" && bset[nt] && !seen[nt] {
			seen[nt] = true
			n++
		}
	}
	return n
}

// ScorePairWithChapters is ScorePair plus the chapter-evidence
// signals (B2 title overlap). It is used by the second scoring
// pass, where chapter lists actually exist; ingest-time scoring
// keeps using ScorePair because chapters are usually unfetched
// there. Signals are additive only.
func ScorePairWithChapters(a, b source.Series, aAliases, bAliases map[string]bool,
	aChapters, bChapters map[float64]bool, aTitles, bTitles []string,
	aAnilist, bAnilist int64) ScoreBreakdown {
	s := ScorePair(a, b, aAliases, bAliases, aChapters, bChapters, aAnilist, bAnilist)
	if ChapterTitleOverlap(aTitles, bTitles) >= 3 {
		s.Titles = 15
		s.Total += 15
	}
	return s
}

// chapterEvidence collects one canonical's chapter number set and
// the chapter titles as a given source presents them (variant
// labels, falling back to the shared chapter title).
func (e *Engine) chapterEvidence(canonicalID, sourceID string) (map[float64]bool, []string) {
	nums := map[float64]bool{}
	var titles []string
	chs, err := e.store.GetChapters(canonicalID)
	if err != nil {
		return nums, titles
	}
	for _, ch := range chs {
		if ch.Number.Valid {
			nums[ch.Number.Float64] = true
		}
		for _, v := range ch.Variants {
			if v.SourceID == sourceID {
				t := v.Label
				if t == "" {
					t = ch.Title
				}
				if t != "" {
					titles = append(titles, t)
				}
			}
		}
	}
	return nums, titles
}

// RescoreCandidates is the B2/B3 second pass: pending candidates
// are re-scored with the chapter evidence that has accumulated
// since ingest (number sets, title overlap, count similarity).
// A candidate whose refreshed total reaches the auto-merge
// threshold is accepted on the spot; otherwise its stored score
// and breakdown are updated so the review queue shows the
// chapter-informed number. Fail-soft per candidate.
func (e *Engine) RescoreCandidates(ctx context.Context) (updated, accepted int) {
	cands, err := e.store.ListPendingCandidates()
	if err != nil {
		return 0, 0
	}
	for _, c := range cands {
		if c.ASeries == nil || c.BSeries == nil || c.ACanonical == "" || c.BCanonical == "" || c.ACanonical == c.BCanonical {
			continue
		}
		aNums, aTitles := e.chapterEvidence(c.ACanonical, c.ASeries.SourceID)
		bNums, bTitles := e.chapterEvidence(c.BCanonical, c.BSeries.SourceID)
		if len(aNums) == 0 || len(bNums) == 0 {
			continue // no chapter evidence yet on one side
		}
		aS := source.Series{Title: c.ASeries.Title, Author: c.ASeries.Author, Artist: c.ASeries.Artist,
			Year: c.ASeries.Year, Kind: c.ASeries.Kind}
		bS := source.Series{Title: c.BSeries.Title, Author: c.BSeries.Author, Artist: c.BSeries.Artist,
			Year: c.BSeries.Year, Kind: c.BSeries.Kind}
		bs := ScorePairWithChapters(aS, bS,
			e.store.AliasNormsOf(c.ACanonical), e.store.AliasNormsOf(c.BCanonical),
			aNums, bNums, aTitles, bTitles, 0, 0)
		// B4: uncertain band gets the cover-art signal.
		if bs.Total >= 30 && bs.Total <= 79 {
			if sig := e.coverSignal(ctx, c.ASeries.CoverURL, c.BSeries.CoverURL); sig > 0 {
				bs.Cover = sig
				bs.Total += sig
			}
		}
		raw, _ := json.Marshal(bs)
		if bs.Total >= autoMergeThreshold() {
			c.Score = float64(bs.Total)
			if err := e.AcceptCandidate(c); err == nil {
				accepted++
			}
			continue
		}
		if err := e.store.UpdateCandidateScore(c.ID, float64(bs.Total), string(raw)); err == nil {
			updated++
		}
	}
	return updated, accepted
}

// maybeRescoreCandidates throttles the second pass to once an
// hour; it runs at the end of detail syncs, when new chapter
// evidence is most likely to have landed.
func (e *Engine) maybeRescoreCandidates(ctx context.Context) {
	if e.store.Fresh("rescore", "global", time.Hour) {
		return
	}
	e.store.SetSync("rescore", "global", nil)
	u, a := e.RescoreCandidates(ctx)
	if u+a > 0 {
		slog.Info("merge: candidate rescore", "updated", u, "auto_accepted", a)
	}
}

// AutoAcceptStale is silent-merge B7: a pending candidate that
// has waited out its 24h grace period AND has strong chapter
// evidence (>=3 shared chapter titles, the B2 signal) is accepted
// without waiting for a human. A pair the owner rejected can
// never be pending (the candidate row keeps its rejected state),
// so rejection is respected structurally. Called by the B6 job.
func (e *Engine) AutoAcceptStale(ctx context.Context) int {
	cands, err := e.store.ListPendingCandidates()
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	accepted := 0
	for _, c := range cands {
		if c.CreatedAt > cutoff || c.ASeries == nil || c.BSeries == nil ||
			c.ACanonical == "" || c.BCanonical == "" || c.ACanonical == c.BCanonical {
			continue
		}
		_, aTitles := e.chapterEvidence(c.ACanonical, c.ASeries.SourceID)
		_, bTitles := e.chapterEvidence(c.BCanonical, c.BSeries.SourceID)
		if ChapterTitleOverlap(aTitles, bTitles) < 3 {
			continue
		}
		if err := e.AcceptCandidate(c); err == nil {
			accepted++
		}
	}
	if accepted > 0 {
		slog.Info("merge: silent auto-accept after grace period", "accepted", accepted)
	}
	return accepted
}
