package merge

import "testing"

// Sibling-entry disambiguation: a one-shot prequel sharing the
// series' English title must lose to the real series when the local
// work is long.
func TestPickBridge(t *testing.T) {
	hanashi := &bridgeResult{ID: 1, Romaji: "Super no Ura de Yani Suu Hanashi",
		English: "Smoking Behind the Supermarket with You", Chapters: 1}
	futari := &bridgeResult{ID: 2, Romaji: "Super no Ura de Yani Suu Futari",
		English: "Smoking Behind the Supermarket with You", Chapters: 0}
	known := []string{"Smoking Behind the Supermarket with You"}

	if got := pickBridge([]*bridgeResult{hanashi, futari}, known, 76); got != futari {
		t.Fatalf("with chapter hint: picked %v, want the long series (id 2)", got)
	}
	if got := pickBridge([]*bridgeResult{hanashi, futari}, known, 0); got != hanashi {
		t.Fatalf("without hint: picked id %d, want first match (id 1)", got.ID)
	}
	if got := pickBridge([]*bridgeResult{hanashi, futari}, []string{"Unrelated Title"}, 76); got != nil {
		t.Fatalf("no shared title: picked %v, want nil", got)
	}
	// Coverage: a candidate matching two known titles beats one.
	rich := &bridgeResult{ID: 3, Romaji: "Romaji Title", English: "English Title"}
	poor := &bridgeResult{ID: 4, English: "English Title"}
	if got := pickBridge([]*bridgeResult{poor, rich}, []string{"English Title", "Romaji Title"}, 0); got != rich {
		t.Fatalf("coverage: picked id %d, want id 3", got.ID)
	}
	// Novel adaptations never beat the manga itself.
	novel := &bridgeResult{ID: 5, Romaji: "Shousetsu: Boku no Kokoro no Yabai Yatsu",
		English: "The Dangers in My Heart", Format: "NOVEL"}
	manga := &bridgeResult{ID: 6, Romaji: "Boku no Kokoro no Yabai Yatsu",
		English: "The Dangers in My Heart", Format: "MANGA"}
	if got := pickBridge([]*bridgeResult{novel, manga}, []string{"The Dangers in My Heart"}, 170); got != manga {
		t.Fatalf("novel trap: picked id %d, want the manga (id 6)", got.ID)
	}
}
