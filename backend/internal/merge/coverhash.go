package merge

// Cover dHash signal (silent-merge plan B4 — optional, last):
// candidates in the uncertain band (30–79) get one more piece of
// evidence. If both covers are fetched and their 64-bit
// difference hashes are within Hamming distance 8, the covers are
// almost certainly the same artwork: +15. Hashes are cached in
// the store (cover_hashes) so each cover is downloaded once.
// Strictly fail-soft: any error means "no signal", never a
// penalty.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"net/http"
)

// dHash computes the 64-bit difference hash of an image: shrink
// to 9x8 grayscale, then each bit compares a pixel to its right
// neighbour.
func dHash(img image.Image) uint64 {
	const w, h = 9, 8
	var gray [h][w]uint8
	b := img.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Nearest-neighbour sample from the source.
			sx := b.Min.X + (x*b.Dx())/w
			sy := b.Min.Y + (y*b.Dy())/h
			r, g, bl, _ := img.At(sx, sy).RGBA()
			gray[y][x] = uint8((299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000)
		}
	}
	var hash uint64
	for y := 0; y < h; y++ {
		for x := 0; x < w-1; x++ {
			hash <<= 1
			if gray[y][x] > gray[y][x+1] {
				hash |= 1
			}
		}
	}
	return hash
}

func hamming(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// coverHashFor returns the dHash of a cover URL, using the store
// cache first. ok=false on any failure.
func (e *Engine) coverHashFor(ctx context.Context, url string) (uint64, bool) {
	if url == "" || e.http == nil {
		return 0, false
	}
	sum := sha256.Sum256([]byte(url))
	key := hex.EncodeToString(sum[:16])
	if h, ok := e.store.CoverHash(key); ok {
		return h, true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, false
	}
	// Cover hosts can reject the default Go UA the way the page
	// CDNs do; identify as a browser so the fetch is not refused
	// for its fingerprint alone.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := e.http.Do(req)
	if err != nil || resp.StatusCode != 200 {
		if resp != nil {
			resp.Body.Close()
		}
		return 0, false
	}
	defer resp.Body.Close()
	img, _, err := image.Decode(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, false
	}
	h := dHash(img)
	e.store.SetCoverHash(key, h)
	return h, true
}

// coverSignal returns 15 when both covers hash within Hamming
// distance 8, else 0.
func (e *Engine) coverSignal(ctx context.Context, aURL, bURL string) int {
	ha, okA := e.coverHashFor(ctx, aURL)
	hb, okB := e.coverHashFor(ctx, bURL)
	if !okA || !okB {
		return 0
	}
	if hamming(ha, hb) <= 8 {
		return 15
	}
	return 0
}
