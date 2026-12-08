package imgproxy

// Perf plan P4.1: a decoded-image LRU (~10MB of pixels) so repeat
// widths of the same source image share one decode. Keyed by the
// SHA-256 of the encoded bytes — the same bytes always decode to
// the same image, so the key is exact, and no URL needs to be
// threaded through the resize path.

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"image"
	"sync"

	"github.com/disintegration/imaging"
)

const decodeCacheBudget = 10 << 20 // ~10MB of decoded pixels

type decodeEntry struct {
	key  string
	img  image.Image
	cost int // approx bytes: w*h*4
}

type decodeLRU struct {
	mu    sync.Mutex
	ll    *list.List // front = most recent
	items map[string]*list.Element
	used  int
}

var decoded = &decodeLRU{ll: list.New(), items: map[string]*list.Element{}}

func (c *decodeLRU) get(key string) (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(decodeEntry).img, true
	}
	return nil, false
}

func (c *decodeLRU) put(key string, img image.Image) {
	b := img.Bounds()
	cost := b.Dx() * b.Dy() * 4
	if cost > decodeCacheBudget {
		return // a single image bigger than the budget is not cached
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(decodeEntry{key: key, img: img, cost: cost})
	c.items[key] = el
	c.used += cost
	for c.used > decodeCacheBudget {
		back := c.ll.Back()
		if back == nil {
			break
		}
		e := back.Value.(decodeEntry)
		delete(c.items, e.key)
		c.ll.Remove(back)
		c.used -= e.cost
	}
}

// decodeCached decodes body, consulting (and populating) the
// decoded-image LRU first.
func decodeCached(body []byte) (image.Image, bool) {
	sum := sha256.Sum256(body)
	key := string(sum[:])
	if img, ok := decoded.get(key); ok {
		return img, true
	}
	img, err := imaging.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	decoded.put(key, img)
	return img, true
}
