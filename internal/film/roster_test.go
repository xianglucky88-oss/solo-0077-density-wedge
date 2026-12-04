package film

import (
	"fmt"
	"strings"
	"testing"
)

func ids(rep *PlanReport) string { return strings.Join(rep.ChosenBackupIDs, "+") }

func TestDemoCanonicalSelection(t *testing.T) {
	wo, err := DemoWorkOrder("canonical")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := PlanRoster(wo)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Feasible {
		t.Fatal("canonical work order must have a qualifying roster")
	}
	if rep.MinBackupCount != 2 {
		t.Fatalf("minimum backups = %d, want 2", rep.MinBackupCount)
	}
	if got := ids(rep); got != "WO-08+WO-10" {
		t.Fatalf("tie-break choice = %s, want WO-08+WO-10 (work-order order)", got)
	}
	foundTie := false
	for _, set := range rep.TiedMinBackupSets {
		if strings.Join(set, "+") == "WO-09+WO-10" {
			foundTie = true
		}
	}
	if !foundTie {
		t.Fatalf("expected tied alternative WO-09+WO-10, got %v", rep.TiedMinBackupSets)
	}
	if len(rep.ChosenScenarios) != 1+len(rep.RosterIDs) {
		t.Fatalf("scenario count = %d", len(rep.ChosenScenarios))
	}
	for _, sc := range rep.ChosenScenarios {
		if !sc.OK {
			t.Fatalf("chosen roster scenario %s lost=%s fails: %s", sc.Kind, sc.LostID, sc.CurveError)
		}
	}
	if rep.PositiveWidth != 720 || rep.PositiveHeight != 236 || rep.PositiveBitDepth != 16 {
		t.Fatalf("positive PNG meta = %dx%d %d-bit", rep.PositiveWidth, rep.PositiveHeight, rep.PositiveBitDepth)
	}
}

func TestDemoTightHasNoRosterDiagnostics(t *testing.T) {
	wo, err := DemoWorkOrder("tight")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := PlanRoster(wo)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Feasible {
		t.Fatal("tight tolerance must make every roster infeasible")
	}
	if len(rep.MaxRosterScenarios) == 0 {
		t.Fatal("missing max-roster diagnostics")
	}
	saw := map[string]bool{}
	for _, sc := range rep.MaxRosterScenarios {
		if sc.OK {
			continue
		}
		for _, f := range sc.Failures {
			if f.Name == "P-DUP-ZERO 零档保护坐标(设计0停)" && (f.ChannelName == "R" || f.ChannelName == "G") {
				saw[sc.LostID+"/"+f.ChannelName] = true
			}
		}
	}
	for _, key := range []string{"WO-03/R", "WO-03/G", "WO-04/R", "WO-04/G"} {
		if !saw[key] {
			t.Fatalf("tight diagnostics missing %s; saw %v", key, saw)
		}
	}
}

// TestSingleBackupRejectionTable proves no one-backup roster is sufficient and
// records the decisive failing withdrawal for each candidate.
func TestSingleBackupRejectionTable(t *testing.T) {
	wo, err := DemoWorkOrder("canonical")
	if err != nil {
		t.Fatal(err)
	}
	confirmed := []string{"WO-01", "WO-02", "WO-03", "WO-04", "WO-05", "WO-06"}
	for _, cand := range []string{"WO-07", "WO-08", "WO-09", "WO-10", "WO-11"} {
		roster := append(append([]string{}, confirmed...), cand)
		scs, err := EvaluateRosterScenarios(wo, roster)
		if err != nil {
			t.Fatal(err)
		}
		anyFail := false
		for _, sc := range scs {
			if sc.OK {
				continue
			}
			anyFail = true
			decisive := ""
			if sc.CurveError != "" {
				decisive = "制尺: " + sc.CurveError
			} else if len(sc.Failures) > 0 {
				f := sc.Failures[0]
				decisive = fmt.Sprintf("%s@(%d,%d)%s: %s", f.Name, f.X, f.Y, f.ChannelName, f.Reason)
			}
			t.Logf("单备阶 %s + 已确认：撤下 %s 失败 -> %s", cand, sc.LostID, decisive)
		}
		if !anyFail {
			t.Fatalf("single backup %s unexpectedly qualifies", cand)
		}
	}
}

// TestTrapContrasts prints the exact numbers behind the three brief-mandated
// checks: shared exposure档 with duplicate pooling, duplicate-loss drift
// without scale shortening, and the unique edge-support block.
func TestTrapContrasts(t *testing.T) {
	wo, err := DemoWorkOrder("canonical")
	if err != nil {
		t.Fatal(err)
	}
	confirmed := []string{"WO-01", "WO-02", "WO-03", "WO-04", "WO-05", "WO-06"}

	logScenario := func(label string, scs []Scenario) {
		for _, sc := range scs {
			t.Logf("[%s] scenario kind=%s lost=%s ok=%v curveErr=%q", label, sc.Kind, sc.LostID, sc.OK, sc.CurveError)
			for _, ck := range sc.Checks {
				if ck.Name == "P-DUP-ZERO 零档保护坐标(设计0停)" || ck.Name == "P-EDGE-LOW 低边保护坐标(设计-2.85停)" {
					t.Logf("    %s @(%d,%d) ch%s d=%.6f inRange=%v new=%.4f app=%.4f delta=%.4f tol=%.2f pass=%v reason=%s",
						ck.Name, ck.X, ck.Y, ck.ChannelName, ck.Density, ck.InRange, ck.NewStops, ck.ApprovedStops,
						ck.DeltaStops, ck.ToleranceStops, ck.Pass, ck.Reason)
				}
			}
		}
	}

	// 1) Confirmed-only roster: the current negative before adding backups.
	scs, err := EvaluateRosterScenarios(wo, confirmed)
	if err != nil {
		t.Fatal(err)
	}
	logScenario("confirmed-only", scs)
	for _, sc := range scs {
		switch sc.LostID {
		case "WO-01":
			if sc.OK {
				t.Fatal("losing the unique low-edge block WO-01 must fail the edge pixel range gate")
			}
			found := false
			for _, f := range sc.Failures {
				if f.Name == "P-EDGE-LOW 低边保护坐标(设计-2.85停)" && !f.InRange {
					found = true
				}
			}
			if !found {
				t.Fatal("WO-01 loss must produce out-of-range failure at P-EDGE-LOW")
			}
		case "WO-03", "WO-04":
			if sc.OK {
				t.Fatalf("losing duplicate %s without anchor backup must exceed tolerance", sc.LostID)
			}
			for _, f := range sc.Failures {
				if f.Name == "P-DUP-ZERO 零档保护坐标(设计0停)" && f.ChannelName == "R" && f.TolOK {
					t.Fatalf("duplicate loss %s R should exceed tolerance", sc.LostID)
				}
			}
			// The scale itself must still be valid (not shortened):
			if sc.CurveError != "" || len(sc.Knots[0]) != 5 {
				t.Fatalf("duplicate loss must keep a valid 5-档 curve, got err=%q knots=%d", sc.CurveError, len(sc.Knots[0]))
			}
		}
	}

	// 2) Single backup WO-10 (zero anchor) alone cannot cover edge support.
	scs10, err := EvaluateRosterScenarios(wo, append(append([]string{}, confirmed...), "WO-10"))
	if err != nil {
		t.Fatal(err)
	}
	logScenario("confirmed+WO-10", scs10)
	var edgeFail bool
	for _, sc := range scs10 {
		if sc.LostID == "WO-01" && !sc.OK {
			for _, f := range sc.Failures {
				if f.Name == "P-EDGE-LOW 低边保护坐标(设计-2.85停)" && !f.InRange {
					edgeFail = true
				}
			}
		}
	}
	if !edgeFail {
		t.Fatal("WO-10 alone must not protect against WO-01 edge loss")
	}

	// 3) Single backup WO-08 (edge) alone cannot anchor the duplicate档.
	scs08, err := EvaluateRosterScenarios(wo, append(append([]string{}, confirmed...), "WO-08"))
	if err != nil {
		t.Fatal(err)
	}
	logScenario("confirmed+WO-08", scs08)
	var dupFail bool
	for _, sc := range scs08 {
		if sc.LostID == "WO-03" || sc.LostID == "WO-04" {
			if !sc.OK {
				for _, f := range sc.Failures {
					if f.Name == "P-DUP-ZERO 零档保护坐标(设计0停)" && !f.TolOK {
						dupFail = true
					}
				}
			}
		}
	}
	if !dupFail {
		t.Fatal("WO-08 alone must not cover the duplicate drift trap")
	}
}
