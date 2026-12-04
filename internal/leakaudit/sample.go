package leakaudit

import (
	"image"
	"image/color"
	"math"

	"local/density-wedge/internal/film"
)

const (
	SampleWidth  = 440
	SampleHeight = 260
	SampleBlack  = uint16(160)
	SampleWhite  = uint16(65160)
)

var sampleBaseT = [3]float64{0.38, 0.28, 0.18}
var sampleSlopes = [3]float64{0.18, 0.205, 0.23}
var leakSpotT = [3]float64{0.75, 0.28, 0.18}

func sampleRawFromT(t float64) uint16 {
	return uint16(math.Round(float64(SampleBlack) + t*(float64(SampleWhite-SampleBlack))))
}

func setT(img *image.NRGBA64, x, y int, t [3]float64) {
	img.SetNRGBA64(x, y, color.NRGBA64{
		R: sampleRawFromT(t[0]), G: sampleRawFromT(t[1]), B: sampleRawFromT(t[2]), A: 65535,
	})
}

func fillRectT(img *image.NRGBA64, r film.Rect, value [3]float64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			setT(img, x, y, value)
		}
	}
}

func sampleStageT(channel int, stops float64) float64 {
	return sampleBaseT[channel] * math.Pow(10, -sampleSlopes[channel]*(stops+1))
}

func SampleSeams() []Seam {
	return []Seam{
		{ID: "S-A-common", Range: film.Rect{X: 120, Y: 10, Width: 130, Height: 240}},
		{ID: "S-B-left", Range: film.Rect{X: 120, Y: 10, Width: 50, Height: 60}},
		{ID: "S-C-right", Range: film.Rect{X: 200, Y: 10, Width: 50, Height: 60}},
	}
}

func SampleWitnesses() []Witness {
	return []Witness{
		{ID: "W-R-red", Point: Point{X: 145, Y: 34}, Sample: film.Rect{X: 143, Y: 32, Width: 5, Height: 5}},
		{ID: "W-G-green", Point: Point{X: 225, Y: 34}, Sample: film.Rect{X: 223, Y: 32, Width: 5, Height: 5}},
		{ID: "W-C-clean", Point: Point{X: 330, Y: 34}, Sample: film.Rect{X: 328, Y: 32, Width: 5, Height: 5}},
		{ID: "W-X-ambiguous", Point: Point{X: 285, Y: 34}, Sample: film.Rect{X: 283, Y: 32, Width: 5, Height: 5}},
	}
}

func SampleStages() []Stage {
	return []Stage{
		{ID: "F0", Role: RoleFit, Area: film.Rect{X: 10, Y: 220, Width: 35, Height: 30}, Stops: -3, MinPixels: 700},
		{ID: "F1", Role: RoleFit, Area: film.Rect{X: 50, Y: 220, Width: 35, Height: 30}, Stops: -1.5, MinPixels: 700},
		{ID: "F2", Role: RoleFit, Area: film.Rect{X: 90, Y: 220, Width: 30, Height: 30}, Stops: 0, MinPixels: 700},
		{ID: "F3-contaminated", Role: RoleFit, Area: film.Rect{X: 130, Y: 220, Width: 35, Height: 30}, Stops: 2.5, MinPixels: 700},
		{ID: "F5", Role: RoleFit, Area: film.Rect{X: 280, Y: 220, Width: 35, Height: 30}, Stops: 1.5, MinPixels: 700},
		{ID: "F6", Role: RoleFit, Area: film.Rect{X: 390, Y: 220, Width: 40, Height: 30}, Stops: 3, MinPixels: 700},
		{ID: "H1-ambiguous-hypothesis", Role: RoleHoldout, Area: film.Rect{X: 210, Y: 220, Width: 60, Height: 30}, Stops: 0.7, MinPixels: 700},
		{ID: "H2-verified", Role: RoleHoldout, Area: film.Rect{X: 325, Y: 220, Width: 55, Height: 30}, Stops: 2.2, MinPixels: 700, Tolerance: 0.02},
	}
}

// BuildSample constructs the deterministic scan required by the audit brief:
// two differently colored hard-leak witnesses have both a one-seam and a
// two-seam explanation; the broad common seam makes one holdout fail the
// minimum-area rule, while another holdout verifies the calibration. A bright
// intrinsic film spot lies outside every seam range.
func BuildSample() Input {
	img := image.NewNRGBA64(image.Rect(0, 0, SampleWidth, SampleHeight))
	for y := 0; y < SampleHeight; y++ {
		for x := 0; x < SampleWidth; x++ {
			setT(img, x, y, sampleBaseT)
		}
	}

	for _, stage := range SampleStages() {
		stops := stage.Stops
		fillRectT(img, stage.Area, [3]float64{
			sampleStageT(0, stops), sampleStageT(1, stops), sampleStageT(2, stops),
		})
	}

	// The uniform witness strip is already the base transmission. Overwrite
	// only the marked witness neighborhoods.
	fillRectT(img, film.Rect{X: 143, Y: 32, Width: 5, Height: 5}, [3]float64{0.75, 0.28, 0.18})
	fillRectT(img, film.Rect{X: 223, Y: 32, Width: 5, Height: 5}, [3]float64{0.38, 0.72, 0.18})
	fillRectT(img, film.Rect{X: 283, Y: 32, Width: 5, Height: 5}, [3]float64{0.55, 0.28, 0.18})

	crop := film.Rect{X: 0, Y: 60, Width: SampleWidth, Height: 140}
	for y := crop.Y; y < crop.Y+crop.Height; y++ {
		v := float64(y-crop.Y) / float64(crop.Height)
		for x := crop.X; x < crop.X+crop.Width; x++ {
			u := float64(x-crop.X) / float64(crop.Width)
			level := -2.6 + 5.2*u + 0.25*math.Sin(6*u+4*v)
			setT(img, x, y, [3]float64{
				sampleStageT(0, level), sampleStageT(1, level), sampleStageT(2, level),
			})
		}
	}

	// Same brightness signature as the red leak witness, but geometrically
	// outside all three calibrated seam ranges.
	spotX, spotY, radius := 380, 120, 10
	for y := spotY - radius; y <= spotY+radius; y++ {
		for x := spotX - radius; x <= spotX+radius; x++ {
			dx, dy := x-spotX, y-spotY
			if dx*dx+dy*dy <= radius*radius && x >= 0 && y >= 0 && x < SampleWidth && y < SampleHeight {
				setT(img, x, y, leakSpotT)
			}
		}
	}

	// Scan-boundary pixels for ruler/domain evidence.
	for y := 194; y < 200; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA64(x, y, color.NRGBA64{R: 0, G: 0, B: 0, A: 65535})
		}
	}
	for y := 60; y < 66; y++ {
		for x := 432; x < 440; x++ {
			img.SetNRGBA64(x, y, color.NRGBA64{R: 65535, G: 65535, B: 65535, A: 65535})
		}
	}

	pngData, err := encodePNG(img)
	if err != nil {
		panic(err)
	}
	return Input{
		Scan:             pngData,
		Black:            SampleBlack,
		White:            SampleWhite,
		Base:             film.Rect{X: 10, Y: 24, Width: 40, Height: 20},
		Crop:             crop,
		Seams:            SampleSeams(),
		MaxActive:        2,
		Witnesses:        SampleWitnesses(),
		LeakRanges:       [3]Interval{{Min: 0.65, Max: 0.95}, {Min: 0.60, Max: 0.90}, {Min: 0.55, Max: 0.85}},
		CleanRanges:      [3]Interval{{Min: 0.30, Max: 0.45}, {Min: 0.22, Max: 0.34}, {Min: 0.12, Max: 0.24}},
		Stages:           SampleStages(),
		HoldoutTolerance: 0.02,
		DisplayMin:       -3,
		DisplayMax:       3,
		IntrinsicSpot:    &Point{X: spotX, Y: spotY},
		IntrinsicRadius:  radius,
	}
}

// ConflictSample adds a clean witness at the same covering seam set as W-R.
// It makes every retained canonical combination violate a hard-clean point.
func ConflictSample() Input {
	in := BuildSample()
	in.Witnesses = append(in.Witnesses, Witness{
		ID:     "W-CONF-CLEAN",
		Point:  Point{X: 150, Y: 34},
		Sample: film.Rect{X: 150, Y: 34, Width: 1, Height: 1},
	})
	return in
}
