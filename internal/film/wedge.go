package film

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
)

// WedgeWorkOrder 是“阶梯条调头 / 干扰条带”定位工单。
// 所有矩形与坐标均为原扫描图像素坐标，原点在左上，与既有 Input 一致。
type WedgeWorkOrder struct {
	Scan              []byte            `json:"scan"`
	Base              Rect              `json:"base"` // 用现有方式圈出的片基
	Crop              Rect              `json:"crop"` // 确认后逆解的场景裁切
	Black             uint16            `json:"black"`
	White             uint16            `json:"white"`
	DisplayMin        float64           `json:"display_min"`
	DisplayMax        float64           `json:"display_max"`
	Strips            []StripCircle     `json:"strips"`             // 工单圈出的窄条（可多条）
	PitchMin          float64           `json:"pitch_min"`          // 相邻槽位中心阶距下限（像素）
	PitchMax          float64           `json:"pitch_max"`          // 相邻槽位中心阶距上限（像素）
	PositionTolerance float64           `json:"position_tolerance"` // 参考阶定位与共同格点的位置容差（像素）
	MaxMissing        int               `json:"max_missing"`        // 允许被亮斑等盖住而缺失的槽位数
	CheckTolerance    float64           `json:"check_tolerance"`    // 独立核对阶的停数残差容差
	LadderStart       float64           `json:"ladder_start"`       // 无参考锚定时，阅读方向第 0 槽的记录停数
	LadderStep        float64           `json:"ladder_step"`        // 无参考锚定时，相邻槽的停数增量
	References        []ReferenceRecord `json:"references"`         // 多处独立参考阶（定位记录，仅用于核对）
}

// StripCircle 是操作员在原扫描坐标圈出的一条窄条包络。
// JSON 既接受 {"label":"..","rect":{...}}，也接受裸 Rect {x,y,width,height}。
type StripCircle struct {
	Label string `json:"label,omitempty"`
	Rect  Rect   `json:"rect"`
}

func (s *StripCircle) UnmarshalJSON(data []byte) error {
	var bare Rect
	if err := json.Unmarshal(data, &bare); err == nil && (bare.Width > 0 || bare.Height > 0) {
		s.Rect = bare
		return nil
	}
	var wrapped struct {
		Label string `json:"label"`
		Rect  Rect   `json:"rect"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	s.Label = strings.TrimSpace(wrapped.Label)
	s.Rect = wrapped.Rect
	return nil
}

// ReferenceRecord 是一条独立参考阶的定位记录：给出定位块（或定位点）与记录曝光停数。
// 它只参与几何锚定与事后核对，不进入密度曲线拟合。
type ReferenceRecord struct {
	Label string  `json:"label"`
	Area  Rect    `json:"area,omitempty"`
	X     float64 `json:"x,omitempty"`
	Y     float64 `json:"y,omitempty"`
	Stops float64 `json:"stops"`
}

func (r ReferenceRecord) center() (float64, float64) {
	if r.Area.Width > 0 && r.Area.Height > 0 {
		return float64(r.Area.X) + float64(r.Area.Width)/2,
			float64(r.Area.Y) + float64(r.Area.Height)/2
	}
	return r.X, r.Y
}

// WedgeSlot 是一个连续阶梯槽位在原扫描坐标中的归属。
// Index 是共同格点编号：中间槽缺失时编号保留，不重新编号。
type WedgeSlot struct {
	Index   int     `json:"index"`
	Rect    Rect    `json:"rect"`
	Center  PointF  `json:"center"`
	State   string  `json:"state"` // fit | missing | reference
	Stops   float64 `json:"stops"`
	Density RGB     `json:"density,omitempty"`
	Trusted bool    `json:"trusted"`
	Note    string  `json:"note,omitempty"`
}

// PointF 是原扫描坐标中的浮点点位。
type PointF struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// WedgeCheck 是一条独立核对阶的验证结果。
type WedgeCheck struct {
	Label        string     `json:"label"`
	Area         Rect       `json:"area"`
	Stops        float64    `json:"stops"`
	SnappedIndex int        `json:"snapped_index"`
	SnapError    float64    `json:"snap_error"`
	Predicted    [3]float64 `json:"predicted"`
	Residual     [3]float64 `json:"residual"`
	Pass         bool       `json:"pass"`
	Reason       string     `json:"reason,omitempty"`
}

// WedgeCandidate 是一个完整的槽位归属候选（条带 × 格距/相位 × 阅读方向）。
type WedgeCandidate struct {
	ID           string       `json:"id"`
	Signature    string       `json:"signature"`
	Source       string       `json:"source"` // circle:<label> | auto | reference
	Strip        Rect         `json:"strip"`
	Axis         string       `json:"axis"`      // horizontal | vertical
	Direction    int          `json:"direction"` // +1 阅读方向沿扫描坐标正轴；-1 为调头反向
	Pitch        float64      `json:"pitch"`
	Origin       float64      `json:"origin"` // 格点编号 0 的槽中心沿轴坐标
	Tolerance    float64      `json:"position_tolerance"`
	Slots        []WedgeSlot  `json:"slots"`
	Missing      []WedgeSlot  `json:"missing"`
	Checks       []WedgeCheck `json:"checks"`
	ChecksPassed bool         `json:"checks_passed"`
	FitCount     int          `json:"fit_count"`
	SlotCount    int          `json:"slot_count"`
	MaxResidual  float64      `json:"max_residual"`
	Score        float64      `json:"score"`
	Rank         int          `json:"rank,omitempty"`
	Reasons      []string     `json:"reasons,omitempty"`

	// 以下不序列化：确认发布时据此重建标准 Input。
	steps    []Step        `json:"-"`
	obs      []Observation `json:"-"`
	curves   [3]Curve      `json:"-"`
	fitOK    bool          `json:"-"`
	eligible bool          `json:"-"`
	madSum   float64       `json:"-"`
	margin   float64       `json:"-"`
	mapErr   float64       `json:"-"`
}

// LocateResult 是工单定位与仲裁结果。
// Status 为 ready 时 Selected.Report 已是发布的新逆解；
// ambiguous 时 Tied 给出同分但槽位归属不同的候选原位坐标，且不含 Report。
type LocateResult struct {
	Status      string            `json:"status"` // ready | ambiguous | unresolved
	ImageWidth  int               `json:"image_width"`
	ImageHeight int               `json:"image_height"`
	Candidates  []*WedgeCandidate `json:"candidates"`
	Selected    *WedgeCandidate   `json:"selected,omitempty"`
	Tied        []*WedgeCandidate `json:"tied,omitempty"`
	Report      *Report           `json:"report,omitempty"`
	Warnings    []string          `json:"warnings,omitempty"`
}

const (
	wedgeStatusReady      = "ready"
	wedgeStatusAmbiguous  = "ambiguous"
	wedgeStatusUnresolved = "unresolved"
)

// 对外暴露的定位仲裁状态。
const (
	WedgeStatusReady      = wedgeStatusReady
	WedgeStatusAmbiguous  = wedgeStatusAmbiguous
	WedgeStatusUnresolved = wedgeStatusUnresolved
)

const (
	// minDensityStep 与既有 fit 的可分辨密度门槛保持一致（每通道相邻阶至少 0.003 OD）。
	minDensityStep = 0.003
	// defaultCheckTolerance 是合成/常规扫描下独立核对阶的停数容差。
	defaultCheckTolerance = 0.25
	defaultPositionTol    = 4.0
)

// normalize 填充默认值并做基础规整。
func (o WedgeWorkOrder) normalize() WedgeWorkOrder {
	if o.PositionTolerance <= 0 {
		o.PositionTolerance = defaultPositionTol
	}
	if o.CheckTolerance <= 0 {
		o.CheckTolerance = defaultCheckTolerance
	}
	if o.LadderStep == 0 {
		o.LadderStep = 1
	}
	for i := range o.Strips {
		o.Strips[i].Label = strings.TrimSpace(o.Strips[i].Label)
	}
	for i := range o.References {
		o.References[i].Label = strings.TrimSpace(o.References[i].Label)
	}
	return o
}

func validateOrder(o WedgeWorkOrder, b image.Rectangle) error {
	if len(o.Scan) == 0 {
		return fmt.Errorf("工单缺少扫描图 scan")
	}
	if o.White <= o.Black || o.White-o.Black < 256 {
		return fmt.Errorf("扫描黑白点至少相差 256 级")
	}
	if o.DisplayMin < -30 || o.DisplayMax > 30 || o.DisplayMax-o.DisplayMin < .1 {
		return fmt.Errorf("显示曝光范围应在 -30 至 30 停之间，间距至少 0.1 停")
	}
	if !o.Base.bounded(b) || o.Base.Width*o.Base.Height < 9 {
		return fmt.Errorf("片基框必须在扫描图内且至少九个像素")
	}
	if !o.Crop.bounded(b) || o.Crop.Width*o.Crop.Height < 1 {
		return fmt.Errorf("场景裁切框必须在扫描图内")
	}
	if o.Base.rect().Overlaps(o.Crop.rect()) {
		return fmt.Errorf("场景区域不可与片基区域重叠")
	}
	if o.PitchMin < 4 || o.PitchMax > 512 || o.PitchMin > o.PitchMax {
		return fmt.Errorf("阶距范围无效：需满足 4 ≤ pitch_min ≤ pitch_max ≤ 512 像素")
	}
	if o.PositionTolerance < 0 || o.PositionTolerance > 128 {
		return fmt.Errorf("位置容差应在 0 至 128 像素之间")
	}
	if o.MaxMissing < 0 || o.MaxMissing > 8 {
		return fmt.Errorf("可缺失拟合阶数应在 0 至 8 之间")
	}
	if o.CheckTolerance < 0 || o.CheckTolerance > 10 {
		return fmt.Errorf("独立核对容差应在 0 至 10 停之间")
	}
	if len(o.References) > 12 {
		return fmt.Errorf("独立参考阶最多 12 处")
	}
	labels := map[string]bool{}
	for i, r := range o.References {
		label := r.Label
		if label == "" {
			label = fmt.Sprintf("REF%d", i+1)
		}
		if len(label) > 96 || labels[label] {
			return fmt.Errorf("参考阶标签重复或无效：%s", label)
		}
		labels[label] = true
		if r.Stops < -24 || r.Stops > 24 {
			return fmt.Errorf("参考阶 %s 曝光停数超限", label)
		}
		if r.Area.Width > 0 || r.Area.Height > 0 {
			if !r.Area.bounded(b) || r.Area.Width*r.Area.Height < 9 {
				return fmt.Errorf("参考阶 %s 定位块超出图像或小于九个像素", label)
			}
		} else if !(r.X >= 0 && r.Y >= 0 && r.X <= float64(b.Dx()) && r.Y <= float64(b.Dy())) {
			return fmt.Errorf("参考阶 %s 定位点超出扫描图", label)
		}
	}
	for i, s := range o.Strips {
		if !s.Rect.bounded(b) || s.Rect.Width < 6 || s.Rect.Height < 6 || s.Rect.Width*s.Rect.Height < 36 {
			return fmt.Errorf("第 %d 条圈出窄条超出图像或过小", i+1)
		}
	}
	return nil
}

// axisInfo 描述条带长轴方向与坐标投影。
type axisInfo struct {
	horizontal bool
	u          [2]float64 // 沿扫描坐标正方向的单位轴向量
	n          [2]float64 // 垂直轴单位向量
	lineQ      float64    // 条带中心线在垂直轴上的坐标
	along0     float64    // 包络沿轴起点
	along1     float64    // 包络沿轴终点
	crossHalf  float64    // 包络垂直半厚
	bl         int        // 槽采样块沿轴长度
	bh         int        // 槽采样块垂直厚度
}

func axisFor(r Rect) axisInfo {
	cx := float64(r.X) + float64(r.Width)/2
	cy := float64(r.Y) + float64(r.Height)/2
	if r.Width >= r.Height {
		inset := int(math.Max(1, math.Round(float64(r.Height)*0.12)))
		bh := r.Height - 2*inset
		if bh < 6 {
			bh = r.Height
		}
		return axisInfo{
			horizontal: true,
			u:          [2]float64{1, 0},
			n:          [2]float64{0, 1},
			lineQ:      cy,
			along0:     float64(r.X),
			along1:     float64(r.X + r.Width),
			crossHalf:  float64(r.Height) / 2,
			bh:         bh,
		}
	}
	inset := int(math.Max(1, math.Round(float64(r.Width)*0.12)))
	bl := r.Width - 2*inset
	if bl < 6 {
		bl = r.Width
	}
	return axisInfo{
		horizontal: false,
		u:          [2]float64{0, 1},
		n:          [2]float64{1, 0},
		lineQ:      cx,
		along0:     float64(r.Y),
		along1:     float64(r.Y + r.Height),
		crossHalf:  float64(r.Width) / 2,
		bh:         bl, // 垂直条带时 bh 复用为垂直厚度方向的块尺寸（沿 x）
	}
}

// slotBlock 计算编号 k 的槽在原扫描坐标中的采样块。
// origin 是编号 0 槽中心沿轴坐标，pitch 为格距。
func (a axisInfo) slotBlock(origin, pitch float64, k int, bounds image.Rectangle) (Rect, PointF, bool) {
	alongCenter := origin + float64(k)*pitch
	bl := int(math.Round(math.Min(48, math.Max(6, pitch*0.78))))
	var cx, cy float64
	if a.horizontal {
		cx, cy = alongCenter, a.lineQ
	} else {
		cx, cy = a.lineQ, alongCenter
	}
	var r Rect
	if a.horizontal {
		r = Rect{X: int(math.Round(cx - float64(bl)/2)), Y: int(math.Round(cy - float64(a.bh)/2)), Width: bl, Height: a.bh}
	} else {
		r = Rect{X: int(math.Round(cx - float64(a.bh)/2)), Y: int(math.Round(cy - float64(bl)/2)), Width: a.bh, Height: bl}
	}
	if !r.bounded(bounds) {
		return Rect{}, PointF{}, false
	}
	return r, PointF{X: cx, Y: cy}, true
}

// project 把原扫描坐标点投影到条带轴：返回沿轴坐标 t 与垂直坐标 q。
func (a axisInfo) project(x, y float64) (t, q float64) {
	if a.horizontal {
		return x, y
	}
	return y, x
}

func clampFloat(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// leastSquaresLine 拟合 stops = a + b*index。
func leastSquaresLine(xs, ys []float64) (a, b float64, maxErr float64) {
	n := float64(len(xs))
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if math.Abs(den) < 1e-12 {
		return sy / n, 0, 0
	}
	b = (n*sxy - sx*sy) / den
	a = (sy - b*sx) / n
	for i := range xs {
		maxErr = math.Max(maxErr, math.Abs(ys[i]-(a+b*xs[i])))
	}
	return a, b, maxErr
}

func sortedFloatKeys(m map[int]*WedgeSlot) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}
