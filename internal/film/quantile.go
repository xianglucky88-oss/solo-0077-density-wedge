package film

import (
	"math"
	"slices"
)

func median(values []float64) float64 {
	slices.Sort(values)
	n := len(values)
	return .5 * (values[n/2] + values[(n-1)/2])
}
func mad(values []float64, center float64) float64 {
	deviations := make([]float64, len(values))
	for i, v := range values {
		deviations[i] = math.Abs(v - center)
	}
	return median(deviations)
}
