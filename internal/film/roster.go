package film

// 备拍阶 robustness planner for the film density workbench.
//
// It implements the work-order rule set on top of the existing scanning
// pipeline: blocks are read with the same sampling rule as the HTTP workflow
// (patch: strict black/white window, >=80% accepted pixels, per-channel
// median transmission, base-relative optical density log10(Tbase/Tblock)).
//
// A roster is the confirmed blocks plus a chosen subset of the ordered
// candidate backup blocks. It is accepted only if, for the intact roster and
// for every single-block withdrawal, the surviving blocks can be rebuilt into
// three monotone colour curves satisfying the existing calibration minimum
// (>=3 knots, adjacent stop gap >= 0.01 and adjacent density gap >= 0.003 per
// channel), every protected scene pixel stays inside the actually measured
// density range of the rebuilt curves, and its converted stops agree with the
// approved ruler within the work-order per-channel tolerance.
//
// Repeated strips of the same nominal exposure are merged into one exposure
//档: with both reads present the knot density is the median of the available
// block densities; after one block is withdrawn the档 is recomputed from the
// surviving read(s).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"sort"
)

// WorkOrder is the planner input. It reuses the film.Input scan vocabulary
// and adds the roster / approved-ruler / protected-coordinate specification.
type WorkOrder struct {
	Name       string           `json:"name,omitempty"`
	Scan       []byte           `json:"scan"`
	Base       Rect             `json:"base"`
	Black      uint16           `json:"black"`
	White      uint16           `json:"white"`
	Crop       Rect             `json:"crop"`
	DisplayMin float64          `json:"display_min"`
	DisplayMax float64          `json:"display_max"`
	Blocks     []WOBlock        `json:"blocks"`
	Protected  []ProtectedPoint `json:"protected"`
	Approved   ApprovedRuler    `json:"approved"`
	Tolerance  [3]float64       `json:"tolerance"`
	MinKnots   int              `json:"min_knots,omitempty"`
	StopGap    float64          `json:"stop_gap,omitempty"`
	DensityGap float64          `json:"density_gap,omitempty"`
}

// WOBlock is one physical step block (实物块). Role is "confirmed" or
// "backup". Order is the work-order sequence used for the tie break; when
// zero the slice index is used. Group identifies repeated strips sharing one
// nominal exposure; when empty blocks are grouped by exact Stops value.
type WOBlock struct {
	ID    string  `json:"id"`
	Label string  `json:"label,omitempty"`
	Area  Rect    `json:"area"`
	Stops float64 `json:"stops"`
	Role  string  `json:"role"`
	Group string  `json:"group,omitempty"`
	Order int     `json:"order,omitempty"`
}

type ProtectedPoint struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Name string `json:"name,omitempty"`
}

type ApprovedRuler struct {
	Curves [3]Curve `json:"curves"`
}

type BlockReadingReport struct {
	ID                  string  `json:"id"`
	Label               string  `json:"label"`
	Role                string  `json:"role"`
	Group               string  `json:"group"`
	Order               int     `json:"order"`
	Stops               float64 `json:"stops"`
	Area                Rect    `json:"area"`
	Pixels              int     `json:"pixels"`
	Accepted            [3]int  `json:"accepted"`
	MedianTransmission  RGB     `json:"median_transmission"`
	BaseRelativeDensity RGB     `json:"base_relative_density"`
}

type PointCheck struct {
	Name           string  `json:"name"`
	X              int     `json:"x"`
	Y              int     `json:"y"`
	Channel        int     `json:"channel"`
	ChannelName    string  `json:"channel_name"`
	Raw            uint16  `json:"raw"`
	Density        float64 `json:"density"`
	InRange        bool    `json:"in_range"`
	NewStops       float64 `json:"new_stops"`
	NewState       string  `json:"new_state"`
	ApprovedStops  float64 `json:"approved_stops"`
	ApprovedState  string  `json:"approved_state"`
	DeltaStops     float64 `json:"delta_stops"`
	ToleranceStops float64 `json:"tolerance_stops"`
	TolOK          bool    `json:"tol_ok"`
	Pass           bool    `json:"pass"`
	Reason         string  `json:"reason,omitempty"`
}

type Scenario struct {
	Kind       string       `json:"kind"` // "intact" or "lost"
	LostID     string       `json:"lost_id,omitempty"`
	LostRole   string       `json:"lost_role,omitempty"`
	Survivors  []string     `json:"survivor_ids"`
	OK         bool         `json:"ok"`
	CurveError string       `json:"curve_error,omitempty"`
	Knots      [3]Curve     `json:"knots"`
	Checks     []PointCheck `json:"checks"`
	Failures   []PointCheck `json:"failures"`
}

type PlanReport struct {
	WorkOrderName          string               `json:"work_order_name"`
	Feasible               bool                 `json:"feasible"`
	MinBackupCount         int                  `json:"min_backup_count"`
	ChosenBackupIDs        []string             `json:"chosen_backup_ids"`
	ChosenBackupByOrder    []string             `json:"chosen_backup_in_workorder_order"`
	RosterIDs              []string             `json:"roster_ids"`
	TiedMinBackupSets      [][]string           `json:"tied_min_backup_sets"`
	ConfirmedIDs           []string             `json:"confirmed_ids"`
	CandidateIDsInOrder    []string             `json:"candidate_ids_in_workorder_order"`
	BlockReadings          []BlockReadingReport `json:"block_readings"`
	BaseMedianTransmission RGB                  `json:"base_median_transmission"`
	ChosenScenarios        []Scenario           `json:"chosen_roster_scenarios"`
	MaxRosterScenarios     []Scenario           `json:"max_roster_scenarios,omitempty"`
	SubsetsEvaluated       int                  `json:"subsets_evaluated"`
	PositiveWidth          int                  `json:"positive_width,omitempty"`
	PositiveHeight         int                  `json:"positive_height,omitempty"`
	PositiveBitDepth       int                  `json:"positive_bit_depth,omitempty"`
	PositivePNG            []byte               `json:"-"`
	Notes                  []string             `json:"notes,omitempty"`
}

// LoadWorkOrder decodes a work-order JSON document.
func LoadWorkOrder(data []byte) (WorkOrder, error) {
	var wo WorkOrder
	if err := json.Unmarshal(data, &wo); err != nil {
		return WorkOrder{}, fmt.Errorf("工单 JSON 解析失败：%w", err)
	}
	if len(wo.Scan) == 0 {
		return WorkOrder{}, fmt.Errorf("工单缺少 scan（base64 PNG）")
	}
	if wo.Black >= wo.White || wo.White-wo.Black < 256 {
		return WorkOrder{}, fmt.Errorf("扫描黑白点至少相差 256 级")
	}
	if len(wo.Blocks) < 1 {
		return WorkOrder{}, fmt.Errorf("工单没有阶梯块")
	}
	if len(wo.Approved.Curves) != 3 || len(wo.Approved.Curves[0]) < 3 {
		return WorkOrder{}, fmt.Errorf("批准标尺需要三通道且每通道至少三个节点")
	}
	return wo, nil
}

func (wo WorkOrder) defaults() WorkOrder {
	if wo.MinKnots <= 0 {
		wo.MinKnots = 3
	}
	if wo.StopGap <= 0 {
		wo.StopGap = 0.01
	}
	if wo.DensityGap <= 0 {
		wo.DensityGap = 0.003
	}
	return wo
}

func stateName(e Estimate) string {
	switch e {
	case Supported:
		return "supported"
	case Below:
		return "below"
	case Above:
		return "above"
	default:
		return "clipped"
	}
}

type blockReading struct {
	block   WOBlock
	patch   Patch
	density RGB
}

// preparedWorkOrder holds the decoded scan and every physical block reading.
type preparedWorkOrder struct {
	wo       WorkOrder
	img      *image.NRGBA64
	base     Patch
	readings map[string]blockReading
	reports  []BlockReadingReport
}

// prepareWorkOrder decodes the scan and applies the existing sampling rule to
// the base rectangle and every work-order block.
func prepareWorkOrder(raw WorkOrder) (*preparedWorkOrder, error) {
	wo := raw.defaults()
	img, err := decode(wo.Scan)
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	if !wo.Base.bounded(bounds) || wo.Base.Width*wo.Base.Height < 9 {
		return nil, fmt.Errorf("片基矩形超出扫描图或小于九像素")
	}
	if !wo.Crop.bounded(bounds) {
		return nil, fmt.Errorf("场景框超出扫描图")
	}
	basePatch, err := patch(img, wo.Base, wo.Black, wo.White)
	if err != nil {
		return nil, fmt.Errorf("片基取样失败：%w", err)
	}
	readings := make(map[string]blockReading, len(wo.Blocks))
	reports := make([]BlockReadingReport, 0, len(wo.Blocks))
	seenIDs := map[string]bool{}
	for i, b := range wo.Blocks {
		id := b.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i+1)
			b.ID = id
		}
		if seenIDs[id] {
			return nil, fmt.Errorf("实物块号重复：%s", id)
		}
		seenIDs[id] = true
		if b.Order == 0 {
			b.Order = i + 1
		}
		if !b.Area.bounded(bounds) || b.Area.Width*b.Area.Height < 9 {
			return nil, fmt.Errorf("阶梯块 %s 超出图像或小于九像素", id)
		}
		pr, err := patch(img, b.Area, wo.Black, wo.White)
		if err != nil {
			return nil, fmt.Errorf("阶梯块 %s：%w", id, err)
		}
		d := densities(pr.Median, basePatch.Median)
		readings[id] = blockReading{block: b, patch: pr, density: d}
		label := b.Label
		if label == "" {
			label = id
		}
		reports = append(reports, BlockReadingReport{
			ID: id, Label: label, Role: b.Role, Group: wo.groupKey(b), Order: b.Order,
			Stops: b.Stops, Area: b.Area, Pixels: pr.Pixels, Accepted: pr.Accepted,
			MedianTransmission: pr.Median, BaseRelativeDensity: d,
		})
	}
	return &preparedWorkOrder{wo: wo, img: img, base: basePatch, readings: readings, reports: reports}, nil
}

// EvaluateRosterScenarios runs the intact roster plus every single-block
// withdrawal for an explicit ordered list of physical block IDs. This backs
// the "withdraw one block by physical number and re-check" review path.
func EvaluateRosterScenarios(raw WorkOrder, roster []string) ([]Scenario, error) {
	prep, err := prepareWorkOrder(raw)
	if err != nil {
		return nil, err
	}
	for _, id := range roster {
		if _, ok := prep.readings[id]; !ok {
			return nil, fmt.Errorf("名单包含未知实物块号 %s", id)
		}
	}
	scs := []Scenario{prep.wo.evaluateScenario(prep.img, prep.base, prep.readings, roster, "")}
	for _, id := range roster {
		scs = append(scs, prep.wo.evaluateScenario(prep.img, prep.base, prep.readings, roster, id))
	}
	return scs, nil
}

// PlanRoster runs the full minimum-backup selection and every robustness
// scenario. The returned report carries the rendered 16-bit positive PNG for
// the chosen intact roster (same inversion path as the production workflow).
func PlanRoster(raw WorkOrder) (*PlanReport, error) {
	prep, err := prepareWorkOrder(raw)
	if err != nil {
		return nil, err
	}
	wo := prep.wo
	img, basePatch, readings := prep.img, prep.base, prep.readings
	reports := prep.reports

	var confirmed, candidates []string
	for _, b := range wo.Blocks {
		switch b.Role {
		case "confirmed":
			confirmed = append(confirmed, b.ID)
		case "backup":
			candidates = append(candidates, b.ID)
		default:
			return nil, fmt.Errorf("块 %s 的 role 必须是 confirmed 或 backup", b.ID)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return readings[candidates[i]].block.Order < readings[candidates[j]].block.Order
	})
	sort.SliceStable(confirmed, func(i, j int) bool {
		return readings[confirmed[i]].block.Order < readings[confirmed[j]].block.Order
	})

	evaluate := func(roster []string) []Scenario {
		scs := []Scenario{wo.evaluateScenario(img, basePatch, readings, roster, "")}
		for _, id := range roster {
			scs = append(scs, wo.evaluateScenario(img, basePatch, readings, roster, id))
		}
		return scs
	}
	allOK := func(scs []Scenario) bool {
		for _, s := range scs {
			if !s.OK {
				return false
			}
		}
		return true
	}

	rep := &PlanReport{
		WorkOrderName:          wo.Name,
		ConfirmedIDs:           confirmed,
		CandidateIDsInOrder:    candidates,
		BlockReadings:          reports,
		BaseMedianTransmission: basePatch.Median,
	}

	m := len(candidates)
	if m > 20 {
		return nil, fmt.Errorf("备阶候选 %d 个过多（穷举上限 20）", m)
	}
	var chosen []string
	var tied [][]string
	minK := -1
	for k := 0; k <= m; k++ {
		var feasible [][]string
		enumerateCombinations(m, k, func(idx []int) {
			rep.SubsetsEvaluated++
			subset := make([]string, k)
			for j, ci := range idx {
				subset[j] = candidates[ci]
			}
			roster := append(append([]string{}, confirmed...), subset...)
			if allOK(evaluate(roster)) {
				feasible = append(feasible, append([]string{}, subset...))
			}
		})
		if len(feasible) > 0 {
			minK = k
			chosen = feasible[0] // combinations are lexicographic in work-order order
			tied = feasible
			break
		}
	}

	if minK < 0 {
		rep.Feasible = false
		maxRoster := append(append([]string{}, confirmed...), candidates...)
		rep.MaxRosterScenarios = evaluate(maxRoster)
		rep.Notes = append(rep.Notes, "全部候选备阶都纳入后仍无合格名单；MaxRosterScenarios 给出造成失败的丢阶与受影响坐标/颜色。")
		return rep, nil
	}

	rep.Feasible = true
	rep.MinBackupCount = minK
	rep.ChosenBackupIDs = chosen
	rep.ChosenBackupByOrder = orderIDs(readings, chosen)
	rep.TiedMinBackupSets = tied
	roster := append(append([]string{}, confirmed...), chosen...)
	rep.RosterIDs = orderIDs(readings, roster)
	rep.ChosenScenarios = evaluate(roster)

	// Same roster must render the positive directly through the production
	// inversion path, using the intact merged curve.
	intact := rep.ChosenScenarios[0]
	cal := Calibration{Base: basePatch, Curves: intact.Knots}
	in := Input{
		Scan: wo.Scan, Base: wo.Base, Crop: wo.Crop, Black: wo.Black, White: wo.White,
		DisplayMin: wo.DisplayMin, DisplayMax: wo.DisplayMax,
	}
	rr, err := invert(context.Background(), img, in, cal)
	if err != nil {
		return nil, fmt.Errorf("名单无法直接出正片：%w", err)
	}
	rep.PositivePNG = rr.Positive
	if cfg, err := png.DecodeConfig(bytes.NewReader(rr.Positive)); err == nil {
		rep.PositiveWidth, rep.PositiveHeight = cfg.Width, cfg.Height
	}
	if pm, err := png.Decode(bytes.NewReader(rr.Positive)); err == nil {
		switch pm.(type) {
		case *image.NRGBA64, *image.RGBA64:
			rep.PositiveBitDepth = 16
		}
	}
	rep.Notes = append(rep.Notes, fmt.Sprintf("选定名单在完好及 %d 次单块撤下情景下全部通过制尺与保护像素容差检查。", len(roster)))
	return rep, nil
}

func (wo WorkOrder) groupKey(b WOBlock) string {
	if b.Group != "" {
		return b.Group
	}
	return fmt.Sprintf("stops:%g", b.Stops)
}

func orderIDs(readings map[string]blockReading, ids []string) []string {
	out := append([]string{}, ids...)
	sort.SliceStable(out, func(i, j int) bool {
		return readings[out[i]].block.Order < readings[out[j]].block.Order
	})
	return out
}

// evaluateScenario builds the merged curves for one withdrawal and runs all
// protected-pixel gates. lost=="" denotes the intact roster.
func (wo WorkOrder) evaluateScenario(img *image.NRGBA64, base Patch, readings map[string]blockReading, roster []string, lost string) Scenario {
	s := Scenario{Kind: "intact", Survivors: append([]string{}, roster...),
		Checks: []PointCheck{}, Failures: []PointCheck{}}
	if lost != "" {
		s.Kind = "lost"
		s.LostID = lost
		if r, ok := readings[lost]; ok {
			s.LostRole = r.block.Role
		}
		s.Survivors = s.Survivors[:0]
		for _, id := range roster {
			if id != lost {
				s.Survivors = append(s.Survivors, id)
			}
		}
	}
	groups := map[string][]string{}
	var groupOrder []string
	for _, id := range s.Survivors {
		r, ok := readings[id]
		if !ok {
			s.OK = false
			s.CurveError = fmt.Sprintf("名单包含未知块号 %s", id)
			return s
		}
		key := wo.groupKey(r.block)
		if _, exists := groups[key]; !exists {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], id)
	}
	sort.Slice(groupOrder, func(i, j int) bool {
		return readings[groups[groupOrder[i]][0]].block.Stops < readings[groups[groupOrder[j]][0]].block.Stops
	})

	var knots [3]Curve
	for _, key := range groupOrder {
		members := groups[key]
		first := readings[members[0]].block
		for c := 0; c < 3; c++ {
			vals := make([]float64, 0, len(members))
			for _, id := range members {
				vals = append(vals, readings[id].density[c])
			}
			knots[c] = append(knots[c], Knot{
				Label:   key,
				Stops:   first.Stops,
				Density: median(vals), // 重复试片合用可用读数的中位密度
			})
		}
	}
	s.Knots = knots
	if err := validateMergedCurves(knots, wo.MinKnots, wo.StopGap, wo.DensityGap); err != nil {
		s.OK = false
		s.CurveError = err.Error()
		return s
	}

	chName := [3]string{"R", "G", "B"}
	for _, p := range wo.Protected {
		if p.X < 0 || p.Y < 0 || p.X >= img.Bounds().Dx() || p.Y >= img.Bounds().Dy() {
			for c := 0; c < 3; c++ {
				ck := PointCheck{Name: p.Name, X: p.X, Y: p.Y, Channel: c, ChannelName: chName[c], Pass: false, Reason: "保护坐标超出扫描图"}
				s.Checks = append(s.Checks, ck)
				s.Failures = append(s.Failures, ck)
			}
			continue
		}
		raw := channels(img.NRGBA64At(p.X, p.Y))
		for c := 0; c < 3; c++ {
			ck := PointCheck{Name: p.Name, X: p.X, Y: p.Y, Channel: c, ChannelName: chName[c], Raw: raw[c], ToleranceStops: wo.Tolerance[c]}
			v := raw[c]
			if v <= wo.Black || v >= wo.White {
				ck.Pass = false
				ck.Reason = "场景像素触及扫描黑白界限（Clipped），无法测得密度"
				ck.NewState = "clipped"
				s.Checks = append(s.Checks, ck)
				s.Failures = append(s.Failures, ck)
				continue
			}
			d := density(transmission(v, wo.Black, wo.White), base.Median[c])
			ck.Density = d
			curve := knots[c]
			dmin, dmax := curve[0].Density, curve[len(curve)-1].Density
			ck.InRange = d >= dmin-1e-9 && d <= dmax+1e-9
			newStops, newState := curve.lookup(d)
			ck.NewStops, ck.NewState = newStops, stateName(newState)
			appStops, appState := wo.Approved.Curves[c].lookup(d)
			ck.ApprovedStops, ck.ApprovedState = appStops, stateName(appState)
			ck.DeltaStops = math.Abs(newStops - appStops)
			ck.TolOK = ck.DeltaStops <= wo.Tolerance[c]+1e-12
			switch {
			case !ck.InRange:
				ck.Pass = false
				if d < dmin {
					ck.Reason = fmt.Sprintf("密度 %.6f 低于本标尺最低节点密度 %.6f（低密界外，换算被钳到 %.3f 停）", d, dmin, curve[0].Stops)
				} else {
					ck.Reason = fmt.Sprintf("密度 %.6f 高于本标尺最高节点密度 %.6f（高密界外，换算被钳到 %.3f 停）", d, dmax, curve[len(curve)-1].Stops)
				}
			case newState != Supported:
				ck.Pass = false
				ck.Reason = "逆解状态非 Supported"
			case appState != Supported:
				ck.Pass = false
				ck.Reason = "批准标尺不覆盖该像素密度"
			case !ck.TolOK:
				ck.Pass = false
				ck.Reason = fmt.Sprintf("换算档差 %.4f 停 > 容差 %.4f 停（新 %.4f vs 批准 %.4f）", ck.DeltaStops, wo.Tolerance[c], newStops, appStops)
			default:
				ck.Pass = true
			}
			s.Checks = append(s.Checks, ck)
			if !ck.Pass {
				s.Failures = append(s.Failures, ck)
			}
		}
	}
	s.OK = len(s.Failures) == 0
	return s
}

func validateMergedCurves(curves [3]Curve, minKnots int, stopGap, densityGap float64) error {
	if len(curves[0]) < minKnots {
		return fmt.Errorf("合并重复档后只剩 %d 个有效曝光档，低于最低 %d 档", len(curves[0]), minKnots)
	}
	for c, line := range curves {
		for i := 1; i < len(line); i++ {
			ds := line[i].Stops - line[i-1].Stops
			dd := line[i].Density - line[i-1].Density
			if ds < stopGap {
				return fmt.Errorf("通道 %d：相邻曝光档 %s(%g) 与 %s(%g) 间隔 %.4f < %.2f 停", c+1, line[i-1].Label, line[i-1].Stops, line[i].Label, line[i].Stops, ds, stopGap)
			}
			if dd < densityGap {
				return fmt.Errorf("通道 %d：档 %s 与 %s 密度差 %.6f < %.4f，不形成可区分单调曲线", c+1, line[i-1].Label, line[i].Label, dd, densityGap)
			}
		}
	}
	return nil
}

// enumerateCombinations calls fn with every k-element index combination of n
// in lexicographic order.
func enumerateCombinations(n, k int, fn func([]int)) {
	if k == 0 {
		fn([]int{})
		return
	}
	idx := make([]int, k)
	var rec func(start, depth int)
	rec = func(start, depth int) {
		if depth == k {
			out := append([]int{}, idx...)
			fn(out)
			return
		}
		// remaining positions must fit
		for v := start; v <= n-(k-depth); v++ {
			idx[depth] = v
			rec(v+1, depth+1)
		}
	}
	rec(0, 0)
}

// WriteReportJSON marshals a plan report; the rendered PNG bytes are excluded
// from the JSON (the CLI writes them as a separate .png file).
func WriteReportJSON(rep *PlanReport) ([]byte, error) {
	out, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
