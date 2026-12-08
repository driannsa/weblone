package source

import (
	"context"
	"testing"
)

type fakeSource struct {
	id   string
	prio int
}

func (f fakeSource) ID() string    { return f.id }
func (f fakeSource) Name() string  { return f.id }
func (f fakeSource) Priority() int { return f.prio }
func (f fakeSource) Search(ctx context.Context, q string) ([]Series, error) {
	return nil, nil
}
func (f fakeSource) Series(ctx context.Context, id string) (*Series, error) { return nil, nil }
func (f fakeSource) Chapters(ctx context.Context, id string) ([]Chapter, error) {
	return nil, nil
}
func (f fakeSource) Pages(ctx context.Context, id string) ([]string, error) { return nil, nil }

func TestRegistry(t *testing.T) {
	// The registry is package-global; this is the only test in the
	// package, so registration order here is deterministic.
	Register(fakeSource{"zeta", 3})
	Register(fakeSource{"alpha", 1})
	Register(fakeSource{"mid", 2})

	if Get("alpha") == nil || Get("alpha").ID() != "alpha" {
		t.Fatal("Get(alpha) failed")
	}
	if Get("nope") != nil {
		t.Fatal("Get(nope) returned a source")
	}
	if len(All()) != 3 {
		t.Fatalf("All() = %d sources", len(All()))
	}
	byPrio := ByPriority()
	got := []string{byPrio[0].ID(), byPrio[1].ID(), byPrio[2].ID()}
	want := []string{"alpha", "mid", "zeta"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ByPriority = %v, want %v", got, want)
		}
	}
}
