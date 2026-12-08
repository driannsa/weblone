// Package source defines the multi-source contract for weebclone
// (docs/MERGE-SOURCE-DESIGN.md): every upstream site implements
// Source and returns the normalized structs below. Adapters know
// nothing about merging, the DB, or other sources.
package source

import (
	"context"
	"time"
)

type Series struct {
	SourceID       string // adapter id, e.g. "weebcentral"
	SourceSeriesID string // source-native id (opaque)
	URL            string
	Title          string
	AltTitles      []string
	Author         string
	Artist         string
	Year           int // 0 = unknown
	Status         string
	Kind           string
	Description    string
	CoverURL       string
	Tags           []string
	AnilistID      int64 // 0 = unknown; decisive identity signal when set
}

type Chapter struct {
	SourceID        string
	SourceChapterID string
	SourceSeriesID  string
	Label           string
	Number          *float64
	Volume          *int
	Title           string
	PageCount       int
	PublishedAt     *time.Time
}

type Update struct {
	Series  Series
	Chapter Chapter
}

type BrowseFilter struct {
	Text     string
	Tags     []string
	ExTags   []string
	Statuses []string
	Types    []string
	Sort     string
	Order    string
	Official string
	Anime    string
	Adult    string
}

type Source interface {
	ID() string
	Name() string
	Priority() int

	Search(ctx context.Context, q string) ([]Series, error)
	Series(ctx context.Context, sourceSeriesID string) (*Series, error)
	Chapters(ctx context.Context, sourceSeriesID string) ([]Chapter, error)
	Pages(ctx context.Context, sourceChapterID string) ([]string, error)
}

// ListSource is optional: sources that can provide hot/latest lists.
type ListSource interface {
	Hot(ctx context.Context, sort string) ([]Series, error)
	Latest(ctx context.Context, page int) ([]Update, error)
}

// BrowseSource is optional: sources with a rich browse/filter endpoint.
type BrowseSource interface {
	Browse(ctx context.Context, f BrowseFilter) ([]Series, error)
}

var registry []Source

func Register(s Source) { registry = append(registry, s) }

func Get(id string) Source {
	for _, s := range registry {
		if s.ID() == id {
			return s
		}
	}
	return nil
}

// ByPriority returns registered sources in default preference order.
func ByPriority() []Source {
	out := make([]Source, len(registry))
	copy(out, registry)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Priority() < out[i].Priority() {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// All returns every registered source, in registration order.
func All() []Source {
	out := make([]Source, len(registry))
	copy(out, registry)
	return out
}
