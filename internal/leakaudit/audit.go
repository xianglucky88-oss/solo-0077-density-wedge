package leakaudit

import (
	"context"
	"fmt"
	"image"
	"math"

	"local/density-wedge/internal/film"
)

const (
	RoleFit     = "fit"
	RoleHoldout = "holdout"

	StatusRetained  = "retained"
	StatusDiscarded = "discarded"

	VerdictLeak      = "leak"
	VerdictClean     = "clean"
	VerdictAmbiguous = "ambiguous"

	StatusIssued     = "issued"
	StatusStopped    = "stopped"
	StatusUnverified = "unverified"
)

func (r Interval) contains(v float64) bool { return v >= r.Min && v <= r.Max }

func rectBounded(r film.Rect, b image.Rectangle) bool {
	return r.Width > 0 && r.Height > 0 &&
		r.X >= b.Min.X && r.Y >= b.Min.Y &&
		r.X+r.Width <= b.Max.X && r.Y+r.Height <= b.Max.Y
}

func validateInput(in Input) error {
	if in.White <= in.Black || in.White-in.Black < 256 {
		return fmt.Errorf("扫描黑白码值无效：白位至少比黑位大 256")
	}
	if len(in.Scan) == 0 {
		return fmt.Errorf("缺少扫描 PNG")
	}
	if len(in.Seams) == 0 || len(in.Seams) > 8 {
		return fmt.Errorf("夹缝数量须为 1 至 8 段")
	}
	seenSeam := map[string]bool{}
	for _, s := range in.Seams {
		if s.ID == "" || len(s.ID) > 64 || seenSeam[s.ID] {
			return fmt.Errorf("夹缝标识为空、过长或重复")
		}
		seenSeam[s.ID] = true
		if s.Range.Width <= 0 || s.Range.Height <= 0 {
			return fmt.Errorf("夹缝 %s 的标定范围无效", s.ID)
		}
	}
	if in.MaxActive < 1 || in.MaxActive > len(in.Seams) {
		return fmt.Errorf("同时漏光夹缝数上限须在 1 至夹缝数之间")
	}
	if len(in.Witnesses) == 0 {
		return fmt.Errorf("至少需要一个见证点")
	}
	seenWitness := map[string]bool{}
	for _, w := range in.Witnesses {
		if w.ID == "" || len(w.ID) > 64 || seenWitness[w.ID] {
			return fmt.Errorf("见证点标识为空、过长或重复")
		}
		seenWitness[w.ID] = true
	}
	for c := 0; c < 3; c++ {
		if !validInterval(in.LeakRanges[c]) || !validInterval(in.CleanRanges[c]) {
			return fmt.Errorf("通道 %d 的确认漏光/干净透过率区间无效", c+1)
		}
	}
	if len(in.Stages) < 2 {
		return fmt.Errorf("至少需要一个拟合阶和一个独立留出阶")
	}
	hasFit, hasHoldout := false, false
	for _, st := range in.Stages {
		if st.Role != RoleFit && st.Role != RoleHoldout {
			return fmt.Errorf("阶 %s 的角色只能是 fit 或 holdout", st.ID)
		}
		if st.ID == "" || st.MinPixels <= 0 || st.Area.Width <= 0 || st.Area.Height <= 0 {
			return fmt.Errorf("阶 %s 的采样区域或最低面积无效", st.ID)
		}
		if math.IsNaN(st.Stops) || st.Stops < -24 || st.Stops > 24 {
			return fmt.Errorf("阶 %s 的曝光停数无效", st.ID)
		}
		if st.Role == RoleFit {
			hasFit = true
		} else {
			hasHoldout = true
		}
	}
	if !hasFit || !hasHoldout {
		return fmt.Errorf("必须同时提供拟合阶与独立留出阶")
	}
	if in.HoldoutTolerance <= 0 || in.HoldoutTolerance > 10 {
		return fmt.Errorf("留出阶曝光误差容限须在 (0,10] 停之间")
	}
	if in.DisplayMin < -30 || in.DisplayMax > 30 || in.DisplayMax-in.DisplayMin < 0.1 {
		return fmt.Errorf("显示曝光范围应在 -30 至 30 停之间且间距至少 0.1")
	}
	return nil
}

func validInterval(r Interval) bool {
	return !math.IsNaN(r.Min) && !math.IsNaN(r.Max) && r.Min >= 0 && r.Max <= 1 && r.Min <= r.Max
}

func Audit(ctx context.Context, in Input) (Report, error) {
	if err := validateInput(in); err != nil {
		return Report{}, err
	}
	img, err := decodeScan(in.Scan)
	if err != nil {
		return Report{}, err
	}
	b := img.Bounds()
	if !rectBounded(in.Base, b) || !rectBounded(in.Crop, b) {
		return Report{}, fmt.Errorf("片基或场景裁切框超出扫描图")
	}
	for _, s := range in.Seams {
		if !rectBounded(s.Range, b) {
			return Report{}, fmt.Errorf("夹缝 %s 的标定范围超出扫描图", s.ID)
		}
	}
	for _, w := range in.Witnesses {
		area := w.Sample
		if area.Width == 0 || area.Height == 0 {
			area = film.Rect{X: w.Point.X, Y: w.Point.Y, Width: 1, Height: 1}
		}
		if !rectBounded(area, b) {
			return Report{}, fmt.Errorf("见证点 %s 的采样区超出扫描图", w.ID)
		}
	}
	for _, st := range in.Stages {
		if !rectBounded(st.Area, b) {
			return Report{}, fmt.Errorf("阶 %s 的采样区超出扫描图", st.ID)
		}
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}

	a := &auditor{in: in, img: img}
	a.report.InputSummary = InputSummary{Width: b.Dx(), Height: b.Dy(), SeamCount: len(in.Seams), MaxActive: in.MaxActive}

	base, err := sampleArea(img, in.Base, in.Black, in.White, true)
	if err != nil {
		return Report{}, fmt.Errorf("片基取样失败：%w", err)
	}
	a.baseT = base.MedianT
	a.report.Base = PatchSummary{MedianT: base.MedianT, Pixels: in.Base.Width * in.Base.Height}

	a.classifyWitnesses()
	allEvaluated := a.evaluate(nil)
	a.addStageImpacts(allEvaluated)
	a.report.Combinations = comboReports(allEvaluated)
	for _, c := range allEvaluated {
		if c.Report.Compatible {
			a.report.CompatibleCount++
		}
	}
	if a.report.CompatibleCount == 0 {
		a.report.Status = StatusStopped
		a.report.TrustedPositive = false
		a.report.Contradictions = a.contradictions()
		return a.report, nil
	}

	compat := compatibleEvaluated(allEvaluated)
	a.report.CandidateSeamIDs = candidateSeamIDs(compat)
	if err := a.sampleStages(); err != nil {
		return Report{}, err
	}
	curves, err := buildCurves(a.report.Stages)
	if err != nil {
		return Report{}, err
	}
	a.report.Curves = curves
	a.evaluateHoldouts()
	a.report.PassedHoldouts = passedHoldoutIDs(a.report.Stages)
	a.report.TrustedPositive = len(a.report.PassedHoldouts) > 0
	if a.report.TrustedPositive {
		a.report.Status = StatusIssued
	} else {
		a.report.Status = StatusUnverified
	}
	if err := a.renderScene(ctx, compat, curves); err != nil {
		return Report{}, err
	}
	return a.report, nil
}
