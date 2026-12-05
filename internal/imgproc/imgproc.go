package imgproc

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"

	"github.com/disintegration/imaging"
	_ "golang.org/x/image/webp"
)

// Options configures square image processing before upload.
type Options struct {
	Size           *uint32
	Background     bool
	BackgroundBlur float32
	CornerRadius   *float32
}

// DefaultOptions returns defaults matching Jellyfin-RPC.
func DefaultOptions() Options {
	radius := float32(4.0)
	return Options{
		Background:     true,
		BackgroundBlur: 3.0,
		CornerRadius:   &radius,
	}
}

// Processor transforms arbitrary aspect-ratio media artwork into square PNGs.
type Processor struct {
	opts Options
}

// NewProcessor creates a Processor with the provided options.
func NewProcessor(opts Options) *Processor {
	return &Processor{opts: opts}
}

// Process decodes inputBytes, resizes onto a square canvas with either a blurred
// background or transparent rounded corners, and encodes the result as PNG.
func (p *Processor) Process(inputBytes []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(inputBytes))
	if err != nil {
		return nil, err
	}

	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, errors.New("empty image dimensions")
	}
	size := max(width, height)
	if p.opts.Size != nil && *p.opts.Size > 0 {
		size = int(*p.opts.Size)
	}

	var fg *image.NRGBA
	if width > height {
		newHeight := max(1, int(float32(size)*(float32(height)/float32(width))))
		fg = imaging.Resize(img, size, newHeight, imaging.Lanczos)
	} else {
		newWidth := max(1, int(float32(size)*(float32(width)/float32(height))))
		fg = imaging.Resize(img, newWidth, size, imaging.Lanczos)
	}

	fgW, fgH := fg.Bounds().Dx(), fg.Bounds().Dy()
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	offset := image.Pt((size-fgW)/2, (size-fgH)/2)

	if p.opts.Background {
		bg := imaging.Resize(img, size, size, imaging.BSpline)
		if p.opts.BackgroundBlur > 0 {
			sigma := float64(size) * (float64(p.opts.BackgroundBlur) / 100.0)
			bg = imaging.Blur(bg, sigma)
		}
		draw.Draw(canvas, canvas.Bounds(), bg, image.Point{}, draw.Src)
		draw.Draw(canvas, fg.Bounds().Add(offset), fg, image.Point{}, draw.Over)
	} else {
		if p.opts.CornerRadius != nil {
			radius := int(float32(size) * (*p.opts.CornerRadius / 100.0))
			if radius > 0 {
				applyRoundedCorners(fg, radius)
			}
		}
		draw.Draw(canvas, fg.Bounds().Add(offset), fg, image.Point{}, draw.Over)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func applyRoundedCorners(img *image.NRGBA, radius int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	radiusF := float64(radius)

	for y := range h {
		for x := range w {
			var cx, cy int
			inCorner := false
			switch {
			case x < radius && y < radius:
				cx, cy, inCorner = radius-1, radius-1, true
			case x >= w-radius && y < radius:
				cx, cy, inCorner = w-radius, radius-1, true
			case x < radius && y >= h-radius:
				cx, cy, inCorner = radius-1, h-radius, true
			case x >= w-radius && y >= h-radius:
				cx, cy, inCorner = w-radius, h-radius, true
			}
			if !inCorner {
				continue
			}

			dx := float64(x - cx)
			dy := float64(y - cy)
			dist := math.Hypot(dx, dy)
			idx := img.PixOffset(x, y) + 3
			if dist > radiusF {
				img.Pix[idx] = 0
			} else if dist > radiusF-1.0 {
				alphaFactor := radiusF - dist
				img.Pix[idx] = uint8(math.Round(float64(img.Pix[idx]) * alphaFactor))
			}
		}
	}
}
