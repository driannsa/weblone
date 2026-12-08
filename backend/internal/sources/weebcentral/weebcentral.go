package weebcentral

// Package weebcentral is the WeebCentral source adapter: it wraps
// the fragment parsers in scrape.go behind the source.Source
// interface. Parsing behavior is unchanged from v1.

import (
	"context"
	"net/http"
	"strconv"

	"weebclone/internal/source"
	"weebclone/internal/textutil"
)

// Source is the WeebCentral adapter. The HTTP client and the
// image-host learner (the image proxy's allowlist hook, fed by the
// hosts observed in chapter image fragments) are injected.
type Source struct {
	http       *http.Client
	learnHosts func([]string)
}

func New(client *http.Client, learnHosts func([]string)) *Source {
	return &Source{http: client, learnHosts: learnHosts}
}

func (s *Source) ID() string      { return "weebcentral" }
func (s *Source) Name() string    { return "WeebCentral" }
func (s *Source) Priority() int   { return 1 }
func (s *Source) baseURL() string { return "https://weebcentral.com" }

func wcSeries(s Series) source.Series {
	return source.Series{
		SourceID:       "weebcentral",
		SourceSeriesID: s.ID,
		URL:            "https://weebcentral.com/series/" + s.ID,
		Title:          s.Title,
		CoverURL:       s.Cover,
	}
}

func wcBrowseItem(b BrowseItem) source.Series {
	year, _ := strconv.Atoi(b.Year)
	return source.Series{
		SourceID:       "weebcentral",
		SourceSeriesID: b.ID,
		URL:            "https://weebcentral.com/series/" + b.ID,
		Title:          b.Title,
		Author:         b.Author,
		Year:           year,
		Status:         b.Status,
		Kind:           b.Kind,
		CoverURL:       b.Cover,
		Tags:           b.Tags,
	}
}

func (s *Source) Search(ctx context.Context, q string) ([]source.Series, error) {
	res, err := s.search(q)
	if err != nil {
		return nil, err
	}
	out := make([]source.Series, 0, len(res))
	for _, s := range res {
		out = append(out, wcSeries(s))
	}
	return out, nil
}

func (s *Source) Browse(ctx context.Context, f source.BrowseFilter) ([]source.Series, error) {
	res, err := s.browse(f.Text, f.Tags, f.ExTags, f.Statuses, f.Types, f.Sort, f.Order, f.Official, f.Anime, f.Adult)
	if err != nil {
		return nil, err
	}
	out := make([]source.Series, 0, len(res))
	for _, b := range res {
		out = append(out, wcBrowseItem(b))
	}
	return out, nil
}

func (s *Source) Hot(ctx context.Context, sort string) ([]source.Series, error) {
	res, err := s.hotSeries(sort)
	if err != nil {
		return nil, err
	}
	out := make([]source.Series, 0, len(res))
	for _, s := range res {
		out = append(out, wcSeries(s))
	}
	return out, nil
}

func (s *Source) Latest(ctx context.Context, page int) ([]source.Update, error) {
	res, err := s.latestUpdatesPage(strconv.Itoa(page))
	if err != nil {
		return nil, err
	}
	out := make([]source.Update, 0, len(res))
	for _, u := range res {
		out = append(out, source.Update{
			Series: source.Series{
				SourceID:       "weebcentral",
				SourceSeriesID: u.SeriesID,
				URL:            "https://weebcentral.com/series/" + u.SeriesID,
				Title:          u.SeriesTitle,
				CoverURL:       u.Cover,
			},
			Chapter: source.Chapter{
				SourceID:        "weebcentral",
				SourceChapterID: u.ChapterID,
				SourceSeriesID:  u.SeriesID,
			},
		})
	}
	return out, nil
}

func (s *Source) Series(ctx context.Context, id string) (*source.Series, error) {
	d, err := s.seriesDetail(id)
	if err != nil {
		return nil, err
	}
	return &source.Series{
		SourceID:       "weebcentral",
		SourceSeriesID: d.ID,
		URL:            "https://weebcentral.com/series/" + d.ID,
		Title:          d.Title,
		Author:         d.Author,
		Description:    d.Description,
		CoverURL:       d.Cover,
		Tags:           d.Tags,
	}, nil
}

func (s *Source) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	d, err := s.seriesDetail(id)
	if err != nil {
		return nil, err
	}
	out := make([]source.Chapter, 0, len(d.Chapters))
	for _, c := range d.Chapters {
		num := textutil.ParseChapterNumber(c.Label)
		out = append(out, source.Chapter{
			SourceID:        "weebcentral",
			SourceChapterID: c.ID,
			SourceSeriesID:  id,
			Label:           c.Label,
			Number:          num,
		})
	}
	return out, nil
}

func (s *Source) Pages(ctx context.Context, chapterID string) ([]string, error) {
	ch, err := s.ChapterPages(chapterID)
	if err != nil {
		return nil, err
	}
	return ch.Pages, nil
}
