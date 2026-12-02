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
type Input struct {
	Scan       []byte  `json:"scan"`
	Base       Rect    `json:"base"`
	Steps      []Step  `json:"steps"`
	Crop       Rect    `json:"crop"`
	Black      uint16  `json:"black"`
	White      uint16  `json:"white"`
	DisplayMin float64 `json:"display_min"`
	DisplayMax float64 `json:"display_max"`
}
type RGB [3]float64
