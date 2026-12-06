package temp

import (
	"math"
	"slices"
	"sort"

	"local/density-wedge/internal/film"
)

const curveEps = 1e-9

var channelNames = [3]string{"红", "绿", "蓝"}

// densityAtStop 在拟合曲线上按停数坐标分段线性求密度；
// s 落在标尺标定停数区间之外时 ok=false（不做外推）。
func densityAtStop(c film.Curve, s float64) (float64, bool) {
	n := len(c) - 1
	if s < c[0].Stops-curveEps || s > c[n].Stops+curveEps {
		return 0, false
	}
	if s <= c[0].Stops {
		return c[0].Density, true
	}
	if s >= c[n].Stops {
		return c[n].Density, true
	}
	idx, _ := slices.BinarySearchFunc(c, s, func(k film.Knot, target float64) int {
		if k.Stops < target {
			return -1
		}
		if k.Stops > target {
			return 1
		}
		return 0
	})
	if idx == 0 {
		return c[0].Density, true
	}
	a, b := c[idx-1], c[idx]
	return a.Density + (b.Density-a.Density)*(s-a.Stops)/(b.Stops-a.Stops), true
}

// slopeOver 返回曲线在停数区间 [lo,hi] 内的平均每停密度变化量。
func slopeOver(c film.Curve, lo, hi float64) (float64, bool) {
	dLo, ok1 := densityAtStop(c, lo)
	dHi, ok2 := densityAtStop(c, hi)
	if !ok1 || !ok2 || hi <= lo {
		return 0, false
	}
	return (dHi - dLo) / (hi - lo), true
}

// knotSlopeAt 返回 s 所在线性段的密度/停数斜率 β。
func knotSlopeAt(c film.Curve, s float64) float64 {
	if s <= c[0].Stops {
		return segmentSlope(c, 0)
	}
	if s >= c[len(c)-1].Stops {
		return segmentSlope(c, len(c)-2)
	}
	idx, _ := slices.BinarySearchFunc(c, s, func(k film.Knot, target float64) int {
		if k.Stops < target {
			return -1
		}
		if k.Stops > target {
			return 1
		}
		return 0
	})
	if idx == 0 {
		return segmentSlope(c, 0)
	}
	return segmentSlope(c, idx-1)
}

func segmentSlope(c film.Curve, i int) float64 {
	a, b := c[i], c[i+1]
	return (b.Density - a.Density) / (b.Stops - a.Stops)
}

// diffAt 计算对齐 δ 下某色两份标尺在同一实际曝光段内的反差差绝对值；
// 任一端点落到第二份尺外时返回 ok=false。
func diffAt(seg Segment, delta float64, aCurve, bCurve film.Curve, kA float64) (float64, bool) {
	kB, ok := slopeOver(bCurve, seg.Lo-delta, seg.Hi-delta)
	if !ok {
		return 0, false
	}
	return math.Abs(kA - kB), true
}

// analyzeCell 对一个检查段的一个颜色，在全部可行偏移范围内做精确分区判读。
func analyzeCell(seg Segment, ch int, gate float64, ranges []OffsetRange, aCurve, bCurve film.Curve) ColorCell {
	cell := ColorCell{Channel: ch, ChannelName: channelNames[ch], Gate: gate, Windows: []MetricWindow{}}
	kA, okA := slopeOver(aCurve, seg.Lo, seg.Hi)
	if !okA {
		// 圈在第一份记录上的段连第一份标尺都不覆盖：整段尺外。
		cell.FirstSlope = 0
		cell.Verdict = VerdictOutOfRuler
		cell.OutOfRuler = true
		cell.CoveredAll = false
		return cell
	}
	cell.FirstSlope = kA

	var atomic []MetricWindow
	var critical []float64 // 用于极值的候选 δ

	b0 := bCurve[0].Stops
	b1 := bCurve[len(bCurve)-1].Stops
	// 覆盖边界：v=Hi-δ ≤ b1 得 δ ≥ Hi-b1；u=Lo-δ ≥ b0 得 δ ≤ Lo-b0。
	covLo := seg.Hi - b1
	covHi := seg.Lo - b0

	for _, r := range ranges {
		rlo, rhi := r.Lo, r.Hi
		cuts := map[float64]bool{rlo: true, rhi: true}
		addCut := func(d float64) {
			if d >= rlo-rangeEps && d <= rhi+rangeEps {
				cuts[clamp(d, rlo, rhi)] = true
			}
		}
		addCut(covLo)
		addCut(covHi)
		for _, k := range bCurve {
			addCut(seg.Lo - k.Stops)
			addCut(seg.Hi - k.Stops)
		}
		baseCuts := sortedKeys(cuts)

		// 第一遍：在每个由结切换/覆盖边界切出的原子区间上，把 g=|h|=门限
		// 的解析根加入切分点（区间内 kB(δ) 与 h(δ)=kA-kB(δ) 均为 δ 的仿射）。
		for i := 0; i+1 < len(baseCuts); i++ {
			p, q := baseCuts[i], baseCuts[i+1]
			if q-p <= 1e-12 {
				continue
			}
			mid := (p + q) / 2
			uMid, vMid := seg.Lo-mid, seg.Hi-mid
			if !(uMid >= b0-curveEps && vMid <= b1+curveEps) {
				continue // 尺外区间无需阈值根
			}
			kBMid, _ := slopeOver(bCurve, uMid, vMid)
			hMid := kA - kBMid
			w := seg.Hi - seg.Lo
			h1 := (knotSlopeAt(bCurve, vMid) - knotSlopeAt(bCurve, uMid)) / w
			critical = append(critical, p, q, mid)
			if h1 == 0 {
				continue
			}
			if rootZero := mid + (0-hMid)/h1; rootZero > p && rootZero < q {
				critical = append(critical, rootZero) // g 的极小点
			}
			for _, target := range []float64{gate, -gate} {
				root := mid + (target-hMid)/h1
				if root > p+1e-12 && root < q-1e-12 {
					cuts[root] = true
				}
			}
		}

		// 第二遍：用完整切分逐原子窗分类（严格 g>gate 才超限）。
		cs := sortedKeys(cuts)
		for i := 0; i+1 < len(cs); i++ {
			p, q := cs[i], cs[i+1]
			if q-p <= 1e-12 {
				continue
			}
			critical = append(critical, p, q)
			mid := (p + q) / 2
			uMid, vMid := seg.Lo-mid, seg.Hi-mid
			if !(uMid >= b0-curveEps && vMid <= b1+curveEps) {
				atomic = append(atomic, MetricWindow{Offset: [2]float64{p, q}, Covered: false, Outcome: WindowOut})
				continue
			}
			g, ok := diffAt(seg, mid, aCurve, bCurve, kA)
			if !ok {
				atomic = append(atomic, MetricWindow{Offset: [2]float64{p, q}, Covered: false, Outcome: WindowOut})
				continue
			}
			outcome := WindowWithin
			if g > gate {
				outcome = WindowExceed
			}
			atomic = append(atomic, MetricWindow{Offset: [2]float64{p, q}, Covered: true, Outcome: outcome})
		}
	}

	cell.Windows = mergeWindows(atomic)

	// 极值只在覆盖域内统计；临界点已包含结切换、覆盖边界、阈值根与 h=0 根。
	minDiff, maxDiff := math.Inf(1), 0.0
	anyCovered := false
	for _, d := range critical {
		g, ok := diffAt(seg, d, aCurve, bCurve, kA)
		if !ok {
			continue
		}
		anyCovered = true
		minDiff = math.Min(minDiff, g)
		maxDiff = math.Max(maxDiff, g)
	}
	if anyCovered {
		cell.MinDiff, cell.MaxDiff = minDiff, maxDiff
	}

	hasOut := false
	allExceed := true
	allWithin := true
	coveredCount := 0
	for _, w := range cell.Windows {
		if !w.Covered || w.Outcome == WindowOut {
			hasOut = true
			continue
		}
		coveredCount++
		if w.Outcome != WindowExceed {
			allExceed = false
		}
		if w.Outcome != WindowWithin {
			allWithin = false
		}
	}
	cell.OutOfRuler = hasOut
	cell.CoveredAll = !hasOut && coveredCount > 0

	switch {
	case hasOut || coveredCount == 0:
		cell.Verdict = VerdictOutOfRuler
	case allExceed:
		cell.Verdict = VerdictExceed
	case allWithin:
		cell.Verdict = VerdictWithin
	default:
		cell.Verdict = VerdictDependent
	}
	return cell
}

func mergeWindows(in []MetricWindow) []MetricWindow {
	if len(in) == 0 {
		return []MetricWindow{}
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].Offset[0] < in[j].Offset[0] })
	out := []MetricWindow{in[0]}
	for _, w := range in[1:] {
		cur := &out[len(out)-1]
		if cur.Outcome == w.Outcome && cur.Covered == w.Covered && w.Offset[0] <= cur.Offset[1]+rangeEps {
			if w.Offset[1] > cur.Offset[1] {
				cur.Offset[1] = w.Offset[1]
			}
		} else {
			out = append(out, w)
		}
	}
	return out
}

func segmentOverall(cells []ColorCell) string {
	verdicts := map[string]bool{}
	for _, c := range cells {
		verdicts[c.Verdict] = true
	}
	if verdicts[VerdictOutOfRuler] {
		return VerdictOutOfRuler
	}
	if verdicts[VerdictExceed] && !verdicts[VerdictWithin] && !verdicts[VerdictDependent] {
		return VerdictExceed
	}
	if verdicts[VerdictWithin] && !verdicts[VerdictExceed] && !verdicts[VerdictDependent] {
		return VerdictWithin
	}
	return VerdictDependent
}

func sortedKeys(m map[float64]bool) []float64 {
	out := make([]float64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Float64s(out)
	merged := out[:0]
	for _, v := range out {
		if len(merged) == 0 || v-merged[len(merged)-1] > 1e-10 {
			merged = append(merged, v)
		}
	}
	return merged
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}
