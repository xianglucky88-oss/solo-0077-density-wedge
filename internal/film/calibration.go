package film

import (
	"fmt"
	"image"
)

func calibrate(in Input, src *image.NRGBA64) (Calibration, error) {
	base, err := patch(src, in.Base, in.Black, in.White)
	if err != nil {
		return Calibration{}, fmt.Errorf("片基：%w", err)
	}
	report := Calibration{Base: base}
	for _, step := range in.Steps {
		reading, err := patch(src, step.Area, in.Black, in.White)
		if err != nil {
			return Calibration{}, fmt.Errorf("阶梯 %s：%w", step.Label, err)
		}
		report.Observations = append(report.Observations, Observation{Label: step.Label, Area: step.Area, Stops: step.Stops, Holdout: step.Holdout, Patch: reading, Density: densities(reading.Median, base.Median)})
	}
	report.Curves, err = fit(report.Observations)
	if err != nil {
		return Calibration{}, err
	}
	for i := range report.Observations {
		sample := &report.Observations[i]
		if !sample.Holdout {
			continue
		}
		for c, value := range sample.Density {
			predicted, state := report.Curves[c].lookup(value)
			if state == Supported {
				residual := predicted - sample.Stops
				sample.Residual[c] = &residual
			}
		}
	}
	return report, nil
}
