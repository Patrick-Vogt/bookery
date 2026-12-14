package api

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	coverHeight = 900
	maxPixels   = 50_000_000
)

// saveCover shrinks an image for tablet use, writes it as JPEG and returns
// the colour the dashboard paints the room with.
func saveCover(dst string, raw []byte) (string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("unsupported image: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > maxPixels {
		return "", errors.New("image dimensions are too large")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("unsupported image: %w", err)
	}

	b := img.Bounds()
	h := min(b.Dy(), coverHeight)
	w := max(1, b.Dx()*h/b.Dy())
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(small, small.Bounds(), img, b, draw.Src, nil)

	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	err = jpeg.Encode(f, small, &jpeg.Options{Quality: 85})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return accent(small), nil
}

// accent averages the pixels of the most prominent saturated hue.
func accent(img *image.RGBA) string {
	type bucket struct{ weight, r, g, b float64 }
	var buckets [12]bucket
	var all bucket
	for y := 0; y < img.Rect.Dy(); y += 4 {
		for x := 0; x < img.Rect.Dx(); x += 4 {
			c := img.RGBAAt(x, y)
			r, g, b := float64(c.R), float64(c.G), float64(c.B)
			all.weight, all.r, all.g, all.b = all.weight+1, all.r+r, all.g+g, all.b+b
			hi, lo := max(r, g, b), min(r, g, b)
			if hi < 50 || (hi-lo)/hi < .35 {
				continue
			}
			var hue float64
			switch hi {
			case r:
				hue = math.Mod((g-b)/(hi-lo)+6, 6)
			case g:
				hue = (b-r)/(hi-lo) + 2
			default:
				hue = (r-g)/(hi-lo) + 4
			}
			k := &buckets[int(hue*2)%12]
			w := (hi - lo) / 255
			k.weight, k.r, k.g, k.b = k.weight+w, k.r+r*w, k.g+g*w, k.b+b*w
		}
	}
	best := buckets[0]
	for _, k := range buckets[1:] {
		if k.weight > best.weight {
			best = k
		}
	}
	if best.weight < all.weight*.02 {
		best = all
	}
	if best.weight == 0 {
		return "#6b7280"
	}
	return fmt.Sprintf("#%02x%02x%02x", int(best.r/best.weight), int(best.g/best.weight), int(best.b/best.weight))
}
