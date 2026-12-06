package temp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"

	"local/density-wedge/internal/film"
)

// 验收夹具的确定性几何与扫描码值。
const (
	fixtureW     = 760
	fixtureH     = 280
	fixtureBlack = uint16(160)
	fixtureWhite = uint16(65160)
	fixtureDelta = 0.5 // 第二份记录相对第一份的整份共用倍率：δ=+0.5 停
)

var fixtureBaseT = [3]float64{0.80, 0.55, 0.35} // 片基中位透过率（与黑/白码一致）

func fixtureBaseRect() film.Rect { return film.Rect{X: 0, Y: 0, Width: 34, Height: 26} }
func fixtureWedgeRect(k int) film.Rect {
	return film.Rect{X: 42 + k*42, Y: 0, Width: 34, Height: 26}
}
func fixturePatchRect(i int) film.Rect {
	return film.Rect{X: 8 + i*64, Y: 38, Width: 52, Height: 28}
}
func fixturePointRect(i int) film.Rect {
	return film.Rect{X: 24 + i*150, Y: 150, Width: 18, Height: 18}
}

// profile 是定义在阶梯实际曝光网格上的逐通道密度表；
// 网格点即楔形阶，表内分段线性，表外按端部斜率外推（用于构造尺外取样）。
type profile struct {
	e []float64
	d [][3]float64
}

func profileFromSlopes(grid []float64, d0 [3]float64, slopes [][3]float64) profile {
	d := make([][3]float64, len(grid))
	d[0] = d0
	for k := 0; k+1 < len(grid); k++ {
		w := grid[k+1] - grid[k]
		for c := 0; c < 3; c++ {
			d[k+1][c] = d[k][c] + slopes[k][c]*w
		}
	}
	return profile{e: grid, d: d}
}

func (p profile) at(e float64) [3]float64 {
	n := len(p.e)
	if e <= p.e[0] {
		s := p.d[1]
		for c := range s {
			s[c] = (p.d[1][c] - p.d[0][c]) / (p.e[1] - p.e[0])
		}
		return [3]float64{p.d[0][0] + s[0]*(e-p.e[0]), p.d[0][1] + s[1]*(e-p.e[0]), p.d[0][2] + s[2]*(e-p.e[0])}
	}
	if e >= p.e[n-1] {
		s := p.d[n-1]
		for c := range s {
			s[c] = (p.d[n-1][c] - p.d[n-2][c]) / (p.e[n-1] - p.e[n-2])
		}
		return [3]float64{p.d[n-1][0] + s[0]*(e-p.e[n-1]), p.d[n-1][1] + s[1]*(e-p.e[n-1]), p.d[n-1][2] + s[2]*(e-p.e[n-1])}
	}
	k := 0
	for k+1 < len(p.e)-1 && p.e[k+1] < e {
		k++
	}
	w := p.e[k+1] - p.e[k]
	t := (e - p.e[k]) / w
	var out [3]float64
	for c := 0; c < 3; c++ {
		out[c] = p.d[k][c] + (p.d[k+1][c]-p.d[k][c])*t
	}
	return out
}

type scanBuilder struct {
	img *image.NRGBA64
	t0  [3]float64
}

func newScanBuilder() *scanBuilder {
	b := &scanBuilder{img: image.NewNRGBA64(image.Rect(0, 0, fixtureW, fixtureH)), t0: fixtureBaseT}
	b.paintDensity(film.Rect{X: 0, Y: 0, Width: fixtureW, Height: fixtureH}, [3]float64{0, 0, 0})
	return b
}

func (b *scanBuilder) code(density float64, ch int) uint16 {
	t := b.t0[ch] * math.Pow(10, -density)
	v := math.Round(float64(fixtureBlack) + float64(fixtureWhite-fixtureBlack)*t)
	if v <= float64(fixtureBlack) {
		v = float64(fixtureBlack) + 1
	}
	if v >= float64(fixtureWhite) {
		v = float64(fixtureWhite) - 1
	}
	return uint16(v)
}

func (b *scanBuilder) paintDensity(r film.Rect, d [3]float64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			b.img.SetNRGBA64(x, y, color.NRGBA64{
				R: b.code(d[0], 0), G: b.code(d[1], 1), B: b.code(d[2], 2), A: 65535,
			})
		}
	}
}

func (b *scanBuilder) paintSceneBackground(p profile) {
	r := film.Rect{X: 0, Y: 78, Width: fixtureW, Height: fixtureH - 78}
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			u := float64(x) / float64(fixtureW)
			e := -3 + 6*u + 0.35*math.Sin(float64(y)*0.05)
			b.paintDensity(film.Rect{X: x, Y: y, Width: 1, Height: 1}, p.at(e))
		}
	}
}

func (b *scanBuilder) png() []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, b.img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

type controlSpec struct {
	id string
	e  float64
}

type spotSpec struct {
	id      string
	label   string
	damaged bool
	e       float64
}

type candidateSpec struct {
	first  string
	second string
	tol    float64
}

type segmentSpec struct {
	id    string
	label string
	lo    float64
	hi    float64
	gates [3]float64
}

type pointSpec struct {
	id   string
	name string
	eA   float64
	eB   float64
}

type caseSpec struct {
	title      string
	delta      float64
	gridA      []float64
	gridB      []float64
	profA      profile
	profB      profile
	gates      [3]float64
	controls   []controlSpec
	spots      []spotSpec
	candidates []candidateSpec
	segments   []segmentSpec
	points     []pointSpec
}

func buildCase(s caseSpec) WorkOrder {
	wo := WorkOrder{Title: s.title, Gates: s.gates}

	// 第一份扫描：阶梯记录停数就是实际曝光基准网格。
	bA := newScanBuilder()
	bA.paintSceneBackground(s.profA)
	copyA := Copy{Name: "第一份（基准药温）", Black: fixtureBlack, White: fixtureWhite, Base: fixtureBaseRect()}
	for k, e := range s.gridA {
		r := fixtureWedgeRect(k)
		copyA.Steps = append(copyA.Steps, film.Step{
			Label: fmt.Sprintf("A阶%02d", k+1), Area: r, Stops: e,
		})
		bA.paintDensity(r, s.profA.d[k])
	}
	for i, c := range s.controls {
		r := fixturePatchRect(i)
		bA.paintDensity(r, s.profA.at(c.e))
		wo.Controls = append(wo.Controls, Control{ID: c.id, Area: r})
	}
	for i, p := range s.points {
		r := fixturePointRect(i)
		bA.paintDensity(r, s.profA.at(p.eA))
		wo.ScenePoints = append(wo.ScenePoints, ScenePoint{ID: p.id, Name: p.name, First: r})
	}
	copyA.Scan = bA.png()
	wo.First = copyA

	// 第二份扫描：记录停数整体相差 δ（标签坐标 = 实际曝光 − δ）。
	bB := newScanBuilder()
	bB.paintSceneBackground(s.profB)
	copyB := Copy{Name: "第二份（对比药温，部分标签污损）", Black: fixtureBlack, White: fixtureWhite, Base: fixtureBaseRect()}
	for k, e := range s.gridB {
		r := fixtureWedgeRect(k)
		copyB.Steps = append(copyB.Steps, film.Step{
			Label: fmt.Sprintf("B阶%02d", k+1), Area: r, Stops: e - s.delta,
		})
		bB.paintDensity(r, s.profB.d[k])
	}
	for j, sp := range s.spots {
		r := fixturePatchRect(j)
		bB.paintDensity(r, s.profB.at(sp.e))
		wo.Spots = append(wo.Spots, Spot{ID: sp.id, Label: sp.label, Damaged: sp.damaged, Area: r})
	}
	for i, p := range s.points {
		r := fixturePointRect(i)
		bB.paintDensity(r, s.profB.at(p.eB))
		wo.ScenePoints[i].Second = r
	}
	copyB.Scan = bB.png()
	wo.Second = copyB

	for _, c := range s.candidates {
		wo.Candidates = append(wo.Candidates, Candidate{First: c.first, Second: c.second, Tolerance: c.tol})
	}
	for _, seg := range s.segments {
		wo.Segments = append(wo.Segments, Segment{ID: seg.id, Label: seg.label, Lo: seg.lo, Hi: seg.hi, Gates: seg.gates})
	}
	// 保证可选数组序列化为 [] 而不是 null，前端可直接 forEach。
	if wo.Controls == nil {
		wo.Controls = []Control{}
	}
	if wo.Spots == nil {
		wo.Spots = []Spot{}
	}
	if wo.Candidates == nil {
		wo.Candidates = []Candidate{}
	}
	if wo.Segments == nil {
		wo.Segments = []Segment{}
	}
	if wo.ScenePoints == nil {
		wo.ScenePoints = []ScenePoint{}
	}
	return wo
}

// grid9 是 -4..4 的整数阶梯网格。
var grid9 = []float64{-4, -3, -2, -1, 0, 1, 2, 3, 4}

// shapeProfile 用形状斜率 × 通道系数构造密度表，d0 为最低阶密度。
func shapeProfile(grid []float64, shape []float64, factors [3]float64, d0 float64) profile {
	slopes := make([][3]float64, len(shape))
	for k, sh := range shape {
		for c := 0; c < 3; c++ {
			slopes[k][c] = sh * factors[c]
		}
	}
	return profileFromSlopes(grid, [3]float64{d0, d0 * 0.9, d0 * 0.8}, slopes)
}

// Cases 返回四份验收工单及一份记录冲突变体，每次调用重新生成确定性扫描。
func Cases() map[string]WorkOrder {
	return map[string]WorkOrder{
		"pair":            pairCase(),
		"shoulder":        shoulderCase(),
		"partial":         partialCase(),
		"conflict":        conflictCase(),
		"record-conflict": recordConflictCase(),
		"within":          withinCase(),
	}
}

// Sample 是浏览器与默认 /sample 入口使用的旗舰工单（歧义配对 + 尺外段 + 尺外取样）。
func Sample() WorkOrder { return pairCase() }

// pairCase：两张污损标签各自都能对上同一实物斑 B-04，但一一配对禁止重复使用；
// 唯一完整且支持偏移的配对恢复 δ≈0.5，可行范围 [0.35,0.65]。
func pairCase() WorkOrder {
	shapeA := []float64{0.18, 0.22, 0.26, 0.30, 0.34, 0.36, 0.30, 0.18}
	shapeB := []float64{0.22, 0.28, 0.34, 0.40, 0.46, 0.48, 0.42}
	gridB := []float64{-4, -3, -2, -1, 0, 1, 2, 3}
	factors := [3]float64{0.80, 0.95, 1.10}
	return buildCase(caseSpec{
		title: "验收工单 P-017：两张污损标签共同候选 B-04 的一一配对",
		delta: fixtureDelta,
		gridA: grid9,
		gridB: gridB,
		profA: shapeProfile(grid9, shapeA, factors, 0.03),
		profB: shapeProfile(gridB, shapeB, factors, 0.03),
		gates: [3]float64{0.06, 0.08, 0.10},
		controls: []controlSpec{
			{id: "C-01", e: -2.0},
			{id: "C-02", e: 0.0},
			{id: "C-03", e: 1.5},
			{id: "C-04", e: 3.0},
		},
		spots: []spotSpec{
			{id: "B-01", label: "B-01", e: -2.0},
			{id: "B-02", label: "B-02（标签污损）", damaged: true, e: 0.0},
			{id: "B-03", label: "B-03（标签污损）", damaged: true, e: 1.5},
			{id: "B-04", label: "B-04", e: 3.0},
			{id: "B-05", label: "B-05", e: -0.5},
		},
		candidates: []candidateSpec{
			{first: "C-01", second: "B-01", tol: 0.15},
			{first: "C-02", second: "B-02", tol: 0.35},
			{first: "C-02", second: "B-04", tol: 0.55}, // 污损标签之一可对上同一实物斑
			{first: "C-03", second: "B-03", tol: 0.35},
			{first: "C-03", second: "B-04", tol: 0.55}, // 另一张污损标签也可对上 B-04
			{first: "C-04", second: "B-04", tol: 0.15},
			{first: "C-04", second: "B-05", tol: 0.60},
		},
		segments: []segmentSpec{
			{id: "SEG-EDGE", label: "高分边界检查段（部分对齐落尺外）", lo: 2.0, hi: 2.95},
		},
		points: []pointSpec{
			{id: "SP-1", name: "中调场景取样点", eA: 0.6, eB: 0.6},
			{id: "SP-2", name: "高密度肩点（第二份尺外，原片可查）", eA: 3.6, eB: 4.6},
		},
	})
}

// shoulderCase：肩部检查段在狭窄可行偏移带内对三色都稳定超门限。
func shoulderCase() WorkOrder {
	shapeA := []float64{0.15, 0.20, 0.25, 0.30, 0.34, 0.32, 0.16, 0.10}
	shapeB := []float64{0.20, 0.27, 0.34, 0.41, 0.48, 0.50, 0.44, 0.30}
	factors := [3]float64{0.75, 0.90, 1.05}
	ids := []string{"C-01", "C-02", "C-03", "C-04"}
	es := []float64{0.5, 1.5, 2.5, 3.5}
	cs := make([]controlSpec, 0, 4)
	ss := make([]spotSpec, 0, 4)
	cands := make([]candidateSpec, 0, 4)
	for i, e := range es {
		id := ids[i]
		cs = append(cs, controlSpec{id: id, e: e})
		ss = append(ss, spotSpec{id: "B-" + id[2:], label: "B-" + id[2:], e: e})
		cands = append(cands, candidateSpec{first: id, second: "B-" + id[2:], tol: 0.08})
	}
	return buildCase(caseSpec{
		title:      "验收工单 S-SHOULDER：肩部段所有有效对齐均超限",
		delta:      fixtureDelta,
		gridA:      grid9,
		gridB:      grid9,
		profA:      shapeProfile(grid9, shapeA, factors, 0.02),
		profB:      shapeProfile(grid9, shapeB, factors, 0.02),
		gates:      [3]float64{0.06, 0.08, 0.10},
		controls:   cs,
		spots:      ss,
		candidates: cands,
		segments: []segmentSpec{
			{id: "SEG-SHOULDER", label: "肩部检查段 2.30–3.50 停", lo: 2.3, hi: 3.5},
		},
		points: []pointSpec{{id: "SP-1", name: "肩部场景点", eA: 2.9, eB: 2.9}},
	})
}

// partialCase：宽可行偏移带 [0,1]；过渡段在一部分对齐下超限、另一部分下不超限。
func partialCase() WorkOrder {
	grid := []float64{-4, -3, -2, -1, 0, 0.5, 1, 1.5, 2, 3, 4}
	// A 标尺在过渡区近似恒定中反差 0.22。
	shapeA := []float64{0.20, 0.21, 0.22, 0.22, 0.22, 0.22, 0.22, 0.21, 0.20, 0.18}
	// B 标尺在 e=1.0 处有陡肩膝：膝前 0.55，膝后 0.12。
	shapeB := []float64{0.30, 0.40, 0.50, 0.55, 0.55, 0.55, 0.12, 0.12, 0.10, 0.08}
	factors := [3]float64{1.0, 1.0, 1.0}
	es := []float64{-1.0, 0.5, 2.0, 3.5}
	ids := []string{"C-01", "C-02", "C-03", "C-04"}
	cs := make([]controlSpec, 0, 4)
	ss := make([]spotSpec, 0, 4)
	cands := make([]candidateSpec, 0, 4)
	for i, e := range es {
		id := ids[i]
		cs = append(cs, controlSpec{id: id, e: e})
		ss = append(ss, spotSpec{id: "B-" + id[2:], label: "B-" + id[2:], e: e})
		// 允差 0.5：四个真实对的区间都是 [0,1]，交集即完整可行带。
		cands = append(cands, candidateSpec{first: id, second: "B-" + id[2:], tol: 0.5})
	}
	return buildCase(caseSpec{
		title:      "验收工单 S-PARTIAL：过渡段只在部分对齐下超限",
		delta:      fixtureDelta,
		gridA:      grid,
		gridB:      grid,
		profA:      shapeProfile(grid, shapeA, factors, 0.02),
		profB:      shapeProfile(grid, shapeB, factors, 0.02),
		gates:      [3]float64{0.06, 0.06, 0.06},
		controls:   cs,
		spots:      ss,
		candidates: cands,
		segments: []segmentSpec{
			{id: "SEG-KNEE", label: "膝部过渡检查段 0.20–1.40 停", lo: 0.2, hi: 1.4},
		},
		points: []pointSpec{{id: "SP-1", name: "膝部场景点", eA: 0.9, eB: 0.9}},
	})
}

// conflictCase：三张第一份斑只有两张第二份实物斑可对应，
// C-1 与 C-2 的候选共同指向 B-01，一一配对不存在（Hall 违例）。
func conflictCase() WorkOrder {
	grid := []float64{-3, -2, -1, 0, 1, 2, 3}
	shape := []float64{0.18, 0.22, 0.26, 0.30, 0.32, 0.26}
	factors := [3]float64{0.85, 1.0, 1.15}
	prof := shapeProfile(grid, shape, factors, 0.03)
	return buildCase(caseSpec{
		title: "验收工单 X-CONFLICT：没有完整配对（候选斑数不足）",
		delta: fixtureDelta,
		gridA: grid,
		gridB: grid,
		profA: prof,
		profB: prof,
		gates: [3]float64{0.06, 0.08, 0.10},
		controls: []controlSpec{
			{id: "C-01", e: 0.0},
			{id: "C-02", e: 1.0},
			{id: "C-03", e: 2.0},
		},
		spots: []spotSpec{
			{id: "B-01", label: "B-01", e: 0.0},
			{id: "B-02", label: "B-02", e: 1.0},
		},
		candidates: []candidateSpec{
			{first: "C-01", second: "B-01", tol: 0.10},
			{first: "C-02", second: "B-01", tol: 0.10},
			{first: "C-02", second: "B-02", tol: 0.10},
			{first: "C-03", second: "B-02", tol: 0.10},
		},
		segments: []segmentSpec{
			{id: "SEG-ANY", label: "不应被判读的检查段", lo: 0.5, hi: 1.5},
		},
	})
}

// recordConflictCase：图上一一对应存在，但 C-02 候选对的实测偏移与其余
// 对相差约 3 停，所有允差区间无交集——记录相互冲突。
func recordConflictCase() WorkOrder {
	grid := grid9
	shapeA := []float64{0.18, 0.22, 0.26, 0.30, 0.34, 0.36, 0.30, 0.18}
	shapeB := []float64{0.20, 0.24, 0.28, 0.32, 0.36, 0.38, 0.32, 0.20}
	factors := [3]float64{0.9, 1.0, 1.1}
	return buildCase(caseSpec{
		title: "验收工单 X-RECORD：配对存在但候选记录偏移互斥",
		delta: fixtureDelta,
		gridA: grid,
		gridB: grid,
		profA: shapeProfile(grid, shapeA, factors, 0.03),
		profB: shapeProfile(grid, shapeB, factors, 0.03),
		gates: [3]float64{0.06, 0.08, 0.10},
		controls: []controlSpec{
			{id: "C-01", e: 0.0},
			{id: "C-02", e: 1.0},
			{id: "C-03", e: 2.0},
		},
		spots: []spotSpec{
			{id: "B-01", label: "B-01", e: 0.0},
			{id: "B-02", label: "B-02（记录异常）", damaged: true, e: -2.0},
			{id: "B-03", label: "B-03", e: 2.0},
		},
		candidates: []candidateSpec{
			{first: "C-01", second: "B-01", tol: 0.05},
			{first: "C-02", second: "B-02", tol: 0.05},
			{first: "C-03", second: "B-03", tol: 0.05},
		},
		segments: []segmentSpec{
			{id: "SEG-ANY", label: "不应被判读的检查段", lo: 0.5, hi: 1.5},
		},
	})
}

// withinCase：两份标尺在检查段内斜率一致，全部可行对齐都未超门限。
func withinCase() WorkOrder {
	grid := grid9
	shape := []float64{0.20, 0.22, 0.24, 0.26, 0.28, 0.28, 0.26, 0.22}
	factors := [3]float64{0.9, 1.0, 1.1}
	prof := shapeProfile(grid, shape, factors, 0.02)
	es := []float64{-2.0, 0.0, 2.0, 3.0}
	ids := []string{"C-01", "C-02", "C-03", "C-04"}
	cs := make([]controlSpec, 0, 4)
	ss := make([]spotSpec, 0, 4)
	cands := make([]candidateSpec, 0, 4)
	for i, e := range es {
		id := ids[i]
		cs = append(cs, controlSpec{id: id, e: e})
		ss = append(ss, spotSpec{id: "B-" + id[2:], label: "B-" + id[2:], e: e})
		cands = append(cands, candidateSpec{first: id, second: "B-" + id[2:], tol: 0.08})
	}
	return buildCase(caseSpec{
		title:      "验收工单 S-WITHIN：所有对齐均未超限",
		delta:      fixtureDelta,
		gridA:      grid,
		gridB:      grid,
		profA:      prof,
		profB:      prof,
		gates:      [3]float64{0.02, 0.02, 0.02},
		controls:   cs,
		spots:      ss,
		candidates: cands,
		segments: []segmentSpec{
			{id: "SEG-FLAT", label: "线性中段检查段 -1.55–-0.55 停", lo: -1.55, hi: -0.55},
		},
		points: []pointSpec{{id: "SP-1", name: "中段场景点", eA: -1.05, eB: -1.05}},
	})
}
