package film

type Observation struct {
	Label    string      `json:"label"`
	Area     Rect        `json:"area"`
	Stops    float64     `json:"stops"`
	Holdout  bool        `json:"holdout"`
	Patch    Patch       `json:"patch"`
	Density  RGB         `json:"density"`
	Residual [3]*float64 `json:"residual"`
}
type Calibration struct {
	Base         Patch         `json:"base"`
	Observations []Observation `json:"observations"`
	Curves       [3]Curve      `json:"curves"`
}
type Report struct {
	Width         int         `json:"width"`
	Height        int         `json:"height"`
	Crop          Rect        `json:"crop"`
	DisplayMin    float64     `json:"display_min"`
	DisplayMax    float64     `json:"display_max"`
	Calibration   Calibration `json:"calibration"`
	Positive      []byte      `json:"positive"`
	Evidence      []byte      `json:"evidence"`
	Scan          []byte      `json:"scan"`
	Counts        [4]int      `json:"counts"`
	ChannelCounts [3][4]int   `json:"channel_counts"`
	Long          *LongReport `json:"long,omitempty"`
}
