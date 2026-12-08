package httpapi

// Input validation helpers (plan §1.4). Handlers validate every
// query parameter and body against the known value sets before the
// service layer sees them; bodies are size-capped and decoded with
// unknown fields rejected so typos fail loudly instead of being
// silently ignored.

import (
	json "github.com/goccy/go-json"
	"net/http"
	"strings"
)

// decodeBody decodes a JSON request body into v with a 64 KB cap
// and unknown-field rejection. On failure it writes a 400 with the
// stable error shape and returns false.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErrR(w, r, http.StatusBadRequest, "bad body")
		return false
	}
	return true
}

// limitInt parses an integer query parameter, clamping it into
// [min, max] and falling back to def when absent or unparsable.
func limitInt(r *http.Request, key string, min, max, def int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	n := def
	if v, err := parseInt(raw); err == nil {
		n = v
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func parseInt(s string) (int, error) {
	var n int
	neg := false
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	if s == "" {
		return 0, errBadInt
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errBadInt
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, nil
}

var errBadInt = &badIntError{}

type badIntError struct{}

func (*badIntError) Error() string { return "not an integer" }

// oneOf reports whether v is empty (unset) or in the allowed set.
func oneOf(v string, allowed ...string) bool {
	if v == "" {
		return true
	}
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}
