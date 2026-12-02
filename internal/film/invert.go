package film

import (
	"context"
	"image"
)

func invert(ctx context.Context, src *image.NRGBA64, input Input, calibration Calibration) (Report, error) {
	area := image.Rect(0, 0, input.Crop.Width, input.Crop.Height)
	out, proof, scan := image.NewNRGBA64(area), image.NewNRGBA(area), image.NewNRGBA64(area)
	report := Report{Calibration: calibration, Width: area.Dx(), Height: area.Dy(), Crop: input.Crop, DisplayMin: input.DisplayMin, DisplayMax: input.DisplayMax}
	for y := 0; y < area.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		for x := 0; x < area.Dx(); x++ {
			c := src.NRGBA64At(input.Crop.X+x, input.Crop.Y+y)
			exposure, state := evaluate(channels(c), calibration, input)
			for ch, code := range state {
				report.ChannelCounts[ch][code]++
			}
			group := combined(state)
			report.Counts[group]++
			out.SetNRGBA64(x, y, asImage(exposure, input.DisplayMin, input.DisplayMax))
			proof.SetNRGBA(x, y, evidenceColors[group])
			scan.SetNRGBA64(x, y, c)
		}
	}
	var err error
	if report.Positive, err = encode(out); err != nil {
		return Report{}, err
	}
	if report.Evidence, err = encode(proof); err != nil {
		return Report{}, err
	}
	if report.Scan, err = encode(scan); err != nil {
		return Report{}, err
	}
	return report, nil
}
