package atsumaru

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIdentity(t *testing.T) {
	s := Source{}
	if s.ID() != "atsumaru" || s.Priority() != 2 || s.Name() == "" {
		t.Fatalf("id/priority = %s/%d", s.ID(), s.Priority())
	}
}

func TestParseSearch(t *testing.T) {
	var resp atSearchResp
	fixture := `{"found":1,"hits":[{"document":{"id":"1y53s","title":"Vagabond",
	"otherNames":["Vagabond","vagabond","Avare"],"authors":["Takehiko Inoue"],
	"poster":"/static/posters/MU6hyZUEzgJenWpF.jpg","status":"Hiatus",
	"type":"Manga","year":1998,"tags":["Action"],"synopsis":"Musashi."}}]}`
	if err := json.Unmarshal([]byte(fixture), &resp); err != nil {
		t.Fatal(err)
	}
	out := atParseSearch(&resp)
	if len(out) != 1 {
		t.Fatalf("want 1 result, got %d", len(out))
	}
	if out[0].SourceSeriesID != "1y53s" || out[0].Title != "Vagabond" {
		t.Fatalf("first = %+v", out[0])
	}
	if out[0].CoverURL != "https://cdn.atsu.moe/static/posters/MU6hyZUEzgJenWpF.jpg" {
		t.Fatalf("cover = %s", out[0].CoverURL)
	}
	if len(out[0].AltTitles) != 1 || out[0].AltTitles[0] != "Avare" {
		t.Fatalf("alt titles = %v", out[0].AltTitles)
	}
}

func TestParseSeries(t *testing.T) {
	var resp atPageResp
	fixture := `{"mangaPage":{"id":"1y53s","title":"Vagabond","englishTitle":null,
	"otherNames":["Avare"],"synopsis":"Musashi.","anilistId":"30656",
	"status":"Hiatus","type":"Manga","released":883612800000,
	"poster":{"image":"posters/MU6hyZUEzgJenWpF.jpg"},
	"authors":[{"name":"Eiji Yoshikawa","type":"Author"},
	{"name":"Takehiko Inoue","type":"Author"},
	{"name":"Takehiko Inoue","type":"Artist"}],
	"genres":[{"name":"Action"},{"name":"Drama"}],
	"scanlators":[{"id":"s1","name":"Alpha","score":0,"chapterCount":327}]}}`
	if err := json.Unmarshal([]byte(fixture), &resp); err != nil {
		t.Fatal(err)
	}
	ss := atParseSeries(resp.MangaPage, "1y53s")
	if ss.AnilistID != 30656 {
		t.Fatalf("anilist = %d", ss.AnilistID)
	}
	if ss.Author != "Eiji Yoshikawa, Takehiko Inoue" || ss.Artist != "Takehiko Inoue" {
		t.Fatalf("author/artist = %q/%q", ss.Author, ss.Artist)
	}
	if ss.Year != 1998 || ss.CoverURL != "https://cdn.atsu.moe/static/posters/MU6hyZUEzgJenWpF.jpg" {
		t.Fatalf("year/cover = %d %s", ss.Year, ss.CoverURL)
	}
	if len(ss.Tags) != 2 {
		t.Fatalf("tags = %v", ss.Tags)
	}
}

func TestDedupeChapters(t *testing.T) {
	scanlators := []atScanlator{
		{ID: "asura", Name: "Asura", Score: 26, ChapterCount: 201},
		{ID: "alpha", Name: "Alpha", Score: 9, ChapterCount: 201},
		{ID: "qi", Name: "QI", Score: 0, ChapterCount: 201},
	}
	rows := []atChapterRow{
		{ID: "a100", ScanlationMangaID: "asura", Title: "Chapter 100", Number: 100, PageCount: 43, CreatedAt: 1000},
		{ID: "q100", ScanlationMangaID: "qi", Title: "Chapter 100", Number: 100, PageCount: 48, CreatedAt: 2000},
		{ID: "al100", ScanlationMangaID: "alpha", Title: "Chapter 100", Number: 100, PageCount: 43, CreatedAt: 3000},
		{ID: "q101", ScanlationMangaID: "qi", Title: "Chapter 101 - The Gate", Number: 101, PageCount: 30, CreatedAt: 2000},
		{ID: "a271", ScanlationMangaID: "asura", Title: "# 271.5", Number: 271.5, PageCount: 12, CreatedAt: 1000},
		// Renumbered side story from the top-scored scanlator must
		// not beat the substantially fuller main chapter.
		{ID: "a200", ScanlationMangaID: "asura", Title: "Chapter 200 Side Story 21", Number: 200, PageCount: 15, CreatedAt: 1000},
		{ID: "al200", ScanlationMangaID: "alpha", Title: "Chapter 200", Number: 200, PageCount: 49, CreatedAt: 1000},
	}
	out := atDedupeChapters("oZOG5", rows, scanlators)
	if len(out) != 4 {
		t.Fatalf("want 4 distinct chapters, got %d", len(out))
	}
	// Newest first.
	if *out[0].Number != 271.5 || out[0].Label != "Chapter 271.5" {
		t.Fatalf("first = %+v", out[0])
	}
	// Chapter 100: Asura wins on score despite QI's fuller copy.
	var ch100, ch101 = out[3], out[2]
	if ch100.SourceChapterID != "oZOG5/a100" || ch100.PageCount != 43 {
		t.Fatalf("ch100 = %+v", ch100)
	}
	if ch100.Title != "(Asura)" {
		t.Fatalf("ch100 title = %q", ch100.Title)
	}
	if ch101.Title != "Chapter 101 - The Gate (QI)" {
		t.Fatalf("ch101 title = %q", ch101.Title)
	}
	if out[1].SourceChapterID != "oZOG5/al200" || out[1].PageCount != 49 {
		t.Fatalf("ch200 = %+v, want fuller main chapter", out[1])
	}
}

func TestPagesViaServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/read/chapter" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("mangaId") != "8zlR" || r.URL.Query().Get("chapterId") != "Vi4B2g" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"readChapter":{"id":"Vi4B2g","pages":[
		{"image":"/static/pages/Vi4B2g/b.avif","number":1},
		{"image":"/static/pages/Vi4B2g/a.avif","number":0}]}}`))
	}))
	defer srv.Close()
	old := atBaseURL
	atBaseURL = srv.URL
	defer func() { atBaseURL = old }()

	pages, err := Source{}.Pages(context.Background(), "8zlR/Vi4B2g")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || !strings.HasSuffix(pages[0], "/a.avif") ||
		!strings.HasPrefix(pages[0], "https://cdn.atsu.moe/static/pages/") {
		t.Fatalf("pages = %v", pages)
	}
	if _, err := (Source{}).Pages(context.Background(), "bad-id"); err == nil {
		t.Fatal("bad chapter id should error")
	}
}

func TestParseHome(t *testing.T) {
	var resp atHomeResp
	fixture := `{"items":[
	{"id":"mAGK","title":"As the Heart Leads","image":"posters/a.jpg","type":"Manhwa","medium":"Comic","isAdult":false},
	{"id":"novel1","title":"Some Novel","image":"posters/b.jpg","type":"Novel","medium":"Novel"},
	{"id":"mAGK","title":"Dup","image":"posters/a.jpg","type":"Manhwa","medium":"Comic"}]}`
	if err := json.Unmarshal([]byte(fixture), &resp); err != nil {
		t.Fatal(err)
	}
	out := atParseHome(&resp)
	if len(out) != 1 || out[0].SourceSeriesID != "mAGK" {
		t.Fatalf("home = %+v", out)
	}
	if out[0].CoverURL != "https://cdn.atsu.moe/static/posters/a.jpg" {
		t.Fatalf("cover = %s", out[0].CoverURL)
	}
}
