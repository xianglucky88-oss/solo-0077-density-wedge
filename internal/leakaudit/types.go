package leakaudit

import (
	"image"
	"image/color"

	"local/density-wedge/internal/film"
)

// Interval is an inclusive range of linear normalized transmittance.
type Interval struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type Seam struct {
	ID    string    `json:"id"`
	Range film.Rect `json:"range"`
}

type Witness struct {
	ID     string    `json:"id"`
	Point  Point     `json:"point"`
	Sample film.Rect `json:"sample"`
}

type Stage struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"` // fit or holdout
	Area      film.Rect `json:"area"`
	Stops     float64   `json:"stops"`
	MinPixels int       `json:"min_pixels"`
	Tolerance float64   `json:"tolerance,omitempty"`
}

type Input struct {
	Scan             []byte      `json:"scan"`
	Black            uint16      `json:"black"`
	White            uint16      `json:"white"`
	Base             film.Rect   `json:"base"`
	Crop             film.Rect   `json:"crop"`
	Seams            []Seam      `json:"seams"`
	MaxActive        int         `json:"max_active"`
	Witnesses        []Witness   `json:"witnesses"`
	LeakRanges       [3]Interval `json:"leak_ranges"`
	CleanRanges      [3]Interval `json:"clean_ranges"`
	Stages           []Stage     `json:"stages"`
	HoldoutTolerance float64     `json:"holdout_tolerance"`
	DisplayMin       float64     `json:"display_min"`
	DisplayMax       float64     `json:"display_max"`
	IntrinsicSpot    *Point      `json:"intrinsic_spot,omitempty"`
	IntrinsicRadius  int         `json:"intrinsic_radius,omitempty"`
}

type Knot struct {
	Stops   float64 `json:"stops"`
	Density float64 `json:"density"`
}

type WitnessReading struct {
	ID            string     `json:"id"`
	Point         Point      `json:"point"`
	MedianT       [3]float64 `json:"median_t"`
	Verdict       string     `json:"verdict"` // leak, clean, ambiguous
	LeakChannels  []int      `json:"leak_channels"`
	CleanChannels []int      `json:"clean_channels"`
	HardLeak      bool       `json:"hard_leak"`
	HardClean     bool       `json:"hard_clean"`
	Reason        string     `json:"reason"`
}

type StageResult struct {
	ID             string      `json:"id"`
	Role           string      `json:"role"`
	Area           film.Rect   `json:"area"`
	Stops          float64     `json:"stops"`
	RequiredPixels int         `json:"required_pixels"`
	GeometryPixels int         `json:"geometry_pixels"`
	UsablePixels   int         `json:"usable_pixels"`
	Status         string      `json:"status"` // retained, discarded
	Reason         string      `json:"reason,omitempty"`
	MedianT        [3]float64  `json:"median_t,omitempty"`
	Density        [3]float64  `json:"density,omitempty"`
	Residual       [3]*float64 `json:"residual,omitempty"`
	Tolerance      float64     `json:"tolerance,omitempty"`
	Pass           bool        `json:"pass,omitempty"`
}

type StageImpact struct {
	StageID        string `json:"stage_id"`
	UsablePixels   int    `json:"usable_pixels"`
	RequiredPixels int    `json:"required_pixels"`
	AreaEnough     bool   `json:"area_enough"`
}

type Combination struct {
	IDs                []string      `json:"ids"`
	Size               int           `json:"size"`
	Compatible         bool          `json:"compatible"`
	Reasons            []string      `json:"reasons"`
	UncoveredWitnesses []string      `json:"uncovered_witnesses"`
	CleanViolations    []string      `json:"clean_violations"`
	UnsupportedSeams   []string      `json:"unsupported_seams"`
	SceneContaminated  int           `json:"scene_contaminated_pixels"`
	StageImpacts       []StageImpact `json:"stage_impacts,omitempty"`
}

type SceneSummary struct {
	Width               int    `json:"width"`
	Height              int    `json:"height"`
	AllContaminated     int    `json:"all_explanations_contaminate"`
	PartialContaminated int    `json:"partial_explanations_contaminate"`
	NoSeamContamination int    `json:"no_seam_contamination"`
	RulerSupported      int    `json:"ruler_supported"`
	RulerBelow          int    `json:"ruler_below"`
	RulerAbove          int    `json:"ruler_above"`
	RulerClipped        int    `json:"ruler_clipped"`
	IntrinsicSpotClass  string `json:"intrinsic_spot_class,omitempty"`
}

type Images struct {
	ExposurePNG []byte `json:"exposure_png"`
	GeometryPNG []byte `json:"geometry_png"`
	EvidencePNG []byte `json:"evidence_png"`
	ScanCropPNG []byte `json:"scan_crop_png"`
}

type Report struct {
	Status           string           `json:"status"` // issued, stopped, unverified
	TrustedPositive  bool             `json:"trusted_positive"`
	Contradictions   []string         `json:"contradictions,omitempty"`
	InputSummary     InputSummary     `json:"input_summary"`
	Witnesses        []WitnessReading `json:"witnesses"`
	Combinations     []Combination    `json:"combinations"`
	CompatibleCount  int              `json:"compatible_count"`
	CandidateSeamIDs []string         `json:"candidate_seam_ids"`
	Base             PatchSummary     `json:"base"`
	Stages           []StageResult    `json:"stages"`
	Curves           [3][]Knot        `json:"curves"`
	PassedHoldouts   []string         `json:"passed_holdouts"`
	Scene            SceneSummary     `json:"scene"`
	Images           Images           `json:"images"`
}

type InputSummary struct {
	Width     int `json:"width"`
	Height    int `json:"height"`
	SeamCount int `json:"seam_count"`
	MaxActive int `json:"max_active"`
}

type PatchSummary struct {
	MedianT [3]float64 `json:"median_t"`
	Pixels  int        `json:"pixels"`
}

type auditState uint8

const (
	stateSupported auditState = iota
	stateBelow
	stateAbove
	stateClipped
)

var evidenceColors = [4]color.NRGBA{
	{28, 96, 78, 255},
	{72, 123, 232, 255},
	{247, 169, 63, 255},
	{232, 68, 97, 255},
}

type auditor struct {
	in     Input
	img    *image.NRGBA64
	baseT  [3]float64
	report Report
}
