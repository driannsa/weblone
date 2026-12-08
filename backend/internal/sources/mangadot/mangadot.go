package mangadot

// Package mangadot is the MangaDot source adapter — a stub pending
// recon of mangadot.net's URL/API structure
// (docs/MERGE-SOURCE-DESIGN.md Phase 2). Methods return errors so
// the merge engine degrades gracefully (fail-soft).

import (
	"context"
	"fmt"

	"weebclone/internal/source"
)

// Source is the MangaDot adapter (stub).
type Source struct{}

func (Source) ID() string    { return "mangadot" }
func (Source) Name() string  { return "MangaDot" }
func (Source) Priority() int { return 3 }

// ErrPending is returned by every method until the adapter is implemented.
var ErrPending = fmt.Errorf("mangadot adapter pending recon")

func (Source) Search(ctx context.Context, q string) ([]source.Series, error) {
	return nil, ErrPending
}
func (Source) Series(ctx context.Context, id string) (*source.Series, error) {
	return nil, ErrPending
}
func (Source) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return nil, ErrPending
}
func (Source) Pages(ctx context.Context, chapterID string) ([]string, error) {
	return nil, ErrPending
}
