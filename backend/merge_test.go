package main

import (
	"math"
	"testing"
)

func TestNormalizeTitleRomajiEnglish(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Shingeki no Kyojin", "shingeki no kyojin"},
		{"Shingeki no Kyojin (Official)", "shingeki no kyojin"},
		{"The Promised Neverland", "promised neverland"},
		{"Kōri no Jōheki", "kori no joheki"},
		{"Attack on Titan", "attack on titan"},
		{"Solo Leveling - Digital Colored Comics", "solo leveling"},
	}
	for _, c := range cases {
		if got := normalizeTitle(c.in); got != c.want {
			t.Errorf("normalizeTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeRomajiVariantsFold(t *testing.T) {
	a := normalizeTitle("Shingeki no Kyojin")
	b := normalizeTitle("Shingeki no Kyojin")
	// long-vowel spelling variants must fold together
	c := normalizeTitle("Koukou no Regios")
	d := normalizeTitle("Koko no Regios")
	if a != b {
		t.Errorf("identity fold failed: %q vs %q", a, b)
	}
	if c != d {
		t.Errorf("ou->o fold failed: %q vs %q", c, d)
	}
}

func f64(v float64) *float64 { return &v }

func TestChapterKey(t *testing.T) {
	key, sort := chapterKey(SourceChapter{Label: "Chapter 12.5", Number: f64(12.5)}, 100)
	if key != "n:12.5" || sort != 12.5 {
		t.Errorf("decimal chapter: got (%q,%v)", key, sort)
	}
	key, _ = chapterKey(SourceChapter{Label: "Ch. 7"}, 100)
	if key != "n:7" {
		t.Errorf("label parse: got %q", key)
	}
	key, sort = chapterKey(SourceChapter{Label: "Oneshot"}, 100)
	if key[:6] != "class:" || sort <= 100 || sort >= 101 {
		t.Errorf("oneshot class: got (%q,%v)", key, sort)
	}
}

func TestScorePairDesignExample(t *testing.T) {
	// §7.7: "Attack on Titan" (WeebCentral) vs "Shingeki no Kyojin"
	// (MangaDot) with bridge aliases imported on the WC canonical.
	a := SourceSeries{Title: "Shingeki no Kyojin", Author: "Hajime Isayama", Year: 2009, Kind: "manga"}
	b := SourceSeries{Title: "Attack on Titan", Author: "Hajime Isayama", Year: 2009, Kind: "manga"}
	bAliases := map[string]bool{
		normalizeTitle("Attack on Titan"):    true,
		normalizeTitle("Shingeki no Kyojin"): true,
	}
	aAliases := map[string]bool{normalizeTitle("Shingeki no Kyojin"): true}
	s := scorePair(a, b, aAliases, bAliases, nil, nil, 0, 0)
	// alias 50 + author 20 + year 10 + kind 5 = 85 >= 80 -> auto-merge
	if s.Total < 80 {
		t.Errorf("design example should auto-merge, got %+v", s)
	}
}

func TestScorePairDifferentWorks(t *testing.T) {
	a := SourceSeries{Title: "Naruto", Author: "Masashi Kishimoto", Year: 1999, Kind: "manga"}
	b := SourceSeries{Title: "Boruto", Author: "Mikio Ikemoto", Year: 2016, Kind: "manga"}
	s := scorePair(a, b,
		map[string]bool{normalizeTitle("Naruto"): true},
		map[string]bool{normalizeTitle("Boruto"): true}, nil, nil, 0, 0)
	if s.Total >= 50 {
		t.Errorf("different works must not reach candidate threshold, got %+v", s)
	}
}

func TestScorePairBridgeDecisive(t *testing.T) {
	a := SourceSeries{Title: "Kimetsu no Yaiba"}
	b := SourceSeries{Title: "Demon Slayer"}
	s := scorePair(a, b, map[string]bool{}, map[string]bool{}, nil, nil, 21000, 21000)
	if s.Bridge != 60 || s.Total < 60 {
		t.Errorf("equal bridge ids must dominate, got %+v", s)
	}
}

func TestParseChapterNumber(t *testing.T) {
	if v := parseChapterNumber("Chapter 201"); v == nil || *v != 201 {
		t.Errorf("want 201, got %v", v)
	}
	if v := parseChapterNumber("Ch. 12.5 – Decisive Battle"); v == nil || math.Abs(*v-12.5) > 0.001 {
		t.Errorf("want 12.5, got %v", v)
	}
	if v := parseChapterNumber("Prologue"); v != nil {
		t.Errorf("prologue must be unparseable, got %v", *v)
	}
}
