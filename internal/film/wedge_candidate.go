package film

import (
	"fmt"
	"image"
	"math"
)

type refSnap struct {
	ref        refPoint
	q          int
	snapErr    float64
	geo        bool
	area       Rect
	meas       Patch
	density    RGB
	measOK     bool
	measReason string
}

// buildCandidate 对一个格网在指定阅读方向上构造候选：
// 密度正向可分辨性闸门 → 参考阶格点锚定与停数映射 → 仅用拟合阶建曲线 → 独立核对验证。
// 密度闸门不通过时返回 nil（该方向不是此条带的合法阅读方向）。
func buildCandidate(o WedgeWorkOrder, img *image.NRGBA64, base Patch, lat *lattice, refs []refPoint, dir int) *WedgeCandidate {
	present := map[int]sampledSlot{}
	for _, s := range lat.samples {
		if s.ok {
			present[s.q] = s
		}
	}
	if len(present) < 3 {
		return nil
	}

	// 两个阅读方向：dir=+1 沿规范编号 q 增大方向；dir=-1 反向（调头条带）。
	walk := make([]int, 0, len(present))
	if dir == 1 {
		for q := 0; q < lat.count; q++ {
			if _, ok := present[q]; ok {
				walk = append(walk, q)
			}
		}
	} else {
		for q := lat.count - 1; q >= 0; q-- {
			if _, ok := present[q]; ok {
				walk = append(walk, q)
			}
		}
	}

	// 现有的可分辨正向密度：沿阅读方向相邻实际采样块在三个颜色上密度均单调递增，
	// 且间隔不小于既有 fit 使用的 0.003 OD 门槛。跨越缺失格的相邻存在块同样受检。
	margin := math.Inf(1)
	for i := 1; i < len(walk); i++ {
		a := present[walk[i-1]].density
		b := present[walk[i]].density
		for c := 0; c < 3; c++ {
			gap := b[c] - a[c]
			if gap < minDensityStep {
				return nil
			}
			if gap < margin {
				margin = gap
			}
		}
	}

	axisName := "horizontal"
	if !lat.axis.horizontal {
		axisName = "vertical"
	}

	// 参考阶定位记录 → 格点吸附。
	snaps := make([]refSnap, len(refs))
	qToSnap := map[int]int{}
	anchored := len(refs) > 0
	for i, r := range refs {
		t, q := lat.axis.project(r.x, r.y)
		qStar := int(math.Round((t - lat.first) / lat.pitch))
		alongErr := math.Abs(t - (lat.first + float64(qStar)*lat.pitch))
		perpErr := math.Abs(q - lat.axis.lineQ)
		sn := refSnap{ref: r, q: qStar, snapErr: math.Max(alongErr, perpErr)}
		if qStar < 0 || qStar >= lat.count || sn.snapErr > o.PositionTolerance {
			sn.geo = false
			anchored = false
		} else if _, dup := qToSnap[qStar]; dup {
			sn.geo = false
			anchored = false
		} else {
			sn.geo = true
			qToSnap[qStar] = i
		}
		if r.rec.Area.Width > 0 && r.rec.Area.Height > 0 {
			sn.area = r.rec.Area
		} else if qStar >= 0 && qStar < lat.count {
			sn.area = lat.samples[qStar].block
		}
		if sn.area.Width > 0 && sn.area.Height > 0 {
			reading, err := patch(img, sn.area, o.Black, o.White)
			if err != nil {
				sn.measOK = false
				sn.measReason = err.Error()
			} else {
				sn.measOK = true
				sn.meas = reading
				sn.density = densities(reading.Median, base.Median)
			}
		}
		snaps[i] = sn
	}
	if anchored {
		for _, sn := range snaps {
			if !sn.measOK {
				anchored = false
				break
			}
		}
	}

	// 槽位曝光停数归属：有参考锚定时由 (格点编号, 记录停数) 线性标定；
	// 否则按阅读方向的规范格位序与工单阶梯参数分配（缺失格保留序号，不重新编号）。
	stopAt := make([]float64, lat.count)
	mapErr := 0.0
	if anchored {
		xs := make([]float64, len(snaps))
		ys := make([]float64, len(snaps))
		for i, sn := range snaps {
			xs[i] = float64(sn.q)
			ys[i] = sn.ref.rec.Stops
		}
		a, b, e := leastSquaresLine(xs, ys)
		mapErr = e
		for q := range stopAt {
			stopAt[q] = a + b*float64(q)
		}
	} else {
		for q := 0; q < lat.count; q++ {
			ord := q
			if dir == -1 {
				ord = lat.count - 1 - q
			}
			stopAt[q] = o.LadderStart + o.LadderStep*float64(ord)
		}
	}

	c := &WedgeCandidate{
		Source:    lat.env.sourceName(),
		Strip:     lat.env.rect,
		Axis:      axisName,
		Direction: dir,
		Pitch:     lat.pitch,
		Origin:    lat.first,
		Tolerance: o.PositionTolerance,
		Slots:     make([]WedgeSlot, 0, lat.count),
		Missing:   []WedgeSlot{},
		Checks:    []WedgeCheck{},
		SlotCount: lat.count,
		madSum:    lat.madSum,
		margin:    margin,
		mapErr:    mapErr,
	}

	var steps []Step
	obs := make([]Observation, 0, lat.count)
	missingCount := 0
	for q := 0; q < lat.count; q++ {
		s := lat.samples[q]
		view := WedgeSlot{
			Index:  q,
			Rect:   s.block,
			Center: s.center,
			Stops:  stopAt[q],
		}
		if si, isRef := qToSnap[q]; isRef && anchored {
			sn := snaps[si]
			view.State = "reference"
			if sn.measOK {
				view.Density = sn.density
			} else if s.ok {
				view.Density = s.density
			}
			label := sn.ref.rec.Label
			obs = append(obs, Observation{
				Label: label, Area: sn.area, Stops: sn.ref.rec.Stops,
				Holdout: true, Density: sn.density,
			})
			steps = append(steps, Step{Label: label, Area: sn.area, Stops: sn.ref.rec.Stops, Holdout: true})
		} else if !s.ok {
			view.State = "missing"
			view.Note = s.reason
			c.Missing = append(c.Missing, view)
			missingCount++
		} else {
			view.State = "fit"
			view.Trusted = true
			view.Density = s.density
			label := fmt.Sprintf("拟合槽%02d", q)
			obs = append(obs, Observation{
				Label: label, Area: s.block, Stops: stopAt[q], Density: s.density,
			})
			steps = append(steps, Step{Label: label, Area: s.block, Stops: stopAt[q]})
		}
		c.Slots = append(c.Slots, view)
	}

	c.steps = steps
	c.obs = obs
	c.eligible = missingCount <= o.MaxMissing && len(steps) >= 4 && len(steps) <= 24
	if missingCount > o.MaxMissing {
		c.Reasons = append(c.Reasons, fmt.Sprintf("缺失槽位 %d 个超过工单允许的 %d", missingCount, o.MaxMissing))
	}
	if len(steps) < 4 {
		c.Reasons = append(c.Reasons, fmt.Sprintf("可用阶梯（含核对阶）仅 %d 个，不足既有标定要求的 4 个", len(steps)))
	}
	if len(steps) > 24 {
		c.Reasons = append(c.Reasons, fmt.Sprintf("槽位总数 %d 超过既有标定上限 24", len(steps)))
	}

	curves, fitErr := fit(obs)
	if fitErr != nil {
		c.fitOK = false
		c.FitCount = 0
		c.Reasons = append(c.Reasons, "密度曲线："+fitErr.Error())
	} else {
		c.fitOK = true
		c.curves = curves
		c.FitCount = len(curves[0])
		c.Checks = evaluateChecks(o, snaps, anchored, curves)
		maxRes := 0.0
		for _, ch := range c.Checks {
			for _, r := range ch.Residual {
				if absF(r) > maxRes {
					maxRes = absF(r)
				}
			}
		}
		c.MaxResidual = maxRes
		if len(o.References) == 0 {
			// 没有独立核对记录时，几何+密度闸门通过即视为核对环节无反证。
			c.ChecksPassed = true
		} else {
			c.ChecksPassed = true
			for _, ch := range c.Checks {
				if !ch.Pass {
					c.ChecksPassed = false
					break
				}
			}
		}
	}

	c.ID, c.Signature = candidateID(axisName, dir, lat.pitch, c.Slots)
	c.Score = float64(c.FitCount) + boolScore(c.ChecksPassed)*1000 - c.MaxResidual*100 + c.margin*50 - c.madSum
	return c
}

func boolScore(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// evaluateChecks 用拟合曲线对独立定位记录逐通道核对停数残差；
// 参考阶密度从未进入 fit，满足“独立核对阶不帮助完成候选拟合”。
func evaluateChecks(o WedgeWorkOrder, snaps []refSnap, anchored bool, curves [3]Curve) []WedgeCheck {
	checks := make([]WedgeCheck, 0, len(snaps))
	for _, sn := range snaps {
		ch := WedgeCheck{
			Label:        sn.ref.rec.Label,
			Area:         sn.area,
			Stops:        sn.ref.rec.Stops,
			SnappedIndex: sn.q,
			SnapError:    sn.snapErr,
		}
		if !anchored || !sn.geo {
			ch.Pass = false
			ch.Reason = "参考阶定位记录未落在候选共同阶距格点的位置容差内"
			checks = append(checks, ch)
			continue
		}
		if !sn.measOK {
			ch.Pass = false
			ch.Reason = "参考阶采样块读取失败：" + sn.measReason
			checks = append(checks, ch)
			continue
		}
		pass := true
		for c := 0; c < 3; c++ {
			predicted, state := curves[c].lookup(sn.density[c])
			ch.Predicted[c] = predicted
			residual := predicted - sn.ref.rec.Stops
			ch.Residual[c] = residual
			if state != Supported || absF(residual) > o.CheckTolerance {
				pass = false
			}
		}
		ch.Pass = pass
		if !pass {
			ch.Reason = "独立核对停数残差超出容差或密度落在拟合尺范围外"
		}
		checks = append(checks, ch)
	}
	return checks
}
