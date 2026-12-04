package product

import (
	"bytes"
	"fmt"
	"image/png"
	"math"

	"local/density-wedge/internal/realign"
	"local/density-wedge/internal/webkit"
)

func realignChecks() map[string]webkit.Check {
	return map[string]webkit.Check{
		// realign：内置确定性工单上的完整分离—校准—逆解，并走生产 HTTP 入口。
		"realign": func(p webkit.Probe) error {
			wo, truth := realign.Sample()
			res, err := realign.Solve(wo)
			if err != nil {
				return fmt.Errorf("演示工单应可共同满足：%w", err)
			}
			cell := func(ch string, x, y int) *realign.CellReport {
				for i := range res.Cells {
					c := &res.Cells[i]
					if c.Channel == ch && c.X == x && c.Y == y {
						return c
					}
				}
				return nil
			}
			col := func(ch string, c int) *realign.ColumnReport {
				for i := range res.Columns {
					k := &res.Columns[i]
					if k.Channel == ch && k.Column == c {
						return k
					}
				}
				return nil
			}

			// 情景一：首张 col12 条纹与 x=12 窄线重合，移片后分开；
			// 窄线中点必须恢复到工单真值的工单精度内，col12 偏差中点回到真值。
			for _, ch := range wo.Channels {
				c := cell(ch, realign.FixtureLineX, 12)
				if c == nil {
					return fmt.Errorf("缺少窄线格 %s(12,12)", ch)
				}
				if !c.Trusted || c.Class != "resolved" {
					return fmt.Errorf("重合窄线 %s(12,12) 应在重扫分离后可信，实际 %s", ch, c.Class)
				}
				tv := truth.T[ch][realign.Cell{X: realign.FixtureLineX, Y: 12}.Key()]
				if math.Abs(c.T.Mid-tv) > 0.01 {
					return fmt.Errorf("窄线 %s 中点 %.5f 偏离真值 %.5f 超过工单精度", ch, c.T.Mid, tv)
				}
				k := col(ch, realign.FixtureLineX)
				bv := truth.B[ch][realign.FixtureLineX]
				if k == nil || math.Abs(k.Bias.Mid-bv) > 0.002 {
					return fmt.Errorf("col12 条纹 %s 偏差未恢复：%+v 真值 %+.4f", ch, k, bv)
				}
			}

			// 情景二：触底点三通道全部 clip-only、不可信，且区间只给单侧上界。
			for _, ch := range wo.Channels {
				c := cell(ch, realign.FixtureBottomX, realign.FixtureBottomY)
				if c == nil || c.Class != "clip-only" || c.Trusted {
					return fmt.Errorf("触底点 %s(%d,%d) 应为 clip-only 且不可信", ch, realign.FixtureBottomX, realign.FixtureBottomY)
				}
				if c.T.Lo != 0 || c.T.Hi > 0.05 {
					return fmt.Errorf("触底点 %s 应保留 [0, 窄上界] 范围，实际 [%.5f,%.5f]", ch, c.T.Lo, c.T.Hi)
				}
			}
			// 触顶点同样排除。
			for _, ch := range wo.Channels {
				c := cell(ch, realign.FixtureHighX, realign.FixtureHighY)
				if c == nil || c.Class != "clip-only" || c.Trusted || c.T.Hi != 1 || c.T.Lo < 0.95 {
					return fmt.Errorf("触顶点 %s(%d,%d) 应为 clip-only 单侧下界，实际 %+v", ch, realign.FixtureHighX, realign.FixtureHighY, c)
				}
			}

			// 情景三：三个复核孤岛分量（每通道一个），不含实测列；
			// 全部 16×3 个复核格不可信且区间半宽远大于工单精度。
			islands := 0
			for _, c := range res.Components {
				if c.IsRecheckIsland {
					islands++
					if c.HasMeasuredCol || len(c.Cells) != 16 || len(c.Roles) != 1 || c.Roles[0] != realign.RoleRecheck {
						return fmt.Errorf("复核孤岛结构异常：%+v", c)
					}
				}
			}
			if islands != 3 {
				return fmt.Errorf("应有 3 个通道级复核孤岛，实际 %d", islands)
			}
			for x := realign.FixtureRecheckX0; x < realign.FixtureRecheckX0+realign.RecheckSize; x++ {
				for y := realign.FixtureRecheckY0; y < realign.FixtureRecheckY0+realign.RecheckSize; y++ {
					for _, ch := range wo.Channels {
						c := cell(ch, x, y)
						if c == nil || c.Trusted || c.T.Width/2 <= 0.1 {
							return fmt.Errorf("复核格 %s(%d,%d) 应保留宽范围且不可信：%+v", ch, x, y, c)
						}
					}
				}
			}

			// 校准重做：每个拟合阶 6/6 可信，每通道 5 个单调节点；留验残差 < 0.05 停。
			if len(res.Steps) != 6 {
				return fmt.Errorf("应有 6 个阶梯报告")
			}
			for _, s := range res.Steps {
				if !s.Usable || s.TrustedCells != s.Cells {
					return fmt.Errorf("阶梯 %s 未全部使用可信中点：%+v", s.Label, s)
				}
				if s.Holdout {
					for _, ch := range wo.Channels {
						v := s.Residual[ch]
						if v == nil || math.Abs(*v) > 0.05 {
							return fmt.Errorf("留验阶 %s 通道 %s 残差异常：%v", s.Label, ch, v)
						}
					}
				}
			}
			for _, ch := range wo.Channels {
				knots := res.Curves[ch]
				if len(knots) != 5 || knots[0].Stops != -3 || knots[4].Stops != 3 || knots[4].Density <= knots[0].Density {
					return fmt.Errorf("通道 %s 曲线节点错位：%+v", ch, knots)
				}
			}

			// 场景计数必须覆盖整个裁切，且两个纯触限像素被单独分类。
			total := 0
			for _, n := range res.Counts.Scene {
				total += n
			}
			if total != wo.Scene.Width*wo.Scene.Height {
				return fmt.Errorf("场景分类未覆盖全部像素：%d != %d", total, wo.Scene.Width*wo.Scene.Height)
			}
			if res.Counts.Scene["clip-only"] != 2 || res.Counts.Scene["supported"] < 300 {
				return fmt.Errorf("场景分类计数不符合预期：%v", res.Counts.Scene)
			}

			// 报告文本包含三个情景与冲突处理说明。
			md := realign.RenderMarkdown(wo, truth, res)
			for _, want := range []string{"竖条纹", "窄线", "触底", "原片复核", "留验", "负环"} {
				if !bytes.Contains([]byte(md), []byte(want)) {
					return fmt.Errorf("报告缺少关键内容：%s", want)
				}
			}

			// 生产 HTTP 入口：样例端点与 POST 求解。
			var sampleWO realign.WorkOrder
			if e := p.Call("GET", realignEndpoint+"/sample", nil, &sampleWO, 200); e != nil {
				return e
			}
			if sampleWO.ID != wo.ID || len(sampleWO.Readings) != len(wo.Readings) {
				return fmt.Errorf("样例端点工单不一致")
			}
			var got realign.Result
			if e := p.Call("POST", realignEndpoint, wo, &got, 200); e != nil {
				return e
			}
			if got.OrderID != wo.ID || len(got.ScenePixels) != wo.Scene.Width*wo.Scene.Height {
				return fmt.Errorf("HTTP 结果结构不完整")
			}
			img, e := png.Decode(bytes.NewReader(got.EvidencePNG))
			if e != nil {
				return fmt.Errorf("证据 PNG 解码失败：%w", e)
			}
			b := img.Bounds()
			if b.Dx() != wo.Scene.Width || b.Dy() != wo.Scene.Height {
				return fmt.Errorf("证据图尺寸错误：%dx%d", b.Dx(), b.Dy())
			}
			return nil
		},

		// realign-conflict：冲突证据组返回 422 并点名矛盾读数；上一份成功校正保留可取。
		"realign-conflict": func(p webkit.Probe) error {
			good := realign.SampleWorkOrder()
			var ok realign.Result
			if e := p.Call("POST", realignEndpoint, good, &ok, 200); e != nil {
				return e
			}
			if e := p.Call("GET", realignEndpoint+"/last", nil, &ok, 200); e != nil {
				return e
			}
			if ok.OrderID != good.ID {
				return fmt.Errorf("last 初始内容错误：%s", ok.OrderID)
			}

			var body struct {
				Error            string                 `json:"error"`
				Conflict         *realign.ConflictError `json:"conflict"`
				RetainedLastGood bool                   `json:"retained_last_good"`
			}
			if e := p.Call("POST", realignEndpoint, realign.ConflictWorkOrder(), &body, 422); e != nil {
				return e
			}
			if body.Conflict == nil {
				return fmt.Errorf("422 响应缺少 conflict 证据组：%s", body.Error)
			}
			ids := map[string]bool{}
			for _, ev := range body.Conflict.Witness.Evidence {
				ids[ev.ID] = true
			}
			if !ids["cf-r1"] || !ids["cf-r2"] {
				return fmt.Errorf("冲突证据组未包含 cf-r1/cf-r2：%v", body.Conflict.Witness.Evidence)
			}
			if !body.RetainedLastGood {
				return fmt.Errorf("冲突响应应标明保留了上一份成功校正")
			}
			// 再次冲突与查询：last 必须仍是演示工单的成功结果。
			var raw map[string]any
			if e := p.Call("POST", realignEndpoint, realign.ConflictWorkOrder(), &raw, 422); e != nil {
				return e
			}
			var last realign.Result
			if e := p.Call("GET", realignEndpoint+"/last", nil, &last, 200); e != nil {
				return e
			}
			if last.OrderID != good.ID {
				return fmt.Errorf("冲突覆盖了上一份成功校正：last=%s", last.OrderID)
			}
			// 无效工单返回 400。
			bad := good
			bad.Precision = 0
			var badBody map[string]any
			if e := p.Call("POST", realignEndpoint, bad, &badBody, 400); e != nil {
				return e
			}
			return nil
		},
	}
}
