package textutil

import (
	"testing"

	"weebclone/internal/source"
)

func TestNormalizeTitle(t *testing.T) {
	cases := map[string]string{
		"Solo Leveling":            "solo leveling",
		"The Solo Leveling":        "solo leveling",
		"Solo Leveling (Official)": "solo leveling",
		"Ōoku: The Inner Chambers": "ooku the inner chambers",
		"Kanojo mo Kanojo":         "kanojo mo kanojo",
		"  Spaces   Everywhere  ":  "spaces everywhere",
		"":                         "",
	}
	for in, want := range cases {
		if got := NormalizeTitle(in); got != want {
			t.Errorf("NormalizeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseChapterNumber(t *testing.T) {
	cases := map[string]*float64{
		"Chapter 12.5": f64(12.5),
		"Ch. 7":        f64(7),
		"Episode 3":    f64(3),
		"12.5":         f64(12.5),
		"":             nil,
		"Prologue":     nil,
		"Oneshot":      nil,
	}
	for in, want := range cases {
		got := ParseChapterNumber(in)
		switch {
		case want == nil && got != nil:
			t.Errorf("ParseChapterNumber(%q) = %v, want nil", in, *got)
		case want != nil && got == nil:
			t.Errorf("ParseChapterNumber(%q) = nil, want %v", in, *want)
		case want != nil && got != nil && *got != *want:
			t.Errorf("ParseChapterNumber(%q) = %v, want %v", in, *got, *want)
		}
	}
}

// TestParseChapterNumberTrailingNumber pins the tight trailing-number
// shapes: a "# N" label, one unit word + number ("Round 85"), and the
// volume-qualified "Vol.2 7" the ParseChapterNumber comment promises.
// Multi-word titles and class labels must stay unparseable so their
// raw:/class: keys are unaffected.
func TestParseChapterNumberTrailingNumber(t *testing.T) {
	cases := map[string]*float64{
		"# 327":     f64(327),
		"#327":      f64(327),
		"Round 85":  f64(85),
		"Babu 67":   f64(67),
		"Log. 4":    f64(4),
		"Volume 14": f64(14),
		"Vol.2 7":   f64(7),
		// pinned pre-existing behaviour: reChapNum matches the
		// "Chapter 12" prefix and the rest is ignored
		"Chapter 12 Part 2": f64(12),
		"The Long Night 12": nil,
		"12.5.3":            nil,
		// class words keep their class: key, number or not
		"Special 3": nil,
	}
	for in, want := range cases {
		got := ParseChapterNumber(in)
		switch {
		case want == nil && got != nil:
			t.Errorf("ParseChapterNumber(%q) = %v, want nil", in, *got)
		case want != nil && got == nil:
			t.Errorf("ParseChapterNumber(%q) = nil, want %v", in, *want)
		case want != nil && got != nil && *got != *want:
			t.Errorf("ParseChapterNumber(%q) = %v, want %v", in, *got, *want)
		}
	}
}

func TestChapterKey(t *testing.T) {
	n := 12.5
	key, sort := ChapterKey(source.Chapter{Label: "Chapter 12.5", Number: &n}, 100)
	if key != "n:12.5" || sort != 12.5 {
		t.Errorf("numbered: key=%q sort=%v", key, sort)
	}
	key, sort = ChapterKey(source.Chapter{Label: "Oneshot"}, 100)
	if key[:6] != "class:" || sort != 100.9 {
		t.Errorf("oneshot: key=%q sort=%v", key, sort)
	}
	key, sort = ChapterKey(source.Chapter{Label: "Special Announcement"}, 100)
	if key[:6] != "class:" || sort != 100.9 {
		t.Errorf("special: key=%q sort=%v", key, sort)
	}
	key, sort = ChapterKey(source.Chapter{Label: "zzz unparseable"}, 100)
	if key[:4] != "raw:" || sort != 100.95 {
		t.Errorf("raw: key=%q sort=%v", key, sort)
	}
}

func f64(v float64) *float64 { return &v }

func TestPrettyTitle(t *testing.T) {
	cases := map[string]string{
		"castoff magic tool researcher is actually an srank mage": "Castoff Magic Tool Researcher Is Actually An Srank Mage",
		"the dark mages return to enlistment":                      "The Dark Mages Return To Enlistment",
		"KILLER'S FAMILIA":                                         "KILLER'S FAMILIA",
		"Dead Mount Death Play":                                    "Dead Mount Death Play",
		"i'm glad they kicked me":                                  "I'm Glad They Kicked Me",
		"re-zero kara":                                             "Re-Zero Kara",
	}
	for in, want := range cases {
		if got := PrettyTitle(in); got != want {
			t.Errorf("PrettyTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
