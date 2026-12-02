package film

import "image/color"

type Estimate uint8

const (
	Supported Estimate = iota
	Below
	Above
	Clipped
)

var evidenceColors = [4]color.NRGBA{
	{28, 96, 78, 255}, {72, 123, 232, 255}, {247, 169, 63, 255}, {232, 68, 97, 255},
}

func combined(values [3]Estimate) Estimate {
	if values[0] == Clipped || values[1] == Clipped || values[2] == Clipped {
		return Clipped
	}
	if values[0] == Above || values[1] == Above || values[2] == Above {
		return Above
	}
	if values[0] == Below || values[1] == Below || values[2] == Below {
		return Below
	}
	return Supported
}
