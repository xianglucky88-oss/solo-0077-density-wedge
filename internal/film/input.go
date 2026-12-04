package film

type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type Step struct {
	Label   string  `json:"label"`
	Area    Rect    `json:"area"`
	Stops   float64 `json:"stops"`
	Holdout bool    `json:"holdout"`
}
type LongStrip struct {
	Label     string     `json:"label"`
	Area      Rect       `json:"area"`
	Duration  float64    `json:"duration"`
	Stops     float64    `json:"stops"`
	MeterMin  float64    `json:"meter_min"`
	MeterMax  float64    `json:"meter_max"`
	Tolerance [3]float64 `json:"tolerance"`
	Accept    bool       `json:"accept"`
}
type LongOrder struct {
	ShortDuration float64     `json:"short_duration"`
	SceneDuration float64     `json:"scene_duration"`
	MaxReject     int         `json:"max_reject"`
	Strips        []LongStrip `json:"strips"`
}
type Input struct {
	Scan       []byte     `json:"scan"`
	Base       Rect       `json:"base"`
	Steps      []Step     `json:"steps"`
	Crop       Rect       `json:"crop"`
	Black      uint16     `json:"black"`
	White      uint16     `json:"white"`
	DisplayMin float64    `json:"display_min"`
	DisplayMax float64    `json:"display_max"`
	Long       *LongOrder `json:"long,omitempty"`
}
type RGB [3]float64
