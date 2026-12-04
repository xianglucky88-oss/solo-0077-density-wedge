package scale

// A small two-phase simplex solver for the tiny linear programs used by the
// common-scale engine. Variables are free exposure coordinates in stops; the
// caller supplies finite lower bounds per variable and all constraints as
// A·x <= b in the original coordinates. The solver shifts x_i = u_i + lo_i
// so that the tableau only contains non-negative variables.

import "math"

const (
	lpEps      = 1e-10
	lpFeasEps  = 1e-7
	lpPivotEps = 1e-12
)

// Row is one linear inequality A·x <= B in original x coordinates.
type Row struct {
	A []float64
	B float64
}

type lp struct {
	n    int // number of original variables
	lo   []float64
	rows []Row
}

type lpSolution struct {
	ok  bool
	x   []float64 // solution in original coordinates
	obj float64   // objective value c·x (c may be nil)
}

// solve maximizes c·x. A nil c only asks for a feasible point.
func (l lp) solve(c []float64) lpSolution {
	n := l.n
	r := len(l.rows)
	if len(l.lo) != n {
		return lpSolution{}
	}
	// Shift to u = x - lo >= 0 and shift every right-hand side.
	shifted := make([]Row, r)
	for i, row := range l.rows {
		b := row.B
		a := make([]float64, n)
		copy(a, row.A)
		for j := 0; j < n; j++ {
			b -= a[j] * l.lo[j]
		}
		shifted[i] = Row{A: a, B: b}
	}

	// Column layout: [0,n) original u vars; [n,n+r) one logic var per row
	// (slack for b>=0, surplus for b<0); then artificial columns; rhs last.
	artRows := 0
	for _, row := range shifted {
		if row.B < 0 {
			artRows++
		}
	}
	artStart := n + r
	cols := artStart + artRows + 1 // +1 rhs
	rhsCol := cols - 1
	t := make([][]float64, r)
	basis := make([]int, r)
	artColOfRow := make([]int, r)
	artIndex := 0
	for i, row := range shifted {
		t[i] = make([]float64, cols)
		for j := 0; j < n; j++ {
			t[i][j] = row.A[j]
		}
		if row.B >= 0 {
			t[i][n+i] = 1 // slack
			t[i][rhsCol] = row.B
			basis[i] = n + i
			artColOfRow[i] = -1
		} else {
			// -A·u - q + a = -b  (q surplus with coefficient -1, a artificial)
			for j := 0; j < n; j++ {
				t[i][j] = -row.A[j]
			}
			t[i][n+i] = -1 // surplus
			ac := artStart + artIndex
			artIndex++
			t[i][ac] = 1
			t[i][rhsCol] = -row.B
			basis[i] = ac
			artColOfRow[i] = ac
		}
	}

	// Objective coefficients over tableau columns (in shifted u space).
	objC := make([]float64, cols)
	if c != nil {
		for j := 0; j < n; j++ {
			objC[j] = c[j]
		}
	}
	// Phase I objective: maximize -sum(artificial).
	phase1C := make([]float64, cols)
	for i := 0; i < r; i++ {
		if ac := artColOfRow[i]; ac >= 0 {
			phase1C[ac] = -1
		}
	}

	if !simplexPivot(t, basis, phase1C, rhsCol, artStart, cols) {
		return lpSolution{}
	}
	// Total artificial value.
	artTotal := 0.0
	for i := 0; i < r; i++ {
		if ac := artColOfRow[i]; ac >= 0 {
			if basis[i] == ac {
				artTotal += math.Max(0, t[i][rhsCol])
			}
		}
	}
	if artTotal > lpFeasEps {
		return lpSolution{} // infeasible
	}

	// Drive any artificial still basic at (near) zero out of the basis.
	for i := 0; i < r; i++ {
		ac := artColOfRow[i]
		if ac < 0 || basis[i] != ac {
			continue
		}
		if math.Abs(t[i][rhsCol]) > lpFeasEps {
			return lpSolution{} // artificial positive: should not happen after phase I
		}
		pivotCol := -1
		for j := 0; j < artStart; j++ { // real + logic columns only
			if math.Abs(t[i][j]) > lpPivotEps {
				pivotCol = j
				break
			}
		}
		if pivotCol < 0 {
			// Redundant row (all real coefficients zero): zero it out.
			for j := 0; j < cols; j++ {
				t[i][j] = 0
			}
			basis[i] = -1
			continue
		}
		pivotOn(t, i, pivotCol, r, cols)
		basis[i] = pivotCol
	}

	if c == nil {
		x := l.currentX(t, basis, n, rhsCol)
		return lpSolution{ok: true, x: x}
	}

	// Phase II: optimize the real objective, excluding artificial columns.
	if !simplexPivot(t, basis, objC, rhsCol, artStart, cols) {
		return lpSolution{}
	}
	x := l.currentX(t, basis, n, rhsCol)
	if x == nil {
		return lpSolution{}
	}
	val := 0.0
	for j := 0; j < n; j++ {
		val += c[j] * x[j]
	}
	return lpSolution{ok: true, x: x, obj: val}
}

// simplexPivot runs the primal simplex to optimality for a maximization with
// the given column objective coefficients. Only columns [0, limit) may enter.
// Tableau rows are constraint equations with unit basic columns; basis[i] is
// the column basic in row i (or -1 for a removed redundant row).
func simplexPivot(t [][]float64, basis []int, oc []float64, rhsCol, limit, cols int) bool {
	r := len(t)
	basicSet := make(map[int]bool, r)
	for _, b := range basis {
		if b >= 0 {
			basicSet[b] = true
		}
	}
	for iter := 0; iter < 10000; iter++ {
		// Reduced cost rc[j] = c_j - sum_i c[basis[i]] * t[i][j].
		rc := make([]float64, cols)
		for j := 0; j < limit; j++ {
			if basicSet[j] {
				continue
			}
			v := oc[j]
			for i := 0; i < r; i++ {
				b := basis[i]
				if b >= 0 {
					v -= oc[b] * t[i][j]
				}
			}
			rc[j] = v
		}
		// Bland entering rule: smallest index with positive reduced cost.
		enter := -1
		for j := 0; j < limit; j++ {
			if basicSet[j] {
				continue
			}
			if rc[j] > lpEps {
				enter = j
				break
			}
		}
		if enter < 0 {
			return true // optimal
		}
		// Ratio test.
		pivotRow := -1
		bestRatio := math.Inf(1)
		bestBasisCol := math.MaxInt
		for i := 0; i < r; i++ {
			if basis[i] < 0 {
				continue
			}
			a := t[i][enter]
			if a <= lpPivotEps {
				continue
			}
			ratio := t[i][rhsCol] / a
			if ratio < -lpFeasEps {
				continue
			}
			if ratio < 0 {
				ratio = 0
			}
			bc := basis[i]
			if ratio < bestRatio-lpEps || (math.Abs(ratio-bestRatio) <= lpEps && bc < bestBasisCol) {
				bestRatio = ratio
				pivotRow = i
				bestBasisCol = bc
			}
		}
		if pivotRow < 0 {
			// Unbounded along the entering direction; for our bounded
			// polytopes this should not happen.
			return false
		}
		pivotOn(t, pivotRow, enter, r, cols)
		old := basis[pivotRow]
		basis[pivotRow] = enter
		delete(basicSet, old)
		basicSet[enter] = true
	}
	return false // iteration cap
}

func pivotOn(t [][]float64, pr, pc, r, cols int) {
	pv := t[pr][pc]
	for j := 0; j < cols; j++ {
		t[pr][j] /= pv
	}
	t[pr][pc] = 1
	for i := 0; i < r; i++ {
		if i == pr {
			continue
		}
		f := t[i][pc]
		if math.Abs(f) < 1e-15 {
			continue
		}
		for j := 0; j < cols; j++ {
			t[i][j] -= f * t[pr][j]
		}
		t[i][pc] = 0
	}
}

func (l lp) currentX(t [][]float64, basis []int, n, rhsCol int) []float64 {
	// Non-basic original variables are zero in shifted coordinates; a basic
	// original variable takes its tableau RHS value.
	u := make([]float64, n)
	for i, b := range basis {
		if b >= 0 && b < n {
			u[b] = t[i][rhsCol]
		}
	}
	x := make([]float64, n)
	for j := 0; j < n; j++ {
		x[j] = u[j] + l.lo[j]
	}
	return x
}

// extremum returns min and max of obj·x over the polytope defined by rows
// with per-variable lower bounds lo. ok is false when the polytope is empty.
func extremum(lo []float64, rows []Row, obj []float64) (minV, maxV float64, ok bool) {
	l := lp{n: len(lo), lo: lo, rows: rows}
	mx := l.solve(obj)
	if !mx.ok {
		return 0, 0, false
	}
	mn := l.solve(negate(obj))
	if !mn.ok {
		return 0, 0, false
	}
	// mn maximizes -obj, so its value is the negation of the true minimum.
	return -mn.obj, mx.obj, true
}

func feasiblePoint(lo []float64, rows []Row) ([]float64, bool) {
	l := lp{n: len(lo), lo: lo, rows: rows}
	res := l.solve(nil)
	return res.x, res.ok
}

func negate(v []float64) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		out[i] = -v[i]
	}
	return out
}
