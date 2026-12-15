package projectsuki

import (
	"strings"
	"testing"
)

const psSearchFixture = `
<div class="col-6 browse"><div class="mr-2 float-left">
<a class="inherit-color p-1" href="/book/387"><img class="browse" src="/images/gallery/387/thumb?"></a></div>
<div class="details"><h4><a class="inherit-color" href="/book/387">Vagabond</a></h4>
<small><div>Status: Unknown</div></small></div></div>
<div class="details"><h4><a class="inherit-color" href="/book/207958">Heavenly Grand Archive&#039;s Young Master</a></h4></div>`

const psSeriesFixture = `<html><head><title>Heavenly Grand Archive&#039;s Young Master | Project Suki</title>
<meta property="og:image" content="https://projectsuki.com/images/gallery/207958/thumb.png"></head><body>
<div class="row py-1"><div class="col-4 col-md-3 strong">Alternative titles:</div>
<div class="col-8 col-md-9">Cheonmu Gwan, Heavenly Archive</div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Author:</div>
<div class="col-8 col-md-9 comma-sep"><a href="/search?q=&adv=1&author=Kim+Hyeon+Yeong" class="inherit-color">Kim Hyeon Yeong</a></div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Artist:</div>
<div class="col-8 col-md-9 comma-sep"><a href="/search?q=&adv=1&artist=Midnight+Studio" class="inherit-color">Midnight Studio</a></div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Status:</div>
<div class="col-8 col-md-9"><a href="/search?q=&status=Hiatus&adv=1" class="inherit-color">Hiatus</a></div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Origin:</div>
<div class="col-8 col-md-9"><a href="/search?q=&origin=kr&adv=1" class="inherit-color">Korea (South)</a></div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Release Year:</div>
<div class="col-8 col-md-9">2023</div></div>
<div class="row py-1"><div class="col-4 col-md-3 strong">Genre(s):</div>
<div class="col-8 col-md-9" itemprop="genre"><a href="/genre/action" class="inherit-color">Action</a>, <a href="/genre/seinen" class="inherit-color">Seinen</a></div></div>
<div class="row py-1"><div class="col-sm-12 strong">Description:</div>
<div class="col-sm-12 col-md-12 collapse" id="descriptionCollapse">The soul of the Murim Alliance Leader possesses a young man.</div></div>
<table><tbody>
<tr class="row mx-0"><td class="col-5"><a href="/read/207958/40340/1" class="inherit-color d-flex" title="Nameless Divine Spirit">
Chapter 196 <span class="d-none d-lg-block text-truncate">&nbsp;- Nameless Divine Spirit</span></a></td>
<td class="d-none d-sm-block"><span class="inherit-color" itemscope="itemscope" itemtype="https://schema.org/language">English</span></td>
<td class="col-4"><a href="/group/1100" class="inherit-color">Asura Scans</a></td>
<td class="d-none d-md-block">8</td>
<td class="col-3 text-right"><span class="inherit-color" itemscope="itemscope" itemtype="https://schema.org/dateCreated" title='15-12-2026'>7 hours ago</span></td></tr>
<tr class="row mx-0"><td class="col-5"><a href="/read/207958/40341/1" class="inherit-color d-flex" title="Capitulo">
Chapter 196 <span>&nbsp;- Capitulo</span></a></td>
<td class="d-none d-sm-block"><span class="inherit-color" itemscope="itemscope" itemtype="https://schema.org/language">Spanish</span></td>
<td class="col-4"><a href="/group/5" class="inherit-color">Otro Grupo</a></td>
<td class="d-none d-md-block">1</td>
<td class="col-3 text-right"><span class="inherit-color" itemscope="itemscope" itemtype="https://schema.org/dateCreated" title='15-12-2026'>1 hour ago</span></td></tr>
</tbody></table></body></html>`

func TestIdentity(t *testing.T) {
	s := Source{}
	if s.ID() != "projectsuki" || s.Priority() != 3 {
		t.Fatalf("id/priority = %s/%d", s.ID(), s.Priority())
	}
}

func TestParseSearch(t *testing.T) {
	out := psParseSearch(psSearchFixture)
	if len(out) != 2 {
		t.Fatalf("want 2 results, got %d", len(out))
	}
	if out[0].SourceSeriesID != "387" || out[0].Title != "Vagabond" {
		t.Fatalf("first = %+v", out[0])
	}
	if !strings.Contains(out[0].CoverURL, "/images/gallery/387/thumb.png") {
		t.Fatalf("cover = %s", out[0].CoverURL)
	}
}

func TestParseSeriesPage(t *testing.T) {
	page, err := psParseSeriesPage(psSeriesFixture, "207958")
	if err != nil {
		t.Fatal(err)
	}
	ss := page.Series
	if ss.Title != "Heavenly Grand Archive's Young Master" {
		t.Fatalf("title = %q", ss.Title)
	}
	if ss.Author != "Kim Hyeon Yeong" || ss.Artist != "Midnight Studio" {
		t.Fatalf("author/artist = %q/%q", ss.Author, ss.Artist)
	}
	if ss.Status != "Hiatus" || ss.Year != 2023 || ss.Kind != "Manhwa" {
		t.Fatalf("status/year/kind = %q/%d/%q", ss.Status, ss.Year, ss.Kind)
	}
	if len(ss.AltTitles) != 2 || len(ss.Tags) != 2 {
		t.Fatalf("alt/tags = %v/%v", ss.AltTitles, ss.Tags)
	}
	if len(page.Chapters) != 1 {
		t.Fatalf("want 1 English chapter, got %d", len(page.Chapters))
	}
	ch := page.Chapters[0]
	if ch.SourceChapterID != "207958/40340" || ch.Number == nil || *ch.Number != 196 {
		t.Fatalf("chapter = %+v", ch)
	}
	if ch.Title != "Nameless Divine Spirit (Asura Scans)" {
		t.Fatalf("chapter title = %q", ch.Title)
	}
	if ch.PublishedAt == nil || ch.PublishedAt.Year() != 2026 {
		t.Fatalf("published = %v", ch.PublishedAt)
	}
}

func TestPageURLsNamingQuirk(t *testing.T) {
	urls := psPageURLs("207958", "6bf3dca99d704b6d859117a90b8aed7d", 22)
	if len(urls) != 22 {
		t.Fatalf("want 22, got %d", len(urls))
	}
	want := map[int]string{0: "/001", 8: "/009", 10: "/0011", 14: "/0015", 21: "/0022"}
	for i, suffix := range want {
		if !strings.HasSuffix(urls[i], suffix) {
			t.Fatalf("urls[%d] = %s, want suffix %s", i, urls[i], suffix)
		}
	}
}

func TestParseLatest(t *testing.T) {
	htmlBody := `<div class="item col-12"><div class="mr-2 float-left">
<a href="/book/208014"><img loading="lazy" class="thumbnail" src="https://projectsuki.com/images/gallery/208014/150-thumb.webp?1" title="Reborn as the Enemy Prince" onerror="x"/></a></div>
<div class="details"><div class="small"><p class="title"><a class="inherit-color" href="/book/208014" title="Reborn as the Enemy Prince">Reborn as the Enemy Prince</a></p><hr>
<div class=""><div class="pages text-truncate"><span class="fa fa-book"></span><a class="inherit-color" href="/read/208014/40403/1" title="x - Chapter 131"> Chapter 131</a></div>
<div class="group text-truncate"><span class="fa fa-users"></span><a class="inherit-color" href="/group/1100"> Asura Scans</a></div>
<div class="language text-truncate"><span class="fa fa-globe"></span> English</div>
</div></div></div></div>
<div class="item"><a href="/book/9"><img src="https://projectsuki.com/images/gallery/9/150-thumb.webp" title="Spanish Only"/></a>
<a class="inherit-color" href="/read/9/10/1"> Chapter 5</a><div class="language"> Spanish</div></div></div></div>`
	ups := psParseLatest(htmlBody)
	if len(ups) != 1 {
		t.Fatalf("want 1 english update, got %d: %+v", len(ups), ups)
	}
	u := ups[0]
	if u.Series.SourceSeriesID != "208014" || u.Series.Title != "Reborn as the Enemy Prince" {
		t.Fatalf("series mismatch: %+v", u.Series)
	}
	if u.Chapter.SourceChapterID != "208014/40403" || u.Chapter.Label != "Chapter 131" || u.Chapter.Title != "(Asura Scans)" {
		t.Fatalf("chapter mismatch: %+v", u.Chapter)
	}
}
