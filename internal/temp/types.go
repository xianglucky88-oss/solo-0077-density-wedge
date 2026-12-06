// Package temp 实现同一卷试片两种药温显影的双份扫描对比：
// 控制斑候选的一一配对与所有完整配对支持的固定偏移范围、
// 检查曝光段在全部可行对齐下的逐色每停密度变化（反差）判读，
// 以及场景取样点统一到第一份曝光刻度后的可行范围报告。
//
// 偏移约定（全模块统一）：
//
//	δ = 第一份记录停数 − 第二份记录停数，针对同一实际曝光；
//	把第二份反求停数换算到第一份刻度：s₁ = s₂ + δ。
//
// 控制斑只参与对齐，绝不进入阶梯拟合曲线。
package temp

import "local/density-wedge/internal/film"

// 判读结论常量。
const (
	VerdictExceed     = "exceed"              // 所有可行对齐均覆盖整段且反差差恒超门限：温差超限
	VerdictWithin     = "within"              // 所有可行对齐均覆盖整段且均未超门限：未超限
	VerdictDependent  = "alignment-dependent" // 均覆盖，但不同对齐下结论不同
	VerdictOutOfRuler = "out-of-ruler"        // 至少一种可行对齐使检查段落到尺外
	StatusComplete    = "complete"            // 存在完整配对支持的偏移范围
	StatusConflict    = "conflict"            // 没有完整配对，温差判读停止
	WindowExceed      = "exceed"
	WindowWithin      = "within"
	WindowOut         = "out-of-ruler"
)

// WorkOrder 是双药温对比工单。两份扫描各自带片基与阶梯；
// 控制斑与候选对应由工单给出，检查段圈在第一份记录刻度上。
type WorkOrder struct {
	Title       string       `json:"title"`
	First       Copy         `json:"first"`
	Second      Copy         `json:"second"`
	Gates       [3]float64   `json:"gates"` // 红/绿/蓝通道的反差差门限（密度每停）
	Controls    []Control    `json:"controls"`
	Spots       []Spot       `json:"spots"`
	Candidates  []Candidate  `json:"candidates"`
	Segments    []Segment    `json:"segments"`
	ScenePoints []ScenePoint `json:"scene_points"`
}

// Copy 是一份扫描及其片基、阶梯标定输入。阶梯 Stops 使用该份记录自己的刻度。
type Copy struct {
	Name  string      `json:"name"`
	Scan  []byte      `json:"scan"` // Base64 由 encoding/json 自动处理；线上为 16 位彩色 PNG
	Base  film.Rect   `json:"base"`
	Steps []film.Step `json:"steps"`
	Black uint16      `json:"black"`
	White uint16      `json:"white"`
}

// Control 是第一份扫描上的控制斑（每个都必须获得一处对应）。
type Control struct {
	ID    string    `json:"id"`
	Label string    `json:"label,omitempty"`
	Area  film.Rect `json:"area"`
}

// Spot 是第二份扫描上的实物控制斑；污损标签只影响工单候选，不影响实物取样。
type Spot struct {
	ID      string    `json:"id"`
	Label   string    `json:"label,omitempty"`
	Damaged bool      `json:"damaged,omitempty"`
	Area    film.Rect `json:"area"`
}

// Candidate 是工单允许的一条第一份控制斑 → 第二份斑候选对；
// Tolerance 是该候选对的停数允差（候选对隐含偏移与对齐 δ 的最大偏差）。
type Candidate struct {
	First     string  `json:"first"`
	Second    string  `json:"second"`
	Tolerance float64 `json:"tolerance"`
}

// Segment 是第一份记录上圈出的非零宽度检查曝光段，端点单位为第一份刻度停数。
type Segment struct {
	ID    string     `json:"id"`
	Label string     `json:"label"`
	Lo    float64    `json:"lo"`
	Hi    float64    `json:"hi"`
	Gates [3]float64 `json:"gates,omitempty"` // 非零项覆盖工单级对应色门限
}

// ScenePoint 是需要核对的场景取样点在两份图上的采样矩形。
type ScenePoint struct {
	ID     string    `json:"id"`
	Name   string    `json:"name,omitempty"`
	First  film.Rect `json:"first"`
	Second film.Rect `json:"second"`
}

// Conflict 记录导致无法完整配对或无法判读的冲突记录。
type Conflict struct {
	Kind    string  `json:"kind"` // missing-candidate|hall|interval|measurement|segment|scene
	Message string  `json:"message"`
	First   string  `json:"first,omitempty"`
	Second  string  `json:"second,omitempty"`
	Detail  string  `json:"detail,omitempty"`
	Gap     float64 `json:"gap,omitempty"`
}

// OffsetRange 是一段获得至少一个完整配对支持的 δ 范围。
type OffsetRange struct {
	Lo              float64 `json:"lo"`
	Hi              float64 `json:"hi"`
	MatchingIndexes []int   `json:"matching_indexes"`
}

// PairEdgeReport 是一条候选对的实测偏移与允差区间。
type PairEdgeReport struct {
	First          string     `json:"first"`
	Second         string     `json:"second"`
	Offset         float64    `json:"offset"` // 三通道中位的候选对隐含 δ
	ChannelOffsets [3]float64 `json:"channel_offsets"`
	Tolerance      float64    `json:"tolerance"`
	Interval       [2]float64 `json:"interval"` // [offset-tol, offset+tol]
	FirstStops     [3]float64 `json:"first_stops"`
	SecondStops    [3]float64 `json:"second_stops"`
	FirstState     [3]uint8   `json:"first_state"`
	SecondState    [3]uint8   `json:"second_state"`
}

// PairReport 是一条枚举到的、覆盖全部第一份控制斑的一一配对。
type PairReport struct {
	Index     int              `json:"index"`
	Pairs     []PairEdgeReport `json:"pairs"`
	Supported bool             `json:"supported"`
	Interval  *[2]float64      `json:"interval,omitempty"` // 各候选区间的交集
	Conflict  *Conflict        `json:"conflict,omitempty"`
}

// SharedSpot 描述被多个第一份控制斑候选同时指向的同一实物斑。
type SharedSpot struct {
	Second string   `json:"second"`
	Firsts []string `json:"firsts"`
	Note   string   `json:"note"`
}

// ControlReadingReport 是控制斑经各自标尺反求的停数证据（不参与拟合）。
type ControlReadingReport struct {
	Side    string     `json:"side"` // first|second
	ID      string     `json:"id"`
	Label   string     `json:"label,omitempty"`
	Damaged bool       `json:"damaged,omitempty"`
	Density [3]float64 `json:"density"`
	Stops   [3]float64 `json:"stops"`
	State   [3]uint8   `json:"state"`
}

// PairingReport 汇总配对、全部可行偏移范围与冲突。
type PairingReport struct {
	Convention      string                 `json:"convention"`
	FeasibleRanges  []OffsetRange          `json:"feasible_ranges"`
	Matchings       []PairReport           `json:"matchings"`
	SharedSpots     []SharedSpot           `json:"shared_spots"`
	ControlReadings []ControlReadingReport `json:"control_readings"`
}

// MetricWindow 是某个 δ 子区间内的覆盖与超限分类。
type MetricWindow struct {
	Offset  [2]float64 `json:"offset"`
	Covered bool       `json:"covered"`
	Outcome string     `json:"outcome"` // exceed|within|out-of-ruler
	DiffMin float64    `json:"diff_min,omitempty"`
	DiffMax float64    `json:"diff_max,omitempty"`
}

// ColorCell 是一个检查段在一个颜色上的完整判读。
type ColorCell struct {
	Channel     int            `json:"channel"`
	ChannelName string         `json:"channel_name"`
	Gate        float64        `json:"gate"`
	FirstSlope  float64        `json:"first_slope"` // 第一份标尺在该实际段的每停密度变化
	Verdict     string         `json:"verdict"`
	CoveredAll  bool           `json:"covered_all"`
	OutOfRuler  bool           `json:"out_of_ruler"`
	MinDiff     float64        `json:"min_diff"`
	MaxDiff     float64        `json:"max_diff"`
	Windows     []MetricWindow `json:"windows"`
}

// SegmentReport 是一个检查段逐色的结果。
type SegmentReport struct {
	ID             string      `json:"id"`
	Label          string      `json:"label"`
	FirstInterval  [2]float64  `json:"first_interval"`
	Width          float64     `json:"width"`
	Cells          []ColorCell `json:"cells"`
	OverallVerdict string      `json:"overall_verdict"`
}

// SceneChannel 是单个通道的取样点反求与换算范围。
type SceneChannel struct {
	Channel       int        `json:"channel"`
	FirstStops    float64    `json:"first_stops"`
	FirstState    uint8      `json:"first_state"`
	SecondStops   float64    `json:"second_stops"`
	SecondState   uint8      `json:"second_state"`
	DensityFirst  [3]float64 `json:"density_first,omitempty"`
	DensitySecond [3]float64 `json:"density_second,omitempty"`
	// Converted 按每个可行偏移范围给出第二份读数换算到第一份刻度后的区间。
	Converted []ConvertedRange `json:"converted"`
}

// ConvertedRange 是一个可行 δ 范围下的换算结果。
type ConvertedRange struct {
	Offset [2]float64 `json:"offset"`
	Low    float64    `json:"low"` // second_stops + offset.lo
	High   float64    `json:"high"`
}

// ScenePointReport 是场景取样点核对结果。
type ScenePointReport struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	OutOfRuler bool           `json:"out_of_ruler"`
	Channels   []SceneChannel `json:"channels"`
}

// Report 是双药温对比的完整产物。
type Report struct {
	Title          string             `json:"title"`
	Status         string             `json:"status"`
	Stopped        bool               `json:"stopped"`
	Convention     string             `json:"convention"`
	Gates          [3]float64         `json:"gates"`
	Pairing        PairingReport      `json:"pairing"`
	Segments       []SegmentReport    `json:"segments,omitempty"`
	ScenePoints    []ScenePointReport `json:"scene_points,omitempty"`
	Conflicts      []Conflict         `json:"conflicts,omitempty"`
	FirstScan      []byte             `json:"first_scan,omitempty"`
	SecondScan     []byte             `json:"second_scan,omitempty"`
	FirstCopyName  string             `json:"first_copy_name"`
	SecondCopyName string             `json:"second_copy_name"`
}
