package eventlogo

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestFitAndTransparency(t *testing.T) {
	for _, size := range []image.Point{{2400, 800}, {400, 1600}, {1024, 1024}} {
		source := image.NewNRGBA(image.Rect(0, 0, size.X, size.Y))
		for vertical := 0; vertical < size.Y; vertical++ {
			for horizontal := 0; horizontal < size.X; horizontal++ {
				source.SetNRGBA(horizontal, vertical, color.NRGBA{R: 255, A: 128})
			}
		}
		var input bytes.Buffer
		if err := png.Encode(&input, source); err != nil {
			t.Fatal(err)
		}
		wide, square, err := Render(input.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		for index, data := range [][]byte{wide, square} {
			canvas, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			width, height := 1200, 400
			if index == 1 {
				width, height = 512, 512
			}
			if canvas.Bounds().Dx() != width || canvas.Bounds().Dy() != height {
				t.Fatal("wrong canvas")
			}
			minX, minY, maxX, maxY := width, height, 0, 0
			for vertical := 0; vertical < height; vertical++ {
				for horizontal := 0; horizontal < width; horizontal++ {
					_, _, _, alpha := canvas.At(horizontal, vertical).RGBA()
					if alpha > 0 {
						if alpha > 33000 {
							t.Fatal("lost source transparency")
						}
						minX = min(minX, horizontal)
						minY = min(minY, vertical)
						maxX = max(maxX, horizontal)
						maxY = max(maxY, vertical)
					}
				}
			}
			fittedWidth, fittedHeight := maxX-minX+1, maxY-minY+1
			difference := fittedWidth*size.Y - fittedHeight*size.X
			if difference < 0 {
				difference = -difference
			}
			if difference > size.X+size.Y {
				t.Fatal("aspect ratio changed")
			}
			if minX > 0 || minY > 0 {
				_, _, _, alpha := canvas.At(0, 0).RGBA()
				if alpha != 0 {
					t.Fatal("padding is opaque")
				}
			}
		}
	}
}
func TestRejectInvalid(t *testing.T) {
	for _, input := range [][]byte{[]byte("<svg></svg>"), []byte("not an image"), make([]byte, MaxUploadBytes+1)} {
		if _, _, err := Render(input); err == nil {
			t.Fatal("accepted invalid upload")
		}
	}
}
