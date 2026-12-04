package leakaudit

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"strings"
)

func witnessByID(r Report, id string) (WitnessReading, bool) {
	for _, w := range r.Witnesses {
		if w.ID == id {
			return w, true
		}
	}
	return WitnessReading{}, false
}

func stageByID(r Report, id string) (StageResult, bool) {
	for _, st := range r.Stages {
		if st.ID == id {
			return st, true
		}
	}
	return StageResult{}, false
}

func comboKey(ids []string) string { return strings.Join(ids, "+") }

func stageImpact(combo Combination, stageID string) (StageImpact, bool) {
	for _, impact := range combo.StageImpacts {
		if impact.StageID == stageID {
			return impact, true
		}
	}
	return StageImpact{}, false
}

func AssertCanonical(r Report) error {
	if r.Status != StatusIssued || !r.TrustedPositive {
		return fmt.Errorf(" canonical audit 未签发：status=%s trusted=%v", r.Status, r.TrustedPositive)
	}
	if r.CompatibleCount != 4 {
		return fmt.Errorf("相容组合数应为 4，实际 %d：%s", r.CompatibleCount, comboKeys(r.Combinations, true))
	}
	expected := map[string]bool{
		"S-A-common":           true,
		"S-A-common+S-B-left":  true,
		"S-A-common+S-C-right": true,
		"S-B-left+S-C-right":   true,
	}
	actual := map[string]bool{}
	for _, c := range r.Combinations {
		if c.Compatible {
			actual[comboKey(c.IDs)] = true
		}
	}
	for key := range expected {
		if !actual[key] {
			return fmt.Errorf("缺少相容组合 %s；实际 %v", key, actual)
		}
	}
	if len(actual) != len(expected) {
		return fmt.Errorf("出现未预期相容组合：%v", actual)
	}
	comboByKey := map[string]Combination{}
	for _, c := range r.Combinations {
		comboByKey[comboKey(c.IDs)] = c
	}
	h1UnderCommon, ok := stageImpact(comboByKey["S-A-common"], "H1-ambiguous-hypothesis")
	if !ok || h1UnderCommon.UsablePixels != 600 || h1UnderCommon.AreaEnough {
		return fmt.Errorf("单缝 S-A 解释应使 H1 仅剩 600 像素且面积不足：%+v", h1UnderCommon)
	}
	h1UnderTwoSeams, ok := stageImpact(comboByKey["S-B-left+S-C-right"], "H1-ambiguous-hypothesis")
	if !ok || h1UnderTwoSeams.UsablePixels != 1800 || !h1UnderTwoSeams.AreaEnough {
		return fmt.Errorf("S-B+S-C 共同解释不应污染 H1，应保留 1800 像素：%+v", h1UnderTwoSeams)
	}
	wantCandidates := []string{"S-A-common", "S-B-left", "S-C-right"}
	if strings.Join(r.CandidateSeamIDs, ",") != strings.Join(wantCandidates, ",") {
		return fmt.Errorf("稳健安全取样排除的候选夹缝集合错误：%v", r.CandidateSeamIDs)
	}

	wr, ok := witnessByID(r, "W-R-red")
	if !ok || !wr.HardLeak || len(wr.LeakChannels) != 1 || wr.LeakChannels[0] != 1 {
		return fmt.Errorf("红色漏光见证分类错误：%+v", wr)
	}
	wg, ok := witnessByID(r, "W-G-green")
	if !ok || !wg.HardLeak || len(wg.LeakChannels) != 1 || wg.LeakChannels[0] != 2 {
		return fmt.Errorf("绿色漏光见证分类错误：%+v", wg)
	}
	wc, ok := witnessByID(r, "W-C-clean")
	if !ok || !wc.HardClean || wc.Verdict != VerdictClean {
		return fmt.Errorf("三色干净见证分类错误：%+v", wc)
	}
	wx, ok := witnessByID(r, "W-X-ambiguous")
	if !ok || wx.HardLeak || wx.HardClean || wx.Verdict != VerdictAmbiguous {
		return fmt.Errorf("模糊见证应不作硬判：%+v", wx)
	}

	f3, ok := stageByID(r, "F3-contaminated")
	if !ok || f3.Status != StatusDiscarded || f3.UsablePixels != 0 {
		return fmt.Errorf("被 A 覆盖的拟合阶应弃用：%+v", f3)
	}
	h1, ok := stageByID(r, "H1-ambiguous-hypothesis")
	if !ok || h1.Status != StatusDiscarded || h1.UsablePixels != 600 || h1.RequiredPixels != 700 {
		return fmt.Errorf("单一宽缝解释应使 H1 剩余 600 像素并因低于 700 弃用：%+v", h1)
	}
	h2, ok := stageByID(r, "H2-verified")
	if !ok || h2.Status != StatusRetained || !h2.Pass || len(h2.Residual) != 3 {
		return fmt.Errorf("H2 应保留并通过：%+v", h2)
	}
	for c, res := range h2.Residual {
		if res == nil || absFloat(*res) > 0.02 {
			return fmt.Errorf("H2 通道 %d 残差不合格：%+v", c+1, h2.Residual)
		}
	}
	if len(r.PassedHoldouts) != 1 || r.PassedHoldouts[0] != "H2-verified" {
		return fmt.Errorf("通过留出阶列表错误：%v", r.PassedHoldouts)
	}
	for c, curve := range r.Curves {
		if len(curve) != 5 {
			return fmt.Errorf("通道 %d 安全拟合节点数应为 5，实际 %d", c+1, len(curve))
		}
	}
	if r.Scene.Width != 440 || r.Scene.Height != 140 ||
		r.Scene.AllContaminated+r.Scene.PartialContaminated+r.Scene.NoSeamContamination != 440*140 {
		return fmt.Errorf("场景三分类计数未覆盖裁切区：%+v", r.Scene)
	}
	if r.Scene.IntrinsicSpotClass != "none" {
		return fmt.Errorf("片内亮斑应落在所有夹缝范围之外，实际类别 %q", r.Scene.IntrinsicSpotClass)
	}
	for name, data := range map[string][]byte{
		"exposure": r.Images.ExposurePNG, "geometry": r.Images.GeometryPNG,
		"evidence": r.Images.EvidencePNG, "scan": r.Images.ScanCropPNG,
	} {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s PNG 无法解码：%w", name, err)
		}
		if cfg.Width != 440 || cfg.Height != 140 {
			return fmt.Errorf("%s 图像尺寸错误：%dx%d", name, cfg.Width, cfg.Height)
		}
	}
	return nil
}

func comboKeys(cs []Combination, compatibleOnly bool) []string {
	var out []string
	for _, c := range cs {
		if compatibleOnly && !c.Compatible {
			continue
		}
		out = append(out, comboKey(c.IDs))
	}
	return out
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func AssertCanonicalScan(in Input, _ Report) error {
	img, err := decodeScan(in.Scan)
	if err != nil {
		return fmt.Errorf("canonical scan decode failed: %w", err)
	}
	witnessPixel := img.NRGBA64At(145, 34)
	spotPixel := img.NRGBA64At(380, 120)
	if witnessPixel.R != spotPixel.R || witnessPixel.G != spotPixel.G || witnessPixel.B != spotPixel.B {
		return fmt.Errorf("片内亮斑与漏光见证应具有相同扫描色值：witness=%+v spot=%+v", witnessPixel, spotPixel)
	}
	for _, seam := range in.Seams {
		if rectContains(seam.Range, 380, 120) {
			return fmt.Errorf("片内亮斑不应落在夹缝 %s 的标定范围内", seam.ID)
		}
	}
	return nil
}

// SelfCheck runs the deterministic canonical scan and the contradictory
// witness branch entirely in process.
func SelfCheck() error {
	sample := BuildSample()
	canonical, err := Audit(context.Background(), sample)
	if err != nil {
		return fmt.Errorf("canonical audit failed: %w", err)
	}
	if err := AssertCanonical(canonical); err != nil {
		return err
	}
	if err := AssertCanonicalScan(sample, canonical); err != nil {
		return err
	}
	conflict, err := Audit(context.Background(), ConflictSample())
	if err != nil {
		return fmt.Errorf("conflict audit returned error: %w", err)
	}
	if conflict.Status != StatusStopped || conflict.TrustedPositive || conflict.CompatibleCount != 0 {
		return fmt.Errorf("冲突样例应停止签发：status=%s trusted=%v compatible=%d",
			conflict.Status, conflict.TrustedPositive, conflict.CompatibleCount)
	}
	joined := strings.Join(conflict.Contradictions, "\n")
	if !strings.Contains(joined, "W-CONF-CLEAN") || !strings.Contains(joined, "W-R-red") {
		return fmt.Errorf("冲突报告未指出不能同时成立的见证证据：%s", joined)
	}
	return nil
}
