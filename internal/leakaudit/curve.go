package leakaudit

import (
	"fmt"
	"slices"
)

func buildCurves(fit []StageResult) ([3][]Knot, error) {
	var curves [3][]Knot
	for _, st := range fit {
		if st.Role != RoleFit || st.Status != StatusRetained {
			continue
		}
		for c := 0; c < 3; c++ {
			curves[c] = append(curves[c], Knot{Stops: st.Stops, Density: st.Density[c]})
		}
	}
	for c := range curves {
		if len(curves[c]) < 3 {
			return curves, fmt.Errorf("通道 %d 的安全拟合阶不足三个（实际 %d）", c+1, len(curves[c]))
		}
		slices.SortFunc(curves[c], func(a, b Knot) int {
			if a.Stops < b.Stops {
				return -1
			}
			if a.Stops > b.Stops {
				return 1
			}
			return 0
		})
		for i := 1; i < len(curves[c]); i++ {
			if curves[c][i].Stops-curves[c][i-1].Stops < 1e-9 {
				return curves, fmt.Errorf("通道 %d 存在重复曝光阶", c+1)
			}
			if curves[c][i].Density-curves[c][i-1].Density < 1e-9 {
				return curves, fmt.Errorf("通道 %d 的安全密度曲线不是严格单调", c+1)
			}
		}
	}
	return curves, nil
}

func lookupCurve(curve []Knot, d float64) (float64, auditState) {
	if d < curve[0].Density {
		return curve[0].Stops, stateBelow
	}
	last := len(curve) - 1
	if d > curve[last].Density {
		return curve[last].Stops, stateAbove
	}
	index, _ := slices.BinarySearchFunc(curve, d, func(k Knot, target float64) int {
		if k.Density < target {
			return -1
		}
		if k.Density > target {
			return 1
		}
		return 0
	})
	if index < 0 {
		index = -index - 1
	}
	if index == 0 {
		return curve[0].Stops, stateSupported
	}
	a, b := curve[index-1], curve[index]
	if b.Density == a.Density {
		return a.Stops, stateSupported
	}
	return a.Stops + (b.Stops-a.Stops)*(d-a.Density)/(b.Density-a.Density), stateSupported
}

func combinedState(states [3]auditState) auditState {
	for _, s := range states {
		if s == stateClipped {
			return stateClipped
		}
	}
	for _, s := range states {
		if s == stateAbove {
			return stateAbove
		}
	}
	for _, s := range states {
		if s == stateBelow {
			return stateBelow
		}
	}
	return stateSupported
}
