package realign

import (
	"fmt"
	"math"
)

// 合成工单的确定性真值（仅用于自检与报告核对，不属于工单 JSON）。
type Truth struct {
	T map[string]map[cellKey]float64 // 通道 -> 胶片格 -> 真实透过率
	B map[string]map[int]float64     // 通道 -> 扫描列 -> 真实加性偏差
}

const (
	sampleID      = "solo-rescan-stripe-0077"
	precisionDemo = 0.01
)

var (
	truthBase = map[string]float64{"R": 0.82, "G": 0.52, "B": 0.33}
	truthK    = map[string]float64{"R": 0.16, "G": 0.185, "B": 0.21}
	chIndex   = map[string]int{"R": 0, "G": 1, "B": 2}
)

// filmTransmission 与既有样例同一套密度响应律：
// T_c(stops) = base_c * 10^{-k_c*(stops+3.5)}。
func filmTransmission(ch string, stops float64) float64 {
	return truthBase[ch] * math.Pow(10, -truthK[ch]*(stops+3.5))
}

// biasTruth 是扫描头列偏差的确定性真值：少数强条纹列 + 小幅背景起伏。
// 实测先验列（devSpecs）的范围以真值为中心。
func biasTruth(ch string, col int) float64 {
	v := 0.0032 * math.Sin(float64(col)*1.7+float64(chIndex[ch])*2.3)
	// 未单独实测的固定条纹列（重扫融合仍需处理）。
	if col == 19 {
		v += map[string]float64{"R": 0.010, "G": 0.014, "B": 0.008}[ch]
	}
	if col == 41 {
		v += map[string]float64{"R": -0.009, "G": -0.006, "B": -0.011}[ch]
	}
	// 已实测列的强条纹/偏差（col 12 即首张与负片窄线重合的那条竖条纹）。
	for _, d := range devSpecs {
		if d.col == col && d.ch == ch {
			return d.truth
		}
	}
	return v
}

type devSpec struct {
	ch    string
	col   int
	truth float64
	half  float64
}

// devSpecs：扫描头若干列、各色单独测得的偏差范围（区间以真值为中心）。
// 列集合同时覆盖片基、阶梯、窄线、触底点与高光点所在的重扫列簇。
var devSpecs = []devSpec{
	// col 12：所有通道共有的强竖条纹，首张（平移 0）恰好压在负片 x=12 窄线上。
	{ch: "R", col: 12, truth: 0.050, half: 0.005},
	{ch: "G", col: 12, truth: 0.035, half: 0.004},
	{ch: "B", col: 12, truth: 0.020, half: 0.004},
	{ch: "R", col: 4, truth: -0.012, half: 0.004},
	{ch: "G", col: 4, truth: -0.010, half: 0.004},
	{ch: "B", col: 4, truth: -0.020, half: 0.005},
	{ch: "R", col: 5, truth: -0.030, half: 0.006},
	{ch: "G", col: 5, truth: -0.014, half: 0.004},
	{ch: "B", col: 5, truth: -0.010, half: 0.004},
	{ch: "R", col: 7, truth: -0.016, half: 0.004},
	{ch: "G", col: 7, truth: -0.026, half: 0.005},
	{ch: "B", col: 7, truth: -0.014, half: 0.004},
	{ch: "R", col: 10, truth: 0.018, half: 0.004},
	{ch: "G", col: 10, truth: 0.012, half: 0.004},
	{ch: "B", col: 10, truth: 0.016, half: 0.004},
	{ch: "R", col: 15, truth: -0.014, half: 0.004},
	{ch: "G", col: 15, truth: -0.018, half: 0.004},
	{ch: "B", col: 15, truth: -0.010, half: 0.004},
	{ch: "R", col: 18, truth: 0.024, half: 0.005},
	{ch: "G", col: 18, truth: 0.016, half: 0.004},
	{ch: "B", col: 18, truth: 0.026, half: 0.005},
	{ch: "R", col: 21, truth: -0.012, half: 0.004},
	{ch: "G", col: 21, truth: 0.020, half: 0.004},
	{ch: "B", col: 21, truth: -0.016, half: 0.004},
	{ch: "R", col: 24, truth: 0.022, half: 0.005},
	{ch: "G", col: 24, truth: -0.014, half: 0.004},
	{ch: "B", col: 24, truth: 0.018, half: 0.004},
	{ch: "R", col: 27, truth: -0.018, half: 0.004},
	{ch: "G", col: 27, truth: 0.014, half: 0.004},
	{ch: "B", col: 27, truth: -0.012, half: 0.004},
	{ch: "R", col: 30, truth: 0.010, half: 0.004},
	{ch: "G", col: 30, truth: -0.016, half: 0.004},
	{ch: "B", col: 30, truth: 0.012, half: 0.004},
	{ch: "R", col: 33, truth: -0.018, half: 0.005},
	{ch: "G", col: 33, truth: 0.014, half: 0.004},
	{ch: "B", col: 33, truth: -0.012, half: 0.004},
	{ch: "R", col: 36, truth: 0.012, half: 0.004},
	{ch: "G", col: 36, truth: -0.014, half: 0.005},
	{ch: "B", col: 36, truth: 0.010, half: 0.004},
	{ch: "R", col: 39, truth: -0.010, half: 0.004},
	{ch: "G", col: 39, truth: 0.012, half: 0.004},
	{ch: "B", col: 39, truth: -0.014, half: 0.004},
	{ch: "R", col: 42, truth: 0.016, half: 0.004},
	{ch: "G", col: 42, truth: -0.010, half: 0.004},
	{ch: "B", col: 42, truth: 0.012, half: 0.004},
}

// 关键情景坐标（导出供检查与报告复用）。
const (
	// FixtureLineX 负片窄竖线的胶片列：首张 S0 平移 0 时与 col12 条纹重合。
	FixtureLineX = 12
	// FixtureBottomX/Y 只剩触底读数的那一处（所在列均无实测先验，但经
	// 其他行/扫描与锚定列交叉相连，区间仍被真实证据收窄为单侧范围）。
	FixtureBottomX = 2
	FixtureBottomY = 12
	// FixtureHighX/Y 顺带覆盖触顶单侧约束的位置。
	FixtureHighX = 34
	FixtureHighY = 21
	// FixtureRecheckX0/Y0 原片复核孤岛的起始格。
	FixtureRecheckX0 = 50
	FixtureRecheckY0 = 24
	RecheckSize      = 4
)

// 旧常量名保留为内部别名。
const (
	lineX       = FixtureLineX
	bottomX     = FixtureBottomX
	bottomY     = FixtureBottomY
	highX       = FixtureHighX
	highY       = FixtureHighY
	recheckX0   = FixtureRecheckX0
	recheckY0   = FixtureRecheckY0
	recheckSize = RecheckSize
)

// clipError 是触限读数的误差半宽：触限只给单侧约束，误差档略宽。
const clipError = 0.01

// Sample 构造确定性演示工单及其真值。
func Sample() (WorkOrder, Truth) {
	wo := WorkOrder{
		ID:         sampleID,
		Title:      "竖条纹与负片窄线重扫分离工单（含触底点与复核孤岛）",
		Precision:  precisionDemo,
		Channels:   []string{"R", "G", "B"},
		DisplayMin: -3,
		DisplayMax: 3,
		Scene:      Rect{X: 2, Y: 8, Width: 33, Height: 14},
	}
	truth := Truth{T: map[string]map[cellKey]float64{}, B: map[string]map[int]float64{}}
	for _, ch := range wo.Channels {
		truth.T[ch] = map[cellKey]float64{}
		truth.B[ch] = map[int]float64{}
	}

	scans := []Scan{
		{ID: "S0", ShiftX: 0, Width: 72, Black: 1024, White: 64512, Note: "首张：窄线与 col12 条纹重合"},
		{ID: "S1", ShiftX: 4, Width: 72, Black: 1024, White: 64512, Note: "右移 4 整像素"},
		{ID: "S2", ShiftX: 9, Width: 72, Black: 1024, White: 64512, Note: "右移 9 整像素"},
		{ID: "RC1", ShiftX: 8, Width: 72, Black: 1024, White: 64512, Note: "原片复核第一遍"},
		{ID: "RC2", ShiftX: 9, Width: 72, Black: 1024, White: 64512, Note: "原片复核第二遍（列与第一遍互有重叠）"},
	}
	wo.Scans = scans
	scanByID := map[string]Scan{}
	for _, s := range scans {
		scanByID[s.ID] = s
	}

	for _, d := range devSpecs {
		wo.ColumnDev = append(wo.ColumnDev, ColumnDev{
			Channel: d.ch, Column: d.col,
			Low: d.truth - d.half, High: d.truth + d.half,
			Source: "扫描头单列各色偏差单独实测",
		})
		truth.B[d.ch][d.col] = d.truth
	}

	rid := 0
	errFor := func() float64 {
		// 确定性的工单误差档：0.002/0.0025/0.003。
		return []float64{0.002, 0.0025, 0.003}[rid%3]
	}
	add := func(scanID, ch string, col, fx, fy int, tTrue float64, status, role, step string) {
		s := scanByID[scanID]
		b := biasTruth(ch, col)
		truth.B[ch][col] = b
		truth.T[ch][cellKey{fx, fy}] = tTrue
		q := tTrue + b
		code := int(math.Round(float64(s.Black) + q*float64(s.White-s.Black)))
		if code < 0 {
			code = 0
		}
		if code > 65535 {
			code = 65535
		}
		r := Reading{
			ID:   fmt.Sprintf("R%05d", rid),
			Scan: scanID, Channel: ch, ScanCol: col,
			Film: Cell{X: fx, Y: fy},
			Code: code, Error: errFor(), Status: status, Role: role, Step: step,
		}
		if status == StatusLow || status == StatusHigh {
			// 触限读数只约束一侧，误差档按工单的触限读数误差处理。
			r.Error = clipError
		}
		switch status {
		case StatusLow:
			r.Code = s.Black
		case StatusHigh:
			r.Code = s.White
		case StatusRejected:
			r.Code = code
			r.Reason = "工单剔除：坏点/尘埃/离群"
		}
		wo.Readings = append(wo.Readings, r)
		rid++
	}

	// 被剔除的坏点槽位（扫描, 通道, 胶片 x, y）——这些读数不进入约束图。
	rejected := map[string]bool{
		"S2|R|2|1":   true, // 片基
		"S0|R|5|0":   true, // 阶梯 A
		"S1|G|14|1":  true, // 阶梯 C
		"S2|B|24|2":  true, // 留验阶 F
		"S1|R|20|15": true,
		"S2|G|8|10":  true,
	}
	isRejected := func(scan, ch string, fx, fy int) bool {
		return rejected[fmt.Sprintf("%s|%s|%d|%d", scan, ch, fx, fy)]
	}

	// 1) 片基：x 1..3，y 0..2，透过率即各通道片基真值。
	for x := 1; x <= 3; x++ {
		for y := 0; y <= 2; y++ {
			wo.Base = append(wo.Base, Cell{X: x, Y: y})
			for _, scanID := range []string{"S0", "S1", "S2"} {
				d := scanByID[scanID].ShiftX
				for _, ch := range wo.Channels {
					if isRejected(scanID, ch, x, y) {
						add(scanID, ch, x+d, x, y, truthBase[ch], StatusRejected, RoleBase, "")
					} else {
						add(scanID, ch, x+d, x, y, truthBase[ch], StatusOK, RoleBase, "")
					}
				}
			}
		}
	}

	// 2) 阶梯：A..E 拟合，F 留验；每阶 2 列 × 3 行。
	steps := []StepSpec{
		{Label: "A", Stops: -3, Cells: rectCells(5, 0, 2, 3)},
		{Label: "B", Stops: -1.5, Cells: rectCells(8, 0, 2, 3)},
		{Label: "C", Stops: 0, Cells: rectCells(14, 0, 2, 3)},
		{Label: "D", Stops: 1.5, Cells: rectCells(17, 0, 2, 3)},
		{Label: "E", Stops: 3, Cells: rectCells(20, 0, 2, 3)},
		{Label: "F", Stops: 0.7, Holdout: true, Cells: rectCells(23, 0, 2, 3)},
	}
	wo.Steps = steps
	for _, st := range steps {
		for _, c := range st.Cells {
			for _, scanID := range []string{"S0", "S1", "S2"} {
				d := scanByID[scanID].ShiftX
				for _, ch := range wo.Channels {
					t := filmTransmission(ch, st.Stops)
					if isRejected(scanID, ch, c.X, c.Y) {
						add(scanID, ch, c.X+d, c.X, c.Y, t, StatusRejected, RoleStep, st.Label)
					} else {
						add(scanID, ch, c.X+d, c.X, c.Y, t, StatusOK, RoleStep, st.Label)
					}
				}
			}
		}
	}

	// 3) 场景：33×14 网格，曝光剖面沿用原样例；植入窄线、触底点、触顶点。
	for y := wo.Scene.Y; y < wo.Scene.Y+wo.Scene.Height; y++ {
		for x := wo.Scene.X; x < wo.Scene.X+wo.Scene.Width; x++ {
			u := float64(x-wo.Scene.X) / float64(wo.Scene.Width-1)
			v := float64(y-wo.Scene.Y) / float64(wo.Scene.Height-1)
			level := -2 + 4*u + 0.5*math.Sin(8*u+6*v)
			for _, scanID := range []string{"S0", "S1", "S2"} {
				d := scanByID[scanID].ShiftX
				for _, ch := range wo.Channels {
					col := x + d
					switch {
					case x == bottomX && y == bottomY:
						// 只剩触底读数：三次重扫该格在各通道均触下限，只给单侧约束。
						add(scanID, ch, col, x, y, 0, StatusLow, RoleScene, "")
					case x == highX && y == highY:
						add(scanID, ch, col, x, y, 1, StatusHigh, RoleScene, "")
					case x == lineX:
						// 真实窄竖线：高密度（低透过率），首张 col=12 与条纹重合。
						add(scanID, ch, col, x, y, filmTransmission(ch, 3.3), StatusOK, RoleScene, "")
					case isRejected(scanID, ch, x, y):
						add(scanID, ch, col, x, y, filmTransmission(ch, level), StatusRejected, RoleScene, "")
					default:
						add(scanID, ch, col, x, y, filmTransmission(ch, level), StatusOK, RoleScene, "")
					}
				}
			}
		}
	}

	// 4) 原片复核组：同一批胶片格在 RC1/RC2 两遍重叠测量，所用列 58..65
	//    既不在实测偏差列集合中，也不与主扫描采样列相交 → 约束图孤岛。
	for ix := 0; ix < recheckSize; ix++ {
		for iy := 0; iy < recheckSize; iy++ {
			x, y := recheckX0+ix, recheckY0+iy
			wo.Recheck = append(wo.Recheck, Cell{X: x, Y: y})
			for _, scanID := range []string{"RC1", "RC2"} {
				d := scanByID[scanID].ShiftX
				for ci, ch := range wo.Channels {
					t := 0.30 + 0.08*math.Sin(float64(x*3+y)*0.7+float64(ci)*1.3)
					add(scanID, ch, x+d, x, y, t, StatusOK, RoleRecheck, "")
				}
			}
		}
	}

	return wo, truth
}

// SampleWorkOrder 返回演示工单（不含真值），供 HTTP 样例端点使用。
func SampleWorkOrder() WorkOrder {
	wo, _ := Sample()
	return wo
}

func rectCells(x, y, w, h int) []Cell {
	var out []Cell
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			out = append(out, Cell{X: xx, Y: yy})
		}
	}
	return out
}

// ConflictWorkOrder 构造一组数学上无法共同满足的证据：同一胶片格在两次扫描
// 中分别落在两个有实测偏差范围的列上，两组区间推出的 T 互不相交。
func ConflictWorkOrder() WorkOrder {
	return WorkOrder{
		ID:         "solo-conflict-demo",
		Title:      "冲突证据组（两份读数与实测列偏差无法共同满足）",
		Precision:  0.01,
		Channels:   []string{"R"},
		DisplayMin: -3,
		DisplayMax: 3,
		Scene:      Rect{X: 10, Y: 0, Width: 1, Height: 1},
		Scans: []Scan{
			{ID: "CF0", ShiftX: 0, Width: 32, Black: 1024, White: 64512},
			{ID: "CF1", ShiftX: 10, Width: 32, Black: 1024, White: 64512},
		},
		ColumnDev: []ColumnDev{
			{Channel: "R", Column: 10, Low: 0, High: 0.02, Source: "扫描头单列实测"},
			{Channel: "R", Column: 20, Low: 0, High: 0.02, Source: "扫描头单列实测"},
		},
		Base:  []Cell{{X: 10, Y: 0}},
		Steps: nil,
		Readings: []Reading{
			{
				ID: "cf-r1", Scan: "CF0", Channel: "R", ScanCol: 10, Film: Cell{X: 10, Y: 0},
				Code: 32768, Error: 0.002, Status: StatusOK, Role: RoleScene,
			},
			{
				ID: "cf-r2", Scan: "CF1", Channel: "R", ScanCol: 20, Film: Cell{X: 10, Y: 0},
				Code: 36577, Error: 0.002, Status: StatusOK, Role: RoleScene,
			},
		},
	}
}
