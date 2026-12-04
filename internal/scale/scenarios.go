package scale

import (
	"fmt"
	"math"
	"strings"
)

// Deterministic measurement simulator shared by the fixtures. It mirrors the
// built-in workbench sample physics: 16-bit linear scan values from the same
// per-channel base coefficients and density slopes, with the same black/white
// code points. Fixture densities are therefore "measured" values produced by
// a fixed model rather than free-form numbers.
var (
	fixtureBase         = [3]float64{.82, .52, .33}
	fixtureK            = [3]float64{.16, .185, .21}
	fixtureBlack uint16 = 160
	fixtureWhite uint16 = 65160
)

func fixtureCode(x float64, c int) uint16 {
	v := float64(fixtureBlack) + 65000*fixtureBase[c]*math.Pow(10, -fixtureK[c]*(x+3.5))
	return uint16(math.Round(v))
}

// measuredDensity mimics patch-median density after 16-bit code rounding and
// base normalization, exactly as internal/film/density.go does.
func measuredDensity(x float64, c int) float64 {
	baseCode := math.Round(float64(fixtureBlack) + 65000*fixtureBase[c])
	code := fixtureCode(x, c)
	tBase := (baseCode - float64(fixtureBlack)) / float64(fixtureWhite-fixtureBlack)
	t := (float64(code) - float64(fixtureBlack)) / float64(fixtureWhite-fixtureBlack)
	return math.Log10(tBase / t)
}

func exactDensity(x float64, c int) float64 { return fixtureK[c] * (x + 3.5) }

func rawScene(name string, x float64) SceneReading {
	var raw [3]uint16
	for c := 0; c < 3; c++ {
		raw[c] = fixtureCode(x, c)
	}
	return SceneReading{Name: name, HasRaw: true, Raw: raw, Black: fixtureBlack, White: fixtureWhite, BaseTrans: fixtureBase}
}

// Primary is the normal commission: several interval-only steps, three
// holdouts, and scene readings covering verified interiors plus 尺外 and
// 触底/触顶 states.
func Primary() Commission {
	c := Commission{Title: "主工单：区间标签共同标尺与逐通道上下界", Order: OrderSpec{
		MinExposureGap: 0.4, MinDensityGap: 0.05,
		Tol: [3]float64{.10, .12, .14}, BoundWidthCap: 0.5,
	}}
	type stepDef struct {
		label         string
		lo, hi, truth float64
		hold          bool
	}
	defs := []stepDef{
		{"A", -3, -3, -3, false},
		{"B", -2.3, -1.7, -2, false},
		{"C", -1.3, -0.7, -1, false},
		{"D", -0.35, 0.35, 0, false},
		{"E", 0.7, 1.3, 1, false},
		{"F", 1.7, 2.3, 2, false},
		{"G", 3, 3, 3, false},
		{"H1", -0.6, 0.1, -0.25, true},
		{"H2", 0.9, 1.6, 1.25, true},
		{"H3", -2.9, -2.3, -2.6, true},
	}
	for _, d := range defs {
		var dens [3]float64
		for c := 0; c < 3; c++ {
			dens[c] = measuredDensity(d.truth, c)
		}
		c.Steps = append(c.Steps, Record{Label: d.label, Range: [2]float64{d.lo, d.hi}, Holdout: d.hold, Density: dens})
	}
	c.Scene = []SceneReading{
		rawScene("S_mid_0.35", 0.35),
		rawScene("S_low_out_-3.6", -3.6),
		rawScene("S_high_out_3.7", 3.7),
		{
			Name: "S_clip_mixed", HasRaw: true,
			Raw:   [3]uint16{fixtureBlack, fixtureWhite, fixtureCode(0.2, 2)},
			Black: fixtureBlack, White: fixtureWhite, BaseTrans: fixtureBase,
		},
	}
	return c
}

// AcceptCommonLabel is acceptance measurement 1: each channel can pick labels
// that fit its own density order, but the three required orders have no
// common assignment. The minimal contradictory group is the swapped pair B,C.
func AcceptCommonLabel() Commission {
	c := Commission{Title: "收货测量一：三通道各自可拟合、共同标签无解", Order: OrderSpec{
		MinExposureGap: 0.4, MinDensityGap: 0.05,
		Tol: [3]float64{.10, .12, .14}, BoundWidthCap: 0.5,
	}}
	// Densities are hand-set measured values (same scale as the physics
	// model). R and B order A<B<C<D<E; Green's measured order is A<C<B<D<E.
	rows := []struct {
		label  string
		lo, hi float64
		d      [3]float64
	}{
		{"A", -2.3, -1.7, [3]float64{0.2400, 0.2775, 0.3150}},
		{"B", -1.2, 0.6, [3]float64{0.4320, 0.6845, 0.5670}},
		{"C", -0.2, 1.0, [3]float64{0.6240, 0.5920, 0.8190}},
		{"D", 1.0, 2.2, [3]float64{0.8160, 0.9435, 1.0710}},
		{"E", 2.4, 3.2, [3]float64{1.0080, 1.1655, 1.3230}},
	}
	for _, r := range rows {
		c.Steps = append(c.Steps, Record{Label: r.label, Range: [2]float64{r.lo, r.hi}, Density: r.d})
	}
	return c
}

// AcceptHoldoutRange is acceptance measurement 2: fit-only explanations
// give a wide unverified envelope for S_range; the two holdouts pin the
// C-D segment and shrink the same channel bounds inside the work-order cap.
func AcceptHoldoutRange() Commission {
	c := Commission{Title: "收货测量二：留出约束前后可信范围改变", Order: OrderSpec{
		MinExposureGap: 0.4, MinDensityGap: 0.05,
		Tol: [3]float64{.08, .10, .12}, BoundWidthCap: 0.6,
	}}
	anchors := []float64{-2.5, -1.5, -0.5, 0.5, 1.5, 2.5}
	lows := []float64{-3.1, -2.1, -1.1, -0.1, 0.9, 1.9}
	highs := []float64{-1.9, -0.9, 0.1, 1.1, 2.1, 3.1}
	labels := []string{"A", "B", "C", "D", "E", "F"}
	for i, x := range anchors {
		var dens [3]float64
		for cch := 0; cch < 3; cch++ {
			dens[cch] = exactDensity(x, cch)
		}
		c.Steps = append(c.Steps, Record{Label: labels[i], Range: [2]float64{lows[i], highs[i]}, Density: dens})
	}
	hold := []struct {
		label     string
		lo, hi, x float64
	}{
		{"H1", -0.15, 0.15, 0.0}, // midpoint of C(-0.5) and D(0.5)
		{"H2", 1.85, 2.15, 2.0},  // midpoint of E(1.5) and F(2.5)
	}
	for _, h := range hold {
		var dens [3]float64
		for cch := 0; cch < 3; cch++ {
			dens[cch] = exactDensity(h.x, cch)
		}
		c.Steps = append(c.Steps, Record{Label: h.label, Range: [2]float64{h.lo, h.hi}, Holdout: true, Density: dens})
	}
	var rangeDens [3]float64
	for cch := 0; cch < 3; cch++ {
		rangeDens[cch] = exactDensity(0.0, cch) // same density as H1: C-D midpoint
	}
	c.Scene = []SceneReading{{Name: "S_range_CD_mid", Density: rangeDens}}
	return c
}

// HoldoutConflict is the extra branch fixture: fit steps are mutually
// consistent and every holdout is individually satisfiable, but the two
// holdouts measure the A-B midpoint density while carrying mutually
// exclusive nominal exposure bands, so no scale passes all holdouts and the
// minimal contradictory group is {A,B,H1,H2}, tagged holdout-stage.
func HoldoutConflict() Commission {
	c := Commission{Title: "分支测量：没有标尺能通过留出（留出阶矛盾）", Order: OrderSpec{
		MinExposureGap: 0.4, MinDensityGap: 0.05,
		Tol: [3]float64{.08, .10, .12}, BoundWidthCap: 0.6,
	}}
	anchors := []float64{-2.5, -1.5, -0.5, 0.5, 1.5, 2.5}
	// A,B intervals are widened so the A-B knot mean can individually reach
	// either holdout band; the two bands remain disjoint.
	lows := []float64{-3.3, -2.3, -1.1, -0.1, 0.9, 1.9}
	highs := []float64{-1.7, -0.7, 0.1, 1.1, 2.1, 3.1}
	labels := []string{"A", "B", "C", "D", "E", "F"}
	for i, x := range anchors {
		var dens [3]float64
		for cch := 0; cch < 3; cch++ {
			dens[cch] = exactDensity(x, cch)
		}
		c.Steps = append(c.Steps, Record{Label: labels[i], Range: [2]float64{lows[i], highs[i]}, Density: dens})
	}
	// Both holdouts measure the A-B midpoint density (true position -2.0) but
	// carry disjoint nominal intervals around -1.3 and -2.7 stops.
	for _, h := range []struct {
		label  string
		lo, hi float64
	}{
		{"H1", -1.55, -1.05},
		{"H2", -2.95, -2.45},
	} {
		var dens [3]float64
		for cch := 0; cch < 3; cch++ {
			dens[cch] = exactDensity(-2.0, cch)
		}
		c.Steps = append(c.Steps, Record{Label: h.label, Range: [2]float64{h.lo, h.hi}, Holdout: true, Density: dens})
	}
	return c
}

// CheckLine is one acceptance assertion result.
type CheckLine struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// AcceptanceReport collects the four scenario analyses and the acceptance
// assertions corresponding to the two requested delivery measurements plus
// the state/contradiction branches.
type AcceptanceReport struct {
	Results []*Result   `json:"results"`
	Checks  []CheckLine `json:"checks"`
	OK      bool        `json:"ok"`
}

func scenarioByTitle(rep *AcceptanceReport, key string) *Result {
	for _, r := range rep.Results {
		if strings.Contains(r.Title, key) {
			return r
		}
	}
	return nil
}

// Acceptance runs all deterministic measurements and verifies the delivery
// claims. It returns the full report and an error if any assertion fails.
func Acceptance() (*AcceptanceReport, error) {
	comms := []Commission{Primary(), AcceptCommonLabel(), AcceptHoldoutRange(), HoldoutConflict()}
	rep := &AcceptanceReport{OK: true}
	for _, cm := range comms {
		rep.Results = append(rep.Results, Analyze(cm))
	}
	add := func(name string, ok bool, detail string) {
		rep.Checks = append(rep.Checks, CheckLine{Name: name, OK: ok, Detail: detail})
		if !ok {
			rep.OK = false
		}
	}

	primary := rep.Results[0]
	add("主工单可定标且全部留出通过", primary.Stage == StageOK, primary.Reason)
	if primary.Stage == StageOK {
		allTol := true
		for _, w := range primary.HoldoutChecks {
			for c := 0; c < 3; c++ {
				if !w.WithinTol[c] {
					allTol = false
				}
			}
		}
		add("主工单每个留出阶存在共同曝光值且三通道在允差内", allTol,
			fmt.Sprintf("留出见证 %d 组，最小裕度 %.4f 停", len(primary.HoldoutChecks), minMargin(primary.HoldoutChecks)))
		stateSet := map[State]bool{}
		for _, sb := range primary.SceneBounds {
			for c := 0; c < 3; c++ {
				for _, st := range sb.After[c].States {
					stateSet[st] = true
				}
			}
		}
		for _, st := range []State{StateSupported, StateOutsideLow, StateOutsideHigh, StateScanBlack, StateScanWhite} {
			add("主工单场景状态可区分:"+string(st), stateSet[st], "证据图状态枚举覆盖")
		}
	}

	m1 := rep.Results[1]
	add("收货一判定为拟合阶矛盾", m1.Stage == StageFit, m1.Reason)
	if m1.MUS != nil {
		labels := musLabels(m1.MUS)
		add("收货一最小矛盾组恰为互换的 B,C", strings.Join(labels, ",") == "B,C",
			fmt.Sprintf("MUS=%s，阶段=%s；移除检查 %d 条", strings.Join(labels, ","), m1.MUS.Stage, len(m1.MUS.RemovalChecks)))
		property := true
		for _, rc := range m1.MUS.RemovalChecks {
			if rc.Stage == StageFit || rc.Stage == StageHoldout {
				property = false
			}
		}
		add("收货一去掉任一记录后矛盾消解", property, "每条移除检查的剩余阶段均非矛盾")
	} else {
		add("收货一给出最小矛盾组", false, "未找到 MUS")
	}
	soloOK := len(m1.Solo) == 3 && m1.Solo[0].Feasible && m1.Solo[1].Feasible && m1.Solo[2].Feasible
	add("收货一三通道各自挑标签均可拟合", soloOK,
		fmt.Sprintf("R 序=%s；G 序=%s；B 序=%s",
			strings.Join(m1.Solo[0].OrderLabels, ">"),
			strings.Join(m1.Solo[1].OrderLabels, ">"),
			strings.Join(m1.Solo[2].OrderLabels, ">")))
	if soloOK {
		add("收货一绿色通道的可选顺序确实与红/蓝不同",
			strings.Join(m1.Solo[1].OrderLabels, "") != strings.Join(m1.Solo[0].OrderLabels, "") &&
				strings.Join(m1.Solo[1].OrderLabels, "") != strings.Join(m1.Solo[2].OrderLabels, ""),
			"绿通道密度序为 A>C>B>D>E，红/蓝为 A>B>C>D>E")
	}

	m2 := rep.Results[2]
	add("收货二留出后存在通过的共同标尺", m2.Stage == StageOK, m2.Reason)
	if m2.Stage == StageOK {
		sb := findBound(m2, "S_range_CD_mid")
		if sb == nil {
			add("收货二指定场景 S_range", false, "缺少场景界")
		} else {
			cap := comms[2].Order.BoundWidthCap
			beforeWide := true
			afterNarrow := true
			changed := true
			detail := []string{}
			for c := 0; c < 3; c++ {
				b, a := sb.Before[c], sb.After[c]
				if b.Width <= cap+analysisEps || b.Verified {
					beforeWide = false
				}
				if a.Width > cap+analysisEps || !a.Verified {
					afterNarrow = false
				}
				if math.Abs(a.Lo-b.Lo) < 1e-9 && math.Abs(a.Hi-b.Hi) < 1e-9 {
					changed = false
				}
				detail = append(detail, fmt.Sprintf("ch%d 前[%.3f,%.3f]宽%.3f(%s) → 后[%.3f,%.3f]宽%.3f(%s)",
					c+1, b.Lo, b.Hi, b.Width, verifyLabel(b.Verified), a.Lo, a.Hi, a.Width, verifyLabel(a.Verified)))
			}
			add("收货二留出前区间宽过工单上限只展示未证实", beforeWide,
				fmt.Sprintf("上限 %.2f 停；%s", cap, strings.Join(detail, "；")))
			add("收货二留出约束后区间收窄到上限内并转为已证实", afterNarrow, strings.Join(detail, "；"))
			add("收货二留出前后可信范围确实改变", changed, "逐通道上下界均发生移动/收缩")
			add("收货二留出阶共同见证成立", minMargin(m2.HoldoutChecks) > -1e-6,
				fmt.Sprintf("最小允差裕度 %.4f 停", minMargin(m2.HoldoutChecks)))
		}
	}

	m3 := rep.Results[3]
	add("分支测量判定为没有标尺通过留出", m3.Stage == StageHoldout, m3.Reason)
	if m3.MUS != nil {
		labels := musLabels(m3.MUS)
		want := []string{"A", "B", "H1", "H2"}
		exact := len(labels) == len(want)
		if exact {
			for i := range want {
				if labels[i] != want[i] {
					exact = false
				}
			}
		}
		property := true
		for _, rc := range m3.MUS.RemovalChecks {
			if rc.Stage == StageFit || rc.Stage == StageHoldout {
				property = false
			}
		}
		add("分支测量 MUS 为 A,B,H1,H2 且标注留出阶段", m3.MUS.Stage == StageHoldout && exact,
			fmt.Sprintf("MUS=%s（期望 A,B,H1,H2）", strings.Join(labels, ",")))
		add("分支测量 MUS 去掉任一记录后矛盾消解", property,
			removalSummary(m3.MUS))
		// Each holdout must be individually satisfiable on the A-B segment:
		// the full failure is a joint conflict, not a single bad holdout.
		soloH1, _ := classifyCore(comms[3].Order, []Record{comms[3].Steps[0], comms[3].Steps[1], comms[3].Steps[6]})
		soloH2, _ := classifyCore(comms[3].Order, []Record{comms[3].Steps[0], comms[3].Steps[1], comms[3].Steps[7]})
		add("分支测量两个留出阶单独均可通过 A-B 标尺", soloH1 == StageOK && soloH2 == StageOK,
			fmt.Sprintf("H1 单独=%s；H2 单独=%s", soloH1, soloH2))
	} else {
		add("分支测量给出留出阶段 MUS", false, "未找到 MUS")
	}

	if !rep.OK {
		return rep, fmt.Errorf("scale acceptance: %d 项断言未通过", countFailed(rep.Checks))
	}
	return rep, nil
}

// AcceptanceCheck is the entry point for `workbench -check commission`.
func AcceptanceCheck() error {
	_, err := Acceptance()
	return err
}

func verifyLabel(verified bool) string {
	if verified {
		return "已证实"
	}
	return "未证实"
}

func minMargin(ws []HoldoutWitness) float64 {
	m := math.Inf(1)
	for _, w := range ws {
		m = math.Min(m, w.Margin)
	}
	if math.IsInf(m, 1) {
		return 0
	}
	return m
}

func musLabels(m *MUS) []string {
	out := make([]string, len(m.Records))
	for i, r := range m.Records {
		out[i] = r.Label
	}
	return out
}

func findBound(r *Result, name string) *SceneBound {
	for i := range r.SceneBounds {
		if r.SceneBounds[i].Name == name {
			return &r.SceneBounds[i]
		}
	}
	return nil
}

func removalSummary(m *MUS) string {
	parts := []string{}
	for _, rc := range m.RemovalChecks {
		parts = append(parts, fmt.Sprintf("去%s→%s", rc.Removed, rc.Stage))
	}
	return strings.Join(parts, "；")
}

func countFailed(cs []CheckLine) int {
	n := 0
	for _, c := range cs {
		if !c.OK {
			n++
		}
	}
	return n
}
