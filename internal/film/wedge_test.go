package film

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// testTone 与 product.sample 的确定性 16 位透扫响应一致。
func testTone(stops float64) color.NRGBA64 {
	var v [3]uint16
	for c, base := range [3]float64{.82, .52, .33} {
		v[c] = uint16(math.Round(160 + 65000*base*math.Pow(10, -(.16+float64(c)*.025)*(stops+3.5))))
	}
	return color.NRGBA64{R: v[0], G: v[1], B: v[2], A: 65535}
}

func testFill(img *image.NRGBA64, r Rect, c color.NRGBA64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			img.SetNRGBA64(x, y, c)
		}
	}
}

func testPNG(img *image.NRGBA64) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// TestWedgeLocateInvertedDecoyAndBrightSpot 覆盖任务核验图的核心情形：
// 调头条 + 亮斑盖住中间格（编号保留）+ 旁边能拟合但核对失败的干扰条。
func TestWedgeLocateInvertedDecoyAndBrightSpot(t *testing.T) {
	const W, H = 320, 200
	img := image.NewNRGBA64(image.Rect(0, 0, W, H))
	testFill(img, Rect{Width: W, Height: H}, testTone(-3.5))
	base := Rect{X: 0, Y: 0, Width: 20, Height: 16}
	testFill(img, base, testTone(-3.5))

	// 目标条：7 格，pitch 24，格块 18×20，名义停数 -3..3，扫描方向调头（停数随 q 递减）。
	const x0, y0, cw, ch, p, n = 28, 28, 18, 20, 24, 7
	for q := 0; q < n; q++ {
		stops := 3 - q
		box := Rect{X: x0 + q*p, Y: y0, Width: cw, Height: ch}
		if q == 3 { // 中间格被亮斑盖掉
			testFill(img, box, color.NRGBA64{65535, 65535, 65535, 65535})
			continue
		}
		testFill(img, box, testTone(float64(stops)))
	}
	// 干扰条：5 格，pitch 20，正向单调。
	for q := 0; q < 5; q++ {
		testFill(img, Rect{X: 50 + q*20, Y: 78, Width: 16, Height: 18}, testTone(-2+1.1*float64(q)))
	}
	crop := Rect{X: 0, Y: 110, Width: W, Height: 90}
	for y := crop.Y; y < crop.Y+crop.Height; y++ {
		for x := crop.X; x < crop.X+crop.Width; x++ {
			testFill(img, Rect{X: x, Y: y, Width: 1, Height: 1}, testTone(-2+3*float64(x)/W))
		}
	}

	order := WedgeWorkOrder{
		Scan: testPNG(img), Base: base, Crop: crop, Black: 160, White: 65160,
		DisplayMin: -3, DisplayMax: 3,
		Strips:   []StripCircle{{Label: "目标", Rect: Rect{X: 22, Y: 26, Width: 170, Height: 24}}},
		PitchMin: 18, PitchMax: 28, PositionTolerance: 3, MaxMissing: 1, CheckTolerance: 0.05,
		References: []ReferenceRecord{
			{Label: "R1", Area: Rect{X: x0 + 1*p, Y: y0, Width: cw, Height: ch}, Stops: 2},
			{Label: "R2", Area: Rect{X: x0 + 5*p, Y: y0, Width: cw, Height: ch}, Stops: -2},
		},
	}
	res, err := Locate(context.Background(), order)
	if err != nil {
		t.Fatalf("Locate 返回错误：%v", err)
	}
	if res.Status != WedgeStatusReady {
		t.Fatalf("期望 ready，实际 %s；候选数 %d；警告 %v", res.Status, len(res.Candidates), res.Warnings)
	}
	sel := res.Selected
	if sel.Direction != -1 {
		t.Fatalf("调头条阅读方向应为 -1，实际 %d", sel.Direction)
	}
	if sel.SlotCount != 7 || sel.FitCount != 4 { // 7 格 - 1 缺失 - 2 参考 = 4 拟合
		t.Fatalf("格位/拟合阶数错误：slot=%d fit=%d", sel.SlotCount, sel.FitCount)
	}
	if !sel.ChecksPassed {
		t.Fatalf("独立核对应全部通过：%+v", sel.Checks)
	}
	var missing *WedgeSlot
	for i := range sel.Slots {
		if sel.Slots[i].State == "missing" {
			missing = &sel.Slots[i]
		}
	}
	if missing == nil || missing.Index != 3 {
		t.Fatalf("中间缺失格应保留编号 3，实际 %+v", missing)
	}
	if math.Abs(missing.Center.X-(x0+3*p+cw/2)) > 2 {
		t.Fatalf("缺失格坐标错误：%v", missing.Center)
	}
	var decoy *WedgeCandidate
	for _, c := range res.Candidates {
		cy := c.Strip.Y + c.Strip.Height/2
		if c.Axis == "horizontal" && cy > 60 && cy < 100 && math.Abs(c.Pitch-20) <= 1.5 && c.FitCount >= 4 {
			decoy = c
		}
	}
	if decoy == nil {
		t.Fatalf("应发现干扰条候选；候选：%s", candidateSummaryTest(res.Candidates))
	}
	if decoy.ChecksPassed {
		t.Fatalf("干扰条不应通过目标条的独立核对")
	}
	if res.Report == nil || len(res.Report.Calibration.Observations) != 6 { // 4 拟合 + 2 核对
		t.Fatalf("应已发布含 6 个观测的逆解报告")
	}
	rep, err := Confirm(context.Background(), order, sel.ID)
	if err != nil {
		t.Fatalf("Confirm 失败：%v", err)
	}
	if len(rep.Calibration.Observations) != 6 {
		t.Fatalf("确认发布观测数错误：%d", len(rep.Calibration.Observations))
	}
}

// TestWedgeAmbiguityTieGate 验证同分且归属不同的双条带必须歧义，确认前无报告，确认后按选择发布。
func TestWedgeAmbiguityTieGate(t *testing.T) {
	const W, H = 260, 170
	img := image.NewNRGBA64(image.Rect(0, 0, W, H))
	testFill(img, Rect{Width: W, Height: H}, testTone(-3.5))
	base := Rect{X: 0, Y: 0, Width: 18, Height: 14}
	testFill(img, base, testTone(-3.5))
	const x0, yA, yB, cw, ch, p, n = 26, 24, 78, 16, 16, 22, 5
	draw := func(y int) {
		for q := 0; q < n; q++ {
			testFill(img, Rect{X: x0 + q*p, Y: y, Width: cw, Height: ch}, testTone(-2+float64(q)))
		}
	}
	draw(yA)
	draw(yB)
	crop := Rect{X: 0, Y: 116, Width: W, Height: 54}
	testFill(img, crop, testTone(-2))
	order := WedgeWorkOrder{
		Scan: testPNG(img), Base: base, Crop: crop, Black: 160, White: 65160,
		DisplayMin: -3, DisplayMax: 3,
		Strips: []StripCircle{
			{Label: "上", Rect: Rect{X: 20, Y: 22, Width: 130, Height: 20}},
			{Label: "下", Rect: Rect{X: 20, Y: 76, Width: 130, Height: 20}},
		},
		PitchMin: 18, PitchMax: 26, PositionTolerance: 3, MaxMissing: 0,
		LadderStart: -2, LadderStep: 1,
	}
	res, err := Analyze(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != WedgeStatusAmbiguous || len(res.Tied) < 2 {
		t.Fatalf("期望 ambiguous 且至少 2 个同分候选，实际 %s tied=%d", res.Status, len(res.Tied))
	}
	if res.Report != nil {
		t.Fatalf("歧义确认前不得发布报告")
	}
	var up, down *WedgeCandidate
	for _, c := range res.Tied {
		cy := float64(c.Strip.Y) + float64(c.Strip.Height)/2
		if up == nil || cy < float64(up.Strip.Y)+float64(up.Strip.Height)/2 {
			up = c
		}
		if down == nil || cy > float64(down.Strip.Y)+float64(down.Strip.Height)/2 {
			down = c
		}
	}
	if up.ID == down.ID {
		t.Fatal("两个同分候选必须是不同归属")
	}
	ru, err := Confirm(context.Background(), order, up.ID)
	if err != nil {
		t.Fatalf("确认上条失败：%v", err)
	}
	for _, o := range ru.Calibration.Observations {
		if cy := float64(o.Area.Y) + float64(o.Area.Height)/2; cy > 60 {
			t.Fatalf("确认上条却出现下条坐标 y=%.1f", cy)
		}
	}
	rd, err := Confirm(context.Background(), order, down.ID)
	if err != nil {
		t.Fatalf("确认下条失败：%v", err)
	}
	for _, o := range rd.Calibration.Observations {
		if cy := float64(o.Area.Y) + float64(o.Area.Height)/2; cy < 60 {
			t.Fatalf("确认下条却出现上条坐标 y=%.1f", cy)
		}
	}
}

func candidateSummaryTest(cs []*WedgeCandidate) string {
	out := ""
	for _, c := range cs {
		out += c.ID + " "
	}
	return out
}
