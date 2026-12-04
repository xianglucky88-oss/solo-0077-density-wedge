// Package scale implements interval-label common-scale calibration.
//
// An exposure table records some wedge steps only as possible exposure
// intervals. The same physical step has ONE actual exposure shared by all
// three colour channels. The engine enumerates the common exposure orderings
// that the fit steps allow, builds the piecewise-linear density<->exposure
// rulers by interpolation between adjacent ordered steps, eliminates
// interpretations that no holdout step can satisfy jointly across the three
// channels, and propagates the envelope of all surviving interpretations to
// per-channel scene bounds.
package scale

// Stage is the verdict of the coexistence analysis.
type Stage string

const (
	StageOK         Stage = "ok"                // a common scale survives fit and holdouts
	StageFit        Stage = "fit-contradiction" // fit steps alone cannot share a scale
	StageHoldout    Stage = "holdout-contradiction"
	StageIncomplete Stage = "incomplete" // fewer than two fit steps: no interpolation ruler
)

// Channel state for a scene reading under a ruler.
type State string

const (
	StateSupported   State = "supported"    // density lies inside the fitted knot range
	StateOutsideLow  State = "outside-low"  // 尺外：密度低于首阶（低密界外）
	StateOutsideHigh State = "outside-high" // 尺外：密度高于末阶（高密界外）
	StateScanBlack   State = "scan-black"   // 触底：扫描码值 <= black（黑位触界）
	StateScanWhite   State = "scan-white"   // 触顶：扫描码值 >= white（白位触界）
)

// OrderSpec is the work-order specification.
type OrderSpec struct {
	// MinExposureGap is the minimum separation in stops between consecutive
	// ordered adjacent knots, in the exposure direction.
	MinExposureGap float64 `json:"min_exposure_gap"`
	// MinDensityGap is the minimum density separation between consecutive
	// ordered adjacent knots in the SAME direction (density grows with
	// exposure).
	MinDensityGap float64    `json:"min_density_gap"`
	Tol           [3]float64 `json:"holdout_tol"` // per-channel inverse tolerance, stops
	BoundWidthCap float64    `json:"bound_width_cap"`
}

// Record is one exposure-table step (one physical wedge patch).
type Record struct {
	Label   string     `json:"label"`
	Range   [2]float64 `json:"range"` // nominal possible exposure interval, stops; Lo==Hi is exact
	Holdout bool       `json:"holdout"`
	Density [3]float64 `json:"density"` // measured optical density R,G,B relative to the base
}

// SceneReading is one scene measurement to invert. When HasRaw is true the
// scan codes are classified against Black/White exactly like the workbench
// pipeline and densities are derived from BaseTrans.
type SceneReading struct {
	Name      string     `json:"name"`
	Density   [3]float64 `json:"density"`
	HasRaw    bool       `json:"has_raw"`
	Raw       [3]uint16  `json:"raw"`
	Black     uint16     `json:"black"`
	White     uint16     `json:"white"`
	BaseTrans [3]float64 `json:"base_trans"` // base-patch transmittance per channel
}

// Commission is the complete deterministic measurement order.
type Commission struct {
	Title string         `json:"title"`
	Order OrderSpec      `json:"order"`
	Steps []Record       `json:"steps"`
	Scene []SceneReading `json:"scene"`
}

// ChannelBound is the per-channel envelope over all validated explanations.
type ChannelBound struct {
	Channel  int     `json:"channel"`
	States   []State `json:"states"`
	Lo       float64 `json:"lo"`
	Hi       float64 `json:"hi"`
	Width    float64 `json:"width"`
	Cap      float64 `json:"cap"`
	Verified bool    `json:"verified"` // width <= work-order cap; otherwise display as 未证实
}

// SceneBound holds fit-only ("before holdout") and validated ("after") bounds.
type SceneBound struct {
	Name   string          `json:"name"`
	Before [3]ChannelBound `json:"before_holdout"`
	After  [3]ChannelBound `json:"after_holdout"`
}

// HoldoutWitness is one concrete common exposure that validates a holdout.
type HoldoutWitness struct {
	Label     string     `json:"label"`
	Y         float64    `json:"common_exposure"`
	InRange   bool       `json:"in_nominal_range"`
	Inverse   [3]float64 `json:"inverse"`
	Residual  [3]float64 `json:"residual"`
	WithinTol [3]bool    `json:"within_tol"`
	Margin    float64    `json:"margin"` // min_c(tol_c-|residual_c|)
}

// OrderingResult is one feasible common ordering of the fit steps.
type OrderingResult struct {
	OrderLabels      []string         `json:"order_labels"`
	OrderAssignment  []float64        `json:"order_assignment"`        // greedy minimal exposure aligned to OrderLabels
	OrderWitness     []float64        `json:"order_witness,omitempty"` // validated exposure aligned to OrderLabels
	FitAssignment    []float64        `json:"fit_assignment"`          // greedy minimal exposure per fit position
	FitGapsOK        bool             `json:"fit_gaps_ok"`
	HoldoutInterior  bool             `json:"holdout_interior"` // all holdout densities inside all channels
	Validated        bool             `json:"validated"`
	Witness          []float64        `json:"validated_witness,omitempty"` // fit-index exposure vector in V
	HoldoutWitnesses []HoldoutWitness `json:"holdout_witnesses,omitempty"`
}

// RemovalCheck explains what happens when one MUS record is removed.
type RemovalCheck struct {
	Removed string `json:"removed"`
	Stage   Stage  `json:"stage"`
	Detail  string `json:"detail"`
}

// MUS is a minimal set of records that cannot coexist.
type MUS struct {
	Stage         Stage          `json:"stage"`
	Records       []Record       `json:"records"`
	RemovalChecks []RemovalCheck `json:"removal_checks"`
}

// SoloFit is the per-channel "labels can be picked to fit" evidence.
type SoloFit struct {
	Channel      int       `json:"channel"`
	OrderLabels  []string  `json:"order_labels"`
	Assignment   []float64 `json:"assignment"` // aligned with OrderLabels
	ExposureGaps []float64 `json:"exposure_gaps"`
	DensityGaps  []float64 `json:"density_gaps"`
	Feasible     bool      `json:"feasible"`
	Reason       string    `json:"reason,omitempty"`
}

// Result is the full analysis of one commission.
type Result struct {
	Title        string           `json:"title"`
	Stage        Stage            `json:"stage"`
	Reason       string           `json:"reason"`
	FitCount     int              `json:"fit_count"`
	HoldoutCount int              `json:"holdout_count"`
	Orderings    []OrderingResult `json:"orderings"`
	// Representative holdout witnesses from the first validated ordering.
	HoldoutChecks []HoldoutWitness `json:"holdout_checks"`
	SceneBounds   []SceneBound     `json:"scene_bounds"`
	Solo          []SoloFit        `json:"solo_channel_fits"`
	MUS           *MUS             `json:"mus,omitempty"`
}
