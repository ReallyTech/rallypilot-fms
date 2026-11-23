// Package eventlogo renders safe, proportionally fitted event logos.
package eventlogo

import (
	"bytes"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
)

// MaxUploadBytes is the maximum encoded upload size.
const MaxUploadBytes = 5 << 20
const maxSide = 8000

// Render decodes PNG or JPEG and returns wide and square PNGs. Fit never
// enlarges the source: small uploads retain their original pixel dimensions.
func Render(data []byte) (wide, square []byte, err error) {
	if len(data) > MaxUploadBytes {
		return nil, nil, messages.Wrap(nil, "logo.too_large")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, nil, messages.Wrap(nil, "logo.format")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxSide || config.Height > maxSide {
		return nil, nil, messages.Wrap(nil, "logo.too_wide")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, messages.Wrap(nil, "logo.undecodable")
	}
	wide, err = fit(source, 1200, 400)
	if err != nil {
		return
	}
	square, err = fit(source, 512, 512)
	return
}
func fit(source image.Image, width, height int) ([]byte, error) {
	bounds := source.Bounds()
	scale := math.Min(1, math.Min(float64(width)/float64(bounds.Dx()), float64(height)/float64(bounds.Dy())))
	fittedWidth := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	fittedHeight := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	offsetX := (width - fittedWidth) / 2
	offsetY := (height - fittedHeight) / 2
	for targetY := 0; targetY < fittedHeight; targetY++ {
		for targetX := 0; targetX < fittedWidth; targetX++ {
			left := float64(targetX) * float64(bounds.Dx()) / float64(fittedWidth)
			right := float64(targetX+1) * float64(bounds.Dx()) / float64(fittedWidth)
			top := float64(targetY) * float64(bounds.Dy()) / float64(fittedHeight)
			bottom := float64(targetY+1) * float64(bounds.Dy()) / float64(fittedHeight)
			var red, green, blue, alpha float64
			for sourceY := int(top); sourceY < int(math.Ceil(bottom)); sourceY++ {
				for sourceX := int(left); sourceX < int(math.Ceil(right)); sourceX++ {
					weight := (math.Min(right, float64(sourceX+1)) - math.Max(left, float64(sourceX))) * (math.Min(bottom, float64(sourceY+1)) - math.Max(top, float64(sourceY)))
					pixelRed, pixelGreen, pixelBlue, pixelAlpha := source.At(bounds.Min.X+sourceX, bounds.Min.Y+sourceY).RGBA()
					red += float64(pixelRed) * weight
					green += float64(pixelGreen) * weight
					blue += float64(pixelBlue) * weight
					alpha += float64(pixelAlpha) * weight
				}
			}
			divisor := (right - left) * (bottom - top) * 257
			canvas.SetRGBA(offsetX+targetX, offsetY+targetY, color.RGBA{uint8(math.Round(red / divisor)), uint8(math.Round(green / divisor)), uint8(math.Round(blue / divisor)), uint8(math.Round(alpha / divisor))})
		}
	}
	var encoded bytes.Buffer
	err := png.Encode(&encoded, canvas)
	return encoded.Bytes(), err
}
