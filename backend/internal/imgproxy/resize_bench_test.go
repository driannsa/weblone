package imgproxy

// Perf plan P4.2 measurement: Lanczos vs CatmullRom on an
// aggressive (>2x) downscale of a manga-page-sized image, plus
// the end-to-end tryResize path (decode-cache warm).

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/disintegration/imaging"
)

func benchImage(t testing.TB) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1600, 2200))
	for y := 0; y < 2200; y += 7 {
		for x := 0; x < 1600; x += 5 {
			img.Set(x, y, color.RGBA{uint8(x % 251), uint8(y % 239), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkDownscaleLanczos(b *testing.B) {
	body := benchImage(b)
	img, err := imaging.Decode(bytes.NewReader(body))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = imaging.Resize(img, 360, 0, imaging.Lanczos)
	}
}

func BenchmarkDownscaleCatmullRom(b *testing.B) {
	body := benchImage(b)
	img, err := imaging.Decode(bytes.NewReader(body))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = imaging.Resize(img, 360, 0, imaging.CatmullRom)
	}
}

func BenchmarkTryResizeWarmDecode(b *testing.B) {
	body := benchImage(b)
	if _, ok := tryResize(body, 360); !ok {
		b.Fatal("tryResize failed")
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, ok := tryResize(body, 600); !ok {
			b.Fatal("tryResize failed")
		}
	}
}
