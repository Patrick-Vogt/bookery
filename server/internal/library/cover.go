package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // decoders for the accepted cover formats
	"image/jpeg"
	_ "image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

const (
	coverHeight    = 900 // sharp enough on a tablet, small enough to load quickly
	coverQuality   = 85
	maxCoverPixels = 50_000_000 // protects memory against crafted images
)

// ReplaceCover stores a new cover image for the book.
func (l *Library) ReplaceCover(ctx context.Context, bookID int64, imageData []byte) error {
	color, err := writeCover(l.CoverPath(bookID), imageData)
	if err != nil {
		return apperror.Invalid("Use a JPEG, PNG, GIF or WebP image.")
	}
	return l.markCover(ctx, bookID, color)
}

func (l *Library) markCover(ctx context.Context, bookID int64, color string) error {
	_, err := l.db.ExecContext(ctx, `UPDATE books SET has_cover = 1, color = ? WHERE id = ?`, color, bookID)
	return err
}

// writeCover shrinks an image, writes it as JPEG and returns the colour the
// dashboard paints the room with.
func writeCover(path string, imageData []byte) (string, error) {
	source, err := decodeImage(imageData)
	if err != nil {
		return "", err
	}
	bounds := source.Bounds()
	height := min(bounds.Dy(), coverHeight)
	width := max(1, bounds.Dx()*height/bounds.Dy())
	resized := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(resized, resized.Bounds(), source, bounds, draw.Src, nil)

	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	encodeErr := jpeg.Encode(file, resized, &jpeg.Options{Quality: coverQuality})
	if err := errors.Join(encodeErr, file.Close()); err != nil {
		return "", err
	}
	return accentColor(resized), nil
}

func decodeImage(data []byte) (image.Image, error) {
	// Check the dimensions before decoding allocates memory for the pixels.
	header, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported image: %w", err)
	}
	if header.Width < 1 || header.Height < 1 || header.Width*header.Height > maxCoverPixels {
		return nil, errors.New("image dimensions are too large")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported image: %w", err)
	}
	return decoded, nil
}

const (
	fallbackColor  = "#6b7280"
	hueBuckets     = 12
	sampleStep     = 4    // looking at every fourth pixel is plenty
	minBrightness  = 50   // darker pixels have no visible hue
	minSaturation  = 0.35 // greyer pixels don't count as colourful
	minColorShare  = 0.02 // less colour than this and the cover counts as grey
	maxColorValue  = 255
	hueSectorCount = 6
)

// colorSum adds up pixels so that their weighted average can be taken.
type colorSum struct {
	weight, red, green, blue float64
}

func (s *colorSum) add(red, green, blue, weight float64) {
	s.weight += weight
	s.red += red * weight
	s.green += green * weight
	s.blue += blue * weight
}

func (s colorSum) hex() string {
	if s.weight == 0 {
		return fallbackColor
	}
	return fmt.Sprintf("#%02x%02x%02x",
		int(s.red/s.weight), int(s.green/s.weight), int(s.blue/s.weight))
}

// accentColor averages the pixels of the most prominent saturated hue.
func accentColor(img *image.RGBA) string {
	var byHue [hueBuckets]colorSum
	var everything colorSum

	for y := 0; y < img.Rect.Dy(); y += sampleStep {
		for x := 0; x < img.Rect.Dx(); x += sampleStep {
			pixel := img.RGBAAt(x, y)
			red, green, blue := float64(pixel.R), float64(pixel.G), float64(pixel.B)
			everything.add(red, green, blue, 1)

			brightest, darkest := max(red, green, blue), min(red, green, blue)
			chroma := brightest - darkest
			if brightest < minBrightness || chroma/brightest < minSaturation {
				continue
			}
			bucket := int(hueOf(red, green, blue)/hueSectorCount*hueBuckets) % hueBuckets
			byHue[bucket].add(red, green, blue, chroma/maxColorValue)
		}
	}

	strongest := byHue[0]
	for _, candidate := range byHue[1:] {
		if candidate.weight > strongest.weight {
			strongest = candidate
		}
	}
	if strongest.weight < everything.weight*minColorShare {
		return everything.hex()
	}
	return strongest.hex()
}

// hueOf returns the hue of a colourful pixel on the colour wheel, from 0 to 6.
func hueOf(red, green, blue float64) float64 {
	brightest := max(red, green, blue)
	chroma := brightest - min(red, green, blue)
	switch brightest {
	case red:
		return math.Mod((green-blue)/chroma+hueSectorCount, hueSectorCount)
	case green:
		return (blue-red)/chroma + 2
	default:
		return (red-green)/chroma + 4
	}
}
