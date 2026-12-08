package mangapill

import "testing"

// Fixtures mirror the live mangapill.com markup (trimmed).

const mpSearchFixture = `
<div>
  <a href="/manga/2085/jujutsu-kaisen" class="relative block">
    <figure><img data-src="https://cdn.readdetectiveconan.com/file/mangapill/i/2085.jpeg" alt="Jujutsu Kaisen"/></figure>
  </a>
  <div class="flex flex-col justify-end">
    <a href="/manga/2085/jujutsu-kaisen" class="mb-2">
      <div class="mt-3 font-black leading-tight line-clamp-2">Jujutsu Kaisen</div>
    </a>
  </div>
</div>
<div>
  <a href="/manga/3069/naruto" class="mb-2">
    <div class="mt-3 font-black leading-tight line-clamp-2">Naruto</div>
  </a>
</div>`

func TestMPParseSearch(t *testing.T) {
	got := mpParseSearch(mpSearchFixture)
	if len(got) != 2 {
		t.Fatalf("want 2 series, got %d: %+v", len(got), got)
	}
	if got[0].SourceSeriesID != "2085/jujutsu-kaisen" || got[0].Title != "Jujutsu Kaisen" {
		t.Errorf("first result wrong: %+v", got[0])
	}
	if got[0].CoverURL != "https://cdn.readdetectiveconan.com/file/mangapill/i/2085.jpeg" {
		t.Errorf("cover wrong: %s", got[0].CoverURL)
	}
	if got[1].SourceSeriesID != "3069/naruto" {
		t.Errorf("second result wrong: %+v", got[1])
	}
}

const mpSeriesFixture = `
<h1 class="font-bold text-lg md:text-2xl">Jujutsu Kaisen</h1>
<meta property="og:image" content="https://cdn.readdetectiveconan.com/file/mangapill/i/2085.jpeg">
<div><p>Yuuji Itadori is a boy with tremendous physical strength.<br/> <br/> [Written by MAL Rewrite]</p> </div>
<div class="grid grid-cols-1 md:grid-cols-3 gap-3 mb-3">
  <div> <label class="text-secondary">Type</label> <div>manga</div> </div>
  <div> <label class="text-secondary">Status</label> <div>finished</div> </div>
  <div> <label class="text-secondary">Year</label> <div>2018</div> </div>
</div>
<div class="mb-3"> <label class="text-secondary">Genres</label>
  <a class="text-sm mr-1 text-brand" href="/search?genre=Action">Action</a>
  <a class="text-sm mr-1 text-brand" href="/search?genre=Drama">Drama</a>
</div>
<div>
  <a class="border border-border p-1 hover:bg-brand hover:text-white" href="/chapters/2085-10271500/jujutsu-kaisen-chapter-271.5" title=" Chapter 271.5">Chapter 271.5</a>
  <a class="border border-border p-1 hover:bg-brand hover:text-white" href="/chapters/2085-10271000/jujutsu-kaisen-chapter-271" title=" Chapter 271">Chapter 271</a>
  <a class="border border-border p-1 hover:bg-brand hover:text-white" href="/chapters/2085-10001000/jujutsu-kaisen-chapter-1" title=" Chapter 1">Chapter 1</a>
</div>`

func TestMPParseSeriesPage(t *testing.T) {
	page, err := mpParseSeriesPage(mpSeriesFixture, "2085/jujutsu-kaisen")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	s := page.Series
	if s.Title != "Jujutsu Kaisen" || s.Kind != "Manga" || s.Status != "Completed" || s.Year != 2018 {
		t.Errorf("series fields wrong: %+v", s)
	}
	if len(s.Tags) != 2 || s.Tags[0] != "Action" {
		t.Errorf("tags wrong: %v", s.Tags)
	}
	if s.Description == "" || s.Description[:5] != "Yuuji" {
		t.Errorf("description wrong: %q", s.Description)
	}
	if len(page.Chapters) != 3 {
		t.Fatalf("want 3 chapters, got %d", len(page.Chapters))
	}
	c0 := page.Chapters[0]
	if c0.Number == nil || *c0.Number != 271.5 || c0.SourceChapterID != "2085-10271500/jujutsu-kaisen-chapter-271.5" {
		t.Errorf("chapter 0 wrong: %+v", c0)
	}
	c2 := page.Chapters[2]
	if c2.Number == nil || *c2.Number != 1 || c2.Label != "Chapter 1" {
		t.Errorf("chapter 2 wrong: %+v", c2)
	}
}

const mpChapterFixture = `
<img class="js-page" data-src="https://cdn.readdetectiveconan.com/file/mangap/2085/10001000/1.jpeg?t=1726292485"/>
<img class="js-page" data-src="https://cdn.readdetectiveconan.com/file/mangap/2085/10001000/2.jpeg?t=1726292485"/>
<img data-src="https://cdn.readdetectiveconan.com/file/mangapill/i/2085.jpeg" class="lazy"/>
<img class="js-page" data-src="https://cdn.readdetectiveconan.com/file/mangap/2085/10001000/3.jpeg?t=1726292485"/>`

func TestMPParsePages(t *testing.T) {
	got := mpParsePages(mpChapterFixture)
	if len(got) != 3 {
		t.Fatalf("want 3 pages (cover excluded), got %d: %v", len(got), got)
	}
	if got[0] != "https://cdn.readdetectiveconan.com/file/mangap/2085/10001000/1.jpeg?t=1726292485" {
		t.Errorf("page 0 wrong: %s", got[0])
	}
}
