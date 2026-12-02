package film

import (
	"image/color"
	"math"
)

func evaluate(raw [3]uint16, calibration Calibration, input Input) (RGB, [3]Estimate) {
	var positive RGB
	var states [3]Estimate
	for c, value := range raw {
		switch {
		case value <= input.Black:
			positive[c] = calibration.Curves[c][len(calibration.Curves[c])-1].Stops
			states[c] = Clipped
		case value >= input.White:
			positive[c] = calibration.Curves[c][0].Stops
			states[c] = Clipped
		default:
			d := density(transmission(value, input.Black, input.White), calibration.Base.Median[c])
			positive[c], states[c] = calibration.Curves[c].lookup(d)
		}
	}
	return positive, states
}
func asImage(values RGB, low, high float64) color.NRGBA64 {
	var channels [3]uint16
	for c, value := range values {
		channels[c] = uint16(math.Round(max(0, min(1, (value-low)/(high-low))) * 65535))
	}
	return color.NRGBA64{R: channels[0], G: channels[1], B: channels[2], A: 65535}
}
