package scale

import (
	"fmt"
	"math"
	"sort"
)

const analysisEps = 1e-9

// Analyze runs the full common-scale analysis for one commission.
func Analyze(c Commission) *Result {
	res := &Result{Title: c.Title}
	fit, hold := splitSteps(c.Steps)
	res.FitCount = len(fit)
	res.HoldoutCount = len(hold)
	res.Solo = soloAll(c.Order, fit)

	if len(fit) < 2 {
		res.Stage = StageIncomplete
		res.Reason = fmt.Sprintf("拟合阶只有 %d 档，至少需要两档相邻阶才能在阶间插值", len(fit))
		res.MUS = findMUS(c.Order, c.Steps, StageFit)
		return res
	}

	perms := allPermutations(len(fit))
	var fitOrderings []OrderingResult
	var validated []*orderingModel
	for _, perm := range perms {
		om := buildOrdering(c.Order, fit, hold, perm)
		or := OrderingResult{
			OrderLabels:     labelsOf(fit, perm),
			OrderAssignment: orderAligned(om.greedy, perm),
			FitAssignment:   om.greedy,
			FitGapsOK:       om.fitFeasible,
			HoldoutInterior: om.holdoutInterior,
			Validated:       om.validated,
		}
		if om.fitFeasible {
			fitOrderings = append(fitOrderings, or)
		}
		if om.validated {
			// Fill the validated witness and holdout witnesses.
			or.Witness = om.witness
			or.OrderWitness = orderAligned(om.witness, perm)
			or.HoldoutWitnesses = om.witnesses
			fitOrderings[len(fitOrderings)-1] = or
			validated = append(validated, om)
		}
	}
	res.Orderings = fitOrderings

	if len(fitOrderings) == 0 {
		res.Stage = StageFit
		res.Reason = "仅凭拟合阶：不存在同时满足三通道同方向最小密度间隔与标签区间/曝光间隔的共同排列"
		res.MUS = findMUS(c.Order, c.Steps, StageFit)
		return res
	}
	if len(validated) == 0 {
		res.Stage = StageHoldout
		res.Reason = "拟合阶允许的标尺存在，但没有任何一条能让全部留出阶在各自标称区间与通道允差内共同反求"
		res.MUS = findMUS(c.Order, c.Steps, StageHoldout)
		return res
	}

	res.Stage = StageOK
	res.Reason = fmt.Sprintf("%d 个共同排列通过拟合，其中 %d 个通过全部留出约束", len(fitOrderings), len(validated))
	res.HoldoutChecks = validated[0].witnesses
	res.SceneBounds = computeSceneBounds(c.Order, fit, fitOrderings, validated, c.Scene)
	return res
}

func splitSteps(steps []Record) (fit, hold []Record) {
	for _, s := range steps {
		if s.Holdout {
			hold = append(hold, s)
		} else {
			fit = append(fit, s)
		}
	}
	return
}

func labelsOf(fit []Record, perm []int) []string {
	out := make([]string, len(perm))
	for k, p := range perm {
		out[k] = fit[p].Label
	}
	return out
}

// orderAligned reorders a per-fit-position vector into permutation order.
func orderAligned(v []float64, perm []int) []float64 {
	if v == nil {
		return nil
	}
	out := make([]float64, len(perm))
	for k, p := range perm {
		out[k] = v[p]
	}
	return out
}

func allPermutations(n int) [][]int {
	var out [][]int
	var rec func(prefix []int, used []bool)
	rec = func(prefix []int, used []bool) {
		if len(prefix) == n {
			cp := append([]int(nil), prefix...)
			out = append(out, cp)
			return
		}
		for i := 0; i < n; i++ {
			if used[i] {
				continue
			}
			used[i] = true
			rec(append(prefix, i), used)
			used[i] = false
		}
	}
	rec(nil, make([]bool, n))
	return out
}

// orderingModel holds the quantitative model for one candidate permutation.
type orderingModel struct {
	perm            []int
	greedy          []float64 // minimal feasible exposure per fit position
	fitFeasible     bool
	holdoutInterior bool
	validated       bool
	baseRows        []Row
	holdRows        []Row
	witness         []float64 // validated exposure vector in fit positions
	witnesses       []HoldoutWitness
	holdAffine      [][]affine // [holdout][channel]
}

type affine struct {
	coef []float64 // length m over fit positions
}

func buildOrdering(o OrderSpec, fit, hold []Record, perm []int) *orderingModel {
	m := len(fit)
	om := &orderingModel{perm: perm}

	// 1) Same-direction density separation for every channel and adjacency.
	for k := 1; k < m; k++ {
		p, q := perm[k-1], perm[k]
		for c := 0; c < 3; c++ {
			if fit[q].Density[c]-fit[p].Density[c] < o.MinDensityGap-analysisEps {
				return om
			}
		}
	}

	// 2) Exposure interval + minimum gap chain, greedy minimal assignment.
	gx := make([]float64, m)
	prev := 0.0
	for k, p := range perm {
		lo, hi := fit[p].Range[0], fit[p].Range[1]
		var xv float64
		if k == 0 {
			xv = lo
		} else {
			xv = math.Max(lo, prev+o.MinExposureGap)
		}
		if xv > hi+analysisEps {
			return om
		}
		gx[p] = xv
		prev = xv
	}
	om.greedy = gx
	om.fitFeasible = true

	los := make([]float64, m)
	for i := range fit {
		los[i] = fit[i].Range[0]
	}
	// Base polytope rows in original x coordinates.
	for i := range fit {
		row := Row{A: unit(m, i), B: fit[i].Range[1]} // x_i <= Hi
		om.baseRows = append(om.baseRows, row)
	}
	for k := 1; k < m; k++ {
		p, q := perm[k-1], perm[k]
		// x_q - x_p >= gap  <=>  x_p - x_q <= -gap
		a := make([]float64, m)
		a[p] = 1
		a[q] = -1
		om.baseRows = append(om.baseRows, Row{A: a, B: -o.MinExposureGap})
	}

	// 3) Holdout joint constraints.
	om.holdoutInterior = true
	om.holdAffine = make([][]affine, len(hold))
	for h, hr := range hold {
		om.holdAffine[h] = make([]affine, 3)
		for c := 0; c < 3; c++ {
			Dk := make([]float64, m)
			for k, p := range perm {
				Dk[k] = fit[p].Density[c]
			}
			k, lam, lowOut, highOut := locateSegment(Dk, hr.Density[c])
			if lowOut || highOut {
				om.holdoutInterior = false
				continue
			}
			a := make([]float64, m)
			p, q := perm[k], perm[k+1]
			a[p] += 1 - lam
			a[q] += lam
			om.holdAffine[h][c] = affine{coef: a}
		}
	}
	if !om.holdoutInterior {
		return om
	}

	for h, hr := range hold {
		ilo, ihi := hr.Range[0], hr.Range[1]
		for c := 0; c < 3; c++ {
			g := om.holdAffine[h][c].coef
			tc := o.Tol[c]
			// g_c <= Ihi + tol_c
			om.holdRows = append(om.holdRows, Row{A: append([]float64(nil), g...), B: ihi + tc})
			// -g_c <= tol_c - Ilo  <=>  g_c >= Ilo - tol_c
			neg := make([]float64, m)
			for j := range g {
				neg[j] = -g[j]
			}
			om.holdRows = append(om.holdRows, Row{A: neg, B: tc - ilo})
			for c2 := 0; c2 < 3; c2++ {
				if c2 == c {
					continue
				}
				g2 := om.holdAffine[h][c2].coef
				diff := make([]float64, m)
				for j := range g {
					diff[j] = g[j] - g2[j]
				}
				om.holdRows = append(om.holdRows, Row{A: diff, B: o.Tol[c] + o.Tol[c2]})
			}
		}
	}

	allRows := append(append([]Row{}, om.baseRows...), om.holdRows...)
	wx, ok := feasiblePoint(los, allRows)
	if !ok {
		return om
	}
	om.witness = wx
	om.validated = true

	// Concrete common exposure witness per holdout from this explanation.
	for h, hr := range hold {
		var inv [3]float64
		low, high := hr.Range[0], hr.Range[1]
		for c := 0; c < 3; c++ {
			inv[c] = dot(om.holdAffine[h][c].coef, wx)
			tc := o.Tol[c]
			if v := inv[c] - tc; v > low {
				low = v
			}
			if v := inv[c] + tc; v < high {
				high = v
			}
		}
		y := 0.5 * (low + high)
		w := HoldoutWitness{Label: hr.Label, Y: y, InRange: y >= hr.Range[0]-analysisEps && y <= hr.Range[1]+analysisEps}
		margin := math.Inf(1)
		for c := 0; c < 3; c++ {
			w.Residual[c] = inv[c] - y
			w.WithinTol[c] = math.Abs(w.Residual[c]) <= o.Tol[c]+1e-7
			margin = math.Min(margin, o.Tol[c]-math.Abs(w.Residual[c]))
		}
		w.Margin = margin
		w.Inverse = inv
		om.witnesses = append(om.witnesses, w)
	}
	return om
}

// locateSegment finds the adjacent knot interval containing d. D is strictly
// increasing. The returned k is the left knot index; lambda is the
// interpolation fraction.
func locateSegment(D []float64, d float64) (k int, lam float64, lowOut, highOut bool) {
	m := len(D)
	if d < D[0]-analysisEps {
		return 0, 0, true, false
	}
	if d > D[m-1]+analysisEps {
		return m - 2, 1, false, true
	}
	if d <= D[0] {
		return 0, 0, false, false
	}
	if d >= D[m-1] {
		return m - 2, 1, false, false
	}
	idx := sort.Search(m, func(i int) bool { return D[i] >= d })
	if idx == 0 {
		return 0, 0, false, false
	}
	k = idx - 1
	den := D[k+1] - D[k]
	if math.Abs(den) < 1e-15 {
		return k, 0, false, false
	}
	lam = (d - D[k]) / den
	lam = math.Max(0, math.Min(1, lam))
	return k, lam, false, false
}

func unit(n, i int) []float64 {
	a := make([]float64, n)
	a[i] = 1
	return a
}
func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// sceneObjective determines the per-channel objective affine and state for a
// scene reading under one permutation.
type sceneObj struct {
	state State
	coef  []float64 // nil when state is a clip/endpoint handled by unit vector
}

func sceneObjective(o OrderSpec, fit []Record, perm []int, s SceneReading, c int) sceneObj {
	m := len(fit)
	if s.HasRaw {
		switch {
		case s.Raw[c] <= s.Black:
			return sceneObj{state: StateScanBlack, coef: unit(m, perm[m-1])}
		case s.Raw[c] >= s.White:
			return sceneObj{state: StateScanWhite, coef: unit(m, perm[0])}
		}
		t := float64(s.Raw[c]-s.Black) / float64(s.White-s.Black)
		d := math.Log10(s.BaseTrans[c] / t)
		return densityObjective(fit, perm, c, d)
	}
	return densityObjective(fit, perm, c, s.Density[c])
}

func densityObjective(fit []Record, perm []int, c int, d float64) sceneObj {
	m := len(fit)
	Dk := make([]float64, m)
	for k, p := range perm {
		Dk[k] = fit[p].Density[c]
	}
	k, lam, lowOut, highOut := locateSegment(Dk, d)
	switch {
	case lowOut:
		return sceneObj{state: StateOutsideLow, coef: unit(m, perm[0])}
	case highOut:
		return sceneObj{state: StateOutsideHigh, coef: unit(m, perm[m-1])}
	default:
		a := make([]float64, m)
		p, q := perm[k], perm[k+1]
		a[p] += 1 - lam
		a[q] += lam
		return sceneObj{state: StateSupported, coef: a}
	}
}

func computeSceneBounds(o OrderSpec, fit []Record, fitOrderings []OrderingResult, validated []*orderingModel, scene []SceneReading) []SceneBound {
	// Map label order back to perm for the validated models and all fit models.
	fitByLabel := map[string]int{}
	for i, r := range fit {
		fitByLabel[r.Label] = i
	}
	// Reconstruct per-perm models for the before set (fit-feasible) by
	// re-running buildOrdering without holdout rows effect... buildOrdering
	// already computes baseRows; we keep the validated models for after and
	// rebuild lightweight base-only extrema for every fit-feasible perm via
	// the stored ordering labels.
	var beforeModels []*orderingModel
	for _, or := range fitOrderings {
		perm := make([]int, len(or.OrderLabels))
		for k, lab := range or.OrderLabels {
			perm[k] = fitByLabel[lab]
		}
		beforeModels = append(beforeModels, buildOrdering(o, fit, nil, perm))
	}

	out := make([]SceneBound, 0, len(scene))
	for _, s := range scene {
		sb := SceneBound{Name: s.Name}
		for c := 0; c < 3; c++ {
			sb.Before[c] = aggregateChannel(o, fit, beforeModels, s, c, false)
			sb.After[c] = aggregateChannel(o, fit, validated, s, c, true)
		}
		out = append(out, sb)
	}
	return out
}

func aggregateChannel(o OrderSpec, fit []Record, models []*orderingModel, s SceneReading, c int, validatedOnly bool) ChannelBound {
	m := len(fit)
	cb := ChannelBound{Channel: c, Cap: o.BoundWidthCap}
	lo := math.Inf(1)
	hi := math.Inf(-1)
	stateSet := map[State]bool{}
	los := make([]float64, m)
	for i := range fit {
		los[i] = fit[i].Range[0]
	}
	for _, om := range models {
		if om == nil || !om.fitFeasible {
			continue
		}
		if validatedOnly && !om.validated {
			continue
		}
		so := sceneObjective(o, fit, om.perm, s, c)
		stateSet[so.state] = true
		rows := om.baseRows
		if validatedOnly {
			rows = append(append([]Row{}, om.baseRows...), om.holdRows...)
		}
		minV, maxV, ok := extremum(los, rows, so.coef)
		if !ok {
			continue
		}
		lo = math.Min(lo, minV)
		hi = math.Max(hi, maxV)
	}
	if math.IsInf(lo, 1) {
		cb.States = []State{StateSupported}
		return cb
	}
	cb.Lo = lo
	cb.Hi = hi
	cb.Width = hi - lo
	for st := range stateSet {
		cb.States = append(cb.States, st)
	}
	sort.Slice(cb.States, func(i, j int) bool { return cb.States[i] < cb.States[j] })
	cb.Verified = cb.Width <= o.BoundWidthCap+analysisEps
	return cb
}

// classifyCore is the contradiction oracle used by MUS extraction. It applies
// the same rules but treats <2 fit steps as "incomplete" (not a contradiction).
// A holdout whose density is not bracketed by the retained fit knots is a
// 尺外 coverage/state condition rather than a coexistence conflict: only a
// genuine joint interval/tolerance infeasibility on an interior interpolation
// segment is reported as StageHoldout.
func classifyCore(o OrderSpec, steps []Record) (Stage, string) {
	fit, hold := splitSteps(steps)
	if len(fit) < 2 {
		return StageIncomplete, "拟合阶不足两档，无法建立相邻阶插值标尺"
	}
	anyFit := false
	anyValidated := false
	anyInteriorAttempt := false
	for _, perm := range allPermutations(len(fit)) {
		om := buildOrdering(o, fit, hold, perm)
		if !om.fitFeasible {
			continue
		}
		anyFit = true
		if om.holdoutInterior {
			anyInteriorAttempt = true
		}
		if om.validated {
			anyValidated = true
			break
		}
	}
	if !anyFit {
		return StageFit, "没有共同排列同时满足三通道密度同方向最小间隔与标签区间曝光间隔"
	}
	if len(hold) > 0 && !anyValidated {
		if anyInteriorAttempt {
			return StageHoldout, "拟合标尺存在且留出阶均落在插值区间内，但联合区间/允差约束无解"
		}
		return StageOK, "留出阶未被保留拟合阶的密度区间覆盖（尺外状态），不构成记录间共同标签矛盾"
	}
	return StageOK, "存在可共存的共同标尺"
}

// soloAll computes the per-channel label-pick fit evidence.
func soloAll(o OrderSpec, fit []Record) []SoloFit {
	out := make([]SoloFit, 3)
	for c := 0; c < 3; c++ {
		out[c] = soloChannel(o, fit, c)
	}
	return out
}

func soloChannel(o OrderSpec, fit []Record, c int) SoloFit {
	sf := SoloFit{Channel: c}
	n := len(fit)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		return fit[idx[i]].Density[c] < fit[idx[j]].Density[c]
	})
	for k := 1; k < n; k++ {
		if fit[idx[k]].Density[c]-fit[idx[k-1]].Density[c] < o.MinDensityGap-analysisEps {
			sf.Reason = fmt.Sprintf("通道 %d 的密度排序相邻间隔 %.4f 小于工单最小密度间隔 %.3f", c+1,
				fit[idx[k]].Density[c]-fit[idx[k-1]].Density[c], o.MinDensityGap)
			return sf
		}
	}
	gaps := make([]float64, 0, n-1)
	dg := make([]float64, 0, n-1)
	xv := make([]float64, n)
	prev := 0.0
	for k, p := range idx {
		lo, hi := fit[p].Range[0], fit[p].Range[1]
		var x float64
		if k == 0 {
			x = lo
		} else {
			x = math.Max(lo, prev+o.MinExposureGap)
			gaps = append(gaps, x-prev)
			dg = append(dg, fit[p].Density[c]-fit[idx[k-1]].Density[c])
		}
		if x > hi+analysisEps {
			sf.Reason = fmt.Sprintf("通道 %d 按密度序挑选标签后，阶 %s 需要曝光 %.3f 超出标称区间 [%.3f, %.3f]",
				c+1, fit[p].Label, x, lo, hi)
			return sf
		}
		xv[p] = x
		prev = x
	}
	sf.Feasible = true
	for _, p := range idx {
		sf.OrderLabels = append(sf.OrderLabels, fit[p].Label)
	}
	sf.Assignment = make([]float64, len(sf.OrderLabels))
	for k, p := range idx {
		sf.Assignment[k] = xv[p]
	}
	sf.ExposureGaps = gaps
	sf.DensityGaps = dg
	return sf
}
