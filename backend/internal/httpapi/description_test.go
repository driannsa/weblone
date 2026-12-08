package httpapi

import "testing"

// The One Piece case from the live site (2026-12-09): the
// canonical description was WeebCentral's SEO boilerplate while
// another copy carried the real synopsis.
func TestPickDescriptionFillsBoilerplate(t *testing.T) {
	primary := "Read One Piece Manga online for free"
	alt := "Gol D. Roger was known as the Pirate King, the strongest and most infamous being to have sailed the Grand Line. His capture and execution by the World Government brought a change throughout the world."
	if got := pickDescription(primary, []string{alt}); got != alt {
		t.Fatalf("pickDescription = %q, want the alternate synopsis", got)
	}
}

func TestPickDescriptionKeepsRealPrimary(t *testing.T) {
	primary := "A boy sets out to sea to find the One Piece and become King of the Pirates. Along the way he gathers a crew of misfits, each chasing a dream of their own."
	longer := primary + " The story runs for over a thousand chapters and counting, with no end in sight."
	if got := pickDescription(primary, []string{longer}); got != primary {
		t.Fatalf("pickDescription = %q, want the real primary kept", got)
	}
}

func TestPickDescriptionNoRealSynopsisAnywhere(t *testing.T) {
	got := pickDescription("Read Some Manga online for free", []string{"", "Read Some Manga Online"})
	if got != "" {
		t.Fatalf("pickDescription = %q, want empty when no source has a synopsis", got)
	}
}

func TestPickDescriptionCleansFilledSynopsis(t *testing.T) {
	alt := "First line of the synopsis.<br>Second line with <i>markup</i> &amp; entities, long enough to count as a real synopsis here. (Source: AniList)"
	want := "First line of the synopsis.\nSecond line with markup & entities, long enough to count as a real synopsis here."
	if got := pickDescription("", []string{alt}); got != want {
		t.Fatalf("pickDescription = %q, want %q", got, want)
	}
}

func TestIsBoilerplateDesc(t *testing.T) {
	for _, s := range []string{
		"",
		"   ",
		"Read One Piece Manga online for free",
		"Read Solo Leveling online at ExampleScans",
		"One Piece", // stub: no sentence, under 60 chars
	} {
		if !isBoilerplateDesc(s) {
			t.Errorf("isBoilerplateDesc(%q) = false, want true", s)
		}
	}
	for _, s := range []string{
		"A short tale.", // stub length, but it is a sentence
		"Gol D. Roger was known as the Pirate King, the strongest and most infamous being to have sailed the Grand Line.",
	} {
		if isBoilerplateDesc(s) {
			t.Errorf("isBoilerplateDesc(%q) = true, want false", s)
		}
	}
}
