package film

import (
	"image"
	"math"
	"sort"
)

// strongEdge 是相邻像素在三通道 16 位码值上的总跳变门槛。
// 合成阶梯格块边界的跳变通常超过数万，平滑场景渐变每像素仅数百，据此区分。
const strongEdge = 4000.0

// detectStripBands 在全图中查找疑似阶梯窄条包络（不依赖工单圈选），
// 用于发现“旁边碰巧还有一条类似条带”的干扰带。结果为原扫描坐标矩形。
// 水平条带与垂直条带分别按投影剖面检测，并要求细长比与边界间距规律，
// 避免把多条平行带误并为一条或把堆叠的水平带误判成垂直条。
func detectStripBands(img *image.NRGBA64, pitchMax float64) []Rect {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 12 || h < 12 {
		return nil
	}
	vdiff := func(x, y int) float64 {
		c1 := img.NRGBA64At(b.Min.X+x, b.Min.Y+y)
		c2 := img.NRGBA64At(b.Min.X+x+1, b.Min.Y+y)
		return math.Abs(float64(c1.R)-float64(c2.R)) +
			math.Abs(float64(c1.G)-float64(c2.G)) +
			math.Abs(float64(c1.B)-float64(c2.B))
	}
	hdiff := func(x, y int) float64 {
		c1 := img.NRGBA64At(b.Min.X+x, b.Min.Y+y)
		c2 := img.NRGBA64At(b.Min.X+x, b.Min.Y+y+1)
		return math.Abs(float64(c1.R)-float64(c2.R)) +
			math.Abs(float64(c1.G)-float64(c2.G)) +
			math.Abs(float64(c1.B)-float64(c2.B))
	}

	var rects []Rect

	// 水平走向条带：逐行统计强垂直边界数，连续高分行构成条带纵向范围，
	// 再在该 y 区间内统计边界列得到横向跨度。
	rowCnt := make([]int, h)
	for y := 0; y < h; y++ {
		n := 0
		for x := 0; x < w-1; x++ {
			if vdiff(x, y) > strongEdge {
				n++
			}
		}
		rowCnt[y] = n
	}
	for _, run := range contiguousRuns(rowCnt, 4, 6, 2) {
		y0, y1 := run[0], run[1]
		xScore := make([]int, w-1)
		for y := y0; y <= y1; y++ {
			for x := 0; x < w-1; x++ {
				if vdiff(x, y) > strongEdge {
					xScore[x]++
				}
			}
		}
		thr := maxInt(3, int(math.Ceil(float64(y1-y0+1)*0.5)))
		xs := positionsAbove(xScore, thr)
		if len(xs) == 0 {
			continue
		}
		r := Rect{X: xs[0], Y: y0, Width: xs[len(xs)-1] - xs[0] + 2, Height: y1 - y0 + 1}
		r = expandRect(r, 3, b)
		if isNarrowStrip(r, true) {
			rects = append(rects, r)
		}
	}

	// 垂直走向条带：对称处理。
	colCnt := make([]int, w)
	for x := 0; x < w; x++ {
		n := 0
		for y := 0; y < h-1; y++ {
			if hdiff(x, y) > strongEdge {
				n++
			}
		}
		colCnt[x] = n
	}
	for _, run := range contiguousRuns(colCnt, 4, 6, 2) {
		x0, x1 := run[0], run[1]
		yScore := make([]int, h-1)
		for x := x0; x <= x1; x++ {
			for y := 0; y < h-1; y++ {
				if hdiff(x, y) > strongEdge {
					yScore[y]++
				}
			}
		}
		thr := maxInt(3, int(math.Ceil(float64(x1-x0+1)*0.5)))
		ys := positionsAbove(yScore, thr)
		if len(ys) < 4 || !boundaryGapsRegular(ys, pitchMax) {
			continue
		}
		r := Rect{X: x0, Y: ys[0], Width: x1 - x0 + 1, Height: ys[len(ys)-1] - ys[0] + 2}
		r = expandRect(r, 3, b)
		if isNarrowStrip(r, false) {
			rects = append(rects, r)
		}
	}

	return dedupeRects(rects)
}

// boundaryGapsRegular 要求垂直候选沿长轴的强边界行间距不超过工单阶距上限：
// 真正的垂直阶梯边界沿条带连续分布；两条分离水平带堆叠产生的跨带大空隙会被拒绝。
func boundaryGapsRegular(ys []int, pitchMax float64) bool {
	limit := math.Max(12, pitchMax)
	for i := 1; i < len(ys); i++ {
		if float64(ys[i]-ys[i-1]) > limit {
			return false
		}
	}
	return true
}

// isNarrowStrip 要求检出框沿声称走向足够细长（窄条），排除把多条平行带
// 或场景结构框成一个大框的情况。
func isNarrowStrip(r Rect, horizontal bool) bool {
	long := r.Width
	short := r.Height
	if !horizontal {
		long, short = r.Height, r.Width
	}
	return long >= 24 && short >= 6 && float64(long)/float64(short) >= 2.5
}

// contiguousRuns 返回计数 ≥ thr 的连续下标区间，允许 gapMerge 个低计数间隔合并，
// 且区间长度至少 minLen。
func contiguousRuns(values []int, thr, minLen, gapMerge int) [][2]int {
	var runs [][2]int
	start := -1
	lastHigh := -1
	for i, v := range values {
		if v >= thr {
			if start == -1 {
				start = i
			}
			lastHigh = i
		} else if start != -1 && i-lastHigh > gapMerge {
			if lastHigh-start+1 >= minLen {
				runs = append(runs, [2]int{start, lastHigh})
			}
			start = -1
			lastHigh = -1
		}
	}
	if start != -1 && lastHigh-start+1 >= minLen {
		runs = append(runs, [2]int{start, lastHigh})
	}
	return runs
}

func positionsAbove(values []int, thr int) []int {
	var out []int
	for i, v := range values {
		if v >= thr {
			out = append(out, i)
		}
	}
	return out
}

func expandRect(r Rect, pad int, b image.Rectangle) Rect {
	r.X = maxInt(b.Min.X, r.X-pad)
	r.Y = maxInt(b.Min.Y, r.Y-pad)
	r.Width = minInt(b.Dx()-r.X, r.Width+2*pad)
	r.Height = minInt(b.Dy()-r.Y, r.Height+2*pad)
	return r
}

// dedupeRects 去除高度重叠的重复检出；不同条带（即使邻近或投影重叠）保留为独立包络，
// 不做并集链式合并，以免把干扰带与目标带糊成一个搜索框。
func dedupeRects(rs []Rect) []Rect {
	if len(rs) == 0 {
		return nil
	}
	sort.Slice(rs, func(i, j int) bool {
		ai := rs[i].Width * rs[i].Height
		aj := rs[j].Width * rs[j].Height
		if ai != aj {
			return ai > aj
		}
		if rs[i].Y != rs[j].Y {
			return rs[i].Y < rs[j].Y
		}
		return rs[i].X < rs[j].X
	})
	kept := make([]Rect, 0, len(rs))
	for _, r := range rs {
		dup := false
		for _, k := range kept {
			if rectOverlapRatio(r, k) > 0.6 || rectContained(r, k) || rectContained(k, r) {
				dup = true
				break
			}
		}
		if !dup {
			kept = append(kept, r)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Y != kept[j].Y {
			return kept[i].Y < kept[j].Y
		}
		return kept[i].X < kept[j].X
	})
	return kept
}

func rectIntersection(a, b Rect) Rect {
	x := maxInt(a.X, b.X)
	y := maxInt(a.Y, b.Y)
	x2 := minInt(a.X+a.Width, b.X+b.Width)
	y2 := minInt(a.Y+a.Height, b.Y+b.Height)
	if x2 <= x || y2 <= y {
		return Rect{}
	}
	return Rect{X: x, Y: y, Width: x2 - x, Height: y2 - y}
}

func rectOverlapRatio(a, b Rect) float64 {
	inter := rectIntersection(a, b)
	if inter.Width == 0 {
		return 0
	}
	ia := float64(inter.Width * inter.Height)
	small := math.Min(float64(a.Width*a.Height), float64(b.Width*b.Height))
	return ia / small
}

func rectContained(a, b Rect) bool {
	return a.X >= b.X && a.Y >= b.Y &&
		a.X+a.Width <= b.X+b.Width && a.Y+a.Height <= b.Y+b.Height
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
