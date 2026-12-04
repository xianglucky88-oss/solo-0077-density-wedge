package film

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strings"
)

type LongStripReport struct {
	Label    string     `json:"label"`
	Duration float64    `json:"duration"`
	Stops    float64    `json:"stops"`
	Accept   bool       `json:"accept"`
	Density  [3]float64 `json:"density"`
	Equiv    [3]float64 `json:"equivalent"`
	OnRuler  [3]bool    `json:"on_ruler"`
}
type AcceptanceReport struct {
	Label string `json:"label"`
	Pass  bool   `json:"pass"`
}
type ExplanationReport struct {
	ID         string                `json:"id"`
	Kept       []string              `json:"kept"`
	Dropped    []string              `json:"dropped"`
	Shift      [3][2]float64         `json:"shift"`
	Meter      map[string][2]float64 `json:"meter"`
	Acceptance []AcceptanceReport    `json:"acceptance"`
	Pass       bool                  `json:"pass"`
}
type LongNodeReport struct {
	Duration     float64             `json:"duration"`
	Verified     bool                `json:"verified"`
	Note         string              `json:"note,omitempty"`
	Explanations []ExplanationReport `json:"explanations"`
}
type Segment struct {
	Low    float64 `json:"low"`
	High   float64 `json:"high"`
	Source string  `json:"source"`
}
type LongReport struct {
	ShortDuration float64           `json:"short_duration"`
	SceneDuration float64           `json:"scene_duration"`
	MaxReject     int               `json:"max_reject"`
	Strips        []LongStripReport `json:"strips"`
	Nodes         []LongNodeReport  `json:"nodes"`
	Segments      [3][]Segment      `json:"segments"`
	Counts        [2]int            `json:"counts"`
	ChannelCounts [3][2]int         `json:"channel_counts"`
}

// shiftVariant 是一个已核验解释给出的三色感光偏移区间及其出处。
type shiftVariant struct {
	shift  [3][2]float64
	source string
}

// restore 用短曝尺把长曝试片各色密度换成短曝等效档，逐时长拟合感光偏移，
// 再把已知时长的场景还原为实际曝光。
func restore(ctx context.Context, src *image.NRGBA64, in Input, cal Calibration) (Report, error) {
	order := in.Long
	fit := map[float64][]reading{}
	hold := map[float64][]reading{}
	report := LongReport{ShortDuration: order.ShortDuration, SceneDuration: order.SceneDuration, MaxReject: order.MaxReject}
	for _, s := range order.Strips {
		p, err := patch(src, s.Area, in.Black, in.White)
		if err != nil {
			return Report{}, fmt.Errorf("试片 %s：%w", s.Label, err)
		}
		d := densities(p.Median, cal.Base.Median)
		r := reading{label: s.Label, nominal: s.Stops, lo: s.MeterMin, hi: s.MeterMax, tol: s.Tolerance, allOn: true}
		for c := 0; c < 3; c++ {
			eq, state := cal.Curves[c].lookup(d[c])
			r.equiv[c], r.on[c] = eq, state == Supported
			if !r.on[c] {
				r.allOn = false
			}
			r.v[c] = eq - s.Stops
		}
		report.Strips = append(report.Strips, LongStripReport{Label: s.Label, Duration: s.Duration, Stops: s.Stops, Accept: s.Accept, Density: d, Equiv: r.equiv, OnRuler: r.on})
		if s.Accept {
			hold[s.Duration] = append(hold[s.Duration], r)
		} else {
			fit[s.Duration] = append(fit[s.Duration], r)
		}
	}
	durations := make([]float64, 0, len(fit))
	for d := range fit {
		durations = append(durations, d)
	}
	slices.Sort(durations)
	variants := map[float64][]shiftVariant{}
	for _, d := range durations {
		strips := fit[d]
		exps, verified := fitNode(strips, hold[d], order.MaxReject)
		node := LongNodeReport{Duration: d, Verified: verified}
		for i, e := range exps {
			ex := ExplanationReport{ID: fmt.Sprintf("%gs#%d", d, i+1), Meter: map[string][2]float64{}}
			kept := make([]bool, len(strips))
			for _, k := range e.kept {
				kept[k] = true
				ex.Kept = append(ex.Kept, strips[k].label)
			}
			for k := range strips {
				if !kept[k] {
					ex.Dropped = append(ex.Dropped, strips[k].label)
				}
			}
			for c := 0; c < 3; c++ {
				lo, hi := e.domain.shift(c)
				ex.Shift[c] = [2]float64{lo, hi}
			}
			for _, k := range e.kept {
				r := strips[k]
				lo, hi := r.lo, r.hi
				for c := 0; c < 3; c++ {
					sLo, sHi := e.domain.shift(c)
					lo = max(lo, r.v[c]-r.tol[c]-sHi)
					hi = min(hi, r.v[c]+r.tol[c]-sLo)
				}
				ex.Meter[r.label] = [2]float64{lo, hi}
			}
			ex.Pass = true
			for j, chk := range hold[d] {
				ex.Acceptance = append(ex.Acceptance, AcceptanceReport{Label: chk.label, Pass: e.passes[j]})
				if !e.passes[j] {
					ex.Pass = false
				}
			}
			node.Explanations = append(node.Explanations, ex)
			if ex.Pass {
				variants[d] = append(variants[d], shiftVariant{shift: ex.Shift, source: fmt.Sprintf("%s（留 %s）", ex.ID, strings.Join(ex.Kept, "·"))})
			}
		}
		if !verified {
			if len(exps) == 0 {
				node.Note = "无满足工单上限的解释"
			} else {
				node.Note = "验收阶未通过"
			}
		}
		report.Nodes = append(report.Nodes, node)
	}
	report.Segments = interpolate(order.ShortDuration, order.SceneDuration, durations, variants)
	return renderLong(ctx, src, in, cal, report)
}
