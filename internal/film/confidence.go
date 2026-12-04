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

// statusCode 把逐通道 Estimate 与原始码值方向合并为调色件使用的五类证据码。
// 扫描触顶/触底必须按首次读入的整数码与黑/白位判定，显示边界档不参与。
func statusCode(raw uint16, state Estimate, black, white uint16) byte {
	switch state {
	case Clipped:
		if raw <= black {
			return StatusScanBottom
		}
		return StatusScanTop
	case Below:
		return StatusBelow
	case Above:
		return StatusAbove
	default:
		return StatusSupported
	}
}
