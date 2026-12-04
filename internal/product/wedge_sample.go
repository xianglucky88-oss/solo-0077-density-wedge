package product

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"local/density-wedge/internal/film"
)

// wedgePNG 把合成扫描图编码为工单可用的 Base64? 不——film.Input.Scan 是原始 PNG 字节，
// JSON 层由 encoding/json 自动做 Base64。
func encodeWedgeImage(img *image.NRGBA64) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// WedgeWorkOrderSample 生成任务核验图对应的工单：
//   - 目标阶梯条在夹具中调了头（扫描左→右为曝光停数从高到低，正确阅读方向为 -1）；
//   - 中间一格被亮斑整格盖掉（该槽采样越界，作为保留编号的缺失槽）；
//   - 旁边另有一条结构规整、本身能拟合的干扰条带，但它对不上定位记录的独立核对阶；
//   - 工单只圈了目标窄条与片基；干扰带由全图槽位搜索自动发现。
func WedgeWorkOrderSample() film.WedgeWorkOrder {
	const W, H = 360, 220
	img := image.NewNRGBA64(image.Rect(0, 0, W, H))
	baseTone := scanned(-3.5)
	fill(img, film.Rect{Width: W, Height: H}, baseTone)

	base := film.Rect{X: 0, Y: 0, Width: 24, Height: 18}
	fill(img, base, baseTone)

	// 目标条：9 个槽，阶距 26px，格块 20×22，名义停数 -4..4。
	const x0, y0, cw, ch, pitch, n = 30, 30, 20, 22, 26, 9
	for q := 0; q < n; q++ {
		stops := 4 - q // 调头：扫描坐标 q 增大方向上停数递减
		box := film.Rect{X: x0 + q*pitch, Y: y0, Width: cw, Height: ch}
		if q == 4 {
			// 亮斑盖掉中间一格（超过扫描白码值，采样块 80% 有效像素门槛失败）。
			fill(img, box, color.NRGBA64{R: 65535, G: 65535, B: 65535, A: 65535})
			continue
		}
		fill(img, box, scanned(float64(stops)))
	}

	// 旁边的干扰条：7 个槽，阶距 22px，自身是单调可分辨的正规阶梯。
	const dx, dy, dw, dh, dp, m = 60, 84, 18, 20, 22, 7
	for q := 0; q < m; q++ {
		stops := -3 + 1.2*float64(q)
		fill(img, film.Rect{X: dx + q*dp, Y: dy, Width: dw, Height: dh}, scanned(stops))
	}

	// 场景裁切区：平滑渐变，不含强边缘，避免被窄条检出器误判。
	crop := film.Rect{X: 0, Y: 116, Width: W, Height: 104}
	for y := crop.Y; y < crop.Y+crop.Height; y++ {
		for x := crop.X; x < crop.X+crop.Width; x++ {
			u, v := float64(x)/W, float64(y-crop.Y)/float64(crop.Height)
			level := -2 + 4*u + 0.5*math.Sin(8*u+6*v)
			img.SetNRGBA64(x, y, scanned(level))
		}
	}

	return film.WedgeWorkOrder{
		Scan:       encodeWedgeImage(img),
		Base:       base,
		Crop:       crop,
		Black:      160,
		White:      65160,
		DisplayMin: -3,
		DisplayMax: 3,
		Strips: []film.StripCircle{{
			Label: "目标调头阶梯条",
			Rect:  film.Rect{X: 24, Y: 28, Width: 244, Height: 26},
		}},
		PitchMin:          18,
		PitchMax:          30,
		PositionTolerance: 3,
		MaxMissing:        1,
		CheckTolerance:    0.05,
		References: []film.ReferenceRecord{
			{Label: "独立参考R1", Area: film.Rect{X: x0 + 1*pitch, Y: y0, Width: cw, Height: ch}, Stops: 3},
			{Label: "独立参考R2", Area: film.Rect{X: x0 + 3*pitch, Y: y0, Width: cw, Height: ch}, Stops: 1},
			{Label: "独立参考R3", Area: film.Rect{X: x0 + 7*pitch, Y: y0, Width: cw, Height: ch}, Stops: -3},
		},
	}
}

// AmbiguityWorkOrderSample 构造同分歧义核验图：上下两条像素同构的正规阶梯条，
// 工单同时圈出两条且不提供参考阶；两个候选评分持平但槽位归属（纵向坐标）不同。
func AmbiguityWorkOrderSample() film.WedgeWorkOrder {
	const W, H = 320, 190
	img := image.NewNRGBA64(image.Rect(0, 0, W, H))
	fill(img, film.Rect{Width: W, Height: H}, scanned(-3.5))
	base := film.Rect{X: 0, Y: 0, Width: 20, Height: 16}
	fill(img, base, scanned(-3.5))

	const x0, cw, ch, pitch, n = 30, 20, 18, 26, 6
	drawBand := func(y int) {
		for q := 0; q < n; q++ {
			stops := -3 + float64(q) // -3..2，左浅右深，阅读方向 +1
			fill(img, film.Rect{X: x0 + q*pitch, Y: y, Width: cw, Height: ch}, scanned(stops))
		}
	}
	drawBand(26) // 上条
	drawBand(82) // 下条

	crop := film.Rect{X: 0, Y: 124, Width: W, Height: 66}
	for y := crop.Y; y < crop.Y+crop.Height; y++ {
		for x := crop.X; x < crop.X+crop.Width; x++ {
			u := float64(x) / W
			img.SetNRGBA64(x, y, scanned(-2+3*u))
		}
	}

	return film.WedgeWorkOrder{
		Scan:       encodeWedgeImage(img),
		Base:       base,
		Crop:       crop,
		Black:      160,
		White:      65160,
		DisplayMin: -3,
		DisplayMax: 3,
		Strips: []film.StripCircle{
			{Label: "上条带", Rect: film.Rect{X: 24, Y: 24, Width: 164, Height: 22}},
			{Label: "下条带", Rect: film.Rect{X: 24, Y: 80, Width: 164, Height: 22}},
		},
		PitchMin:          20,
		PitchMax:          32,
		PositionTolerance: 3,
		MaxMissing:        0,
		CheckTolerance:    0.25,
		LadderStart:       -3,
		LadderStep:        1,
	}
}
