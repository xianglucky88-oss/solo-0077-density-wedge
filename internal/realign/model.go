// Package realign 实现同一负片多次整像素平移重扫的列偏差分离。
//
// 模型（逐通道、在归一化线性扫描读数上）：
//
//	q_{s,i,c} = T_c(film(x,y)) + b_{c,col(s,i)}
//
// 其中 T 是随负片胶片格走的真实透过率（只允许 [0,1]），b 是随原扫描列
// （扫描头固定列）走的加性偏差，同一组 b 被片基、阶梯、场景与各次重扫共用。
// 每条读数带 ±error 区间；触扫描上下限的读数只给单侧约束；status=rejected
// 的坏点不进入约束图。列偏差另有独立实测范围作为先验区间。
//
// 求解把区间和约束改写为差分约束（令 B=-b，则 T-B ∈ [L,U]），用
// Bellman-Ford 判定可满足性并抽取负环作为无法共同满足的证据组，再用
// Z=0 锚点上的最短路得到每个 T、b 的精确可行区间。
package realign

// Cell 是负片上的胶片格坐标。X 沿垂直于竖条纹的方向（对应扫描头列方向），
// Y 沿扫描走纸方向；列偏差只随 X 对应的原扫描列变化。
type Cell struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (c Cell) key() cellKey { return cellKey{c.X, c.Y} }

// Key 暴露可作为 map 键的胶片格标识（供同模块外的自检/报告工具使用）。
func (c Cell) Key() cellKey { return c.key() }

type cellKey struct {
	X int
	Y int
}

// Rect 是胶片格矩形（含端点尺寸）。
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (r Rect) cells() []Cell {
	var out []Cell
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			out = append(out, Cell{X: x, Y: y})
		}
	}
	return out
}

// Scan 是一次扫描的工单信息。ShiftX 是相对首张的整像素平移：
// 同一胶片点在本次扫描中的原扫描列约为 film.X + ShiftX，精确对应以
// Reading.ScanCol / Reading.Film 为准。Black/White 是该扫黑白码值。
type Scan struct {
	ID     string `json:"id"`
	ShiftX int    `json:"shift_x"`
	Width  int    `json:"width"`
	Black  int    `json:"black"`
	White  int    `json:"white"`
	Note   string `json:"note,omitempty"`
}

// ReadingStatus 取值。
const (
	StatusOK       = "ok"       // 读数在扫描线性范围内，双侧约束
	StatusLow      = "low"      // 触下限（触底），只约束上侧
	StatusHigh     = "high"     // 触上限（触顶），只约束下侧
	StatusRejected = "rejected" // 工单剔除的坏点，不参与求解
)

// ReadingRole 取值。
const (
	RoleBase    = "base"
	RoleStep    = "step"
	RoleScene   = "scene"
	RoleRecheck = "recheck"
)

// Reading 是工单中的一条扫描读数及其与胶片格的坐标对应。
type Reading struct {
	ID      string `json:"id"`
	Scan    string `json:"scan"`
	Channel string `json:"channel"`  // "R" / "G" / "B"
	ScanCol int    `json:"scan_col"` // 原扫描列号（偏差 b 随它走）
	Film    Cell   `json:"film"`     // 对应的胶片格坐标
	Code    int    `json:"code"`     // 原始 16 位码值（溯源；归一化以 Scan.Black/White 为准）
	// Error 是该读数在归一化线性透过率单位上的误差半宽（工单精度）。
	Error  float64 `json:"error"`
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
	Role   string  `json:"role"`
	Step   string  `json:"step,omitempty"` // Role=step 时的阶梯标签
}

// Normalized 把原始码值按该扫黑白点归一化到线性读数。
// 触限读数的码值即限值码，归一化结果为 0 或 1；单侧约束由 Status 决定。
func (r Reading) Normalized(s Scan) float64 {
	if s.White <= s.Black {
		return 0
	}
	return float64(r.Code-s.Black) / float64(s.White-s.Black)
}

// ColumnDev 是扫描头某一列、某一颜色通道已单独测得的加性偏差范围
// （归一化线性读数单位），作为 b 的区间先验。
type ColumnDev struct {
	Channel string  `json:"channel"`
	Column  int     `json:"column"`
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Source  string  `json:"source,omitempty"`
}

// StepSpec 是一个已知曝光阶梯：标签、记录曝光停数、是否留验、采样胶片格。
type StepSpec struct {
	Label   string  `json:"label"`
	Stops   float64 `json:"stops"`
	Holdout bool    `json:"holdout"`
	Cells   []Cell  `json:"cells"`
}

// WorkOrder 是车间工单的完整数据。
type WorkOrder struct {
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Precision  float64     `json:"precision"` // 可信判定：可行 T 区间半宽不超过该工单精度
	Channels   []string    `json:"channels"`
	Scans      []Scan      `json:"scans"`
	Readings   []Reading   `json:"readings"`
	ColumnDev  []ColumnDev `json:"column_deviations"`
	Base       []Cell      `json:"base"`
	Steps      []StepSpec  `json:"steps"`
	Scene      Rect        `json:"scene"`
	Recheck    []Cell      `json:"recheck"`
	DisplayMin float64     `json:"display_min"`
	DisplayMax float64     `json:"display_max"`
}

// Interval 是一个量的可行区间及中点/宽度。
type Interval struct {
	Lo    float64 `json:"lo"`
	Hi    float64 `json:"hi"`
	Mid   float64 `json:"mid"`
	Width float64 `json:"width"`
}

func makeInterval(lo, hi float64) Interval {
	if hi < lo {
		lo, hi = hi, lo
	}
	return Interval{Lo: lo, Hi: hi, Mid: (lo + hi) / 2, Width: hi - lo}
}

// EvidenceRef 指向约束图中的一条证据来源。
type EvidenceRef struct {
	Kind   string `json:"kind"` // reading | deviation | bound
	ID     string `json:"id"`
	Detail string `json:"detail,omitempty"`
}

// Witness 是无法共同满足的一组扫描证据（负环上的约束来源）。
type Witness struct {
	Channel  string        `json:"channel"`
	Message  string        `json:"message"`
	Evidence []EvidenceRef `json:"evidence"`
	CycleIDs []string      `json:"cycle_ids"`
}

// ConflictError 表示一组证据在 [0,1] 透过率、列偏差范围与误差内无法共同满足。
type ConflictError struct {
	OrderID string  `json:"order_id"`
	Witness Witness `json:"witness"`
}

func (e *ConflictError) Error() string {
	return "扫描证据冲突，无法共同满足：" + e.Witness.Message
}

// InvalidError 表示工单本身不符合数据规格。
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return "工单数据无效：" + e.Msg }

// CellReport 是单个胶片格在某通道上的分离结果。
type CellReport struct {
	X        int      `json:"x"`
	Y        int      `json:"y"`
	Channel  string   `json:"channel"`
	T        Interval `json:"transmission"`
	Trusted  bool     `json:"trusted"`
	Class    string   `json:"class"` // resolved | wide | clip-only | unconstrained
	Evidence []string `json:"evidence"`
}

// ColumnReport 是某通道某原扫描列的偏差区间结果。
type ColumnReport struct {
	Channel  string    `json:"channel"`
	Column   int       `json:"column"`
	Bias     Interval  `json:"bias"`
	Prior    *Interval `json:"prior,omitempty"`
	Measured bool      `json:"measured"`
}

// Knot 是密度-曝光曲线上的一个节点。
type Knot struct {
	Label   string  `json:"label"`
	Stops   float64 `json:"stops"`
	Density float64 `json:"density"`
}

// StepReport 是阶梯的校准结果。
type StepReport struct {
	Label        string              `json:"label"`
	Stops        float64             `json:"stops"`
	Holdout      bool                `json:"holdout"`
	Cells        int                 `json:"cells"`
	TrustedCells int                 `json:"trusted_cells"`
	Transmission map[string]float64  `json:"transmission"` // channel -> 可信中点中位数
	Density      map[string]float64  `json:"density"`
	Residual     map[string]*float64 `json:"residual,omitempty"`
	Usable       bool                `json:"usable"`
	Note         string              `json:"note,omitempty"`
}

// ScenePixel 是场景裁切内一个胶片像素的逐通道逆解结果。
type ScenePixel struct {
	X       int                 `json:"x"`
	Y       int                 `json:"y"`
	T       map[string]Interval `json:"t"`
	Trusted map[string]bool     `json:"trusted"`
	Stops   map[string]*float64 `json:"stops,omitempty"`
	State   string              `json:"state"` // supported | below | above | unresolved | clip-only
}

// ComponentReport 是读数二分图的一个连通分量（用于识别复核孤岛）。
type ComponentReport struct {
	ID              int      `json:"id"`
	Cells           []Cell   `json:"cells"`
	Columns         []int    `json:"columns"`
	Roles           []string `json:"roles"`
	HasMeasuredCol  bool     `json:"has_measured_column"`
	MeasuredCols    []int    `json:"measured_columns"`
	ReadingCount    int      `json:"reading_count"`
	IsRecheckIsland bool     `json:"is_recheck_island"`
}

// Counts 汇总分类计数。
type Counts struct {
	ReadingsTotal      int            `json:"readings_total"`
	ReadingsUsed       int            `json:"readings_used"`
	ReadingsRejected   int            `json:"readings_rejected"`
	ReadingsClipLow    int            `json:"readings_clip_low"`
	ReadingsClipHigh   int            `json:"readings_clip_high"`
	CellsResolved      int            `json:"cells_resolved"`
	CellsWide          int            `json:"cells_wide"`
	CellsClipOnly      int            `json:"cells_clip_only"`
	CellsUnconstrained int            `json:"cells_unconstrained"`
	Scene              map[string]int `json:"scene"`
}

// Result 是一次完整工单求解与重做校准/逆解的产物。
type Result struct {
	OrderID     string             `json:"order_id"`
	Title       string             `json:"title"`
	Precision   float64            `json:"precision"`
	Channels    []string           `json:"channels"`
	Columns     []ColumnReport     `json:"columns"`
	Cells       []CellReport       `json:"cells"`
	Components  []ComponentReport  `json:"components"`
	Base        map[string]float64 `json:"base_transmission"`
	BaseTrusted map[string]int     `json:"base_trusted_cells"`
	Steps       []StepReport       `json:"steps"`
	Curves      map[string][]Knot  `json:"curves"`
	ScenePixels []ScenePixel       `json:"scene_pixels"`
	Counts      Counts             `json:"counts"`
	SceneRect   Rect               `json:"scene_rect"`
	DisplayMin  float64            `json:"display_min"`
	DisplayMax  float64            `json:"display_max"`
	// PNG 图层（诊断预览）：16 位透过率中点图、16 位逐通道曝光图、8 位证据分类图。
	TransmissionPNG []byte `json:"transmission_png"`
	ExposurePNG     []byte `json:"exposure_png"`
	EvidencePNG     []byte `json:"evidence_png"`
	// Markdown 是服务端渲染的中文计量报告（通过 HTTP 返回时填充；命令行报告带真值对照）。
	Markdown string `json:"markdown,omitempty"`
}
