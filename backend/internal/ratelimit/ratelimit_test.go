package ratelimit

import (
	"testing"
	"time"
)

func TestBurstThenDenyPerKey(t *testing.T) {
	l := New(60, 2) // 1 token/s, burst 2
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("first request denied")
	}
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("burst request denied")
	}
	if ok, wait := l.Allow("a"); ok || wait <= 0 {
		t.Fatalf("third request: ok=%v wait=%v, want denied with a wait", ok, wait)
	}
	// A different key has its own bucket.
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("different key denied")
	}
}

func TestRefill(t *testing.T) {
	l := New(6000, 1) // 100 tokens/s, burst 1
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("first request denied")
	}
	if ok, _ := l.Allow("k"); ok {
		t.Fatal("second immediate request allowed")
	}
	time.Sleep(25 * time.Millisecond)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("request after refill denied")
	}
}
