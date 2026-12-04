package product

import (
	"bytes"
	"fmt"
	"image/png"
	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
	"math"
	"reflect"
	"slices"
	"strings"
)

func findNode(lg *film.LongReport, duration float64) *film.LongNodeReport {
	for i := range lg.Nodes {
		if lg.Nodes[i].Duration == duration {
			return &lg.Nodes[i]
		}
	}
	return nil
}

func findStrip(lg *film.LongReport, label string) *film.LongStripReport {
	for i := range lg.Strips {
		if lg.Strips[i].Label == label {
			return &lg.Strips[i]
		}
	}
	return nil
}

func sameLabels(have []string, want ...string) bool {
	if len(have) != len(want) {
		return false
	}
	a, b := slices.Clone(have), slices.Clone(want)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func hasLabel(labels []string, want string) bool {
	return slices.Contains(labels, want)
}

func mid(v [2]float64) float64 { return (v[0] + v[1]) / 2 }

func longChecks() map[string]webkit.Check {
	return map[string]webkit.Check{
		// 长曝还原主流程：等效档换算、逐时长拟合、验收、对数插值、
		// 单段中点正片；并核对显示范围不改变证据。
		"long-restore": func(p webkit.Probe) error {
			out, e := call(p, sampleLong())
			if e != nil {
				return e
			}
			lg := out.Long
			if lg == nil {
				return fmt.Errorf("缺少长曝报告")
			}
			if len(lg.Nodes) != 3 {
				return fmt.Errorf("时长节点数 %d，预期 3", len(lg.Nodes))
			}
			for _, node := range lg.Nodes {
				if !node.Verified || len(node.Explanations) != 1 || len(node.Explanations[0].Kept) != 3 {
					return fmt.Errorf("节点 %gs 未按整块试片核验", node.Duration)
				}
				for c := 0; c < 3; c++ {
					if math.Abs(mid(node.Explanations[0].Shift[c])-longShift(c, node.Duration)) > .02 {
						return fmt.Errorf("节点 %gs 通道 %d 感光偏移偏离真值", node.Duration, c+1)
					}
				}
			}
			// 等效档 = 标称档 + 共同测光误差 + 感光偏移
			strip := findStrip(lg, "L100-3")
			if strip == nil {
				return fmt.Errorf("缺少试片 L100-3")
			}
			for c := 0; c < 3; c++ {
				want := 1 + .1 + longShift(c, 100)
				if math.Abs(strip.Equiv[c]-want) > .01 {
					return fmt.Errorf("试片 L100-3 通道 %d 等效档 %.4f，预期 %.4f", c+1, strip.Equiv[c], want)
				}
			}
			// 场景时长逐色可行区间：单段、覆盖真值、出处可溯
			for c := 0; c < 3; c++ {
				segs := lg.Segments[c]
				if len(segs) != 1 {
					return fmt.Errorf("通道 %d 区间段数 %d，预期单段", c+1, len(segs))
				}
				seg, truth := segs[0], longShift(c, 30)
				if seg.Low > truth+.01 || seg.High < truth-.01 {
					return fmt.Errorf("通道 %d 可行区间 [%.3f,%.3f] 未覆盖真值 %.3f", c+1, seg.Low, seg.High, truth)
				}
				if !strings.Contains(seg.Source, "10s") || !strings.Contains(seg.Source, "100s") {
					return fmt.Errorf("通道 %d 缺少校准出处", c+1)
				}
			}
			// 正片单段中点与报告区间一致
			img, e := png.Decode(bytes.NewReader(out.Positive))
			if e != nil {
				return e
			}
			r, g, b, _ := img.At(120, 64).RGBA()
			got := [3]uint16{uint16(r), uint16(g), uint16(b)}
			exposure := -2 + 3.4*.5 + .3*math.Sin(8*.5+6*.5)
			for c := 0; c < 3; c++ {
				seg := lg.Segments[c][0]
				value := exposure + longShift(c, 30) - (seg.Low+seg.High)/2
				want := uint16(math.Round((value + 3) / 6 * 65535))
				if diff := int(got[c]) - int(want); diff < -16 || diff > 16 {
					return fmt.Errorf("正片通道 %d 码值 %d，预期 %d 附近", c+1, got[c], want)
				}
			}
			// 证据计数：越短尺区域标待查，其余可信
			total := out.Width * out.Height
			if lg.Counts[0]+lg.Counts[1] != total {
				return fmt.Errorf("证据没有覆盖整个场景")
			}
			if lg.Counts[1] < 1000 || lg.Counts[1] > 3500 {
				return fmt.Errorf("待查像素 %d 与越尺区域不符", lg.Counts[1])
			}
			// 改变显示范围不能改变证据
			in := sampleLong()
			in.DisplayMin, in.DisplayMax = -4, 4
			again, e := call(p, in)
			if e != nil {
				return e
			}
			if !bytes.Equal(out.Evidence, again.Evidence) || out.Long.Counts != again.Long.Counts {
				return fmt.Errorf("显示范围改变了证据")
			}
			if !reflect.DeepEqual(out.Long.Segments, again.Long.Segments) {
				return fmt.Errorf("显示范围改变了可行区间")
			}
			if bytes.Equal(out.Positive, again.Positive) {
				return fmt.Errorf("显示范围应只影响预览")
			}
			return nil
		},
		// 两组留片数相同但三色搭配不同的试片：逐色挑块会拼出同一实物上
		// 不成立的校准；拟合只留整块组合，独立验收只认其中一组。
		"long-strip-vote": func(p webkit.Probe) error {
			g1 := [3]float64{.3, .6, .9}
			g2 := [3]float64{.8, .1, 1.4}
			tol := [3]float64{.03, .03, .03}
			build := func(withAccept bool) film.Input {
				b := newLongBench()
				b.order(10, 2)
				b.strip("P1", 10, 1.0, .05, -.15, .15, tol, false, g1)
				b.strip("P2", 10, 2.0, -.05, -.15, .15, tol, false, g1)
				b.strip("P3", 10, 1.5, .02, -.15, .15, tol, false, g2)
				b.strip("P4", 10, 1.0, -.02, -.15, .15, tol, false, g2)
				if withAccept {
					b.strip("V1", 10, 1.2, 0, -.15, .15, tol, true, g1)
				}
				b.sceneAt(func(u, v float64) [3]float64 { return [3]float64{.5, .5, .5} })
				return b.input()
			}
			// 无验收阶：两组同票解释并列，场景区间多段，证据全部待查
			out, e := call(p, build(false))
			if e != nil {
				return e
			}
			node := findNode(out.Long, 10)
			if node == nil || !node.Verified || len(node.Explanations) != 2 {
				return fmt.Errorf("应并列保留两组留片最多的解释")
			}
			for _, ex := range node.Explanations {
				if hasLabel(ex.Kept, "P1") && hasLabel(ex.Kept, "P3") || hasLabel(ex.Kept, "P2") && hasLabel(ex.Kept, "P4") {
					return fmt.Errorf("逐色挑块拼出的校准不应成立")
				}
			}
			if !sameLabels(node.Explanations[0].Kept, "P1", "P2") && !sameLabels(node.Explanations[1].Kept, "P1", "P2") {
				return fmt.Errorf("缺少解释 {P1,P2}")
			}
			if !sameLabels(node.Explanations[0].Kept, "P3", "P4") && !sameLabels(node.Explanations[1].Kept, "P3", "P4") {
				return fmt.Errorf("缺少解释 {P3,P4}")
			}
			for c := 0; c < 3; c++ {
				segs := out.Long.Segments[c]
				if len(segs) != 2 || segs[0].High >= segs[1].Low {
					return fmt.Errorf("通道 %d 应保留两段分开的区间", c+1)
				}
			}
			if out.Long.Counts[1] != out.Width*out.Height || out.Long.Counts[0] != 0 {
				return fmt.Errorf("多段区间应全部标待查")
			}
			// 有验收阶：只认与 {P1,P2} 共同成立的一组
			out, e = call(p, build(true))
			if e != nil {
				return e
			}
			node = findNode(out.Long, 10)
			if node == nil || !node.Verified {
				return fmt.Errorf("验收后节点应核验")
			}
			passed, failed := 0, 0
			for _, ex := range node.Explanations {
				if !ex.Pass {
					failed++
					continue
				}
				passed++
				if !sameLabels(ex.Kept, "P1", "P2") {
					return fmt.Errorf("验收只应认 {P1,P2} 一组")
				}
				for c := 0; c < 3; c++ {
					if math.Abs(mid(ex.Shift[c])-g1[c]) > .02 {
						return fmt.Errorf("通过解释通道 %d 偏移偏离真值", c+1)
					}
				}
			}
			if passed != 1 || failed != 1 {
				return fmt.Errorf("验收应只筛掉两组中的一组")
			}
			if out.Long.Counts[0] != out.Width*out.Height {
				return fmt.Errorf("单段区间应全部可信")
			}
			return nil
		},
		// 验收阶蓝色落到短尺外：节点核验失败，相邻有效时长不能跨过该节点。
		"long-accept-offscale": func(p webkit.Probe) error {
			tol := [3]float64{.03, .03, .03}
			shifts := map[float64][3]float64{10: {.2, .4, .6}, 100: {.4, .8, 1.2}, 1000: {.6, 1.2, 1.8}}
			build := func(scene float64, blueOff bool) film.Input {
				b := newLongBench()
				b.order(scene, 0)
				labels := []string{"N1", "N2", "N3", "N4", "N5", "N6"}
				i := 0
				for _, d := range []float64{10, 100, 1000} {
					for _, cfg := range [2][2]float64{{0, .05}, {1, -.05}} {
						b.strip(labels[i], d, cfg[0], cfg[1], -.15, .15, tol, false, shifts[d])
						i++
					}
				}
				accept := shifts[100]
				if blueOff {
					accept[2] = 3.1 // 蓝色等效档越短尺
				}
				b.strip("W1", 100, .5, 0, -.15, .15, tol, true, accept)
				b.sceneAt(func(u, v float64) [3]float64 { return [3]float64{1, 1, 1} })
				return b.input()
			}
			allPending := func(scene float64, blueOff bool, what string) error {
				out, e := call(p, build(scene, blueOff))
				if e != nil {
					return e
				}
				if out.Long.Counts[1] != out.Width*out.Height {
					return fmt.Errorf("%s：场景应全部待查", what)
				}
				return nil
			}
			out, e := call(p, build(5, true))
			if e != nil {
				return e
			}
			if node := findNode(out.Long, 100); node == nil || node.Verified || node.Note == "" {
				return fmt.Errorf("验收阶蓝色越尺应使 100s 节点核验失败")
			}
			if !findNode(out.Long, 10).Verified || !findNode(out.Long, 1000).Verified {
				return fmt.Errorf("其余节点应正常核验")
			}
			if out.Long.Counts[0] != out.Width*out.Height {
				return fmt.Errorf("短曝节点与 10s 之间应全部可信")
			}
			if e := allPending(30, true, "10s 与失败的 100s 相邻"); e != nil {
				return e
			}
			if e := allPending(300, true, "不能跨过失败的 100s 节点"); e != nil {
				return e
			}
			if e := allPending(3000, true, "不能向尺外时长外推"); e != nil {
				return e
			}
			// 验收阶回到尺内后，相邻节点恢复插值
			out, e = call(p, build(30, false))
			if e != nil {
				return e
			}
			if !findNode(out.Long, 100).Verified {
				return fmt.Errorf("验收阶在尺内时 100s 节点应核验")
			}
			if out.Long.Counts[0] != out.Width*out.Height {
				return fmt.Errorf("相邻节点均核验后场景应全部可信")
			}
			return nil
		},
		// 留片最多的解释被验收否决时，不能退回票数更低的解释。
		"long-no-fallback": func(p webkit.Probe) error {
			g1 := [3]float64{.3, .6, .9}
			g2 := [3]float64{.9, .2, 1.5}
			tol := [3]float64{.03, .03, .03}
			build := func(acceptShift [3]float64) film.Input {
				b := newLongBench()
				b.order(10, 3)
				b.strip("P1", 10, .5, .05, -.15, .15, tol, false, g1)
				b.strip("P2", 10, 1.0, -.05, -.15, .15, tol, false, g1)
				b.strip("P3", 10, 1.5, .02, -.15, .15, tol, false, g1)
				b.strip("P4", 10, .5, 0, -.15, .15, tol, false, g2)
				b.strip("P5", 10, 1.2, -.03, -.15, .15, tol, false, g2)
				b.strip("V1", 10, 1.0, 0, -.15, .15, tol, true, acceptShift)
				b.sceneAt(func(u, v float64) [3]float64 { return [3]float64{1, 1, 1} })
				return b.input()
			}
			out, e := call(p, build(g2))
			if e != nil {
				return e
			}
			node := findNode(out.Long, 10)
			if node == nil || node.Verified {
				return fmt.Errorf("最高票解释被否决后节点应失败，不能退回低票解释")
			}
			if len(node.Explanations) != 1 || !sameLabels(node.Explanations[0].Kept, "P1", "P2", "P3") {
				return fmt.Errorf("只应报告留片最多的解释")
			}
			if node.Explanations[0].Pass {
				return fmt.Errorf("该解释不应通过验收")
			}
			if out.Long.Counts[1] != out.Width*out.Height {
				return fmt.Errorf("失败节点的场景应全部待查")
			}
			out, e = call(p, build(g1))
			if e != nil {
				return e
			}
			if !findNode(out.Long, 10).Verified {
				return fmt.Errorf("验收与最高票解释一致时应核验")
			}
			return nil
		},
		// 任一色越短尺或三色不能共用一个测光误差的试片，不能计入支持。
		"long-strip-reject": func(p webkit.Probe) error {
			g1 := [3]float64{.3, .6, .9}
			tol := [3]float64{.03, .03, .03}
			build := func(maxReject int) film.Input {
				b := newLongBench()
				b.order(10, maxReject)
				b.strip("P1", 10, .5, .05, -.15, .15, tol, false, g1)
				b.strip("P2", 10, 1.5, -.05, -.15, .15, tol, false, g1)
				b.strip("E1", 10, 1.0, 0, -.15, .15, tol, false, [3]float64{.3, .6, 1.4}) // 蓝色无法共用测光误差
				b.strip("F1", 10, 1.0, 0, -.15, .15, tol, false, [3]float64{.3, .6, 3.1}) // 蓝色等效档越短尺
				b.sceneAt(func(u, v float64) [3]float64 { return [3]float64{1, 1, 1} })
				return b.input()
			}
			out, e := call(p, build(2))
			if e != nil {
				return e
			}
			node := findNode(out.Long, 10)
			if node == nil || !node.Verified || len(node.Explanations) != 1 {
				return fmt.Errorf("剔除两块问题试片后应核验")
			}
			ex := node.Explanations[0]
			if !sameLabels(ex.Kept, "P1", "P2") || !sameLabels(ex.Dropped, "E1", "F1") {
				return fmt.Errorf("应剔除 E1、F1 并保留 P1、P2")
			}
			if f := findStrip(out.Long, "F1"); f == nil || f.OnRuler[2] || !f.OnRuler[0] || !f.OnRuler[1] {
				return fmt.Errorf("F1 应只有蓝色判为越尺")
			}
			if s := findStrip(out.Long, "E1"); s == nil || !s.OnRuler[0] || !s.OnRuler[1] || !s.OnRuler[2] {
				return fmt.Errorf("E1 三色都在尺内，但不能共用测光误差")
			}
			out, e = call(p, build(1))
			if e != nil {
				return e
			}
			if findNode(out.Long, 10).Verified {
				return fmt.Errorf("超过工单剔除上限不应核验")
			}
			return nil
		},
	}
}
