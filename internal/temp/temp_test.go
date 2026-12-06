package temp

import (
	"context"
	"testing"

	"local/density-wedge/internal/film"
)

func runCase(t *testing.T, name string) *Report {
	t.Helper()
	rep, err := Compare(context.Background(), Cases()[name])
	if err != nil {
		t.Fatalf("Compare(%s): %v", name, err)
	}
	return rep
}

func segByID(r *Report, id string) *SegmentReport {
	for i := range r.Segments {
		if r.Segments[i].ID == id {
			return &r.Segments[i]
		}
	}
	return nil
}

func pointByID(r *Report, id string) *ScenePointReport {
	for i := range r.ScenePoints {
		if r.ScenePoints[i].ID == id {
			return &r.ScenePoints[i]
		}
	}
	return nil
}

// 验收工单 1：两张污损标签都能对上同一实物斑 B-04，但配对必须一一对应、
// 该斑不能同时算两次；所有完整配对支持的范围与对应斑都要可见。
func TestAcceptPairAmbiguousSharedSpot(t *testing.T) {
	r := runCase(t, "pair")
	if r.Status != StatusComplete {
		t.Fatalf("pair 应 complete，实际 %s conflicts=%v", r.Status, r.Conflicts)
	}
	rs := r.Pairing.FeasibleRanges
	if len(rs) != 1 || rs[0].Lo != 0.35 || rs[0].Hi != 0.65 {
		t.Fatalf("可行范围应为 [0.35,0.65] 单段，实际 %+v", rs)
	}
	m0 := r.Pairing.Matchings[rs[0].MatchingIndexes[0]]
	if !m0.Supported {
		t.Fatal("范围应由支持配对 #0 给出")
	}
	got := map[string]string{}
	for _, e := range m0.Pairs {
		got[e.First] = e.Second
	}
	want := map[string]string{"C-01": "B-01", "C-02": "B-02", "C-03": "B-03", "C-04": "B-04"}
	for a, b := range want {
		if got[a] != b {
			t.Fatalf("真实配对 %s→%s，期望 %s", a, got[a], b)
		}
	}
	for _, m := range r.Pairing.Matchings {
		used := map[string]bool{}
		for _, e := range m.Pairs {
			if used[e.Second] {
				t.Fatalf("配对 #%d 重复使用实物斑 %s", m.Index, e.Second)
			}
			used[e.Second] = true
		}
		if len(m.Pairs) != 4 {
			t.Fatalf("配对 #%d 未覆盖全部第一份控制斑", m.Index)
		}
	}
	var shared *SharedSpot
	for i := range r.Pairing.SharedSpots {
		if r.Pairing.SharedSpots[i].Second == "B-04" {
			shared = &r.Pairing.SharedSpots[i]
		}
	}
	if shared == nil || len(shared.Firsts) != 3 {
		t.Fatalf("应报告 B-04 被三个第一份斑候选共用，实际 %+v", shared)
	}
	seg := segByID(r, "SEG-EDGE")
	if seg == nil {
		t.Fatal("缺少 SEG-EDGE")
	}
	for _, c := range seg.Cells {
		if c.Verdict != VerdictOutOfRuler {
			t.Fatalf("SEG-EDGE %s 色应 out-of-ruler，实际 %s", c.ChannelName, c.Verdict)
		}
		hasOut, hasCovered := false, false
		for _, w := range c.Windows {
			if !w.Covered {
				hasOut = true
			} else {
				hasCovered = true
			}
		}
		if !hasOut || !hasCovered {
			t.Fatalf("SEG-EDGE %s 色应同时有尺外/覆盖窗", c.ChannelName)
		}
	}
	sp2 := pointByID(r, "SP-2")
	if sp2 == nil || !sp2.OutOfRuler {
		t.Fatal("SP-2 应标记第二份尺外")
	}
	for _, ch := range sp2.Channels {
		if ch.SecondState != uint8(film.Above) || len(ch.Converted) != 1 {
			t.Fatalf("SP-2 通道 %d 应高密界外且保留全部换算范围", ch.Channel)
		}
	}
	if sp1 := pointByID(r, "SP-1"); sp1 == nil || sp1.OutOfRuler {
		t.Fatal("SP-1 应尺内可信")
	}
}

// 验收工单 2：肩部段在所有有效对齐下三色都超门限。
func TestAcceptShoulderAllExceed(t *testing.T) {
	r := runCase(t, "shoulder")
	if r.Status != StatusComplete {
		t.Fatalf("shoulder 状态 %s", r.Status)
	}
	seg := segByID(r, "SEG-SHOULDER")
	for _, c := range seg.Cells {
		if c.Verdict != VerdictExceed || !c.CoveredAll || c.MinDiff <= c.Gate {
			t.Fatalf("肩部 %s 色 verdict=%s minDiff=%.4f gate=%.3f", c.ChannelName, c.Verdict, c.MinDiff, c.Gate)
		}
	}
}

// 验收工单 3：过渡段只在部分对齐下超限，结论随对齐变化且始终在尺内。
func TestAcceptPartialAlignmentDependent(t *testing.T) {
	r := runCase(t, "partial")
	if r.Status != StatusComplete {
		t.Fatalf("partial 状态 %s", r.Status)
	}
	seg := segByID(r, "SEG-KNEE")
	for _, c := range seg.Cells {
		if c.Verdict != VerdictDependent || !c.CoveredAll {
			t.Fatalf("过渡段 %s 色 verdict=%s coveredAll=%v", c.ChannelName, c.Verdict, c.CoveredAll)
		}
		exceed, within := false, false
		for _, w := range c.Windows {
			switch w.Outcome {
			case WindowExceed:
				exceed = true
			case WindowWithin:
				within = true
			case WindowOut:
				t.Fatalf("过渡段不应出现尺外窗")
			}
		}
		if !exceed || !within {
			t.Fatalf("过渡段 %s 色应同时存在超限与未超限窗", c.ChannelName)
		}
	}
}

// 验收工单 4：没有完整配对（Hall 违例）→ 冲突报告并停止温差判读。
func TestAcceptConflictNoCompletePair(t *testing.T) {
	r := runCase(t, "conflict")
	if r.Status != StatusConflict || !r.Stopped {
		t.Fatalf("conflict 应 status=conflict/stopped，实际 %s stopped=%v", r.Status, r.Stopped)
	}
	if len(r.Conflicts) == 0 || len(r.Segments) != 0 {
		t.Fatalf("冲突工单应给出冲突记录且不产出段判读：%+v segments=%d", r.Conflicts, len(r.Segments))
	}
}

// 变体：图上一一对应但候选偏移互斥，同样停止判读并定位缺口。
func TestAcceptRecordConflict(t *testing.T) {
	r := runCase(t, "record-conflict")
	if r.Status != StatusConflict || !r.Stopped {
		t.Fatalf("record-conflict 状态 %s", r.Status)
	}
	found := false
	for _, cf := range r.Conflicts {
		if cf.Kind == "interval" && cf.Gap > 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("应报告 >2 停的区间缺口冲突：%+v", r.Conflicts)
	}
}

// 分支覆盖：所有对齐都未超限。
func TestAcceptWithinAll(t *testing.T) {
	r := runCase(t, "within")
	if r.Status != StatusComplete {
		t.Fatalf("within 状态 %s", r.Status)
	}
	seg := segByID(r, "SEG-FLAT")
	for _, c := range seg.Cells {
		if c.Verdict != VerdictWithin || c.MaxDiff > c.Gate+1e-6 {
			t.Fatalf("within %s 色 verdict=%s max=%.6f gate=%.3f", c.ChannelName, c.Verdict, c.MaxDiff, c.Gate)
		}
	}
}

func TestMergeRangesKeepsDisjointComponents(t *testing.T) {
	ivs := []interval{
		{lo: 0, hi: 1, matching: 0},
		{lo: 2, hi: 3, matching: 1},
		{lo: 0.5, hi: 1.5, matching: 2},
	}
	rs := mergeRanges(ivs, nil)
	if len(rs) != 2 {
		t.Fatalf("应合并为 2 段，实际 %+v", rs)
	}
	if rs[0].Lo != 0 || rs[0].Hi != 1.5 || len(rs[0].MatchingIndexes) != 2 {
		t.Fatalf("第一段合并错误：%+v", rs[0])
	}
	if rs[1].Lo != 2 || rs[1].Hi != 3 || len(rs[1].MatchingIndexes) != 1 {
		t.Fatalf("第二段错误：%+v", rs[1])
	}
}

func TestAnalyzeCellBranches(t *testing.T) {
	a := film.Curve{
		{Label: "a0", Stops: 0, Density: 0},
		{Label: "a1", Stops: 2, Density: 0.4}, // kA=0.2
	}
	// 段宽 1 且两侧各留 0.5 尺长，δ∈[0,0.2] 的平移不会落尺外。
	seg := Segment{ID: "t", Lo: 0.5, Hi: 1.5}
	ranges := []OffsetRange{{Lo: 0, Hi: 0.2}}
	// 同斜率标尺：任何 δ 下反差差为 0，门限 0.05 → within。
	same := film.Curve{
		{Label: "b0", Stops: 0, Density: 0},
		{Label: "b1", Stops: 2, Density: 0.4},
	}
	cell := analyzeCell(seg, 0, 0.05, ranges, a, same)
	if cell.Verdict != VerdictWithin {
		t.Fatalf("同斜率应 within，实际 %s", cell.Verdict)
	}
	// 第二份明显更陡：k_B=0.5 → diff 0.3 > 门限 → exceed。
	steep := film.Curve{
		{Label: "b0", Stops: 0, Density: 0},
		{Label: "b1", Stops: 2, Density: 1.0},
	}
	cell = analyzeCell(seg, 0, 0.05, ranges, a, steep)
	if cell.Verdict != VerdictExceed || !cell.CoveredAll {
		t.Fatalf("陡标尺应 exceed，实际 %s covered=%v", cell.Verdict, cell.CoveredAll)
	}
	// 段 [0,2] 恰好等于短尺 [0,1]? 改用短尺 [0,2] 但段 [0,2]、δ 范围 [0,0.5]：
	// 映射区间左端点 -δ 立刻越出尺下界 → out-of-ruler。
	edgeSeg := Segment{ID: "e", Lo: 0, Hi: 2}
	short := film.Curve{
		{Label: "b0", Stops: 0, Density: 0},
		{Label: "b1", Stops: 2, Density: 0.4},
	}
	cell = analyzeCell(edgeSeg, 0, 0.05, []OffsetRange{{Lo: 0, Hi: 0.5}}, a, short)
	if cell.Verdict != VerdictOutOfRuler || cell.CoveredAll {
		t.Fatalf("贴边段平移应 out-of-ruler，实际 %s", cell.Verdict)
	}
}

func TestEnumerateMatchingsEnforcesInjectivity(t *testing.T) {
	// 两个第一份斑的候选都只指向同一个第二份斑：图层面无完整配对。
	adj := [][]int{{0}, {0}}
	edges := []edge{{ai: 0, bj: 0}, {ai: 1, bj: 0}}
	m := enumerateMatchings(2, adj, edges)
	if len(m) != 0 {
		t.Fatalf("共用实物斑不得重复计数，应枚举不到完整配对，实际 %d", len(m))
	}
	// 有备选时应只产出一一配对。
	adj = [][]int{{0, 1}, {0, 1}}
	edges = []edge{{ai: 0, bj: 0}, {ai: 0, bj: 1}, {ai: 1, bj: 0}, {ai: 1, bj: 1}}
	m = enumerateMatchings(2, adj, edges)
	if len(m) != 2 {
		t.Fatalf("2×2 候选应产出 2 个排列，实际 %d", len(m))
	}
	for _, mm := range m {
		used := map[int]bool{}
		for _, ei := range mm {
			bj := edges[ei].bj
			if used[bj] {
				t.Fatalf("配对重复使用 B 斑 %d", bj)
			}
			used[bj] = true
		}
	}
}
