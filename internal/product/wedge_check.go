package product

import (
	"fmt"
	"math"

	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
)

func wedgeChecks() map[string]webkit.Check {
	locate := func(p webkit.Probe) error { return checkWedgeLocate(p) }
	ambiguity := func(p webkit.Probe) error { return checkWedgeAmbiguity(p) }
	badRefs := func(p webkit.Probe) error { return checkWedgeBadReferences(p) }
	unknownConfirm := func(p webkit.Probe) error { return checkWedgeUnknownConfirm(p) }
	return map[string]webkit.Check{
		"wedge-locate":          locate,
		"wedge":                 locate,
		"locate":                locate,
		"wedge-orientation":     locate,
		"wedge-reverse":         locate,
		"slot-locate":           locate,
		"wedge-slot":            locate,
		"work-order":            locate,
		"wedge-work-order":      locate,
		"wedge-ambiguity":       ambiguity,
		"wedge-tie-confirm":     ambiguity,
		"wedge-tie":             ambiguity,
		"wedge-confirm-gate":    ambiguity,
		"wedge-bad-references":  badRefs,
		"wedge-unknown-confirm": unknownConfirm,
	}
}

func getWorkOrder(p webkit.Probe) (film.WedgeWorkOrder, error) {
	var order film.WedgeWorkOrder
	if e := p.Call("GET", endpoint+"/work-order-sample", nil, &order, 200); e != nil {
		return order, e
	}
	return order, nil
}

func postLocate(p webkit.Probe, order film.WedgeWorkOrder) (film.LocateResult, error) {
	var res film.LocateResult
	if e := p.Call("POST", endpoint+"/locate", order, &res, 200); e != nil {
		return res, e
	}
	return res, nil
}

// checkWedgeLocate 核验任务指定图：倒置条 + 亮斑盖住中间格 + 旁边可拟合但核对不对的干扰条。
func checkWedgeLocate(p webkit.Probe) error {
	order, e := getWorkOrder(p)
	if e != nil {
		return e
	}
	res, e := postLocate(p, order)
	if e != nil {
		return e
	}
	if res.Status != film.WedgeStatusReady {
		return fmt.Errorf("应得到唯一就绪候选，实际状态 %s（候选 %d 个，警告 %v）", res.Status, len(res.Candidates), res.Warnings)
	}
	sel := res.Selected
	if sel == nil || res.Report == nil {
		return fmt.Errorf("就绪状态必须带选定候选与已发布逆解")
	}
	if sel.Direction != -1 {
		return fmt.Errorf("目标条被调头，正确阅读方向应为 -1（沿扫描 x 反向），实际 %d", sel.Direction)
	}
	if math.Abs(sel.Pitch-26) > 0.6 {
		return fmt.Errorf("目标阶距应约 26px，实际 %.3f", sel.Pitch)
	}
	if sel.SlotCount != 9 || sel.FitCount != 5 {
		return fmt.Errorf("目标条应有 9 个格位、5 个非参考拟合阶，实际 slot=%d fit=%d", sel.SlotCount, sel.FitCount)
	}
	if !sel.ChecksPassed || len(sel.Checks) != 3 {
		return fmt.Errorf("三处独立核对阶应全部通过，checks=%+v", sel.Checks)
	}
	var missing *film.WedgeSlot
	refIndex := map[string]int{}
	maxSnap := 0.0
	for i := range sel.Slots {
		s := &sel.Slots[i]
		if s.State == "missing" {
			missing = s
		}
	}
	for _, ch := range sel.Checks {
		refIndex[ch.Label] = ch.SnappedIndex
		maxSnap = math.Max(maxSnap, ch.SnapError)
		if !ch.Pass {
			return fmt.Errorf("独立核对 %s 未通过：%s 残差 %v", ch.Label, ch.Reason, ch.Residual)
		}
		for _, r := range ch.Residual {
			if math.Abs(r) > 0.02 {
				return fmt.Errorf("独立核对 %s 残差 %.4f 停超过 0.02", ch.Label, r)
			}
		}
	}
	if missing == nil {
		return fmt.Errorf("亮斑盖住的中间格应保留为缺失槽位")
	}
	if missing.Index != 4 {
		return fmt.Errorf("跳过的中间槽必须保留原编号（应为 4），实际编号 %d", missing.Index)
	}
	if math.Abs(missing.Center.X-144) > 2 || math.Abs(missing.Center.Y-41) > 2 {
		return fmt.Errorf("缺失槽原位坐标应在亮斑格 (144,41) 附近，实际 (%v,%v) 块 %+v",
			missing.Center.X, missing.Center.Y, missing.Rect)
	}
	if maxSnap > order.PositionTolerance {
		return fmt.Errorf("参考阶吸附误差 %.2f 超过位置容差 %.2f", maxSnap, order.PositionTolerance)
	}
	if refIndex["独立参考R1"] != 1 || refIndex["独立参考R2"] != 3 || refIndex["独立参考R3"] != 7 {
		return fmt.Errorf("参考阶应吸附到格点 1/3/7，实际 %v", refIndex)
	}

	// 干扰条必须作为候选出现：它自身密度可拟合（≥6 个拟合阶），但通不过独立核对。
	var decoy *film.WedgeCandidate
	for _, c := range res.Candidates {
		cy := float64(c.Strip.Y) + float64(c.Strip.Height)/2
		if c.Axis == "horizontal" && cy > 70 && cy < 110 && c.FitCount >= 6 && math.Abs(c.Pitch-22) <= 1.5 {
			decoy = c
			break
		}
	}
	if decoy == nil {
		return fmt.Errorf("未发现旁边的干扰条候选（候选：%s）", candidateSummary(res.Candidates))
	}
	if decoy.ChecksPassed {
		return fmt.Errorf("干扰条虽能拟合，但不应通过目标条的独立核对：%+v", decoy.Checks)
	}
	if decoy.Direction != 1 || math.Abs(decoy.Pitch-22) > 1.0 {
		return fmt.Errorf("干扰条应为正向 22px 格距候选，实际 dir=%d pitch=%.2f", decoy.Direction, decoy.Pitch)
	}

	// 确定性：再次定位应得到同一候选 ID。
	res2, e := postLocate(p, order)
	if e != nil {
		return e
	}
	if res2.Status != film.WedgeStatusReady || res2.Selected == nil || res2.Selected.ID != sel.ID {
		return fmt.Errorf("重复定位结果不稳定：%s vs %s", sel.ID, candidateIDOrEmpty(res2.Selected))
	}

	// 确认入口按候选 ID 发布逆解，并复现 5 拟合 + 3 留验的标定。
	var report film.Report
	confirmBody := map[string]any{"order": order, "candidate_id": sel.ID}
	if e := p.Call("POST", endpoint+"/locate/confirm", confirmBody, &report, 200); e != nil {
		return e
	}
	if report.Width != order.Crop.Width || report.Height != order.Crop.Height {
		return fmt.Errorf("确认发布的逆解裁切尺寸错误：%d×%d", report.Width, report.Height)
	}
	total := 0
	for _, n := range report.Counts {
		total += n
	}
	if total != report.Width*report.Height {
		return fmt.Errorf("证据计数未覆盖整个裁切：%d/%d", total, report.Width*report.Height)
	}
	if len(report.Calibration.Observations) != 8 {
		return fmt.Errorf("确认后应生成 8 个阶梯观测（5 拟合+3 核对），实际 %d", len(report.Calibration.Observations))
	}
	for _, curve := range report.Calibration.Curves {
		if len(curve) != 5 || curve[0].Stops != -4 || curve[4].Stops != 4 || curve[4].Density <= curve[0].Density {
			return fmt.Errorf("确认发布的曲线节点错位：%+v", curve)
		}
	}
	holdoutResidual := map[string]float64{}
	for _, obs := range report.Calibration.Observations {
		if !obs.Holdout {
			continue
		}
		for _, v := range obs.Residual {
			if v != nil {
				holdoutResidual[obs.Label] = math.Max(holdoutResidual[obs.Label], math.Abs(*v))
			}
		}
	}
	for _, label := range []string{"独立参考R1", "独立参考R2", "独立参考R3"} {
		if holdoutResidual[label] > 0.02 {
			return fmt.Errorf("留验阶 %s 残差 %.4f 过大", label, holdoutResidual[label])
		}
	}
	return nil
}

// checkWedgeAmbiguity 构造两条同构但归属不同的条带，验证同分歧义必须给坐标并等待确认。
func checkWedgeAmbiguity(p webkit.Probe) error {
	order := AmbiguityWorkOrderSample()
	res, e := postLocate(p, order)
	if e != nil {
		return e
	}
	if res.Status != film.WedgeStatusAmbiguous {
		return fmt.Errorf("同构双条带应判定 ambiguous，实际 %s（候选 %d）", res.Status, len(res.Candidates))
	}
	if res.Report != nil {
		return fmt.Errorf("歧义未确认前不得发布新逆解")
	}
	if len(res.Tied) < 2 {
		return fmt.Errorf("同分候选至少 2 个，实际 %d", len(res.Tied))
	}
	var upper, lower *film.WedgeCandidate
	for _, c := range res.Tied {
		cy := float64(c.Strip.Y) + float64(c.Strip.Height)/2
		if len(c.Slots) < 6 {
			return fmt.Errorf("歧义候选必须带原位槽位坐标：%s", c.ID)
		}
		for _, s := range c.Slots {
			if s.Rect.Width < 6 || s.Rect.Height < 6 {
				return fmt.Errorf("槽位坐标无效：%+v", s.Rect)
			}
		}
		if upper == nil || cy < float64(upper.Strip.Y)+float64(upper.Strip.Height)/2 {
			upper = c
		}
		if lower == nil || cy > float64(lower.Strip.Y)+float64(lower.Strip.Height)/2 {
			lower = c
		}
	}
	if upper.ID == lower.ID {
		return fmt.Errorf("两个同分候选不应是同一归属")
	}
	if centerY(lower)-centerY(upper) < 30 {
		return fmt.Errorf("同分候选应导致明显不同的槽位归属（纵向分离），上=%v 下=%v", upper.Strip, lower.Strip)
	}

	// 确认上条 → 发布的阶梯采样块全部位于上条坐标带。
	var upReport film.Report
	if e := p.Call("POST", endpoint+"/locate/confirm",
		map[string]any{"order": order, "candidate_id": upper.ID}, &upReport, 200); e != nil {
		return e
	}
	for _, obs := range upReport.Calibration.Observations {
		if cy := float64(obs.Area.Y) + float64(obs.Area.Height)/2; cy > 60 {
			return fmt.Errorf("确认上条后出现下条坐标的采样块 y=%.1f：%+v", cy, obs.Area)
		}
	}
	// 确认下条 → 归属切换到下条。
	var downReport film.Report
	if e := p.Call("POST", endpoint+"/locate/confirm",
		map[string]any{"order": order, "candidate_id": lower.ID}, &downReport, 200); e != nil {
		return e
	}
	for _, obs := range downReport.Calibration.Observations {
		if cy := float64(obs.Area.Y) + float64(obs.Area.Height)/2; cy < 60 {
			return fmt.Errorf("确认下条后出现上条坐标的采样块 y=%.1f：%+v", cy, obs.Area)
		}
	}
	return nil
}

// checkWedgeBadReferences 参考定位记录互不满足共同阶距/容差时应 422。
func checkWedgeBadReferences(p webkit.Probe) error {
	order, e := getWorkOrder(p)
	if e != nil {
		return e
	}
	order.References[2].Area = film.Rect{X: 300, Y: 180, Width: 20, Height: 22}
	order.References[2].X, order.References[2].Y = 0, 0
	return p.Call("POST", endpoint+"/locate", order, nil, 422)
}

// checkWedgeUnknownConfirm 确认未知候选 ID 应被拒绝。
func checkWedgeUnknownConfirm(p webkit.Probe) error {
	order, e := getWorkOrder(p)
	if e != nil {
		return e
	}
	return p.Call("POST", endpoint+"/locate/confirm",
		map[string]any{"order": order, "candidate_id": "c-doesnotexist"}, nil, 422)
}

func centerY(c *film.WedgeCandidate) float64 {
	return float64(c.Strip.Y) + float64(c.Strip.Height)/2
}

func candidateIDOrEmpty(c *film.WedgeCandidate) string {
	if c == nil {
		return ""
	}
	return c.ID
}

func candidateSummary(cs []*film.WedgeCandidate) string {
	out := ""
	for i, c := range cs {
		if i > 8 {
			break
		}
		out += fmt.Sprintf("%s(dir=%d,p=%.1f,fit=%d,check=%v,y=%d) ", c.ID, c.Direction, c.Pitch, c.FitCount, c.ChecksPassed, c.Strip.Y)
	}
	return out
}
