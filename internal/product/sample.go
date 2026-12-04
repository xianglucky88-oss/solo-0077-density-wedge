package product

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"local/density-wedge/internal/film"
	"math"
)

// scannedEq 按短曝等效档合成三色扫描码值。
func scannedEq(eq [3]float64) color.NRGBA64 {
	var v [3]uint16
	for c, base := range [3]float64{.82, .52, .33} {
		v[c] = uint16(math.Round(160 + 65000*base*math.Pow(10, -(.16+float64(c)*.025)*(eq[c]+3.5))))
	}
	return color.NRGBA64{R: v[0], G: v[1], B: v[2], A: 65535}
}
func scanned(stops float64) color.NRGBA64 {
	return scannedEq([3]float64{stops, stops, stops})
}
func fill(img *image.NRGBA64, r film.Rect, c color.NRGBA64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			img.SetNRGBA64(x, y, c)
		}
	}
}
func sample() film.Input {
	image := image.NewNRGBA64(image.Rect(0, 0, 256, 156))
	input := film.Input{Base: film.Rect{X: 0, Y: 0, Width: 20, Height: 16}, Crop: film.Rect{X: 8, Y: 24, Width: 240, Height: 128}, Black: 160, White: 65160, DisplayMin: -3, DisplayMax: 3}
	fill(image, film.Rect{Width: 256, Height: 156}, scanned(-3.5))
	for i, s := range []float64{-3, -1.5, 0, 1.5, 3, .7} {
		box := film.Rect{X: 24 + i*25, Y: 0, Width: 20, Height: 16}
		input.Steps = append(input.Steps, film.Step{Label: string(rune('A' + i)), Area: box, Stops: s, Holdout: i == 5})
		fill(image, box, scanned(s))
	}
	for y := input.Crop.Y; y < input.Crop.Y+input.Crop.Height; y++ {
		for x := input.Crop.X; x < input.Crop.X+input.Crop.Width; x++ {
			u, v := float64(x-8)/240, float64(y-24)/128
			level := -2 + 4*u + .5*math.Sin(8*u+6*v)
			c := scanned(level)
			if math.Hypot(u-.68, (v-.47)*.64) < .12 {
				c = scanned(3.45)
			}
			if u < .04 && v > .8 {
				c.B = 0
			}
			if u > .86 && v < .13 {
				c = scanned(-3.45)
			}
			image.SetNRGBA64(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image); err != nil {
		panic(err)
	}
	input.Scan = buf.Bytes()
	return input
}
