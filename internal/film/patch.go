package film

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

type Patch struct {
	Median   RGB    `json:"median"`
	MAD      RGB    `json:"mad"`
	MeanDev  RGB    `json:"mean_dev"`
	Accepted [3]int `json:"accepted"`
	Pixels   int    `json:"pixels"`
}

func channels(c color.NRGBA64) [3]uint16 { return [3]uint16{c.R, c.G, c.B} }
func patch(src *image.NRGBA64, area Rect, lo, hi uint16) (Patch, error) {
	var values [3][]float64
	result := Patch{Pixels: area.Width * area.Height}
	for y := area.Y; y < area.Y+area.Height; y++ {
		for x := area.X; x < area.X+area.Width; x++ {
			for c, raw := range channels(src.NRGBA64At(x, y)) {
				if raw > lo && raw < hi {
					values[c] = append(values[c], transmission(raw, lo, hi))
				}
			}
		}
	}
	for c, samples := range values {
		result.Accepted[c] = len(samples)
		if len(samples)*5 < result.Pixels*4 {
			return Patch{}, fmt.Errorf("通道 %d 不到 80%% 像素在扫描范围内", c+1)
		}
		result.Median[c] = median(samples)
		result.MAD[c] = mad(samples, result.Median[c])
		var dev float64
		for _, v := range samples {
			dev += math.Abs(v - result.Median[c])
		}
		result.MeanDev[c] = dev / float64(len(samples))
	}
	return result, nil
}
