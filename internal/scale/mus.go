package scale

// findMUS searches subsets of the commission's step records for an inclusion
// minimal set that is contradictory at the requested stage. The returned set
// satisfies the exact acceptance property:
//
//	Classify(S) == want
//	for every r in S: Classify(S\{r}) is not a contradiction
//	  (StageOK or StageIncomplete — removing a record dissolves the conflict;
//	   a remainder with fewer than two fit steps is incomplete, not contradictory).
//
// Enumeration is by ascending cardinality, so the returned group is a
// smallest witness; sizes are bounded by the deterministic fixtures (<=10).
func findMUS(o OrderSpec, all []Record, want Stage) *MUS {
	n := len(all)
	if n == 0 {
		return nil
	}
	for size := 1; size <= n; size++ {
		for _, combo := range combinations(n, size) {
			subset := make([]Record, size)
			for k, idx := range combo {
				subset[k] = all[idx]
			}
			stage, _ := classifyCore(o, subset)
			if stage != want {
				continue
			}
			checks := make([]RemovalCheck, 0, size)
			minimal := true
			for _, rm := range combo {
				rem := make([]Record, 0, size-1)
				removed := all[rm]
				for _, idx := range combo {
					if idx != rm {
						rem = append(rem, all[idx])
					}
				}
				rs, detail := classifyCore(o, rem)
				checks = append(checks, RemovalCheck{Removed: removed.Label, Stage: rs, Detail: detail})
				if rs == StageFit || rs == StageHoldout {
					minimal = false
				}
			}
			if !minimal {
				continue
			}
			recs := make([]Record, size)
			for k, idx := range combo {
				recs[k] = all[idx]
			}
			return &MUS{Stage: want, Records: recs, RemovalChecks: checks}
		}
	}
	return nil
}

func combinations(n, k int) [][]int {
	var out [][]int
	buf := make([]int, k)
	var rec func(start, depth int)
	rec = func(start, depth int) {
		if depth == k {
			cp := append([]int(nil), buf...)
			out = append(out, cp)
			return
		}
		// positions left to fill: k-depth
		for i := start; i <= n-(k-depth); i++ {
			buf[depth] = i
			rec(i+1, depth+1)
		}
	}
	rec(0, 0)
	return out
}
