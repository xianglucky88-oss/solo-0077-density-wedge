package scale

import "testing"

// TestAcceptanceMeasurements runs the two delivery measurements and the
// contradiction/state branches and requires every assertion to hold.
func TestAcceptanceMeasurements(t *testing.T) {
	rep, err := Acceptance()
	if err != nil {
		t.Fatalf("acceptance failed: %v", err)
	}
	if !rep.OK {
		for _, ck := range rep.Checks {
			if !ck.OK {
				t.Errorf("assertion failed: %s — %s", ck.Name, ck.Detail)
			}
		}
	}
	if len(rep.Results) != 4 {
		t.Fatalf("expected 4 scenarios, got %d", len(rep.Results))
	}

	m1 := rep.Results[1]
	if m1.Stage != StageFit || m1.MUS == nil {
		t.Fatalf("measurement 1: want fit contradiction with MUS, got %s", m1.Stage)
	}
	if got := musLabels(m1.MUS); len(got) != 2 || got[0] != "B" || got[1] != "C" {
		t.Fatalf("measurement 1 MUS = %v, want [B C]", got)
	}
	for _, rc := range m1.MUS.RemovalChecks {
		if rc.Stage == StageFit || rc.Stage == StageHoldout {
			t.Fatalf("measurement 1 removal of %s still contradictory: %s", rc.Removed, rc.Stage)
		}
	}
	if !(m1.Solo[0].Feasible && m1.Solo[1].Feasible && m1.Solo[2].Feasible) {
		t.Fatal("measurement 1: all three channels must have a solo label fit")
	}

	m2 := rep.Results[2]
	if m2.Stage != StageOK {
		t.Fatalf("measurement 2: want OK, got %s (%s)", m2.Stage, m2.Reason)
	}
	sb := findBound(m2, "S_range_CD_mid")
	if sb == nil {
		t.Fatal("measurement 2 missing S_range")
	}
	cap := AcceptHoldoutRange().Order.BoundWidthCap
	for c := 0; c < 3; c++ {
		if sb.Before[c].Width <= cap || sb.Before[c].Verified {
			t.Errorf("measurement 2 ch%d before width %.3f should be unverified (>%.2f)", c, sb.Before[c].Width, cap)
		}
		if sb.After[c].Width > cap || !sb.After[c].Verified {
			t.Errorf("measurement 2 ch%d after width %.3f should be verified (<=%.2f)", c, sb.After[c].Width, cap)
		}
		if sb.After[c].Width >= sb.Before[c].Width {
			t.Errorf("measurement 2 ch%d holdout did not narrow the range", c)
		}
	}

	m3 := rep.Results[3]
	if m3.Stage != StageHoldout || m3.MUS == nil || m3.MUS.Stage != StageHoldout {
		t.Fatalf("branch: want holdout contradiction + MUS, got stage=%s mus=%v", m3.Stage, m3.MUS != nil)
	}
	if got := musLabels(m3.MUS); len(got) != 4 ||
		got[0] != "A" || got[1] != "B" || got[2] != "H1" || got[3] != "H2" {
		t.Fatalf("branch MUS = %v, want [A B H1 H2]", got)
	}
}
