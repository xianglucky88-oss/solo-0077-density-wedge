package leakaudit

import (
	"context"
	"image"
	"image/color"
	"strings"

	"local/density-wedge/internal/film"
)

var geometryColors = [3]color.NRGBA{
	{38, 42, 54, 255},   // 0: no retained explanation contaminates
	{247, 169, 63, 255}, // 1: only some explanations contaminate
	{232, 68, 97, 255},  // 2: every retained explanation contaminates
}

func (a *auditor) renderScene(ctx context.Context, compat []evaluatedCombo, curves [3][]Knot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	crop := a.in.Crop
	exposure := image.NewNRGBA64(image.Rect(0, 0, crop.Width, crop.Height))
	geometry := image.NewNRGBA(image.Rect(0, 0, crop.Width, crop.Height))
	evidence := image.NewNRGBA(image.Rect(0, 0, crop.Width, crop.Height))
	scanCrop := image.NewNRGBA64(image.Rect(0, 0, crop.Width, crop.Height))

	comboPixels := make([]int, len(compat))
	classAt := func(ox, oy int) int {
		covered := 0
		for _, combo := range compat {
			for _, seam := range combo.Seams {
				if rectContains(seam.Range, ox, oy) {
					covered++
					break
				}
			}
		}
		if covered == 0 {
			return 0
		}
		if covered == len(compat) {
			return 2
		}
		return 1
	}

	summary := SceneSummary{Width: crop.Width, Height: crop.Height}
	for y := 0; y < crop.Height; y++ {
		if y%32 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		oy := crop.Y + y
		for x := 0; x < crop.Width; x++ {
			ox := crop.X + x
			c := a.img.NRGBA64At(ox, oy)
			raw := [3]uint16{c.R, c.G, c.B}
			scanCrop.SetNRGBA64(x, y, c)

			coveredCombos := 0
			for ci, combo := range compat {
				hit := false
				for _, seam := range combo.Seams {
					if rectContains(seam.Range, ox, oy) {
						hit = true
						break
					}
				}
				if hit {
					coveredCombos++
					comboPixels[ci]++
				}
			}
			var class int
			switch {
			case coveredCombos == 0:
				class = 0
				summary.NoSeamContamination++
			case coveredCombos == len(compat):
				class = 2
				summary.AllContaminated++
			default:
				class = 1
				summary.PartialContaminated++
			}
			geometry.SetNRGBA(x, y, geometryColors[class])

			var exposureValues [3]float64
			var states [3]auditState
			for ch, value := range raw {
				switch {
				case value <= a.in.Black:
					exposureValues[ch] = curves[ch][len(curves[ch])-1].Stops
					states[ch] = stateClipped
					summary.RulerClipped++
				case value >= a.in.White:
					exposureValues[ch] = curves[ch][0].Stops
					states[ch] = stateClipped
					summary.RulerClipped++
				default:
					t := transmission(value, a.in.Black, a.in.White)
					d := density(t, a.baseT[ch])
					exposureValues[ch], states[ch] = lookupCurve(curves[ch], d)
					switch states[ch] {
					case stateSupported:
						summary.RulerSupported++
					case stateBelow:
						summary.RulerBelow++
					case stateAbove:
						summary.RulerAbove++
					}
				}
			}
			group := combinedState(states)
			evidence.SetNRGBA(x, y, evidenceColors[group])
			exposure.SetNRGBA64(x, y, color.NRGBA64{
				R: exposureCode(exposureValues[0], a.in.DisplayMin, a.in.DisplayMax),
				G: exposureCode(exposureValues[1], a.in.DisplayMin, a.in.DisplayMax),
				B: exposureCode(exposureValues[2], a.in.DisplayMin, a.in.DisplayMax),
				A: 65535,
			})
		}
	}

	// Draw retained candidate seam boundaries in the geometry map.
	for _, id := range a.report.CandidateSeamIDs {
		seam, ok := a.seamByID(id)
		if !ok || !rectOverlaps(seam.Range, crop) {
			continue
		}
		drawRectOutlineNRGBA(geometry, seam.Range, crop, color.NRGBA{255, 236, 190, 255})
	}
	if a.in.IntrinsicSpot != nil {
		center := *a.in.IntrinsicSpot
		if rectContains(crop, center.X, center.Y) {
			lx, ly := center.X-crop.X, center.Y-crop.Y
			radius := a.in.IntrinsicRadius
			if radius <= 0 {
				radius = 10
			}
			drawCircleOutlineNRGBA(geometry, lx, ly, radius, color.NRGBA{80, 230, 230, 255})
			switch classAt(center.X, center.Y) {
			case 0:
				summary.IntrinsicSpotClass = "none"
			case 1:
				summary.IntrinsicSpotClass = "partial"
			default:
				summary.IntrinsicSpotClass = "all"
			}
		}
	}

	a.report.Scene = summary
	for i, combo := range compat {
		key := strings.Join(combo.Report.IDs, ",")
		for j := range a.report.Combinations {
			if strings.Join(a.report.Combinations[j].IDs, ",") == key {
				a.report.Combinations[j].SceneContaminated = comboPixels[i]
			}
		}
	}

	var err error
	if a.report.Images.ExposurePNG, err = encodePNG(exposure); err != nil {
		return err
	}
	if a.report.Images.GeometryPNG, err = encodePNG(geometry); err != nil {
		return err
	}
	if a.report.Images.EvidencePNG, err = encodePNG(evidence); err != nil {
		return err
	}
	if a.report.Images.ScanCropPNG, err = encodePNG(scanCrop); err != nil {
		return err
	}
	return nil
}

func drawRectOutlineNRGBA(dst *image.NRGBA, r film.Rect, crop film.Rect, c color.NRGBA) {
	x0 := max(r.X-crop.X, 0)
	y0 := max(r.Y-crop.Y, 0)
	x1 := min(r.X+r.Width-crop.X, crop.Width)
	y1 := min(r.Y+r.Height-crop.Y, crop.Height)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for x := x0; x < x1; x++ {
		if y0 >= 0 && y0 < crop.Height {
			dst.SetNRGBA(x, y0, c)
		}
		if y1-1 >= 0 && y1-1 < crop.Height {
			dst.SetNRGBA(x, y1-1, c)
		}
	}
	for y := y0; y < y1; y++ {
		if x0 >= 0 && x0 < crop.Width {
			dst.SetNRGBA(x0, y, c)
		}
		if x1-1 >= 0 && x1-1 < crop.Width {
			dst.SetNRGBA(x1-1, y, c)
		}
	}
}

func drawCircleOutlineNRGBA(dst *image.NRGBA, cx, cy, radius int, c color.NRGBA) {
	r2 := radius * radius
	inner := (radius - 1) * (radius - 1)
	for y := cy - radius; y <= cy+radius; y++ {
		for x := cx - radius; x <= cx+radius; x++ {
			dx, dy := x-cx, y-cy
			d2 := dx*dx + dy*dy
			if d2 <= r2 && d2 >= inner && x >= 0 && y >= 0 && x < dst.Bounds().Dx() && y < dst.Bounds().Dy() {
				dst.SetNRGBA(x, y, c)
			}
		}
	}
}
