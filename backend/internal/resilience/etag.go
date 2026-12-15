package resilience

// Conditional-GET support (perf plan P3.3): the shared upstream
// transport remembers ETags for GET responses and revalidates
// with If-None-Match on the next fetch of the same URL. A 304 is
// answered from the cached body, so the caller reuses the
// previous payload without the upstream re-sending it — and
// without any adapter code changing. Fail-soft throughout: any
// surprise (no ETag, no-store, oversized body) simply behaves
// like the plain transport.
//
// Bounds: 256 URLs, bodies up to 1 MB. Only the shared client's
// traffic is covered; MangaPill's private client is not wrapped
// (see docs/PERFORMANCE.md).

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
)

const (
	maxETagEntries = 256
	maxETagBody    = 1 << 20
)

type etagEntry struct {
	etag   string
	header http.Header
	body   []byte
}

type etagCache struct {
	mu    sync.Mutex
	m     map[string]*etagEntry
	order []string
}

func (c *etagCache) get(key string) *etagEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		return nil
	}
	return c.m[key]
}

func (c *etagCache) put(key string, e *etagEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*etagEntry{}
	}
	if _, ok := c.m[key]; !ok {
		c.order = append(c.order, key)
	}
	c.m[key] = e
	for len(c.order) > maxETagEntries {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}

// conditional applies the ETag logic to a completed GET round
// trip: it stores fresh 200 responses that carry an ETag and
// replays the cached body when the upstream answers 304.
func (t *Transport) conditional(req *http.Request, resp *http.Response) (*http.Response, error) {
	key := req.URL.String()
	if resp.StatusCode == http.StatusNotModified {
		if e := t.etags.get(key); e != nil {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			out := &http.Response{
				Status:        "200 OK",
				StatusCode:    http.StatusOK,
				Proto:         resp.Proto,
				ProtoMajor:    resp.ProtoMajor,
				ProtoMinor:    resp.ProtoMinor,
				Header:        e.header.Clone(),
				Body:          io.NopCloser(bytes.NewReader(e.body)),
				ContentLength: int64(len(e.body)),
				Request:       req,
			}
			return out, nil
		}
		return resp, nil
	}
	if resp.StatusCode == http.StatusOK {
		etag := resp.Header.Get("ETag")
		if etag == "" || strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			return resp, nil
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxETagBody+1))
		if err != nil {
			resp.Body.Close()
			return nil, err
		}
		if len(body) > maxETagBody {
			// Oversized: not cached, but the caller must still get
			// the FULL body — returning only the probed prefix
			// truncates large images (2026-12-15: PNG pages over
			// 1 MiB were served cut at maxETagBody+1 bytes).
			rest, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				return nil, err
			}
			body = append(body, rest...)
		} else {
			resp.Body.Close()
			t.etags.put(key, &etagEntry{etag: etag, header: resp.Header.Clone(), body: body})
		}
		out := *resp
		out.Body = io.NopCloser(bytes.NewReader(body))
		out.ContentLength = int64(len(body))
		return &out, nil
	}
	return resp, nil
}
