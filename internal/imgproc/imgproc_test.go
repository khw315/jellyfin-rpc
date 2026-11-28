package imgproc

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 120, G: 180, B: 240, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func TestProcessWithBlurredBackground(t *testing.T) {
	size := uint32(64)
	opts := DefaultOptions()
	opts.Size = &size
	out, err := NewProcessor(opts).Process(makeTestPNG(t, 40, 80))
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if decoded.Bounds().Dx() != 64 || decoded.Bounds().Dy() != 64 {
		t.Fatalf("got %dx%d, want 64x64", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
}

func TestProcessWithTransparentRoundedCorners(t *testing.T) {
	size := uint32(64)
	radius := float32(15.0)
	opts := Options{
		Size:         &size,
		Background:   false,
		CornerRadius: &radius,
	}
	out, err := NewProcessor(opts).Process(makeTestPNG(t, 64, 64))
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	_, _, _, a := decoded.At(0, 0).RGBA()
	if a != 0 {
		t.Fatalf("expected transparent corner pixel at (0,0), got alpha=%d", a)
	}
}
