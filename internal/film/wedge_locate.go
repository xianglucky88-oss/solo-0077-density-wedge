package film

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
)

type envelope struct {
	source string // circle | auto
	label  string
	rect   Rect
}

func (e envelope) sourceName() string {
	if e.source == "circle" {
		if e.label != "" {
			return "circle:" + e.label
		}
		return "circle"
	}
	return e.source
}

type refPoint struct {
	rec  ReferenceRecord
	x, y float64
	t, q float64
}

type sampledSlot struct {
	q       int
	block   Rect
	center  PointF
	patch   Patch
	density RGB
	ok      bool
	reason  string
	mad     float64
}

type lattice struct {
	env     envelope
	axis    axisInfo
	first   float64 // 规范编号 0 槽中心沿轴坐标
	pitch   float64
	count   int
	samples []sampledSlot
	madSum  float64
	failed  int
}

// Analyze runs the full locate/arbitration pipeline without publishing an inverse.
func Analyze(ctx context.Context, order WedgeWorkOrder) (*LocateResult, error) {
	o := order.normalize()
	img, err := decode(o.Scan)
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	if err := validateOrder(o, bounds); err != nil {
		return nil, err
	}
	base, err := patch(img, o.Base, o.Black, o.White)
	if err != nil {
		return nil, fmt.Errorf("片基：%w", err)
	}

	refs := make([]refPoint, 0, len(o.References))
	for _, r := range o.References {
		x, y := r.center()
		refs = append(refs, refPoint{rec: r, x: x, y: y})
	}

	envelopes := make([]envelope, 0, len(o.Strips)+4)
	for i, s := range o.Strips {
		label := s.Label
		if label == "" {
			label = fmt.Sprintf("窄条%d", i+1)
		}
		envelopes = append(envelopes, envelope{source: "circle", label: label, rect: s.Rect})
	}
	for _, br := range detectStripBands(img, o.PitchMax) {
		envelopes = append(envelopes, envelope{source: "auto", rect: br})
	}

	if len(refs) >= 2 && !referenceGeometryFeasible(o, envelopes, refs) {
		return nil, fmt.Errorf("相邻参考阶的定位位置不符合共同阶距范围 %.0f–%.0f 像素与位置容差 %.1f 像素",
			o.PitchMin, o.PitchMax, o.PositionTolerance)
	}

	var candidates []*WedgeCandidate
	for _, env := range envelopes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidates = append(candidates, searchEnvelope(ctx, o, img, base, env, refs)...)
	}

	// 同一归属签名（同一组原位采样块、方向、格距）只保留质量最好的一份。
	byID := map[string]*WedgeCandidate{}
	for _, c := range candidates {
		old, ok := byID[c.ID]
		if !ok || candidateBetter(c, old) > 0 {
			byID[c.ID] = c
		}
	}
	merged := make([]*WedgeCandidate, 0, len(byID))
	for _, c := range byID {
		merged = append(merged, c)
	}
	// 签名不同但描述同一条物理格网（圈选框与自动检出框的垂直内缩差异会产生
	// 略不同的整数块）时，按槽中心重合度再做一次归属合并；真正平行的不同条带保留。
	merged = collapseAttributions(merged)
	sort.SliceStable(merged, func(i, j int) bool { return candidateBetter(merged[i], merged[j]) > 0 })
	for i, c := range merged {
		c.Rank = i + 1
	}

	res := &LocateResult{
		Status:      wedgeStatusUnresolved,
		ImageWidth:  bounds.Dx(),
		ImageHeight: bounds.Dy(),
		Candidates:  merged,
		Warnings:    []string{},
	}

	var pool []*WedgeCandidate
	for _, c := range merged {
		if c.fitOK && c.eligible {
			pool = append(pool, c)
		}
	}
	if len(pool) == 0 {
		res.Status = wedgeStatusUnresolved
		for _, c := range merged {
			for _, reason := range c.Reasons {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s：%s", c.ID, reason))
			}
		}
		if len(res.Warnings) == 0 {
			res.Warnings = append(res.Warnings, "未找到满足密度可分辨性与缺失上限的连续阶梯槽位")
		}
		return res, nil
	}

	top := pool[0]
	var tied []*WedgeCandidate
	for _, c := range pool {
		// 同分指仲裁实质指标完全持平（核对结论、可信拟合阶数、残差与对齐质量）；
		// 仅 ID 不同的重复归属已在签名去重阶段合并。
		if sameArbitrationScore(c, top) {
			tied = append(tied, c)
		}
	}
	if len(tied) == 1 {
		res.Status = wedgeStatusReady
		res.Selected = tied[0]
	} else {
		res.Status = wedgeStatusAmbiguous
		res.Tied = tied
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("有 %d 个候选同分（通过独立核对且可信拟合阶数相同）但槽位归属不同，已给出原位坐标；人工确认前不发布新逆解", len(tied)))
	}
	return res, nil
}

// Locate 执行定位；唯一最优候选时直接发布其逆解报告。
func Locate(ctx context.Context, order WedgeWorkOrder) (*LocateResult, error) {
	res, err := Analyze(ctx, order)
	if err != nil {
		return nil, err
	}
	if res.Status == wedgeStatusReady && res.Selected != nil {
		report, err := publishCandidate(ctx, order, res.Selected)
		if err != nil {
			return nil, fmt.Errorf("发布候选 %s 的逆解失败：%w", res.Selected.ID, err)
		}
		res.Report = &report
	}
	return res, nil
}

// Confirm 按候选 ID 发布人工确认后的逆解（同分歧义的确认入口）。
func Confirm(ctx context.Context, order WedgeWorkOrder, candidateID string) (Report, error) {
	res, err := Analyze(ctx, order)
	if err != nil {
		return Report{}, err
	}
	for _, c := range res.Candidates {
		if c.ID == candidateID {
			if !c.fitOK {
				return Report{}, fmt.Errorf("候选 %s 的密度曲线未通过可分辨单调校验，不能发布", candidateID)
			}
			return publishCandidate(ctx, order, c)
		}
	}
	ids := make([]string, 0, len(res.Candidates))
	for _, c := range res.Candidates {
		ids = append(ids, c.ID)
	}
	return Report{}, fmt.Errorf("未找到候选 %q；可用候选：%s", candidateID, strings.Join(ids, ", "))
}

func publishCandidate(ctx context.Context, order WedgeWorkOrder, c *WedgeCandidate) (Report, error) {
	in := Input{
		Scan:       order.Scan,
		Base:       order.Base,
		Crop:       order.Crop,
		Black:      order.Black,
		White:      order.White,
		DisplayMin: order.DisplayMin,
		DisplayMax: order.DisplayMax,
		Steps:      c.steps,
	}
	return Process(ctx, in)
}

// sameArbitrationScore 判断两个候选在仲裁评分上是否持平（忽略确定性 ID 兜底）。
func sameArbitrationScore(a, b *WedgeCandidate) bool {
	if a.ChecksPassed != b.ChecksPassed || a.FitCount != b.FitCount {
		return false
	}
	const eps = 1e-9
	return math.Abs(a.MaxResidual-b.MaxResidual) <= eps &&
		math.Abs(a.madSum-b.madSum) <= eps &&
		math.Abs(a.margin-b.margin) <= eps &&
		math.Abs(a.mapErr-b.mapErr) <= eps
}

// candidateBetter 按仲裁优先级比较：可拟合/未超缺失上限 → 通过独立核对 → 可信拟合阶最多
// → 核对残差小 → 采样对齐质量 → 密度余量 → 映射误差 → ID 确定性兜底。
func candidateBetter(a, b *WedgeCandidate) int {
	cmpBool := func(x, y bool) int {
		if x == y {
			return 0
		}
		if x {
			return 1
		}
		return -1
	}
	for _, step := range []func() int{
		func() int { return cmpBool(a.eligible && a.fitOK, b.eligible && b.fitOK) },
		func() int { return cmpBool(a.ChecksPassed, b.ChecksPassed) },
		func() int { return compareInt(a.FitCount, b.FitCount) },
		func() int { return compareFloat(-a.MaxResidual, -b.MaxResidual) },
		func() int { return compareFloat(-a.madSum, -b.madSum) },
		func() int { return compareFloat(a.margin, b.margin) },
		func() int { return compareFloat(-a.mapErr, -b.mapErr) },
		func() int { return compareInt(sourceRank(a), sourceRank(b)) },
		func() int { return strings.Compare(a.ID, b.ID) },
	} {
		if d := step(); d != 0 {
			return d
		}
	}
	return 0
}

// sourceRank 让工单显式圈选的窄条在同质量归属上优先于全图自动检出。
func sourceRank(c *WedgeCandidate) int {
	switch {
	case strings.HasPrefix(c.Source, "circle"):
		return 2
	case c.Source == "reference":
		return 3
	default:
		return 1
	}
}

func compareInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
func compareFloat(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// collapseAttributions 合并描述同一物理格网的候选（不同圈选/检出包络导致的块尺寸
// 微差），每个归属保留仲裁表现最好的代表；平行的不同条带因槽中心不重合而保留。
func collapseAttributions(cs []*WedgeCandidate) []*WedgeCandidate {
	var kept []*WedgeCandidate
	for _, c := range cs {
		idx := -1
		for i, k := range kept {
			if sameAttribution(c, k) {
				idx = i
				break
			}
		}
		if idx < 0 {
			kept = append(kept, c)
			continue
		}
		if candidateBetter(c, kept[idx]) > 0 {
			kept[idx] = c
		}
	}
	return kept
}

// sameAttribution 判断两个候选是否指向同一组原扫描槽位归属：
// 轴向、阅读方向、格位数一致，且各规范编号槽的中心在 2px 内重合。
func sameAttribution(a, b *WedgeCandidate) bool {
	if a.Axis != b.Axis || a.Direction != b.Direction || a.SlotCount != b.SlotCount {
		return false
	}
	if math.Abs(a.Pitch-b.Pitch) > 0.75 {
		return false
	}
	if len(a.Slots) != len(b.Slots) {
		return false
	}
	for i := range a.Slots {
		ca, cb := a.Slots[i].Center, b.Slots[i].Center
		if math.Hypot(ca.X-cb.X, ca.Y-cb.Y) > 2.0 {
			return false
		}
	}
	return true
}

func alongBlockLen(pitch float64) int {
	return int(math.Round(math.Min(48, math.Max(6, pitch*0.78))))
}

// referenceGeometryFeasible 检查是否存在至少一条条带轴，使相邻参考阶能落在
// 共同阶距格点上且误差不超过位置容差。
func referenceGeometryFeasible(o WedgeWorkOrder, envs []envelope, refs []refPoint) bool {
	for _, env := range envs {
		a := axisFor(env.rect)
		proj := make([]refPoint, len(refs))
		for i, r := range refs {
			r.t, r.q = a.project(r.x, r.y)
			proj[i] = r
		}
		sort.Slice(proj, func(i, j int) bool { return proj[i].t < proj[j].t })
		okPerp := true
		for _, r := range proj {
			if math.Abs(r.q-a.lineQ) > a.crossHalf+o.PositionTolerance {
				okPerp = false
				break
			}
		}
		if !okPerp {
			continue
		}
		for p := o.PitchMin; p <= o.PitchMax+1e-9; p += 0.5 {
			ok := true
			for i := 1; i < len(proj); i++ {
				d := proj[i].t - proj[i-1].t
				if d <= 0 {
					ok = false
					break
				}
				n := math.Round(d / p)
				if n < 1 || math.Abs(d-n*p) > o.PositionTolerance {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
	}
	return false
}

// searchEnvelope 在一条圈出/检出的窄条内枚举格距与相位，保留每个格距下采样对齐最好的格网，
// 再分别按两个阅读方向构造候选。
func searchEnvelope(ctx context.Context, o WedgeWorkOrder, img *image.NRGBA64, base Patch, env envelope, refs []refPoint) []*WedgeCandidate {
	a := axisFor(env.rect)
	bounds := img.Bounds()
	var lattices []*lattice

	pitchStep := 1.0
	if o.PitchMax-o.PitchMin > 80 {
		pitchStep = (o.PitchMax - o.PitchMin) / 60
	}
	for p := o.PitchMin; p <= o.PitchMax+1e-9; p += pitchStep {
		if err := ctx.Err(); err != nil {
			return nil
		}
		bl := alongBlockLen(p)
		phaseStep := 0.5
		if p > 40 {
			phaseStep = math.Ceil(p / 24)
		}
		nPhase := int(math.Ceil(p / phaseStep))
		c0Start := a.along0 + float64(bl)/2
		var best *lattice
		for ph := 0; ph < nPhase; ph++ {
			first := c0Start + float64(ph)*phaseStep
			jMax := int(math.Floor((a.along1 + 1 - float64(bl)/2 - first) / p))
			if jMax < 2 {
				continue
			}
			lat := sampleLattice(img, base, o.Black, o.White, a, env, first, p, jMax+1, bounds)
			if best == nil || latticeQuality(lat) < latticeQuality(best) {
				best = lat
			}
		}
		if best != nil {
			lattices = append(lattices, best)
		}
	}

	lattices = append(lattices, seededLattices(o, a, env, refs, bounds, img, base)...)

	var out []*WedgeCandidate
	for _, lat := range lattices {
		for _, dir := range []int{1, -1} {
			c := buildCandidate(o, img, base, lat, refs, dir)
			if c != nil {
				out = append(out, c)
			}
		}
	}
	return out
}

func latticeQuality(l *lattice) float64 {
	// 成功块的平均绝对偏差之和越小越对齐：精确落在纯色格内时为 0，错位混入间隔即升高。
	// 被亮斑盖住的缺失格不参与质量比较（缺失数由 MaxMissing 另行裁决）。
	return l.madSum
}

func sampleLattice(img *image.NRGBA64, base Patch, black, white uint16, a axisInfo, env envelope, first, pitch float64, count int, bounds image.Rectangle) *lattice {
	lat := &lattice{env: env, axis: a, first: first, pitch: pitch, count: count, samples: make([]sampledSlot, count)}
	for q := 0; q < count; q++ {
		block, center, ok := a.slotBlock(first, pitch, q, bounds)
		s := sampledSlot{q: q, block: block, center: center}
		if !ok {
			s.ok = false
			s.reason = "槽采样块超出扫描图"
			lat.failed++
			lat.samples[q] = s
			continue
		}
		reading, err := patch(img, block, black, white)
		if err != nil {
			s.ok = false
			s.reason = err.Error()
			lat.failed++
			lat.samples[q] = s
			continue
		}
		s.patch = reading
		s.density = densities(reading.Median, base.Median)
		// 用平均绝对偏差衡量块内一致性：精确落在纯色格内时为 0，错位混入间隔时升高。
		s.mad = (reading.MeanDev[0] + reading.MeanDev[1] + reading.MeanDev[2]) / 3
		s.ok = true
		lat.madSum += s.mad
		lat.samples[q] = s
	}
	return lat
}

// seededLattices 用相邻参考阶的共同阶距对齐直接播种精确格网（含粗格距多解）。
func seededLattices(o WedgeWorkOrder, a axisInfo, env envelope, refs []refPoint, bounds image.Rectangle, img *image.NRGBA64, base Patch) []*lattice {
	if len(refs) < 2 {
		return nil
	}
	proj := make([]refPoint, len(refs))
	for i, r := range refs {
		r.t, r.q = a.project(r.x, r.y)
		proj[i] = r
	}
	sort.Slice(proj, func(i, j int) bool { return proj[i].t < proj[j].t })
	for _, r := range proj {
		if math.Abs(r.q-a.lineQ) > a.crossHalf+o.PositionTolerance {
			return nil
		}
	}
	var out []*lattice
	seen := map[string]bool{}
	for p := o.PitchMin; p <= o.PitchMax+1e-9; p += 0.5 {
		gapIndex := make([]int, len(proj))
		cum := 0
		ok := true
		for i := 1; i < len(proj); i++ {
			d := proj[i].t - proj[i-1].t
			if d <= 0 {
				ok = false
				break
			}
			n := int(math.Round(d / p))
			if n < 1 || math.Abs(d-float64(n)*p) > o.PositionTolerance {
				ok = false
				break
			}
			cum += n
			gapIndex[i] = cum
		}
		if !ok {
			continue
		}
		originAt0 := proj[0].t // 第 0 个参考落在格点编号 0
		for i, r := range proj {
			k := gapIndex[i]
			if math.Abs(r.t-(originAt0+float64(k)*p)) > o.PositionTolerance {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		bl := alongBlockLen(p)
		kLo := int(math.Ceil((a.along0 - 1 + float64(bl)/2 - originAt0) / p))
		kHi := int(math.Floor((a.along1 + 1 - float64(bl)/2 - originAt0) / p))
		if kHi-kLo+1 < 3 {
			continue
		}
		first := originAt0 + float64(kLo)*p
		key := fmt.Sprintf("%.3f@%.2f", first, p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sampleLattice(img, base, o.Black, o.White, a, env, first, p, kHi-kLo+1, bounds))
	}
	return out
}

// candidateID 由归一化后的原位槽块序列与方向生成稳定签名。
// 归属以实际原扫描坐标采样块为准（浮点相位的取整差异不产生新归属）。
func candidateID(axisName string, dir int, pitch float64, slots []WedgeSlot) (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%.4f", axisName, dir, pitch)
	for _, s := range slots {
		fmt.Fprintf(&b, "|%d:%d,%d,%d,%d", s.Index, s.Rect.X, s.Rect.Y, s.Rect.Width, s.Rect.Height)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return "c-" + hex.EncodeToString(sum[:])[:10], b.String()
}
