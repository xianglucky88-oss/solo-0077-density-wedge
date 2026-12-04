package product

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"local/density-wedge/internal/film"
)

// 验收场景的确定性坐标（均为原扫描坐标，原点在左上）。
// 裁区原点刻意不为零；四个标记块分别覆盖：
//   - M1 红通道扫描触底，而同块蓝通道码值在标尺内、仅被原显示范围压白，
//     且蓝通道是一条可在调暗后恢复层次的渐变；
//   - M2 紧邻 M1，绿通道扫描触顶；
//   - M3 红通道尺上（密度高于拟合标尺高端，但未触扫描界限）；
//   - M4 蓝通道尺下（密度低于拟合标尺低端，但未触扫描界限）。
const (
	acceptCanvasW = 320
	acceptCanvasH = 200
	acceptBlack   = 256
	acceptWhite   = 65280
	acceptDispMin = -2.0
	acceptDispMax = 1.5
)

var (
	acceptCrop = film.Rect{X: 72, Y: 56, Width: 56, Height: 28}
	acceptBase = film.Rect{X: 0, Y: 0, Width: 20, Height: 16}

	// M1 红色扫描触底 + 蓝色仅显示压白的渐变块。
	acceptRedBottom = film.Rect{X: 84, Y: 64, Width: 8, Height: 6}
	// M2 旁边绿色扫描触顶块。
	acceptGreenTop = film.Rect{X: 92, Y: 64, Width: 4, Height: 6}
	// M3 尺上块。
	acceptAbove = film.Rect{X: 84, Y: 74, Width: 4, Height: 4}
	// M4 尺下块。
	acceptBelow = film.Rect{X: 92, Y: 74, Width: 4, Height: 4}
)

// acceptQ 是各通道在基准停数 S0=-3.5（片基填充）处的透过率比例，
// acceptK 是密度对停数的斜率。阶梯与标记共用同一传输模型，因此
// 给定停数的标记码会精确落在标定曲线上，便于构造可预测的证据状态。
var acceptQ = [3]float64{0.80, 0.55, 0.38}
var acceptK = [3]float64{0.15, 0.18, 0.21}

func acceptCode(channel int, stops float64) uint16 {
	v := float64(acceptBlack) + float64(acceptWhite-acceptBlack)*acceptQ[channel]*
		math.Pow(10, -acceptK[channel]*(stops+3.5))
	return uint16(math.Round(v))
}

func acceptColor(stops float64) color.NRGBA64 {
	return color.NRGBA64{
		R: acceptCode(0, stops), G: acceptCode(1, stops), B: acceptCode(2, stops), A: 65535,
	}
}

func paint(img *image.NRGBA64, r film.Rect, fn func(x, y int) color.NRGBA64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			img.SetNRGBA64(x, y, fn(x, y))
		}
	}
}

// acceptance 构造题目指定的验收项目：非零原点裁区、红触底/蓝显示压白
// 渐变像素与相邻绿触顶像素，并附带尺上、尺下对照块。
func acceptance() film.Input {
	img := image.NewNRGBA64(image.Rect(0, 0, acceptCanvasW, acceptCanvasH))
	input := film.Input{
		Base: acceptBase, Crop: acceptCrop, Black: acceptBlack, White: acceptWhite,
		DisplayMin: acceptDispMin, DisplayMax: acceptDispMax,
	}
	// 全帧先铺片基基准码。
	fill(img, film.Rect{Width: acceptCanvasW, Height: acceptCanvasH}, acceptColor(-3.5))
	// 五个拟合阶 + 一个留验阶，与样例同构但使用本场景的黑白位。
	for i, s := range []float64{-3, -1.5, 0, 1.5, 3, 0.7} {
		box := film.Rect{X: 24 + i*24, Y: 0, Width: 20, Height: 16}
		input.Steps = append(input.Steps, film.Step{
			Label: string(rune('A' + i)), Area: box, Stops: s, Holdout: i == 5,
		})
		fill(img, box, acceptColor(s))
	}
	// 裁区内的连续场景渐变，保证大多数像素为标尺内可信。
	paint(img, acceptCrop, func(x, y int) color.NRGBA64 {
		u := float64(x-acceptCrop.X) / float64(acceptCrop.Width)
		v := float64(y-acceptCrop.Y) / float64(acceptCrop.Height)
		level := -1.5 + 3*u + 0.35*math.Sin(6*u+4*v)
		return acceptColor(level)
	})
	// M1：红通道钉在扫描黑位以下（触底）；蓝通道铺 1.7→3.0 停渐变，
	// 全部在拟合标尺内，但原显示窗 [-2,1.5] 会把它们全部压成蓝通道白档。
	paint(img, acceptRedBottom, func(x, y int) color.NRGBA64 {
		lx := float64(x - acceptRedBottom.X)
		blueStops := 1.7 + lx/float64(acceptRedBottom.Width-1)*1.3
		return color.NRGBA64{
			R: 0,
			G: acceptCode(1, 0),
			B: acceptCode(2, blueStops),
			A: 65535,
		}
	})
	// M2：绿通道钉在扫描白位以上（触顶），其余两通道为正常读数。
	paint(img, acceptGreenTop, func(x, y int) color.NRGBA64 {
		return color.NRGBA64{
			R: acceptCode(0, -1),
			G: 65535,
			B: acceptCode(2, -0.5),
			A: 65535,
		}
	})
	// M3：红通道尺上（码值仍在黑白位之间，不是扫描截断）。
	fill(img, acceptAbove, color.NRGBA64{R: acceptCode(0, 3.7), G: acceptCode(1, 0), B: acceptCode(2, 0), A: 65535})
	// M4：蓝通道尺下。
	fill(img, acceptBelow, color.NRGBA64{R: acceptCode(0, 0), G: acceptCode(1, 0), B: acceptCode(2, -4.3), A: 65535})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	input.Scan = buf.Bytes()
	return input
}

// decodeCropPNG 解码报告中的裁区 16 位 PNG，返回逐像素 NRGBA64。
func decodeCropPNG(data []byte) (*image.NRGBA64, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	nr, ok := decoded.(*image.NRGBA64)
	if !ok {
		// 某些编码器路径可能给出 RGBA64，统一转换。
		nr = image.NewNRGBA64(decoded.Bounds())
		for y := decoded.Bounds().Min.Y; y < decoded.Bounds().Max.Y; y++ {
			for x := decoded.Bounds().Min.X; x < decoded.Bounds().Max.X; x++ {
				nr.Set(x, y, color.NRGBA64Model.Convert(decoded.At(x, y)).(color.NRGBA64))
			}
		}
	}
	return nr, nil
}
