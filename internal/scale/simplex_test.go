package scale

import (
	"math"
	"testing"
)

func approx(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestSimplexKnownMax(t *testing.T) {
	// max x + y s.t. x + 2y <= 4, x <= 3, y <= 2, x,y have lower bound 0.
	lo := []float64{0, 0}
	rows := []Row{
		{A: []float64{1, 2}, B: 4},
		{A: []float64{1, 0}, B: 3},
		{A: []float64{0, 1}, B: 2},
	}
	mn, mx, ok := extremum(lo, rows, []float64{1, 1})
	if !ok {
		t.Fatal("expected feasible")
	}
	if !approx(mx, 3.5, 1e-6) { // x<=3 binds: (3, 0.5) -> 3.5
		t.Fatalf("max = %v, want 3.5 (x=3,y=0.5)", mx)
	}
	if !approx(mn, 0, 1e-6) {
		t.Fatalf("min = %v, want 0", mn)
	}
}

func TestSimplexFreeCoordinatesAndShift(t *testing.T) {
	// x in [-3, 3], objective x: max 3 min -3 via lower-bound shift.
	lo := []float64{-3}
	rows := []Row{{A: []float64{1}, B: 3}}
	mn, mx, ok := extremum(lo, rows, []float64{1})
	if !ok {
		t.Fatal("expected feasible")
	}
	if !approx(mx, 3, 1e-7) || !approx(mn, -3, 1e-7) {
		t.Fatalf("got min=%v max=%v", mn, mx)
	}
}

func TestSimplexChainAndNegativeRHS(t *testing.T) {
	// x_q - x_p >= 0.4 with x_p in [-1.7,0.3], x_q in [-0.3,1.7].
	// Objective 0.5 x_p + 0.5 x_q max = 1.0 at (0.3,1.7); min = -1.0 at (-1.7,-0.3).
	lo := []float64{-1.7, -0.3}
	rows := []Row{
		{A: []float64{1, 0}, B: 0.3},
		{A: []float64{0, 1}, B: 1.7},
		{A: []float64{1, -1}, B: -0.4}, // x_p - x_q <= -0.4
	}
	mn, mx, ok := extremum(lo, rows, []float64{0.5, 0.5})
	if !ok {
		t.Fatal("expected feasible")
	}
	if !approx(mx, 1.0, 1e-6) {
		t.Fatalf("max = %v want 1.0", mx)
	}
	if !approx(mn, -1.0, 1e-6) {
		t.Fatalf("min = %v want -1.0", mn)
	}
}

func TestSimplexInfeasible(t *testing.T) {
	lo := []float64{0}
	rows := []Row{
		{A: []float64{1}, B: 0},   // x <= 0
		{A: []float64{-1}, B: -1}, // -x <= -1 => x >= 1
	}
	if _, _, ok := extremum(lo, rows, []float64{1}); ok {
		t.Fatal("expected infeasible")
	}
	if _, ok := feasiblePoint(lo, rows); ok {
		t.Fatal("feasiblePoint should fail")
	}
}

func TestSimplexHoldoutBandConflict(t *testing.T) {
	// m = 0.5(x0+x1) must be both >= 0.67 and <= -0.67: infeasible.
	lo := []float64{-1.7, -0.3}
	base := []Row{
		{A: []float64{1, 0}, B: 0.3},
		{A: []float64{0, 1}, B: 1.7},
		{A: []float64{1, -1}, B: -0.4},
	}
	conflict := append(append([]Row{}, base...),
		Row{A: []float64{0.5, 0.5}, B: 1.13},    // m <= 1.13 (loose)
		Row{A: []float64{-0.5, -0.5}, B: -0.67}, // -m <= -0.67 => m >= 0.67
		Row{A: []float64{-0.5, -0.5}, B: 1.13},  // -m <= 1.13 => m >= -1.13
		Row{A: []float64{0.5, 0.5}, B: -0.67},   // m <= -0.67
	)
	if _, ok := feasiblePoint(lo, conflict); ok {
		t.Fatal("conflicting bands must be infeasible")
	}
	// Each band alone is feasible.
	onlyHigh := append(append([]Row{}, base...),
		Row{A: []float64{-0.5, -0.5}, B: -0.67})
	if _, ok := feasiblePoint(lo, onlyHigh); !ok {
		t.Fatal("high band alone should be feasible")
	}
	onlyLow := append(append([]Row{}, base...),
		Row{A: []float64{0.5, 0.5}, B: -0.67})
	if _, ok := feasiblePoint(lo, onlyLow); !ok {
		t.Fatal("low band alone should be feasible")
	}
}
