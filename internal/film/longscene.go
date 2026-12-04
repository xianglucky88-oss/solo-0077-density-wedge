package film

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
)

// 长曝证据层：绿色可信，橙色待查（等效档越短尺、区间多段或没有证据）。
var longEvidenceColors = [2]color.NRGBA{
	{28, 96, 78, 255},
	{247, 169, 63, 255},
}

// interpolate 求场景时长下各色感光偏移的可行区间。
// 短曝节点的感光偏移为零；只在工单相邻且均已核验的两个节点之间
// 按对数时长插值，不跨过失败节点，也不向尺外时长外推。
func interpolate(short, scene float64, durations []float64, variants map[float64][]shiftVariant) [3][]Segment {
	var out [3][]Segment
	points := append(slices.Clone(durations), short)
	slices.Sort(points)
	if scene < short || scene > points[len(points)-1] {
		return out
	}
	lo, hi := points[0], points[len(points)-1]
	for _, d := range points {
		if d <= scene && d > lo {
			lo = d
		}
		if d >= scene && d < hi {
			hi = d
		}
	}
	at := func(d float64) []shiftVariant {
		if d == short {
			return []shiftVariant{{source: fmt.Sprintf("短曝 %gs", short)}}
		}
		return variants[d] // 未核验或失败的节点没有可用解释
	}
	near, far := at(lo), at(hi)
	if near == nil || far == nil {
		return out
	}
	var perColor [3][]Segment
	if hi == lo {
		for _, v := range near {
			for c := 0; c < 3; c++ {
				perColor[c] = append(perColor[c], Segment{Low: v.shift[c][0], High: v.shift[c][1], Source: v.source})
			}
		}
	} else {
		w := math.Log10(scene/lo) / math.Log10(hi/lo)
		for _, a := range near {
			for _, b := range far {
				source := a.source + " ↔ " + b.source
				for c := 0; c < 3; c++ {
					perColor[c] = append(perColor[c], Segment{
						Low:    a.shift[c][0] + w*(b.shift[c][0]-a.shift[c][0]),
						High:   a.shift[c][1] + w*(b.shift[c][1]-a.shift[c][1]),
						Source: source,
					})
				}
			}
		}
	}
	for c := 0; c < 3; c++ {
		out[c] = mergeSegments(perColor[c])
	}
	return out
}

// mergeSegments 合并重叠区间，分开的段各自保留并记录全部出处。
func mergeSegments(in []Segment) []Segment {
	slices.SortFunc(in, func(a, b Segment) int {
		switch {
		case a.Low < b.Low:
			return -1
		case a.Low > b.Low:
			return 1
		default:
			return 0
		}
	})
	var out []Segment
	for _, s := range in {
		if n := len(out); n > 0 && s.Low <= out[n-1].High+1e-9 {
			out[n-1].High = max(out[n-1].High, s.High)
			out[n-1].Source += "＋" + s.Source
		} else {
			out = append(out, s)
		}
	}
	return out
}

func renderLong(ctx context.Context, src *image.NRGBA64, in Input, cal Calibration, long LongReport) (Report, error) {
	area := image.Rect(0, 0, in.Crop.Width, in.Crop.Height)
	out, proof, scan := image.NewNRGBA64(area), image.NewNRGBA(area), image.NewNRGBA64(area)
	report := Report{Calibration: cal, Width: area.Dx(), Height: area.Dy(), Crop: in.Crop, DisplayMin: in.DisplayMin, DisplayMax: in.DisplayMax}
	for y := 0; y < area.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		for x := 0; x < area.Dx(); x++ {
			c := src.NRGBA64At(in.Crop.X+x, in.Crop.Y+y)
			var positive RGB
			ok := true
			for ch, raw := range channels(c) {
				value, supported := restoreChannel(raw, ch, in, cal, long.Segments[ch])
				positive[ch] = value
				if supported {
					long.ChannelCounts[ch][0]++
				} else {
					long.ChannelCounts[ch][1]++
					ok = false
				}
			}
			if ok {
				long.Counts[0]++
			} else {
				long.Counts[1]++
			}
			out.SetNRGBA64(x, y, asImage(positive, in.DisplayMin, in.DisplayMax))
			if ok {
				proof.SetNRGBA(x, y, longEvidenceColors[0])
			} else {
				proof.SetNRGBA(x, y, longEvidenceColors[1])
			}
			scan.SetNRGBA64(x, y, c)
		}
	}
	report.Long = &long
	var err error
	if report.Positive, err = encode(out); err != nil {
		return Report{}, err
	}
	if report.Evidence, err = encode(proof); err != nil {
		return Report{}, err
	}
	if report.Scan, err = encode(scan); err != nil {
		return Report{}, err
	}
	return report, nil
}

// restoreChannel 把单通道扫描码值经短曝尺换成等效档，再扣除该时长的
// 感光偏移还原实际曝光。等效档越短尺、区间多段或没有证据时标待查；
// 单段用中点生成正片。证据判定不依赖显示范围。
func restoreChannel(raw uint16, ch int, in Input, cal Calibration, segs []Segment) (float64, bool) {
	curve := cal.Curves[ch]
	if raw <= in.Black {
		return curve[len(curve)-1].Stops, false
	}
	if raw >= in.White {
		return curve[0].Stops, false
	}
	d := density(transmission(raw, in.Black, in.White), cal.Base.Median[ch])
	eq, state := curve.lookup(d)
	if state != Supported {
		return eq, false // 等效档越短尺
	}
	switch len(segs) {
	case 0:
		return eq, false // 没有证据
	case 1:
		return eq - (segs[0].Low+segs[0].High)/2, true
	default:
		span := (segs[0].Low + segs[len(segs)-1].High) / 2
		return eq - span, false // 多段：预览取总跨度中点，证据标待查
	}
}
