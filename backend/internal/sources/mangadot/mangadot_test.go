package mangadot

import (
	"context"
	"errors"
	"testing"
)

// The stub must keep returning ErrPending from every method so the
// merge engine's fail-soft behaviour is exercised, never a panic
// or a fake success.
func TestStubReturnsErrPending(t *testing.T) {
	s := Source{}
	ctx := context.Background()
	if s.ID() != "mangadot" || s.Priority() != 3 {
		t.Fatalf("identity: id=%q prio=%d", s.ID(), s.Priority())
	}
	if _, err := s.Search(ctx, "x"); !errors.Is(err, ErrPending) {
		t.Errorf("Search err = %v", err)
	}
	if _, err := s.Series(ctx, "x"); !errors.Is(err, ErrPending) {
		t.Errorf("Series err = %v", err)
	}
	if _, err := s.Chapters(ctx, "x"); !errors.Is(err, ErrPending) {
		t.Errorf("Chapters err = %v", err)
	}
	if _, err := s.Pages(ctx, "x"); !errors.Is(err, ErrPending) {
		t.Errorf("Pages err = %v", err)
	}
}
