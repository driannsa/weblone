package merge

// AniList metadata bridge (docs/MERGE-SOURCE-DESIGN.md §7.3).
// Enrichment only, fail-soft: any error or non-match returns nil and the
// matcher proceeds on local signals. Disabled with WEEB_NO_BRIDGE=1.
// Bridge results are persisted on the canonical series (anilist_id +
// aliases), so each series pays this lookup at most once.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
	"weebclone/internal/source"
	"weebclone/internal/textutil"
)

type bridgeResult struct {
	ID       int64
	MalID    int64
	Romaji   string
	English  string
	Native   string
	Synonyms []string
	Author   string
	Year     int
	Chapters int    // AniList chapter count, 0 = unknown
	Format   string // MANGA | NOVEL | ONE_SHOT
}

func (b *bridgeResult) AllTitles() []string {
	out := []string{b.Romaji, b.English, b.Native}
	out = append(out, b.Synonyms...)
	var clean []string
	for _, t := range out {
		if strings.TrimSpace(t) != "" {
			clean = append(clean, t)
		}
	}
	return clean
}

const anilistQuery = `query ($search: String) {
  Page (perPage: 5) {
    media (search: $search, type: MANGA) {
      id
      idMal
      title { romaji english native }
      synonyms
      format
      startDate { year }
      chapters
      staff (perPage: 3) { edges { role node { name { full } } } }
    }
  }
}`

func (e *Engine) bridgeLookup(ctx context.Context, ss source.Series) (*bridgeResult, error) {
	return e.bridgeLookupHint(ctx, ss, 0)
}

// bridgeLookupHint is bridgeLookup with a local chapter count used
// to disambiguate sibling entries (a one-shot prequel often shares
// the series' English title on AniList; its chapter count gives it
// away when the local work is long).
func (e *Engine) bridgeLookupHint(ctx context.Context, ss source.Series, localChapters int) (*bridgeResult, error) {
	if os.Getenv("WEEB_NO_BRIDGE") == "1" {
		return nil, nil
	}
	// Try the display title first, then alt titles; accept only a
	// candidate whose title set contains a title we already know.
	queries := append([]string{ss.Title}, ss.AltTitles...)
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			continue
		}
		cands, err := e.anilistSearch(ctx, q)
		if err != nil {
			return nil, err
		}
		if br := pickBridge(cands, queries, localChapters); br != nil {
			return br, nil
		}
	}
	return nil, nil
}

// pickBridge chooses among AniList candidates: a candidate must
// share at least one title with knownTitles; candidates covering
// more known titles win. When localChapters is substantial,
// candidates whose known chapter count is a small fraction of it
// (sibling one-shots/prequels) are dropped while any alternative
// remains.
func pickBridge(cands []*bridgeResult, knownTitles []string, localChapters int) *bridgeResult {
	known := map[string]bool{}
	for _, t := range knownTitles {
		if n := textutil.NormalizeTitle(t); n != "" {
			known[n] = true
		}
	}
	cover := func(br *bridgeResult) int {
		n := 0
		for _, t := range br.AllTitles() {
			if known[textutil.NormalizeTitle(t)] {
				n++
			}
		}
		return n
	}
	var matched []*bridgeResult
	for _, c := range cands {
		if c != nil && cover(c) > 0 {
			matched = append(matched, c)
		}
	}
	if len(matched) == 0 {
		return nil
	}
	// Light-novel adaptations share titles with their manga; a novel
	// entry never wins while a non-novel match exists.
	var nonNovel []*bridgeResult
	for _, c := range matched {
		if c.Format != "NOVEL" {
			nonNovel = append(nonNovel, c)
		}
	}
	if len(nonNovel) > 0 {
		matched = nonNovel
	}
	if localChapters >= 16 {
		var big []*bridgeResult
		for _, c := range matched {
			if c.Chapters == 0 || c.Chapters >= localChapters/8 {
				big = append(big, c)
			}
		}
		if len(big) > 0 {
			matched = big
		}
	}
	best := matched[0]
	for _, c := range matched[1:] {
		if cover(c) > cover(best) {
			best = c
		}
	}
	return best
}

func (e *Engine) anilistSearch(ctx context.Context, q string) ([]*bridgeResult, error) {
	body, _ := json.Marshal(map[string]any{
		"query":     anilistQuery,
		"variables": map[string]any{"search": q},
	})
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "POST", "https://graphql.anilist.co", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := e.http
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil
	}
	var parsed struct {
		Data struct {
			Page struct {
				Media []struct {
					ID       int64    `json:"id"`
					IDMal    int64    `json:"idMal"`
					Synonyms []string `json:"synonyms"`
					Chapters int      `json:"chapters"`
					Format   string   `json:"format"`
					Title    struct {
						Romaji  string `json:"romaji"`
						English string `json:"english"`
						Native  string `json:"native"`
					} `json:"title"`
					StartDate struct {
						Year int `json:"year"`
					} `json:"startDate"`
					Staff struct {
						Edges []struct {
							Role string `json:"role"`
							Node struct {
								Name struct {
									Full string `json:"full"`
								} `json:"name"`
							} `json:"node"`
						} `json:"edges"`
					} `json:"staff"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, nil
	}
	var out []*bridgeResult
	for _, m := range parsed.Data.Page.Media {
		if m.ID == 0 {
			continue
		}
		br := &bridgeResult{
			ID:       m.ID,
			MalID:    m.IDMal,
			Romaji:   m.Title.Romaji,
			English:  m.Title.English,
			Native:   m.Title.Native,
			Synonyms: m.Synonyms,
			Year:     m.StartDate.Year,
			Chapters: m.Chapters,
			Format:   m.Format,
		}
		for _, e := range m.Staff.Edges {
			if strings.Contains(strings.ToLower(e.Role), "story") {
				br.Author = e.Node.Name.Full
				break
			}
		}
		if br.Author == "" && len(m.Staff.Edges) > 0 {
			br.Author = m.Staff.Edges[0].Node.Name.Full
		}
		out = append(out, br)
	}
	return out, nil
}
