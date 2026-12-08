package merge

// B4 dHash sanity: identical artwork hashes identically; a
// different image is far away in Hamming distance.

import (
	"image"
	"image/color"
	"testing"
)

func gradientImg(invert bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 90, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 90; x++ {
			v := uint8(x * 2)
			if invert {
				v = 255 - v
			}
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func TestDHashDistance(t *testing.T) {
	a := dHash(gradientImg(false))
	b := dHash(gradientImg(false))
	if hamming(a, b) != 0 {
		t.Fatalf("identical images: hamming = %d, want 0", hamming(a, b))
	}
	c := dHash(gradientImg(true))
	if hamming(a, c) <= 8 {
		t.Fatalf("inverted gradient: hamming = %d, want >8", hamming(a, c))
	}
}
