package film

import (
	"math"
	"slices"
)

// zone 是三色感光偏移 s[0..2] 的可行域，下标 3 为参考零点。
// z[i][j] 记录 x[j]-x[i] 的最紧上界。
type zone [4][4]float64

func newZone() (z zone) {
	for i := range z {
		for j := range z[i] {
			z[i][j] = math.Inf(1)
		}
		z[i][i] = 0
	}
	return z
}

// close 求传递闭包；出现负环说明约束矛盾，返回 false。
func (z *zone) close() bool {
	for k := 0; k < 4; k++ {
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				if v := z[i][k] + z[k][j]; v < z[i][j] {
					z[i][j] = v
				}
			}
		}
	}
	for i := 0; i < 4; i++ {
		if z[i][i] < -1e-9 {
			return false
		}
	}
	return true
}

// couple 把一块试片接入可行域：v[c]=等效档-标称档 须满足
// v[c] = m + s[c]（允差 tol[c]），且三色共用一个落在 [lo,hi] 的测光误差 m。
func (z *zone) couple(v, tol [3]float64, lo, hi float64) {
	for c := 0; c < 3; c++ {
		z[c][3] = min(z[c][3], hi+tol[c]-v[c])
		z[3][c] = min(z[3][c], v[c]+tol[c]-lo)
		for d := 0; d < 3; d++ {
			z[c][d] = min(z[c][d], v[d]-v[c]+tol[c]+tol[d])
		}
	}
}

// shift 返回第 c 色感光偏移的投影区间。
func (z zone) shift(c int) (float64, float64) { return -z[c][3], z[3][c] }

// reading 是一块试片的测量结果：短曝等效档与相对标称档的差值。
type reading struct {
	label   string
	nominal float64
	lo      float64
	hi      float64
	tol     [3]float64
	equiv   [3]float64
	on      [3]bool
	allOn   bool
	v       [3]float64
}

type explanation struct {
	kept   []int
	domain zone
	passes []bool
}

// fitNode 在同一时长内枚举解释：拟合以整块实物试片为单位，
// 剔除不超过工单上限，保留至少两种标称曝光档，只留留片最多的解释，
// 再由独立验收阶筛选；验收失败不退回票数更低的解释。
func fitNode(strips []reading, checks []reading, maxReject int) ([]explanation, bool) {
	var usable []int
	forced := 0
	for i, r := range strips {
		if r.allOn {
			usable = append(usable, i)
		} else {
			forced++ // 任一色越短尺的试片不能计入支持
		}
	}
	budget := maxReject - forced
	if budget < 0 {
		return nil, false
	}
	var best []explanation
	bestKept := -1
	consider := func(drop []int) {
		skipped := make([]bool, len(strips))
		for _, i := range drop {
			skipped[i] = true
		}
		var kept []int
		for _, i := range usable {
			if !skipped[i] {
				kept = append(kept, i)
			}
		}
		if len(kept) < 2 || !twoNominals(strips, kept) {
			return
		}
		z := newZone()
		for _, i := range kept {
			r := strips[i]
			z.couple(r.v, r.tol, r.lo, r.hi)
		}
		if !z.close() {
			return
		}
		switch {
		case len(kept) > bestKept:
			bestKept = len(kept)
			best = []explanation{{kept: kept, domain: z}}
		case len(kept) == bestKept:
			best = append(best, explanation{kept: kept, domain: z})
		}
	}
	var enum func(prefix []int, start int)
	enum = func(prefix []int, start int) {
		consider(prefix)
		if len(prefix) == budget {
			return
		}
		for i := start; i < len(usable); i++ {
			enum(append(slices.Clone(prefix), usable[i]), i+1)
		}
	}
	enum(nil, 0)
	verified := false
	for i := range best {
		best[i].passes = make([]bool, len(checks))
		pass := true
		for j, chk := range checks {
			ok := chk.allOn // 验收阶三色都须落在短尺内
			if ok {
				z := best[i].domain
				z.couple(chk.v, chk.tol, chk.lo, chk.hi)
				ok = z.close()
			}
			best[i].passes[j] = ok
			if !ok {
				pass = false
			}
		}
		if pass {
			verified = true
		}
	}
	return best, verified
}

// twoNominals 检查保留的试片是否覆盖至少两种标称曝光档。
func twoNominals(strips []reading, kept []int) bool {
	for a := 0; a < len(kept); a++ {
		for b := a + 1; b < len(kept); b++ {
			if math.Abs(strips[kept[a]].nominal-strips[kept[b]].nominal) > 1e-9 {
				return true
			}
		}
	}
	return false
}
