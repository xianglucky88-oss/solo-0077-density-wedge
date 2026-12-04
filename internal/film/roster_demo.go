package film

// Deterministic canonical work-order used to demonstrate and verify the
// redundancy planner. The scan is synthesised with the same colour law and
// black/white codes as the built-in sample (internal/product/sample.go), so
// every density is produced by the real sampling path.
//
// Story encoded by the fixture (matching the work-order brief):
//   - WO-01 is the only low-edge support block (nominal -3 stops); the
//     protected coordinate P-EDGE-LOW sits just inside its density range.
//   - WO-03/WO-04 are duplicate strips of the same nominal 0-stop exposure
//     with symmetric reading deviations; pooled they equal the approved 0
//     knot, but withdrawing either one leaves an off-approval knot and moves
//     the protected zero-stop pixels beyond the R/G tolerance.
//   - WO-08/WO-09 are two ordered low-edge backup candidates and WO-10 is a
//     zero-stop repeat anchor; WO-07/WO-11 are interior/high-edge decoys that
//     cannot cover the named traps.
//
// The "tight" profile tightens the per-channel tolerance below the anchored
// residual so that NO roster qualifies; PlanReport.MaxRosterScenarios then
// carries the required loss-case / colour / coordinate diagnostics.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
)

const demoBlack = 160
const demoWhite = 65160

var demoBaseCoeff = [3]float64{.82, .52, .33}
var demoSlope = [3]float64{.16, .185, .21}

// demoColor renders the same linear透扫 colour as the product sample; eps is
// a per-channel additive density perturbation (repeat-strip processing drift).
func demoColor(stops float64, eps [3]float64) color.NRGBA64 {
	var v [3]uint16
	for c := 0; c < 3; c++ {
		x := 160 + 65000*demoBaseCoeff[c]*math.Pow(10, -(demoSlope[c]*(stops+3.5)+eps[c]))
		r := int(math.Round(x))
		if r < 0 {
			r = 0
		}
		if r > 65535 {
			r = 65535
		}
		v[c] = uint16(r)
	}
	return color.NRGBA64{R: v[0], G: v[1], B: v[2], A: 65535}
}

func demoFill(img *image.NRGBA64, r Rect, c color.NRGBA64) {
	for y := r.Y; y < r.Y+r.Height; y++ {
		for x := r.X; x < r.X+r.Width; x++ {
			img.SetNRGBA64(x, y, c)
		}
	}
}

// DemoWorkOrder returns the canonical ("canonical") or the tight no-solution
// ("tight") work order, with the scan PNG embedded as base64-ready bytes.
func DemoWorkOrder(profile string) (WorkOrder, error) {
	const W, H = 720, 260
	img := image.NewNRGBA64(image.Rect(0, 0, W, H))
	bg := demoColor(-3.5, [3]float64{})
	demoFill(img, Rect{X: 0, Y: 0, Width: W, Height: H}, bg)

	base := Rect{X: 0, Y: 0, Width: 24, Height: 16}
	demoFill(img, base, demoColor(-3.5, [3]float64{}))

	e := 0.012
	zero := [3]float64{}
	plus := [3]float64{e, e, e}
	minus := [3]float64{-e, -e, -e}
	edgeA := [3]float64{0.0015, 0.0015, 0.0015}
	edgeB := [3]float64{-0.0025, -0.0025, -0.0025}

	type spec struct {
		id, label string
		x         int
		stops     float64
		role      string
		group     string
		order     int
		eps       [3]float64
	}
	blocks := []spec{
		{"WO-01", "块01 低边唯一支持", 30, -3, "confirmed", "EDGE-LOW", 1, zero},
		{"WO-02", "块02 -1.5档", 56, -1.5, "confirmed", "", 2, zero},
		{"WO-03", "块03 零档重复试片A(+)", 82, 0, "confirmed", "DUP-ZERO", 3, plus},
		{"WO-04", "块04 零档重复试片B(-)", 108, 0, "confirmed", "DUP-ZERO", 4, minus},
		{"WO-05", "块05 +1.5档", 134, 1.5, "confirmed", "", 5, zero},
		{"WO-06", "块06 高边+3档", 160, 3, "confirmed", "EDGE-HIGH", 6, zero},
		{"WO-07", "块07 备阶 内阶+0.7", 186, 0.7, "backup", "", 7, zero},
		{"WO-08", "块08 备阶 低边支持A(+)", 212, -3, "backup", "EDGE-LOW", 8, edgeA},
		{"WO-09", "块09 备阶 低边支持B(-)", 238, -3, "backup", "EDGE-LOW", 9, edgeB},
		{"WO-10", "块10 备阶 零档重复锚", 264, 0, "backup", "DUP-ZERO", 10, zero},
		{"WO-11", "块11 备阶 高边+3", 290, 3, "backup", "EDGE-HIGH", 11, zero},
	}
	woBlocks := make([]WOBlock, 0, len(blocks))
	for _, b := range blocks {
		area := Rect{X: b.x, Y: 0, Width: 22, Height: 16}
		demoFill(img, area, demoColor(b.stops, b.eps))
		woBlocks = append(woBlocks, WOBlock{
			ID: b.id, Label: b.label, Area: area, Stops: b.stops,
			Role: b.role, Group: b.group, Order: b.order,
		})
	}

	crop := Rect{X: 0, Y: 24, Width: W, Height: H - 24}
	// Smooth deterministic scene field; all ordinary pixels stay inside the
	// approved [-3,3] stop span.
	for y := crop.Y; y < crop.Y+crop.Height; y++ {
		for x := crop.X; x < crop.X+crop.Width; x++ {
			u := float64(x) / float64(W)
			v := float64(y-crop.Y) / float64(crop.Height)
			level := -1.2 + 2.2*u + 0.25*math.Sin(6*u+4*v)
			img.SetNRGBA64(x, y, demoColor(level, zero))
		}
	}
	protected := []ProtectedPoint{
		{X: 64, Y: 140, Name: "P-EDGE-LOW 低边保护坐标(设计-2.85停)"},
		{X: 150, Y: 120, Name: "P-DUP-ZERO 零档保护坐标(设计0停)"},
		{X: 200, Y: 120, Name: "P-DUP-PLUS 零档上侧保护坐标(设计+0.35停)"},
		{X: 250, Y: 180, Name: "P-DUP-MINUS 零档下侧保护坐标(设计-0.6停)"},
		{X: 360, Y: 120, Name: "P-MID 中部保护坐标(设计+1.0停)"},
	}
	designLevels := []float64{-2.85, 0, 0.35, -0.6, 1.0}
	for i, p := range protected {
		img.SetNRGBA64(p.X, p.Y, demoColor(designLevels[i], zero))
	}

	// Approved ruler: the official law knots at the five canonical stops.
	appr := ApprovedRuler{Curves: [3]Curve{}}
	apprStops := []float64{-3, -1.5, 0, 1.5, 3}
	for c := 0; c < 3; c++ {
		line := make([]Knot, 0, len(apprStops))
		for _, s := range apprStops {
			line = append(line, Knot{Label: fmtLabel(s), Stops: s, Density: demoSlope[c] * (s + 3.5)})
		}
		appr.Curves[c] = line
	}

	tol := [3]float64{0.05, 0.06, 0.08}
	name := "canonical"
	if profile == "tight" {
		name = "tight"
		tol = [3]float64{0.03, 0.03, 0.04}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return WorkOrder{}, err
	}
	return WorkOrder{
		Name:       "workorder-" + name,
		Scan:       buf.Bytes(),
		Base:       base,
		Black:      demoBlack,
		White:      demoWhite,
		Crop:       crop,
		DisplayMin: -3,
		DisplayMax: 3,
		Blocks:     woBlocks,
		Protected:  protected,
		Approved:   appr,
		Tolerance:  tol,
	}, nil
}

func fmtLabel(s float64) string {
	return "APP-" + strconv.FormatFloat(s, 'f', -1, 64)
}
