package product

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
	"math"
)

func call(p webkit.Probe, in film.Input) (film.Report, error) {
	var r film.Report
	e := p.Call("POST", endpoint, in, &r, 200)
	return r, e
}
func checks() map[string]webkit.Check {
	return map[string]webkit.Check{
		"curve": func(p webkit.Probe) error {
			var in film.Input
			if e := p.Call("GET", endpoint+"/sample", nil, &in, 200); e != nil {
				return e
			}
			out, e := call(p, in)
			if e != nil {
				return e
			}
			for _, curve := range out.Calibration.Curves {
				if len(curve) != 5 || curve[0].Stops != -3 || curve[4].Stops != 3 || curve[4].Density <= curve[0].Density {
					return fmt.Errorf("曲线节点错位")
				}
			}
			return nil
		},
		"holdout": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			for _, v := range out.Calibration.Observations[5].Residual {
				if v == nil || math.Abs(*v) > .005 {
					return fmt.Errorf("独立阶梯残差超过 0.005 停")
				}
			}
			return nil
		},
		"evidence": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			total := 0
			for _, n := range out.Counts {
				if n < 1 {
					return fmt.Errorf("演示应覆盖四类证据")
				}
				total += n
			}
			if total != out.Width*out.Height {
				return fmt.Errorf("证据没有覆盖整个场景")
			}
			return nil
		},
		"export": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			img, e := png.Decode(bytes.NewReader(out.Positive))
			if e != nil {
				return e
			}
			if _, ok := img.(*image.RGBA64); !ok || img.Bounds().Dx() != 240 || img.Bounds().Dy() != 128 {
				return fmt.Errorf("输出位深或场景裁切错误")
			}
			return nil
		},
		"bad-curve": func(p webkit.Probe) error {
			in := sample()
			in.Steps[0].Stops, in.Steps[1].Stops = in.Steps[1].Stops, in.Steps[0].Stops
			return p.Call("POST", endpoint, in, nil, 422)
		},
		"leak-audit":    func(p webkit.Probe) error { return leakAuditCheck(p) },
		"leak-conflict": func(p webkit.Probe) error { return leakConflictCheck(p) },
	}
}
