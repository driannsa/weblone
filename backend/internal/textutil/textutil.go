// Package textutil holds the small shared primitives that several
// weebclone packages need identically: title normalization (the
// store keys aliases and search by the same fold the merge engine
// matches titles with) and chapter-key derivation (the store keys
// stored variants by the same key the engine unions chapters with).
// They live here because they can belong to neither consumer.
package textutil

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"weebclone/internal/source"
)

var reEditionNoise = regexp.MustCompile(`(?i)(?:\s*[-\(\[]?\s*(official|digital|colored|coloured|full\s*color|full\s*colour|comics|webtoon|manhwa|manga|manhua)\s*[\)\]]?)+$`)
var reNonAlnum = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// NormalizeTitle folds a title to its comparison key
// (docs/MERGE-SOURCE-DESIGN.md §7.2).
func NormalizeTitle(t string) string {
	t = norm.NFKD.String(t)
	// strip combining marks (macrons, accents) after decomposition
	t = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, t)
	t = strings.ToLower(t)
	t = strings.ReplaceAll(t, "ō", "o")
	t = strings.ReplaceAll(t, "ū", "u")
	t = reEditionNoise.ReplaceAllString(t, "")
	t = reNonAlnum.ReplaceAllString(t, " ")
	parts := strings.Fields(t)
	// romaji long-vowel + particle folding per token
	for i, p := range parts {
		p = strings.ReplaceAll(p, "ou", "o")
		p = strings.ReplaceAll(p, "uu", "u")
		p = strings.ReplaceAll(p, "dzu", "zu")
		p = strings.ReplaceAll(p, "wo", "o")
		parts[i] = p
	}
	// drop leading article
	if len(parts) > 1 && (parts[0] == "the" || parts[0] == "a" || parts[0] == "an") {
		parts = parts[1:]
	}
	return strings.Join(parts, " ")
}

var (
	reChapNum  = regexp.MustCompile(`(?i)(?:chapter|chap|ch|episode|ep)\.?\s*(\d+(?:\.\d+)?)`)
	reClassKey = regexp.MustCompile(`(?i)\b(oneshot|one shot|extra|special|prologue|epilogue|bonus|side story|interlude|afterword)\b`)
	reHashNum  = regexp.MustCompile(`^#\s*(\d+(?:\.\d+)?)$`)
	reUnitNum  = regexp.MustCompile(`^([\p{L}.]{1,12})\s+(\d+(?:\.\d+)?)$`)
	reVolNum   = regexp.MustCompile(`(?i)^vol(?:ume)?\.?\s*\d+(?:\.\d+)?\s+(\d+(?:\.\d+)?)$`)
)

// classWords are the single-token reClassKey keywords. A unit prefix
// that is one of these ("Special 3", "Extra 5") names a class chapter,
// not a numbered one, so the trailing-number rule must not claim it —
// ChapterKey's class branch owns those labels.
var classWords = map[string]bool{
	"oneshot": true, "extra": true, "special": true, "prologue": true,
	"epilogue": true, "bonus": true, "interlude": true, "afterword": true,
}

// ParseChapterNumber extracts a chapter number from a raw label.
func ParseChapterNumber(label string) *float64 {
	if m := reChapNum.FindStringSubmatch(label); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	// labels that are just a number, or end with one ("Vol.2 7")
	trimmed := strings.TrimSpace(label)
	if v, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return &v
	}
	// "# 327" / "#327"
	if m := reHashNum.FindStringSubmatch(trimmed); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	// one unit word + number: "Round 85", "File 1011", "Log. 4",
	// "Volume 14" — the dominant WeebCentral label shape for series
	// whose units are not called chapters. The prefix is a single
	// short letters/dots token with no digits; anything longer or
	// multi-word ("The Long Night 12") stays unparseable.
	if m := reUnitNum.FindStringSubmatch(trimmed); m != nil {
		if !classWords[strings.ToLower(strings.Trim(m[1], "."))] {
			if v, err := strconv.ParseFloat(m[2], 64); err == nil {
				return &v
			}
		}
	}
	// volume-qualified: "Vol.2 7" is volume 2's chapter 7
	if m := reVolNum.FindStringSubmatch(trimmed); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	return nil
}

// ChapterKey returns (merge key, sort key) for a source chapter
// (docs/MERGE-SOURCE-DESIGN.md §8.1). batchMax is the largest
// numbered chapter in the same fetch batch; class/raw chapters sort
// just above it (they are typically specials published after the
// latest numbered chapter, e.g. "Chapter 700.5" style extras and
// oneshots listed at the top by sources).
func ChapterKey(ch source.Chapter, batchMax float64) (string, float64) {
	num := ch.Number
	if num == nil {
		num = ParseChapterNumber(ch.Label)
	}
	if m := reClassKey.FindStringSubmatch(ch.Label); m != nil && num == nil {
		cls := strings.ToLower(strings.ReplaceAll(m[1], " ", ""))
		return "class:" + cls + ":" + NormalizeTitle(ch.Label), batchMax + 0.9
	}
	if num == nil {
		// unparseable: source-specific key, sorts near the top of its batch
		return "raw:" + NormalizeTitle(ch.Label), batchMax + 0.95
	}
	key := "n:" + strconv.FormatFloat(*num, 'f', -1, 64)
	return key, *num
}

// Un trims and HTML-unescapes a scraped text fragment.
func Un(s string) string { return strings.TrimSpace(html.UnescapeString(s)) }

// PrettyTitle title-cases all-lowercase titles for display
// ("castoff magic tool researcher..." -> "Castoff Magic Tool
// Researcher..."). Titles with any uppercase letter are returned
// untouched — intentional casing (KILLER'S FAMILIA, romaji, etc.)
// is the source's call.
func PrettyTitle(t string) string {
	for _, r := range t {
		if unicode.IsUpper(r) {
			return t
		}
	}
	words := strings.Fields(t)
	for i, w := range words {
		words[i] = prettyWord(w)
	}
	return strings.Join(words, " ")
}

func prettyWord(w string) string {
	parts := strings.Split(w, "-")
	for i, p := range parts {
		r := []rune(p)
		for j, c := range r {
			if unicode.IsLetter(c) {
				r[j] = unicode.ToUpper(c)
				break
			}
		}
		parts[i] = string(r)
	}
	return strings.Join(parts, "-")
}
