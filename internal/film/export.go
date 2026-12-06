package film

import "image"

// DecodeScan 解码并归一化一张 16 位彩色 PNG 扫描图，供双药温对比等
// 同一领域内的其他工作流复用既有解码与位深约束。
func DecodeScan(data []byte) (*image.NRGBA64, error) { return decode(data) }

// MeasurePatch 测量一个采样矩形的中位透过率、MAD 与有效像素数。
func MeasurePatch(src *image.NRGBA64, area Rect, lo, hi uint16) (Patch, error) {
	return patch(src, area, lo, hi)
}

// Calibrate 解码扫描并用阶梯阶（不含留验语义）建立各通道密度—停数单调曲线。
func Calibrate(in Input) (Calibration, error) {
	src, err := decode(in.Scan)
	if err != nil {
		return Calibration{}, err
	}
	return calibrate(in, src)
}

// Densities 以片基中位透过率为参照计算 RGB 光学密度。
func Densities(values, base RGB) RGB { return densities(values, base) }

// Lookup 在拟合曲线上由密度反求停数并给出支持状态（含界外标记）。
func (c Curve) Lookup(d float64) (float64, Estimate) { return c.lookup(d) }

// Bounded 报告矩形是否完整落在图像范围内。
func (r Rect) Bounded(b image.Rectangle) bool { return r.bounded(b) }
