package temp

import (
	"context"
	"fmt"
	"image"
	"strings"

	"local/density-wedge/internal/film"
)

const conventionText = "δ = 第一份记录停数 − 第二份记录停数（同一实际曝光）；第二份读数换算到第一份刻度：s₁ = s₂ + δ，并保留每个完整配对支持的全部 δ 范围"

type calibratedCopy struct {
	wo   Copy
	img  *image.NRGBA64
	cal  film.Calibration
	base film.Patch
}

func prepareCopy(c Copy) (*calibratedCopy, error) {
	if len(c.Scan) == 0 {
		return nil, fmt.Errorf("缺少扫描 PNG")
	}
	img, err := film.DecodeScan(c.Scan)
	if err != nil {
		return nil, err
	}
	in := film.Input{Scan: c.Scan, Base: c.Base, Steps: c.Steps, Black: c.Black, White: c.White}
	cal, err := film.Calibrate(in)
	if err != nil {
		return nil, err
	}
	return &calibratedCopy{wo: c, img: img, cal: cal, base: cal.Base}, nil
}

// Compare 执行完整双药温对比。逻辑冲突（无完整配对）返回 Status=conflict
// 的报告且停止温差判读；输入或图像不可用返回错误（HTTP 422）。
func Compare(ctx context.Context, wo WorkOrder) (*Report, error) {
	if err := validate(wo); err != nil {
		return nil, err
	}
	firstName := wo.First.Name
	if firstName == "" {
		firstName = "第一份"
	}
	secondName := wo.Second.Name
	if secondName == "" {
		secondName = "第二份"
	}
	rep := &Report{
		Title: wo.Title, Status: StatusComplete, Convention: conventionText, Gates: wo.Gates,
		FirstScan: wo.First.Scan, SecondScan: wo.Second.Scan,
		FirstCopyName: firstName, SecondCopyName: secondName,
		Pairing:  PairingReport{FeasibleRanges: []OffsetRange{}, Matchings: []PairReport{}, SharedSpots: []SharedSpot{}, ControlReadings: []ControlReadingReport{}},
		Segments: []SegmentReport{}, ScenePoints: []ScenePointReport{},
	}

	first, err := prepareCopy(wo.First)
	if err != nil {
		return nil, fmt.Errorf("第一份扫描：%w", err)
	}
	second, err := prepareCopy(wo.Second)
	if err != nil {
		return nil, fmt.Errorf("第二份扫描：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	pairing, conflicts, err := buildPairing(wo, first, second)
	if err != nil {
		return nil, err
	}
	rep.Pairing = pairing

	if len(pairing.FeasibleRanges) == 0 {
		// 没有完整配对支持任何偏移：指出冲突记录并停止温差判读。
		rep.Status = StatusConflict
		rep.Stopped = true
		rep.Conflicts = conflicts
		if len(rep.Conflicts) == 0 {
			rep.Conflicts = []Conflict{{Kind: "conflict", Message: "不存在获得完整配对支持的偏移范围"}}
		}
		return rep, nil
	}

	for _, seg := range wo.Segments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		gates := wo.Gates
		for c, g := range seg.Gates {
			if g > 0 {
				gates[c] = g
			}
		}
		sr := SegmentReport{
			ID: seg.ID, Label: seg.Label,
			FirstInterval: [2]float64{seg.Lo, seg.Hi}, Width: seg.Hi - seg.Lo,
			Cells: make([]ColorCell, 0, 3),
		}
		for c := 0; c < 3; c++ {
			sr.Cells = append(sr.Cells, analyzeCell(seg, c, gates[c], pairing.FeasibleRanges,
				first.cal.Curves[c], second.cal.Curves[c]))
		}
		sr.OverallVerdict = segmentOverall(sr.Cells)
		rep.Segments = append(rep.Segments, sr)
	}

	for _, sp := range wo.ScenePoints {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rep.ScenePoints = append(rep.ScenePoints, analyzeScenePoint(sp, pairing.FeasibleRanges, first, second))
	}
	return rep, nil
}

func analyzeScenePoint(sp ScenePoint, ranges []OffsetRange, first, second *calibratedCopy) ScenePointReport {
	fr, errF := film.MeasurePatch(first.img, sp.First, first.wo.Black, first.wo.White)
	sr, errS := film.MeasurePatch(second.img, sp.Second, second.wo.Black, second.wo.White)
	out := ScenePointReport{ID: sp.ID, Name: sp.Name, Channels: []SceneChannel{}}
	if errF != nil || errS != nil {
		// 取样失败在 validate 后理论上不会发生；保留一个带错误标记的通道行。
		out.OutOfRuler = true
		return out
	}
	dF := film.Densities(fr.Median, first.base.Median)
	dS := film.Densities(sr.Median, second.base.Median)
	for c := 0; c < 3; c++ {
		fStops, fState := first.cal.Curves[c].Lookup(dF[c])
		sStops, sState := second.cal.Curves[c].Lookup(dS[c])
		ch := SceneChannel{
			Channel: c, FirstStops: fStops, FirstState: uint8(fState),
			SecondStops: sStops, SecondState: uint8(sState),
			DensityFirst: dF, DensitySecond: dS, Converted: []ConvertedRange{},
		}
		if fState != film.Supported || sState != film.Supported {
			out.OutOfRuler = true
		}
		for _, r := range ranges {
			ch.Converted = append(ch.Converted, ConvertedRange{
				Offset: [2]float64{r.Lo, r.Hi},
				Low:    sStops + r.Lo,
				High:   sStops + r.Hi,
			})
		}
		out.Channels = append(out.Channels, ch)
	}
	return out
}

func validate(wo WorkOrder) error {
	if len(wo.First.Scan) == 0 || len(wo.Second.Scan) == 0 {
		return fmt.Errorf("两份扫描的 scan（Base64 PNG）都必须提供")
	}
	if err := validateCopy(wo.First, "第一份"); err != nil {
		return err
	}
	if err := validateCopy(wo.Second, "第二份"); err != nil {
		return err
	}
	for c, g := range wo.Gates {
		if g < 0 || g > 10 {
			return fmt.Errorf("通道 %d 的反差门限须在 0 至 10 密度/停之间", c+1)
		}
	}
	if len(wo.Controls) < 1 || len(wo.Controls) > 24 {
		return fmt.Errorf("第一份控制斑需提供 1 至 24 个")
	}
	if len(wo.Spots) < 1 || len(wo.Spots) > 24 {
		return fmt.Errorf("第二份实物控制斑需提供 1 至 24 个")
	}
	controlIDs := map[string]bool{}
	for i, c := range wo.Controls {
		id := strings.TrimSpace(c.ID)
		if id == "" || len(id) > 64 || controlIDs[id] {
			return fmt.Errorf("第一份控制斑编号为空、过长或重复（第 %d 个）", i+1)
		}
		controlIDs[id] = true
		if err := rectOK(c.Area, "控制斑 "+id, wo.First); err != nil {
			return err
		}
	}
	spotIDs := map[string]bool{}
	for i, s := range wo.Spots {
		id := strings.TrimSpace(s.ID)
		if id == "" || len(id) > 64 || spotIDs[id] {
			return fmt.Errorf("第二份斑号为空、过长或重复（第 %d 个）", i+1)
		}
		spotIDs[id] = true
		if err := rectOK(s.Area, "第二份控制斑 "+id, wo.Second); err != nil {
			return err
		}
	}
	seenEdge := map[[2]string]bool{}
	for i, cand := range wo.Candidates {
		if !controlIDs[cand.First] {
			return fmt.Errorf("候选第 %d 条引用未知第一份控制斑 %q", i+1, cand.First)
		}
		if !spotIDs[cand.Second] {
			return fmt.Errorf("候选第 %d 条引用未知第二份斑号 %q", i+1, cand.Second)
		}
		if cand.Tolerance < 0 || cand.Tolerance > 10 {
			return fmt.Errorf("候选 %s→%s 的停数允差须在 0 至 10 之间", cand.First, cand.Second)
		}
		key := [2]string{cand.First, cand.Second}
		if seenEdge[key] {
			return fmt.Errorf("候选对 %s→%s 重复给出", cand.First, cand.Second)
		}
		seenEdge[key] = true
	}
	if len(wo.Segments) > 12 {
		return fmt.Errorf("检查段最多 12 个")
	}
	segIDs := map[string]bool{}
	for i, seg := range wo.Segments {
		id := strings.TrimSpace(seg.ID)
		if id == "" || segIDs[id] {
			return fmt.Errorf("检查段编号为空或重复（第 %d 个）", i+1)
		}
		segIDs[id] = true
		if !(seg.Hi > seg.Lo) {
			return fmt.Errorf("检查段 %s 必须是非零宽度区间（hi>lo）", id)
		}
		if seg.Lo < -24 || seg.Hi > 24 {
			return fmt.Errorf("检查段 %s 的停数超出 -24 至 24", id)
		}
		for c, g := range seg.Gates {
			if g < 0 || g > 10 {
				return fmt.Errorf("检查段 %s 通道 %d 门限无效", id, c+1)
			}
		}
	}
	if len(wo.ScenePoints) > 16 {
		return fmt.Errorf("场景取样点最多 16 个")
	}
	pointIDs := map[string]bool{}
	for i, sp := range wo.ScenePoints {
		id := strings.TrimSpace(sp.ID)
		if id == "" || pointIDs[id] {
			return fmt.Errorf("场景取样点编号为空或重复（第 %d 个）", i+1)
		}
		pointIDs[id] = true
		if err := rectOK(sp.First, "场景点 "+id+" 第一份", wo.First); err != nil {
			return err
		}
		if err := rectOK(sp.Second, "场景点 "+id+" 第二份", wo.Second); err != nil {
			return err
		}
	}
	return nil
}

func validateCopy(c Copy, side string) error {
	if c.Black >= c.White || c.White-c.Black < 256 || c.White > 65535 {
		return fmt.Errorf("%s扫描黑白码值无效（需 0≤black<white≤65535 且相差至少 256）", side)
	}
	if len(c.Steps) < 3 || len(c.Steps) > 24 {
		return fmt.Errorf("%s阶梯需提供 3 至 24 个拟合阶（控制斑不计入阶梯）", side)
	}
	if c.Base.Width*c.Base.Height < 9 {
		return fmt.Errorf("%s片基矩形至少九个像素", side)
	}
	// 图像尺寸在解码阶段校验；这里先用 PNG 配置拿到边界做矩形校验。
	bounds, err := pngBounds(c.Scan)
	if err != nil {
		return fmt.Errorf("%s扫描图无法读取：%w", side, err)
	}
	if !c.Base.Bounded(bounds) {
		return fmt.Errorf("%s片基矩形超出扫描图", side)
	}
	labels := map[string]bool{}
	for i, st := range c.Steps {
		label := strings.TrimSpace(st.Label)
		if label == "" || len(label) > 96 || labels[label] {
			return fmt.Errorf("%s阶梯标签为空、过长或重复（第 %d 阶）", side, i+1)
		}
		labels[label] = true
		if st.Stops < -24 || st.Stops > 24 {
			return fmt.Errorf("%s阶梯 %s 曝光停数超限", side, label)
		}
		if !st.Area.Bounded(bounds) || st.Area.Width*st.Area.Height < 9 {
			return fmt.Errorf("%s阶梯 %s 的采样矩形超出图像或小于九像素", side, label)
		}
	}
	return nil
}

func rectOK(r film.Rect, what string, c Copy) error {
	bounds, err := pngBounds(c.Scan)
	if err != nil {
		return fmt.Errorf("%s：扫描图无法读取：%w", what, err)
	}
	if !r.Bounded(bounds) || r.Width*r.Height < 9 {
		return fmt.Errorf("%s 矩形超出扫描图或小于九像素", what)
	}
	return nil
}
