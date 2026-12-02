package film

import (
	"fmt"
	"slices"
)

type Knot struct {
	Label   string  `json:"label"`
	Stops   float64 `json:"stops"`
	Density float64 `json:"density"`
}
type Curve []Knot

func fit(all []Observation) ([3]Curve, error) {
	var out [3]Curve
	for _, sample := range all {
		if sample.Holdout {
			continue
		}
		for c, d := range sample.Density {
			out[c] = append(out[c], Knot{sample.Label, sample.Stops, d})
		}
	}
	if len(out[0]) < 3 {
		return out, fmt.Errorf("至少需要三个拟合阶梯")
	}
	for ch, line := range out {
		slices.SortFunc(line, func(a, b Knot) int {
			if a.Stops < b.Stops {
				return -1
			}
			if a.Stops > b.Stops {
				return 1
			}
			return 0
		})
		for i := 1; i < len(line); i++ {
			if line[i].Stops-line[i-1].Stops < .01 || line[i].Density-line[i-1].Density < .003 {
				return out, fmt.Errorf("通道 %d 的阶梯 %s 与 %s 不形成可区分的单调曲线", ch+1, line[i-1].Label, line[i].Label)
			}
		}
	}
	return out, nil
}
func (c Curve) lookup(d float64) (float64, Estimate) {
	n := len(c) - 1
	if d < c[0].Density {
		return c[0].Stops, Below
	}
	if d > c[n].Density {
		return c[n].Stops, Above
	}
	index, _ := slices.BinarySearchFunc(c, d, func(k Knot, d float64) int {
		if k.Density < d {
			return -1
		}
		if k.Density > d {
			return 1
		}
		return 0
	})
	if index == 0 {
		return c[0].Stops, Supported
	}
	a, b := c[index-1], c[index]
	return a.Stops + (b.Stops-a.Stops)*(d-a.Density)/(b.Density-a.Density), Supported
}
