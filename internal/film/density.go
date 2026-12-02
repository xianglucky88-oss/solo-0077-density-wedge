package film

import "math"

func transmission(value, black, white uint16) float64 {
	return (float64(value) - float64(black)) / float64(white-black)
}
func density(value, base float64) float64 { return math.Log10(base / value) }
func densities(values, base RGB) RGB {
	return RGB{density(values[0], base[0]), density(values[1], base[1]), density(values[2], base[2])}
}
