package httpapi

import "testing"

func TestInterleaveHot(t *testing.T) {
	wc := []listItem{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	at := []listItem{{ID: "b"}, {ID: "d"}, {ID: "e"}, {ID: "f"}}
	out := interleaveHot(wc, at)
	want := []string{"a", "b", "d", "c", "e", "f"}
	if len(out) != len(want) {
		t.Fatalf("out = %+v", out)
	}
	for i, id := range want {
		if out[i].ID != id {
			t.Fatalf("out[%d] = %s, want %s (%+v)", i, out[i].ID, id, out)
		}
	}
	if got := interleaveHot(wc, nil); len(got) != 3 {
		t.Fatalf("wc-only = %+v", got)
	}
}
