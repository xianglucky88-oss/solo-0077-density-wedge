package realign

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"sort"
)

// Solve 对工单逐通道分离列偏差与真实透过率，仅用精度内确定的像素中点
// 重做片基/阶梯密度校准与场景逆解，并生成诊断图层。
func Solve(wo WorkOrder) (*Result, error) {
	if err := Validate(wo); err != nil {
		return nil, err
	}
	channels := wo.Channels
	sols := map[string]*channelSolution{}
	var conflict *ConflictError
	for _, ch := range channels {
		sol, err := solveChannel(wo, ch)
		if err != nil {
			if ce, ok := err.(*ConflictError); ok {
				conflict = ce
				continue
			}
			return nil, err
		}
		sols[ch] = sol
	}
	if conflict != nil {
		// 任一通道证据冲突即整体失败：不产出新校正，由服务层保留上一份成功结果。
		return nil, conflict
	}

	res := &Result{
		OrderID:     wo.ID,
		Title:       wo.Title,
		Precision:   wo.Precision,
		Channels:    channels,
		Components:  evidenceComponents(wo),
		Base:        map[string]float64{},
		BaseTrusted: map[string]int{},
		Curves:      map[string][]Knot{},
		SceneRect:   wo.Scene,
		DisplayMin:  wo.DisplayMin,
		DisplayMax:  wo.DisplayMax,
	}

	// 列偏差报告（含未实测列的求解区间）。
	for _, ch := range channels {
		sol := sols[ch]
		cols := map[int]bool{}
		for _, r := range wo.Readings {
			if r.Channel == ch && r.Status != StatusRejected {
				cols[r.ScanCol] = true
			}
		}
		for d := range sol.bPrior {
			cols[d] = true
		}
		list := make([]int, 0, len(cols))
		for c := range cols {
			list = append(list, c)
		}
		sort.Ints(list)
		for _, col := range list {
			cr := ColumnReport{Channel: ch, Column: col, Measured: sol.bMeasured[col]}
			if p, ok := sol.bPrior[col]; ok {
				p := p
				cr.Prior = &p
			}
			if iv, ok := sol.bRange[col]; ok {
				cr.Bias = iv
			} else {
				cr.Bias = Interval{Lo: math.NaN(), Hi: math.NaN(), Mid: math.NaN(), Width: math.Inf(1)}
			}
			res.Columns = append(res.Columns, cr)
		}
	}

	// 全部胶片格的逐通道区间报告。
	for _, ch := range channels {
		sol := sols[ch]
		keys := make([]cellKey, 0, len(sol.tRange))
		for k := range sol.tRange {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].X != keys[j].X {
				return keys[i].X < keys[j].X
			}
			return keys[i].Y < keys[j].Y
		})
		for _, k := range keys {
			iv := sol.tRange[k]
			class := sol.tClass[k]
			rep := CellReport{
				X: k.X, Y: k.Y, Channel: ch, T: iv,
				Trusted: class == "resolved", Class: class,
				Evidence: append([]string(nil), sol.tEvidence[k]...),
			}
			sort.Strings(rep.Evidence)
			res.Cells = append(res.Cells, rep)
			switch class {
			case "resolved":
				res.Counts.CellsResolved++
			case "wide":
				res.Counts.CellsWide++
			case "clip-only":
				res.Counts.CellsClipOnly++
			default:
				res.Counts.CellsUnconstrained++
			}
		}
	}

	// 读数计数。
	for _, r := range wo.Readings {
		res.Counts.ReadingsTotal++
		switch r.Status {
		case StatusRejected:
			res.Counts.ReadingsRejected++
		case StatusLow:
			res.Counts.ReadingsClipLow++
			res.Counts.ReadingsUsed++
		case StatusHigh:
			res.Counts.ReadingsClipHigh++
			res.Counts.ReadingsUsed++
		default:
			res.Counts.ReadingsUsed++
		}
	}

	// 片基：仅用精度内确定的像素中点，取中位数作为各通道片基透过率。
	for _, ch := range channels {
		var mids []float64
		for _, c := range wo.Base {
			iv, ok := sols[ch].tRange[c.key()]
			if !ok || sols[ch].tClass[c.key()] != "resolved" {
				continue
			}
			mids = append(mids, iv.Mid)
		}
		res.BaseTrusted[ch] = len(mids)
		if len(mids) == 0 {
			return nil, &InvalidError{Msg: fmt.Sprintf("通道 %s 片基没有可确定到工单精度的像素，无法重做片基校准", ch)}
		}
		res.Base[ch] = medianFloat(mids)
	}

	// 阶梯校准：每阶每通道用可信像素中点的中位数。
	for _, step := range wo.Steps {
		sr := StepReport{Label: step.Label, Stops: step.Stops, Holdout: step.Holdout, Cells: len(step.Cells), Transmission: map[string]float64{}, Density: map[string]float64{}, Residual: map[string]*float64{}}
		for _, ch := range channels {
			var mids []float64
			for _, c := range step.Cells {
				k := c.key()
				iv, ok := sols[ch].tRange[k]
				if !ok || sols[ch].tClass[k] != "resolved" {
					continue
				}
				mids = append(mids, iv.Mid)
			}
			if len(mids) == 0 {
				sr.Usable = false
				sr.Note = fmt.Sprintf("通道 %s 没有可确定到工单精度的可信像素", ch)
				continue
			}
			t := medianFloat(mids)
			sr.Transmission[ch] = t
			sr.Density[ch] = math.Log10(res.Base[ch] / t)
			sr.Usable = true
		}
		res.Steps = append(res.Steps, sr)
	}
	// TrustedCells 按阶去重统计（任一通道... 改为统计所有通道合计后除以通道数不合适；
	// 这里重新按“该阶存在可信读数的胶片格数（任通道）”统计更直观。）
	for i := range res.Steps {
		step := wo.Steps[i]
		trustedCell := 0
		for _, c := range step.Cells {
			for _, ch := range channels {
				if sols[ch].tClass[c.key()] == "resolved" {
					trustedCell++
					break
				}
			}
		}
		res.Steps[i].TrustedCells = trustedCell
	}

	// 逐通道拟合单调密度-曝光曲线（仅拟合阶；留验阶不参与）。
	for _, ch := range channels {
		var knots []Knot
		for i, step := range wo.Steps {
			if step.Holdout {
				continue
			}
			sr := res.Steps[i]
			d, ok := sr.Density[ch]
			if !ok {
				return nil, &InvalidError{Msg: fmt.Sprintf("阶梯 %s 通道 %s 缺少可信读数，无法拟合曲线", step.Label, ch)}
			}
			knots = append(knots, Knot{Label: step.Label, Stops: step.Stops, Density: d})
		}
		if len(knots) < 3 {
			return nil, &InvalidError{Msg: fmt.Sprintf("通道 %s 至少需要三个拟合阶梯", ch)}
		}
		sort.Slice(knots, func(i, j int) bool { return knots[i].Stops < knots[j].Stops })
		for i := 1; i < len(knots); i++ {
			if knots[i].Stops-knots[i-1].Stops < 0.01 || knots[i].Density-knots[i-1].Density < 0.003 {
				return nil, &InvalidError{Msg: fmt.Sprintf("通道 %s 阶梯 %s 与 %s 不形成可区分的单调曲线", ch, knots[i-1].Label, knots[i].Label)}
			}
		}
		res.Curves[ch] = knots
	}

	// 留验阶单独报残差（不参与拟合）。
	for i, step := range wo.Steps {
		if !step.Holdout {
			continue
		}
		for _, ch := range channels {
			d, ok := res.Steps[i].Density[ch]
			if !ok {
				continue
			}
			pred, state := lookupCurve(res.Curves[ch], d)
			if state == curveSupported {
				v := pred - step.Stops
				res.Steps[i].Residual[ch] = &v
			}
		}
	}

	// 场景逐像素逆解。
	res.ScenePixels = make([]ScenePixel, 0, wo.Scene.Width*wo.Scene.Height)
	res.Counts.Scene = map[string]int{}
	transImg := image.NewNRGBA64(image.Rect(0, 0, wo.Scene.Width, wo.Scene.Height))
	expImg := image.NewNRGBA64(image.Rect(0, 0, wo.Scene.Width, wo.Scene.Height))
	evImg := image.NewNRGBA(image.Rect(0, 0, wo.Scene.Width, wo.Scene.Height))
	for y := wo.Scene.Y; y < wo.Scene.Y+wo.Scene.Height; y++ {
		for x := wo.Scene.X; x < wo.Scene.X+wo.Scene.Width; x++ {
			k := cellKey{X: x, Y: y}
			sp := ScenePixel{X: x, Y: y, T: map[string]Interval{}, Trusted: map[string]bool{}, Stops: map[string]*float64{}}
			states := map[string]string{}
			allClip := true
			allTrusted := true
			for _, ch := range channels {
				sol := sols[ch]
				iv := sol.tRange[k]
				class := sol.tClass[k]
				sp.T[ch] = iv
				trusted := class == "resolved"
				sp.Trusted[ch] = trusted
				if class != "clip-only" {
					allClip = false
				}
				if !trusted {
					allTrusted = false
				}
				if trusted {
					d := math.Log10(res.Base[ch] / iv.Mid)
					stops, state := lookupCurve(res.Curves[ch], d)
					sp.Stops[ch] = &stops
					states[ch] = state
					// 透过率图层：可信中点直接编码 16 位线性 T。
					tv := uint16(math.Round(clamp01(iv.Mid) * 65535))
					setNRGBA64Channel(transImg, x-wo.Scene.X, y-wo.Scene.Y, ch, tv)
					// 曝光图层：每通道逆解停数映射到该颜色通道。
					mapped := (stops - wo.DisplayMin) / (wo.DisplayMax - wo.DisplayMin)
					ev := uint16(math.Round(clamp01(mapped) * 65535))
					setNRGBA64Channel(expImg, x-wo.Scene.X, y-wo.Scene.Y, ch, ev)
				}
			}
			group := combineSceneStates(channels, states, allTrusted, allClip, sols, k)
			sp.State = group
			res.Counts.Scene[group]++
			res.ScenePixels = append(res.ScenePixels, sp)
			evImg.SetNRGBA(x-wo.Scene.X, y-wo.Scene.Y, evidenceColor(group))
			if !allTrusted {
				// 不可信像素在透过率/曝光图中留黑，证据图给出分类颜色。
				transImg.SetNRGBA64(x-wo.Scene.X, y-wo.Scene.Y, color.NRGBA64{A: 65535})
				expImg.SetNRGBA64(x-wo.Scene.X, y-wo.Scene.Y, color.NRGBA64{A: 65535})
			}
		}
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, transImg); err != nil {
		return nil, err
	}
	res.TransmissionPNG = append([]byte(nil), buf.Bytes()...)
	buf.Reset()
	if err := enc.Encode(&buf, expImg); err != nil {
		return nil, err
	}
	res.ExposurePNG = append([]byte(nil), buf.Bytes()...)
	buf.Reset()
	if err := enc.Encode(&buf, evImg); err != nil {
		return nil, err
	}
	res.EvidencePNG = append([]byte(nil), buf.Bytes()...)
	return res, nil
}

const (
	curveSupported = "supported"
	curveBelow     = "below"
	curveAbove     = "above"
)

// lookupCurve 与既有 film.Curve.lookup 同语义：区间内线性插值，界外钳到端节点并标记。
func lookupCurve(curve []Knot, d float64) (float64, string) {
	n := len(curve) - 1
	if d < curve[0].Density {
		return curve[0].Stops, curveBelow
	}
	if d > curve[n].Density {
		return curve[n].Stops, curveAbove
	}
	idx := sort.Search(len(curve), func(i int) bool { return curve[i].Density >= d })
	if idx == 0 {
		return curve[0].Stops, curveSupported
	}
	a, b := curve[idx-1], curve[idx]
	return a.Stops + (b.Stops-a.Stops)*(d-a.Density)/(b.Density-a.Density), curveSupported
}

func combineSceneStates(channels []string, states map[string]string, allTrusted, allClip bool, sols map[string]*channelSolution, k cellKey) string {
	if allClip {
		return "clip-only"
	}
	if !allTrusted {
		// 部分通道未确定时按未决处理；若该格任一通道纯触限则标 clip-only。
		for _, ch := range channels {
			if sols[ch].tClass[k] == "clip-only" {
				return "clip-only"
			}
		}
		return "unresolved"
	}
	for _, ch := range channels {
		if states[ch] == curveAbove {
			return "above"
		}
	}
	for _, ch := range channels {
		if states[ch] == curveBelow {
			return "below"
		}
	}
	return "supported"
}

func evidenceColor(state string) color.NRGBA {
	switch state {
	case "supported":
		return color.NRGBA{28, 96, 78, 255}
	case "below":
		return color.NRGBA{72, 123, 232, 255}
	case "above":
		return color.NRGBA{247, 169, 63, 255}
	case "clip-only":
		return color.NRGBA{232, 68, 97, 255}
	default:
		return color.NRGBA{120, 120, 132, 255}
	}
}

func setNRGBA64Channel(img *image.NRGBA64, x, y int, ch string, v uint16) {
	c := img.NRGBA64At(x, y)
	c.A = 65535
	switch ch {
	case "R":
		c.R = v
	case "G":
		c.G = v
	case "B":
		c.B = v
	}
	img.SetNRGBA64(x, y, c)
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func medianFloat(values []float64) float64 {
	slices.Sort(values)
	n := len(values)
	return 0.5 * (values[n/2] + values[(n-1)/2])
}
