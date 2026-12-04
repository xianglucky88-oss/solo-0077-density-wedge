package realign

import (
	"math"
	"testing"
)

func TestSampleWorkOrderSeparation(t *testing.T) {
	wo, truth := Sample()
	res, err := Solve(wo)
	if err != nil {
		t.Fatalf("内置工单必须可共同满足：%v", err)
	}

	cell := func(ch string, x, y int) *CellReport {
		for i := range res.Cells {
			c := &res.Cells[i]
			if c.Channel == ch && c.X == x && c.Y == y {
				return c
			}
		}
		return nil
	}

	// 情景一：重合窄线经移片重扫后可信，中点恢复真值。
	for _, ch := range wo.Channels {
		c := cell(ch, FixtureLineX, 12)
		if c == nil || !c.Trusted {
			t.Fatalf("窄线 %s 应可信：%+v", ch, c)
		}
		tv := truth.T[ch][Cell{X: FixtureLineX, Y: 12}.Key()]
		if math.Abs(c.T.Mid-tv) > 0.01 {
			t.Fatalf("窄线 %s 中点 %.5f 与真值 %.5f 偏差过大", ch, c.T.Mid, tv)
		}
	}

	// 情景二：触底/触顶点一律 clip-only 且不可信。
	for _, ch := range wo.Channels {
		b := cell(ch, FixtureBottomX, FixtureBottomY)
		if b == nil || b.Class != "clip-only" || b.Trusted {
			t.Fatalf("触底点 %s 分类错误：%+v", ch, b)
		}
		h := cell(ch, FixtureHighX, FixtureHighY)
		if h == nil || h.Class != "clip-only" || h.Trusted {
			t.Fatalf("触顶点 %s 分类错误：%+v", ch, h)
		}
	}

	// 情景三：3 个复核孤岛，复核格全部宽范围不可信。
	islands := 0
	for _, c := range res.Components {
		if c.IsRecheckIsland {
			islands++
			if c.HasMeasuredCol || len(c.Cells) != 16 {
				t.Fatalf("复核孤岛结构错误：%+v", c)
			}
		}
	}
	if islands != 3 {
		t.Fatalf("复核孤岛数 = %d， want 3", islands)
	}
	for x := FixtureRecheckX0; x < FixtureRecheckX0+RecheckSize; x++ {
		for y := FixtureRecheckY0; y < FixtureRecheckY0+RecheckSize; y++ {
			for _, ch := range wo.Channels {
				c := cell(ch, x, y)
				if c == nil || c.Trusted || c.T.Width/2 <= 0.1 {
					t.Fatalf("复核格 %s(%d,%d) 不应可信：%+v", ch, x, y, c)
				}
			}
		}
	}

	// 校准与留验。
	if len(res.Curves["R"]) != 5 {
		t.Fatalf("R 曲线节点数 = %d", len(res.Curves["R"]))
	}
	for _, s := range res.Steps {
		if s.Holdout {
			for _, ch := range wo.Channels {
				v := s.Residual[ch]
				if v == nil || math.Abs(*v) > 0.05 {
					t.Fatalf("留验阶 %s/%s 残差异常：%v", s.Label, ch, v)
				}
			}
		}
	}
	total := 0
	for _, n := range res.Counts.Scene {
		total += n
	}
	if total != wo.Scene.Width*wo.Scene.Height {
		t.Fatalf("场景分类未全覆盖：%d", total)
	}
}

func TestConflictWorkOrderWitness(t *testing.T) {
	_, err := Solve(ConflictWorkOrder())
	ce, ok := err.(*ConflictError)
	if !ok {
		t.Fatalf("期望 *ConflictError，实际 %T: %v", err, err)
	}
	ids := map[string]bool{}
	for _, e := range ce.Witness.Evidence {
		ids[e.ID] = true
	}
	if !ids["cf-r1"] || !ids["cf-r2"] || !ids["dev:R:10"] || !ids["dev:R:20"] {
		t.Fatalf("冲突证据组不完整：%+v", ce.Witness.Evidence)
	}
}

func TestRejectedReadingsAreIgnored(t *testing.T) {
	wo := SampleWorkOrder()
	before := len(wo.Readings)
	// 剔除全部读数中的 rejected 记录后，求解仍应成功且计数一致。
	res, err := Solve(wo)
	if err != nil {
		t.Fatalf("含剔除点的工单应可解：%v", err)
	}
	if res.Counts.ReadingsRejected != 6 || res.Counts.ReadingsUsed != before-6 {
		t.Fatalf("读数计数错误：%+v", res.Counts)
	}
}

func TestIntervalProjectionSimple(t *testing.T) {
	// 同一 T 格在两次平移后落在两个有紧先验的列上，构造一个可解的最小工单，
	// 直接检验通道约束求解的区间投影（真值 T=0.5、两列 b=0、q=0.5）。
	wo := WorkOrder{
		ID: "mini", Precision: 0.01, Channels: []string{"R"},
		Scene: Rect{X: 10, Y: 0, Width: 1, Height: 1},
		Scans: []Scan{
			{ID: "A", ShiftX: 0, Width: 32, Black: 0, White: 10000},
			{ID: "B", ShiftX: 5, Width: 32, Black: 0, White: 10000},
		},
		ColumnDev: []ColumnDev{
			{Channel: "R", Column: 10, Low: -0.004, High: 0.004},
			{Channel: "R", Column: 15, Low: -0.004, High: 0.004},
		},
		Readings: []Reading{
			{ID: "m1", Scan: "A", Channel: "R", ScanCol: 10, Film: Cell{X: 10, Y: 0}, Code: 5000, Error: 0.002, Status: StatusOK, Role: RoleScene},
			{ID: "m2", Scan: "B", Channel: "R", ScanCol: 15, Film: Cell{X: 10, Y: 0}, Code: 5000, Error: 0.002, Status: StatusOK, Role: RoleScene},
		},
	}
	if err := Validate(wo); err != nil {
		t.Fatalf("最小工单应通过校验：%v", err)
	}
	sol, err := solveChannel(wo, "R")
	if err != nil {
		t.Fatalf("最小工单应可解：%v", err)
	}
	iv := sol.tRange[cellKey{X: 10, Y: 0}]
	if math.Abs(iv.Mid-0.5) > 0.002 {
		t.Fatalf("区间中点 %.5f 偏离 0.5", iv.Mid)
	}
	if iv.Width > 0.015 {
		t.Fatalf("区间过宽：%.5f（[%.5f,%.5f]）", iv.Width, iv.Lo, iv.Hi)
	}
	if sol.tClass[cellKey{X: 10, Y: 0}] != "resolved" {
		t.Fatalf("紧证据格应判 resolved，实际 %s", sol.tClass[cellKey{X: 10, Y: 0}])
	}
	b10 := sol.bRange[10]
	if math.Abs(b10.Mid) > 0.002 {
		t.Fatalf("列 10 偏差中点应接近 0，实际 %.5f", b10.Mid)
	}
}
