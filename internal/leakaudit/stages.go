package leakaudit

import (
	"fmt"
	"math"
)

func (a *auditor) seamByID(id string) (Seam, bool) {
	for _, s := range a.in.Seams {
		if s.ID == id {
			return s, true
		}
	}
	return Seam{}, false
}

// robustUnsafe reports whether a pixel lies in a range of a seam that occurs
// in at least one evidence-compatible combination. Such a pixel can be
// contaminated under at least one retained explanation and therefore must not
// be used for calibration.
func (a *auditor) robustUnsafe(x, y int) bool {
	for _, id := range a.report.CandidateSeamIDs {
		s, ok := a.seamByID(id)
		if ok && rectContains(s.Range, x, y) {
			return true
		}
	}
	return false
}

func (a *auditor) sampleStages() error {
	for _, stage := range a.in.Stages {
		result := StageResult{
			ID:             stage.ID,
			Role:           stage.Role,
			Area:           stage.Area,
			Stops:          stage.Stops,
			RequiredPixels: stage.MinPixels,
			Tolerance:      stage.Tolerance,
			Status:         StatusRetained,
		}
		var values [3][]float64
		area := stage.Area
		for y := area.Y; y < area.Y+area.Height; y++ {
			for x := area.X; x < area.X+area.Width; x++ {
				result.GeometryPixels++
				if a.robustUnsafe(x, y) {
					continue
				}
				c := a.img.NRGBA64At(x, y)
				raw := [3]uint16{c.R, c.G, c.B}
				allValid := true
				for ch, value := range raw {
					if value > a.in.Black && value < a.in.White {
						values[ch] = append(values[ch], transmission(value, a.in.Black, a.in.White))
					} else {
						allValid = false
					}
				}
				if allValid {
					result.UsablePixels++
				}
			}
		}
		if result.UsablePixels < stage.MinPixels {
			result.Status = StatusDiscarded
			result.Pass = false
			result.Reason = fmt.Sprintf("任何相容组合都不会污染且三色读数有效的像素为 %d，少于工单要求的 %d；弃用该阶",
				result.UsablePixels, stage.MinPixels)
			a.report.Stages = append(a.report.Stages, result)
			continue
		}
		for ch := range result.MedianT {
			if len(values[ch]) == 0 {
				return fmt.Errorf("阶 %s 通道 %d 缺少有效读数", stage.ID, ch+1)
			}
			result.MedianT[ch] = median(values[ch])
			result.Density[ch] = density(result.MedianT[ch], a.baseT[ch])
		}
		a.report.Stages = append(a.report.Stages, result)
	}
	return nil
}

func (a *auditor) evaluateHoldouts() {
	for i := range a.report.Stages {
		stage := &a.report.Stages[i]
		if stage.Role != RoleHoldout || stage.Status != StatusRetained {
			continue
		}
		tolerance := stage.Tolerance
		if tolerance <= 0 {
			tolerance = a.in.HoldoutTolerance
		}
		passed := true
		for ch := 0; ch < 3; ch++ {
			predicted, state := lookupCurve(a.report.Curves[ch], stage.Density[ch])
			if state != stateSupported {
				passed = false
				continue
			}
			residual := predicted - stage.Stops
			stage.Residual[ch] = &residual
			if math.Abs(residual) > tolerance {
				passed = false
			}
		}
		stage.Pass = passed
	}
}

func passedHoldoutIDs(stages []StageResult) []string {
	var out []string
	for _, st := range stages {
		if st.Role == RoleHoldout && st.Status == StatusRetained && st.Pass {
			out = append(out, st.ID)
		}
	}
	return out
}

// addStageImpacts reports the sampling area that each individual candidate
// combination would leave. The signing rule itself still uses the stricter
// universal safe mask across every compatible combination.
func (a *auditor) addStageImpacts(combos []evaluatedCombo) {
	for ci := range combos {
		for _, stage := range a.in.Stages {
			impact := StageImpact{StageID: stage.ID, RequiredPixels: stage.MinPixels}
			area := stage.Area
			for y := area.Y; y < area.Y+area.Height; y++ {
				for x := area.X; x < area.X+area.Width; x++ {
					contaminated := false
					for _, seam := range combos[ci].Seams {
						if rectContains(seam.Range, x, y) {
							contaminated = true
							break
						}
					}
					if contaminated {
						continue
					}
					c := a.img.NRGBA64At(x, y)
					if c.R > a.in.Black && c.R < a.in.White &&
						c.G > a.in.Black && c.G < a.in.White &&
						c.B > a.in.Black && c.B < a.in.White {
						impact.UsablePixels++
					}
				}
			}
			impact.AreaEnough = impact.UsablePixels >= stage.MinPixels
			combos[ci].Report.StageImpacts = append(combos[ci].Report.StageImpacts, impact)
		}
	}
}
