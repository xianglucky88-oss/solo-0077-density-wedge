package leakaudit

import (
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"local/density-wedge/internal/film"
)

type evaluatedCombo struct {
	Report Combination
	Seams  []Seam
}

func (a *auditor) classifyWitnesses() {
	for _, w := range a.in.Witnesses {
		area := w.Sample
		if area.Width == 0 || area.Height == 0 {
			area = film.Rect{X: w.Point.X, Y: w.Point.Y, Width: 1, Height: 1}
		}
		sample, err := sampleArea(a.img, area, a.in.Black, a.in.White, false)
		reading := WitnessReading{ID: w.ID, Point: w.Point, MedianT: sample.MedianT}
		if err != nil {
			reading.Verdict = VerdictAmbiguous
			reading.Reason = "见证读数无效：" + err.Error()
			a.report.Witnesses = append(a.report.Witnesses, reading)
			continue
		}
		for c, t := range sample.MedianT {
			if a.in.LeakRanges[c].contains(t) {
				reading.LeakChannels = append(reading.LeakChannels, c+1)
			}
			if a.in.CleanRanges[c].contains(t) {
				reading.CleanChannels = append(reading.CleanChannels, c+1)
			}
		}
		switch {
		case len(reading.LeakChannels) > 0:
			reading.HardLeak = true
			reading.Verdict = VerdictLeak
			chs := make([]string, len(reading.LeakChannels))
			for i, c := range reading.LeakChannels {
				chs[i] = fmt.Sprintf("通道%d(T=%.4f)", c, reading.MedianT[c-1])
			}
			reading.Reason = "确认漏光：" + strings.Join(chs, "、")
		case len(reading.CleanChannels) == 3:
			reading.HardClean = true
			reading.Verdict = VerdictClean
			reading.Reason = fmt.Sprintf("三色线性透过率均在确认干净范围（R=%.4f G=%.4f B=%.4f）",
				reading.MedianT[0], reading.MedianT[1], reading.MedianT[2])
		default:
			reading.Verdict = VerdictAmbiguous
			reading.Reason = "至少一个颜色未落入确认干净区间，且没有颜色落入确认漏光区间，不作硬判"
		}
		a.report.Witnesses = append(a.report.Witnesses, reading)
	}
}

func (a *auditor) hardWitnesses(kind string, excluded map[string]bool) []WitnessReading {
	var out []WitnessReading
	for _, w := range a.report.Witnesses {
		if excluded[w.ID] {
			continue
		}
		if kind == VerdictLeak && w.HardLeak {
			out = append(out, w)
		}
		if kind == VerdictClean && w.HardClean {
			out = append(out, w)
		}
	}
	return out
}

func seamCoversPoint(s Seam, p Point) bool { return rectContains(s.Range, p.X, p.Y) }

func (a *auditor) evaluate(excluded map[string]bool) []evaluatedCombo {
	leaks := a.hardWitnesses(VerdictLeak, excluded)
	cleans := a.hardWitnesses(VerdictClean, excluded)
	n := len(a.in.Seams)
	var out []evaluatedCombo
	for mask := 1; mask < 1<<n; mask++ {
		if bits.OnesCount(uint(mask)) > a.in.MaxActive {
			continue
		}
		var selected []Seam
		var ids []string
		for i, s := range a.in.Seams {
			if mask&(1<<i) != 0 {
				selected = append(selected, s)
				ids = append(ids, s.ID)
			}
		}
		combo := Combination{IDs: ids, Size: len(ids)}
		for _, w := range leaks {
			covered := false
			for _, s := range selected {
				if seamCoversPoint(s, w.Point) {
					covered = true
					break
				}
			}
			if !covered {
				combo.UncoveredWitnesses = append(combo.UncoveredWitnesses, w.ID)
			}
		}
		for _, w := range cleans {
			for _, s := range selected {
				if seamCoversPoint(s, w.Point) {
					combo.CleanViolations = append(combo.CleanViolations, w.ID+"@"+s.ID)
					break
				}
			}
		}
		for _, s := range selected {
			supported := false
			for _, w := range leaks {
				if seamCoversPoint(s, w.Point) {
					supported = true
					break
				}
			}
			if !supported {
				combo.UnsupportedSeams = append(combo.UnsupportedSeams, s.ID)
			}
		}
		combo.Compatible = len(combo.UncoveredWitnesses) == 0 &&
			len(combo.CleanViolations) == 0 && len(combo.UnsupportedSeams) == 0
		if combo.Compatible {
			combo.Reasons = append(combo.Reasons, fmt.Sprintf(
				"覆盖 %d 处已证漏光见证；避开 %d 处已证干净见证；每条使用夹缝均有漏光支持；数量 %d 不超过上限 %d",
				len(leaks), len(cleans), combo.Size, a.in.MaxActive))
		} else {
			if len(combo.UncoveredWitnesses) > 0 {
				combo.Reasons = append(combo.Reasons, "未覆盖漏光见证："+strings.Join(combo.UncoveredWitnesses, ","))
			}
			if len(combo.CleanViolations) > 0 {
				combo.Reasons = append(combo.Reasons, "压住干净见证："+strings.Join(combo.CleanViolations, ","))
			}
			if len(combo.UnsupportedSeams) > 0 {
				combo.Reasons = append(combo.Reasons, "夹缝缺少漏光支持："+strings.Join(combo.UnsupportedSeams, ","))
			}
		}
		out = append(out, evaluatedCombo{Report: combo, Seams: selected})
	}
	slices.SortFunc(out, func(x, y evaluatedCombo) int {
		if x.Report.Size != y.Report.Size {
			return x.Report.Size - y.Report.Size
		}
		return strings.Compare(strings.Join(x.Report.IDs, ","), strings.Join(y.Report.IDs, ","))
	})
	return out
}

func comboReports(in []evaluatedCombo) []Combination {
	out := make([]Combination, 0, len(in))
	for _, c := range in {
		out = append(out, c.Report)
	}
	return out
}

func compatibleEvaluated(all []evaluatedCombo) []evaluatedCombo {
	var out []evaluatedCombo
	for _, c := range all {
		if c.Report.Compatible {
			out = append(out, c)
		}
	}
	return out
}

func anyCompatible(all []evaluatedCombo) bool {
	for _, c := range all {
		if c.Report.Compatible {
			return true
		}
	}
	return false
}

func candidateSeamIDs(combos []evaluatedCombo) []string {
	set := map[string]bool{}
	for _, c := range combos {
		for _, id := range c.Report.IDs {
			set[id] = true
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (a *auditor) contradictions() []string {
	var out []string
	for _, w := range a.report.Witnesses {
		if !w.HardLeak {
			continue
		}
		var covers []string
		for _, s := range a.in.Seams {
			if seamCoversPoint(s, w.Point) {
				covers = append(covers, s.ID)
			}
		}
		if len(covers) == 0 {
			out = append(out, fmt.Sprintf("漏光见证 %s(%d,%d) 不在任何夹缝标定范围内，不能用本次夹缝集合解释", w.ID, w.Point.X, w.Point.Y))
		}
	}
	for _, w := range a.report.Witnesses {
		if !w.HardClean {
			continue
		}
		if anyCompatible(a.evaluate(map[string]bool{w.ID: true})) {
			out = append(out, fmt.Sprintf("已证干净见证 %s(%d,%d) 与已证漏光见证、夹缝覆盖关系及同时漏光上限 %d 不能同时成立；排除该干净证据后存在相容夹缝组合",
				w.ID, w.Point.X, w.Point.Y, a.in.MaxActive))
		}
	}
	for _, w := range a.report.Witnesses {
		if !w.HardLeak {
			continue
		}
		if anyCompatible(a.evaluate(map[string]bool{w.ID: true})) {
			out = append(out, fmt.Sprintf("已证漏光见证 %s(%d,%d) 与其余见证约束不能同时成立；排除该漏光证据后存在相容夹缝组合",
				w.ID, w.Point.X, w.Point.Y))
		}
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("全部见证在同时漏光上限 %d 下不存在相容夹缝组合；请核对坐标、透过率区间或上限", a.in.MaxActive))
	}
	return out
}
