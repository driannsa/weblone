package httpapi

// Perf plan P1.4: encoding/json vs goccy/go-json on the biggest
// payload this API serves — a series detail with 500 chapters.
// Adoption rule from the plan: goccy ships only if it is >=2x
// faster AND byte-for-byte identical (asserted in
// TestGoccyByteForByte below + the full handler test suites).

import (
	stdjson "encoding/json"
	"fmt"
	"testing"

	goccy "github.com/goccy/go-json"
)

func benchPayload() seriesDetailOut {
	d := seriesDetailOut{
		ID: "srs-0000000000000001", Slug: "some-long-running-series",
		Title: "Some Long-Running Series", Cover: "https://cdn.example/cover.jpg",
		Description: "A description with enough text to be realistic.",
		Author:      "An Author", Tags: []string{"Action", "Adventure", "Fantasy"},
		Aliases: []string{"Alt Title", "Another Title"},
		Sources: []seriesSourceInfo{
			{Source: "weebcentral", Name: "WeebCentral", SourceSeriesID: "01JEXAMPLE", ChapterCount: 500, Policy: ""},
			{Source: "mangapill", Name: "MangaPill", SourceSeriesID: "1234", ChapterCount: 480, Policy: ""},
		},
	}
	for i := 0; i < 500; i++ {
		n := float64(i + 1)
		d.Chapters = append(d.Chapters, chapterOut{
			ID: fmt.Sprintf("ch-%04d", i), Label: fmt.Sprintf("Chapter %d", i+1),
			Number: &n, Origin: "primary", ChosenVariantID: fmt.Sprintf("var-%04d", i),
			Variants: []variantOut{
				{ID: fmt.Sprintf("var-%04d", i), Source: "weebcentral", SourceName: "WeebCentral", Label: "Chapter", PageCount: 18},
				{ID: fmt.Sprintf("varb-%04d", i), Source: "mangapill", SourceName: "MangaPill", Label: "Chapter", PageCount: 17},
			},
		})
	}
	return d
}

func TestGoccyByteForByte(t *testing.T) {
	d := benchPayload()
	a, err := stdjson.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err := goccy.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("goccy output differs from stdlib\nstdlib: %s\ngoccy:  %s", a[:200], b[:200])
	}
}

func BenchmarkSeriesDetailJSONStdlib(b *testing.B) {
	d := benchPayload()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := stdjson.Marshal(d); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSeriesDetailJSONGoccy(b *testing.B) {
	d := benchPayload()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := goccy.Marshal(d); err != nil {
			b.Fatal(err)
		}
	}
}
