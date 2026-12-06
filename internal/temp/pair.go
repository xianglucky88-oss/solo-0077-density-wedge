package temp

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"local/density-wedge/internal/film"
)

const (
	matchCap  = 20000
	rangeEps  = 1e-9
	offsetEps = 1e-7
)

type measuredControl struct {
	ref     Control
	report  ControlReadingReport
	stops   [3]float64
	state   [3]film.Estimate
	density film.RGB
}

type measuredSpot struct {
	ref     Spot
	report  ControlReadingReport
	stops   [3]float64
	state   [3]film.Estimate
	density film.RGB
}

type edge struct {
	cand   Candidate
	ai     int
	bj     int
	report PairEdgeReport
	center float64
	lo     float64
	hi     float64
}

// buildPairing 测量全部控制斑、枚举一一对应的完整配对，
// 并合并所有获得完整配对支持的偏移范围。控制斑不进入任何拟合曲线。
func buildPairing(wo WorkOrder, first, second *calibratedCopy) (PairingReport, []Conflict, error) {
	pr := PairingReport{
		Convention:      "δ = 第一份记录停数 − 第二份记录停数（同一实际曝光）；第一份刻度 = 第二份反求停数 + δ",
		FeasibleRanges:  []OffsetRange{},
		Matchings:       []PairReport{},
		SharedSpots:     []SharedSpot{},
		ControlReadings: []ControlReadingReport{},
	}
	var conflicts []Conflict

	controls := make([]measuredControl, len(wo.Controls))
	for i, c := range wo.Controls {
		m, err := readControl("first", first, c.Area, c.ID, c.Label, false)
		if err != nil {
			return pr, nil, fmt.Errorf("第一份控制斑 %s：%w", c.ID, err)
		}
		controls[i] = measuredControl{ref: c, report: m.report, stops: m.stops, state: m.state, density: m.density}
		pr.ControlReadings = append(pr.ControlReadings, m.report)
	}
	spots := make([]measuredSpot, len(wo.Spots))
	for j, s := range wo.Spots {
		m, err := readControl("second", second, s.Area, s.ID, s.Label, s.Damaged)
		if err != nil {
			return pr, nil, fmt.Errorf("第二份控制斑 %s：%w", s.ID, err)
		}
		spots[j] = measuredSpot{ref: s, report: m.report, stops: m.stops, state: m.state, density: m.density}
		pr.ControlReadings = append(pr.ControlReadings, m.report)
	}

	indexA := map[string]int{}
	for i, c := range wo.Controls {
		indexA[c.ID] = i
	}
	indexB := map[string]int{}
	for j, s := range wo.Spots {
		indexB[s.ID] = j
	}

	edges := make([]edge, 0, len(wo.Candidates))
	for _, cand := range wo.Candidates {
		ai, okA := indexA[cand.First]
		bj, okB := indexB[cand.Second]
		if !okA || !okB {
			// 校验阶段已拦截未知编号；这里防御性地记为冲突。
			conflicts = append(conflicts, Conflict{Kind: "missing-candidate", First: cand.First, Second: cand.Second,
				Message: fmt.Sprintf("候选对引用了不存在的斑号：%s → %s", cand.First, cand.Second)})
			continue
		}
		var off [3]float64
		for c := 0; c < 3; c++ {
			off[c] = controls[ai].stops[c] - spots[bj].stops[c]
		}
		center := median3(off)
		e := edge{
			cand:   cand,
			ai:     ai,
			bj:     bj,
			center: center,
			lo:     center - cand.Tolerance,
			hi:     center + cand.Tolerance,
		}
		e.report = PairEdgeReport{
			First: cand.First, Second: cand.Second, Offset: center, ChannelOffsets: off,
			Tolerance: cand.Tolerance, Interval: [2]float64{e.lo, e.hi},
			FirstStops: controls[ai].stops, SecondStops: spots[bj].stops,
			FirstState: stateBytes(controls[ai].state), SecondState: stateBytes(spots[bj].state),
		}
		edges = append(edges, e)
	}

	adj := make([][]int, len(wo.Controls))
	edgeByPair := map[[2]int]int{}
	for ei, e := range edges {
		adj[e.ai] = append(adj[e.ai], ei)
		edgeByPair[[2]int{e.ai, e.bj}] = ei
	}

	// 被两个及以上第一份控制斑候选指向的同一实物斑。
	firstsBySpot := map[int][]string{}
	for _, e := range edges {
		firstsBySpot[e.bj] = append(firstsBySpot[e.bj], e.cand.First)
	}
	for bj, firsts := range firstsBySpot {
		if len(firsts) >= 2 {
			uniq := uniqueSorted(firsts)
			pr.SharedSpots = append(pr.SharedSpots, SharedSpot{
				Second: wo.Spots[bj].ID, Firsts: uniq,
				Note: fmt.Sprintf("第二份实物斑 %s 被 %s 同时列为候选；任一完整配对中该实物斑至多充当一次证据", wo.Spots[bj].ID, strings.Join(uniq, "、")),
			})
		}
	}
	sort.Slice(pr.SharedSpots, func(i, j int) bool { return pr.SharedSpots[i].Second < pr.SharedSpots[j].Second })

	matchings := enumerateMatchings(len(wo.Controls), adj, edges)
	if len(matchings) >= matchCap {
		conflicts = append(conflicts, Conflict{Kind: "hall", Message: fmt.Sprintf("完整配对组合超过 %d 组上限，请收窄工单候选", matchCap)})
	}

	supportedIntervals := []interval{}
	worstIntervalConflict := (*Conflict)(nil)
	for mi, m := range matchings {
		rep := PairReport{Index: mi, Pairs: make([]PairEdgeReport, 0, len(m))}
		lo, hi := math.Inf(-1), math.Inf(1) // 交集下界取各下界最大者（单位元 -Inf），上界取各上界最小者（单位元 +Inf）
		for _, ei := range m {
			e := edges[ei]
			rep.Pairs = append(rep.Pairs, e.report)
			lo = math.Max(lo, e.lo) // 交集下界 = 各区间下界的最大者
			hi = math.Min(hi, e.hi) // 交集上界 = 各区间上界的最小者
		}
		if lo <= hi+offsetEps {
			if lo > hi {
				lo, hi = hi, lo // 仅浮点毛刺时收敛为点区间
			}
			rep.Supported = true
			rep.Interval = &[2]float64{lo, hi}
			supportedIntervals = append(supportedIntervals, interval{lo: lo, hi: hi, matching: mi})
		} else {
			cf := intervalConflict(rep.Pairs, lo, hi)
			rep.Conflict = cf
			if worstIntervalConflict == nil || cf.Gap > worstIntervalConflict.Gap {
				worstIntervalConflict = cf
			}
		}
		pr.Matchings = append(pr.Matchings, rep)
	}

	pr.FeasibleRanges = mergeRanges(supportedIntervals, pr.Matchings)

	if len(pr.FeasibleRanges) == 0 {
		conflicts = append(conflicts, graphConflicts(wo, adj, edges, matchings)...)
		if worstIntervalConflict != nil {
			conflicts = append(conflicts, *worstIntervalConflict)
		}
	}
	return pr, conflicts, nil
}

type interval struct {
	lo, hi   float64
	matching int
}

// enumerateMatchings 做带“第二份斑已占用”约束的 DFS，
// 保证每条完整配对中每个第一份斑恰有一处对应、每个实物斑至多使用一次。
func enumerateMatchings(nA int, adj [][]int, edges []edge) [][]int {
	var out [][]int
	usedB := map[int]bool{}
	var current []int
	var dfs func(ai int)
	dfs = func(ai int) {
		if len(out) >= matchCap {
			return
		}
		if ai == nA {
			out = append(out, append([]int(nil), current...))
			return
		}
		for _, ei := range adj[ai] {
			bj := edges[ei].bj
			if usedB[bj] {
				continue // 同一实物斑不能重复充当证据
			}
			usedB[bj] = true
			current = append(current, ei)
			dfs(ai + 1)
			current = current[:len(current)-1]
			delete(usedB, bj)
		}
	}
	dfs(0)
	return out
}

func mergeRanges(in []interval, matchings []PairReport) []OffsetRange {
	if len(in) == 0 {
		return []OffsetRange{}
	}
	slices.SortFunc(in, func(a, b interval) int {
		if a.lo < b.lo {
			return -1
		}
		if a.lo > b.lo {
			return 1
		}
		return 0
	})
	type component struct {
		lo, hi float64
		mi     []int
	}
	var comps []*component
	for _, iv := range in {
		if len(comps) == 0 || iv.lo > comps[len(comps)-1].hi+rangeEps {
			comps = append(comps, &component{lo: iv.lo, hi: iv.hi, mi: []int{iv.matching}})
		} else {
			if iv.hi > comps[len(comps)-1].hi {
				comps[len(comps)-1].hi = iv.hi
			}
			comps[len(comps)-1].mi = append(comps[len(comps)-1].mi, iv.matching)
		}
	}
	out := make([]OffsetRange, 0, len(comps))
	for _, c := range comps {
		mi := append([]int(nil), c.mi...)
		sort.Ints(mi)
		out = append(out, OffsetRange{Lo: c.lo, Hi: c.hi, MatchingIndexes: mi})
	}
	return out
}

func intervalConflict(pairs []PairEdgeReport, interLo, interHi float64) *Conflict {
	// 区间族交集为空时，必有一对区间互不相交；找缺口最大的一对用于指出冲突记录。
	best := &Conflict{Kind: "interval", Gap: math.Abs(interLo - interHi)}
	found := false
	for i := 0; i < len(pairs); i++ {
		for j := i + 1; j < len(pairs); j++ {
			a, b := pairs[i], pairs[j]
			var gap float64
			var left, right PairEdgeReport
			if a.Interval[1] < b.Interval[0] {
				gap = b.Interval[0] - a.Interval[1]
				left, right = a, b
			} else if b.Interval[1] < a.Interval[0] {
				gap = a.Interval[0] - b.Interval[1]
				left, right = b, a
			} else {
				continue
			}
			if !found || gap > best.Gap {
				found = true
				best = &Conflict{
					Kind:   "interval",
					First:  left.First,
					Second: right.Second,
					Gap:    gap,
					Message: fmt.Sprintf("配对 %s↔%s（偏移区间 [%.3f, %.3f] 停）与 %s↔%s（[%.3f, %.3f] 停）记录冲突，缺口 %.3f 停，不存在同时满足全部候选允差的固定偏移",
						left.First, left.Second, left.Interval[0], left.Interval[1],
						right.First, right.Second, right.Interval[0], right.Interval[1], gap),
					Detail: fmt.Sprintf("该完整配对的交集为 [%.3f, %.3f]（空）", interLo, interHi),
				}
			}
		}
	}
	if !found {
		best.Message = fmt.Sprintf("完整配对的候选允差区间无公共交集（交集边界 %.3f/%.3f）", interLo, interHi)
	}
	return best
}

// graphConflicts 在图层面没有任何一一完整配对时给出可定位的冲突记录。
func graphConflicts(wo WorkOrder, adj [][]int, edges []edge, matchings [][]int) []Conflict {
	var out []Conflict
	for i, c := range wo.Controls {
		if len(adj[i]) == 0 {
			out = append(out, Conflict{Kind: "missing-candidate", First: c.ID,
				Message: fmt.Sprintf("第一份控制斑 %s 在工单中没有任何允许对应的第二份斑号", c.ID)})
		}
	}
	if len(matchings) == 0 && len(wo.Controls) <= 16 {
		// 暴力找最小 Hall 违例子集 S：|N(S)| < |S|。
		n := len(wo.Controls)
		bestMask := 0
		bestSize := n + 1
		for mask := 1; mask < 1<<n; mask++ {
			size := popcount(mask)
			if size >= bestSize {
				continue
			}
			neighbors := map[int]bool{}
			for i := 0; i < n; i++ {
				if mask&(1<<i) == 0 {
					continue
				}
				for _, ei := range adj[i] {
					neighbors[edges[ei].bj] = true
				}
			}
			if len(neighbors) < size {
				bestMask, bestSize = mask, size
			}
		}
		if bestMask != 0 {
			var firsts, seconds []string
			neighbors := map[int]bool{}
			for i := 0; i < n; i++ {
				if bestMask&(1<<i) != 0 {
					firsts = append(firsts, wo.Controls[i].ID)
					for _, ei := range adj[i] {
						neighbors[edges[ei].bj] = true
					}
				}
			}
			for bj := range neighbors {
				seconds = append(seconds, wo.Spots[bj].ID)
			}
			sort.Strings(seconds)
			out = append(out, Conflict{Kind: "hall", First: strings.Join(firsts, "、"), Second: strings.Join(seconds, "、"),
				Message: fmt.Sprintf("第一份控制斑 {%s} 的候选只覆盖第二份实物斑 {%s}，斑数不足且同一实物斑不能重复充当证据，无法建立一一完整配对",
					strings.Join(firsts, "、"), strings.Join(seconds, "、"))})
		} else if len(out) == 0 {
			out = append(out, Conflict{Kind: "hall", Message: "候选图不存在覆盖全部第一份控制斑的一一配对"})
		}
	}
	return out
}

type readingResult struct {
	report  ControlReadingReport
	stops   [3]float64
	state   [3]film.Estimate
	density film.RGB
}

func readControl(side string, cc *calibratedCopy, area film.Rect, id, label string, damaged bool) (readingResult, error) {
	p, err := film.MeasurePatch(cc.img, area, cc.wo.Black, cc.wo.White)
	if err != nil {
		return readingResult{}, err
	}
	d := film.Densities(p.Median, cc.base.Median)
	var stops [3]float64
	var state [3]film.Estimate
	for c := 0; c < 3; c++ {
		stops[c], state[c] = cc.cal.Curves[c].Lookup(d[c])
	}
	return readingResult{
		report: ControlReadingReport{
			Side: side, ID: id, Label: label, Damaged: damaged,
			Density: d, Stops: stops, State: stateBytes(state),
		},
		stops: stops, state: state, density: d,
	}, nil
}

func stateBytes(s [3]film.Estimate) [3]uint8 {
	var out [3]uint8
	for c, v := range s {
		out[c] = uint8(v)
	}
	return out
}

func median3(v [3]float64) float64 {
	s := v[:]
	sort.Float64s(s)
	return s[1]
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func popcount(mask int) int {
	n := 0
	for mask != 0 {
		n += mask & 1
		mask >>= 1
	}
	return n
}
