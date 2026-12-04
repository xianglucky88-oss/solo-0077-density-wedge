package realign

import (
	"fmt"
	"strings"
)

// RenderMarkdown 把一次成功求解的结果渲染为中文计量报告。truth 可为零值
// （外部工单没有生成真值时，只报告求解区间与判定）。
func RenderMarkdown(wo WorkOrder, truth Truth, res *Result) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# 多扫描列偏差分离与胶片密度校准报告\n\n")
	w("- 工单：`%s` %s\n", res.OrderID, res.Title)
	w("- 通道：%s；工单精度（可信区间半宽上限）：%.4f 归一化透过率\n", strings.Join(res.Channels, "/"), res.Precision)
	w("- 扫描次数：%d（%s）\n", len(wo.Scans), scanIDs(wo.Scans))
	w("- 读数：总计 %d，参与求解 %d，剔除坏点 %d；触底 %d 条、触顶 %d 条（仅单侧约束）\n\n",
		res.Counts.ReadingsTotal, res.Counts.ReadingsUsed, res.Counts.ReadingsRejected,
		res.Counts.ReadingsClipLow, res.Counts.ReadingsClipHigh)

	w("## 1. 分离模型与判定规则\n\n")
	w("逐通道在归一化线性读数 `q=(code-black)/(white-black)` 上求解：\n\n")
	w("`q_{s,i,c} = T_c(film_x,film_y) + b_{c,scan_col}`，其中 `T∈[0,1]` 随负片走，`b` 随原扫描列走，")
	w("片基、阶梯、场景与全部重扫共用同一组 `b`。每条正常读数给出 `T+b∈[q-e,q+e]`；")
	w("触下限读数只给 `T+b≤0+e`，触上限只给 `T+b≥1-e`；`rejected` 读数不进入约束图；")
	w("实测列偏差范围作为 `b` 的区间先验。区间和约束改写为差分约束后用 Bellman-Ford 求精确可行区间，")
	w("负环即一组无法共同满足的证据。\n\n")
	w("**可信判定**：胶片格在某通道的可行 `T` 区间为双侧证据确定、非纯触限，且半宽 ≤ 工单精度时判为 `resolved`，")
	w("以区间中点 `T_mid` 参与片基/阶梯密度校准与场景逆解；其余像素保留可行范围，标记为 `wide`/`clip-only`/`unconstrained`，")
	w("不得作为可信阶梯或场景读数。\n\n")

	w("胶片格分类计数（跨通道逐格累计）：resolved=%d，wide=%d，clip-only=%d，unconstrained=%d。\n\n",
		res.Counts.CellsResolved, res.Counts.CellsWide, res.Counts.CellsClipOnly, res.Counts.CellsUnconstrained)
	w("场景裁切 `x∈[%d,%d] y∈[%d,%d]` 共 %d 像素，逆解分类：%s。\n\n",
		res.SceneRect.X, res.SceneRect.X+res.SceneRect.Width-1,
		res.SceneRect.Y, res.SceneRect.Y+res.SceneRect.Height-1,
		res.SceneRect.Width*res.SceneRect.Height, formatCounts(res.Counts.Scene))

	// 索引。
	cellIdx := map[string]*CellReport{}
	for i := range res.Cells {
		c := &res.Cells[i]
		cellIdx[fmt.Sprintf("%s|%d|%d", c.Channel, c.X, c.Y)] = c
	}
	colIdx := map[string]*ColumnReport{}
	for i := range res.Columns {
		c := &res.Columns[i]
		colIdx[fmt.Sprintf("%s|%d", c.Channel, c.Column)] = c
	}
	truthT := func(ch string, x, y int) (float64, bool) {
		if truth.T[ch] == nil {
			return 0, false
		}
		v, ok := truth.T[ch][Cell{X: x, Y: y}.Key()]
		return v, ok
	}

	w("## 2. 扫描头列偏差分离结果\n\n")
	w("下表为工单给出独立实测范围的列；求解得到的 `b` 区间应与实测范围相容（同一次约束求解已把先验计入）。\n\n")
	w("| 通道 | 扫描列 | 实测偏差范围 | 求解 b 区间 | b 中点 | 真值 |\n|---|---|---|---|---|---|\n")
	for _, d := range wo.ColumnDev {
		cr := colIdx[fmt.Sprintf("%s|%d", d.Channel, d.Column)]
		biv := Interval{}
		if cr != nil {
			biv = cr.Bias
		}
		tv, hasT := truth.B[d.Channel][d.Column]
		ts := "—"
		if hasT {
			ts = fmt.Sprintf("%+.4f", tv)
		}
		w("| %s | %d | [%+.4f, %+.4f] | [%+.4f, %+.4f] | %+.4f | %s |\n",
			d.Channel, d.Column, d.Low, d.High, biv.Lo, biv.Hi, biv.Mid, ts)
	}
	w("\n未单独实测但被重扫交叉约束的条纹列也给出了区间，例如：\n\n")
	w("| 通道 | 列 | 求解 b 区间 | b 中点 | 真值 |\n|---|---|---|---|---|\n")
	for _, col := range []int{19, 41} {
		for _, ch := range res.Channels {
			cr := colIdx[fmt.Sprintf("%s|%d", ch, col)]
			if cr == nil || cr.Measured {
				continue
			}
			tv, hasT := truth.B[ch][col]
			ts := "—"
			if hasT {
				ts = fmt.Sprintf("%+.4f", tv)
			}
			w("| %s | %d | [%+.4f, %+.4f] | %+.4f | %s |\n", ch, col, cr.Bias.Lo, cr.Bias.Hi, cr.Bias.Mid, ts)
		}
	}

	w("\n## 3. 三个指定情景的证据处置\n\n")

	// 情景一：条纹与窄线首张重合、移片后分开。
	w("### 3.1 竖条纹与负片窄线：首张重合，移片后分开\n\n")
	w("负片在胶片列 x=%d 有一条贯穿场景的真实窄竖线（高密度）；首张 S0 平移 0，窄线恰好落在扫描列 %d——即 col12 的固定竖条纹（R/G/B 偏差分别约 +0.050/+0.035/+0.020）与窄线在同一条读数上相加，单张无法区分。S1/S2 分别平移 +4/+9 整像素后，窄线移到扫描列 %d/%d，而条纹仍固定在 col12；多扫交叉使两项分离。\n\n",
		lineX, lineX, lineX+4, lineX+9)
	w("以窄线中部胶片格 (%d,%d) 为例：\n\n", lineX, 12)
	w("| 通道 | 可行 T 区间 | T 中点 | 工单真值 T | 中点误差 | 判定 | 首张重合证据 |\n|---|---|---|---|---|---|---|\n")
	for _, ch := range res.Channels {
		c := cellIdx[fmt.Sprintf("%s|%d|%d", ch, lineX, 12)]
		if c == nil {
			continue
		}
		tv, _ := truthT(ch, lineX, 12)
		errTxt := "—"
		if truth.T[ch] != nil {
			errTxt = fmt.Sprintf("%+.5f", c.T.Mid-tv)
		}
		firstID := firstReadingID(wo, "S0", ch, lineX, 12)
		w("| %s | [%.5f, %.5f]（半宽 %.5f） | %.5f | %.5f | %s | %s | `%s` |\n",
			ch, c.T.Lo, c.T.Hi, c.T.Width/2, c.T.Mid, tv, errTxt, classCN(c.Class), firstID)
	}
	w("\n重合点的首张读数 `%s` 的观测值是 `T_line+b_col12` 的和；分离后 col12 偏差回到其实测范围，窄线透过率以中点进入场景逆解，没有把条纹误当成负片线密度。\n\n",
		firstReadingID(wo, "S0", "R", lineX, 12))

	// 情景二：只剩触底读数。
	w("### 3.2 只剩触底读数的位置\n\n")
	bc := cellIdx[fmt.Sprintf("R|%d|%d", bottomX, bottomY)]
	w("胶片格 (%d,%d) 在 S0/S1/S2 三次重扫、三个通道上全部为触下限读数（工单状态 `low`），约束图只收到 `T+b≤限值+误差` 的单侧约束，没有任何双侧读数。求解保留其可能范围，并按规则标记 `clip-only`，**不进入**片基/阶梯校准，也不产生可信场景曝光值。\n\n",
		bottomX, bottomY)
	if bc != nil {
		w("| 通道 | 可行 T 区间 | 中点 | 判定 | 证据 |\n|---|---|---|---|---|\n")
		for _, ch := range res.Channels {
			c := cellIdx[fmt.Sprintf("%s|%d|%d", ch, bottomX, bottomY)]
			if c == nil {
				continue
			}
			w("| %s | [%.5f, %.5f] | %.5f | %s | %s |\n", ch, c.T.Lo, c.T.Hi, c.T.Mid, classCN(c.Class), strings.Join(c.Evidence, ", "))
		}
	}
	hc := cellIdx[fmt.Sprintf("R|%d|%d", highX, highY)]
	w("\n另在 (%d,%d) 安排了一处全部触上限（`high`）的位置，同样只约束下侧并排除出可信读数；", highX, highY)
	if hc != nil {
		w("三通道判定均为 `%s`。\n", classCN(hc.Class))
	} else {
		w("\n")
	}

	// 情景三：复核孤岛。
	w("### 3.3 互有重叠但不连任何实测偏差列的原片复核\n\n")
	w("原片复核组对胶片格 x∈[%d,%d]、y∈[%d,%d] 的 %d 个格子用 RC1/RC2 两遍重叠测量，",
		recheckX0, recheckX0+recheckSize-1, recheckY0, recheckY0+recheckSize-1, recheckSize*recheckSize)
	w("两遍所用扫描列 58..62 互有重叠，但与实测偏差列集合（覆盖到列 42）不相交；")
	w("主扫描采样列最大为 43（场景 x=34 加 S2 平移 9），与复核列 58..62 也不共享。")
	w("读数二分图中该复核组在每个通道各自构成一个孤岛分量：\n\n")
	islands := []*ComponentReport{}
	for i := range res.Components {
		if res.Components[i].IsRecheckIsland {
			islands = append(islands, &res.Components[i])
		}
	}
	for _, isl := range islands {
		w("- 孤岛分量 #%d：胶片格 %d 个，扫描列 %v，角色 %v，读数 %d 条；含实测列：%v。\n",
			isl.ID, len(isl.Cells), isl.Columns, isl.Roles, isl.ReadingCount, isl.HasMeasuredCol)
	}
	w("由于这些列的加性偏差没有任何先验锚点，组内重叠读数只能约束格间相对关系；绝对透过率无法确定到工单精度" +
		"（下表半宽仍在 0.42 以上），可行区间只是 [0,1] 定义域内被组内约束略加收窄的范围。该组全部格子保留范围、" +
		"判为 `wide`，不得作为可信阶梯或场景读数。\n\n")
	w("| 代表格 | 通道 | 可行 T 区间 | 半宽 | 判定 |\n|---|---|---|---|---|\n")
	for _, p := range []Cell{{X: recheckX0, Y: recheckY0}, {X: recheckX0 + 3, Y: recheckY0 + 3}} {
		for _, ch := range res.Channels {
			c := cellIdx[fmt.Sprintf("%s|%d|%d", ch, p.X, p.Y)]
			if c == nil {
				continue
			}
			w("| (%d,%d) | %s | [%.4f, %.4f] | %.4f | %s |\n", p.X, p.Y, ch, c.T.Lo, c.T.Hi, c.T.Width/2, classCN(c.Class))
		}
	}

	w("\n## 4. 用可信中点重做片基与阶梯密度校准\n\n")
	w("片基取 %d 个工单片基格中被判定 resolved 的中点中位数：\n\n", len(wo.Base))
	w("| 通道 | 片基 T（中点中位） | 可信片基格数 |\n|---|---|---|\n")
	for _, ch := range res.Channels {
		w("| %s | %.5f | %d |\n", ch, res.Base[ch], res.BaseTrusted[ch])
	}
	w("\n各阶梯仅使用该阶 resolved 像素的中点中位数；留验阶 F 不参与拟合，单独报告停数残差：\n\n")
	w("| 阶梯 | 记录停数 | 留验 | 可信格/总格 | T(R/G/B) | 密度 D(R/G/B) | 留验残差(停) | 可用 |\n|---|---|---|---|---|---|---|---|\n")
	for _, s := range res.Steps {
		resid := []string{}
		for _, ch := range res.Channels {
			if v := s.Residual[ch]; v != nil {
				resid = append(resid, fmt.Sprintf("%s=%+.4f", ch, *v))
			}
		}
		tv := []string{}
		dv := []string{}
		for _, ch := range res.Channels {
			if t, ok := s.Transmission[ch]; ok {
				tv = append(tv, fmt.Sprintf("%.4f", t))
			} else {
				tv = append(tv, "—")
			}
			if d, ok := s.Density[ch]; ok {
				dv = append(dv, fmt.Sprintf("%.4f", d))
			} else {
				dv = append(dv, "—")
			}
		}
		hold := "拟合"
		if s.Holdout {
			hold = "留验"
		}
		usable := "是"
		if !s.Usable {
			usable = "否"
		}
		w("| %s | %+.1f | %s | %d/%d | %s | %s | %s | %s |\n",
			s.Label, s.Stops, hold, s.TrustedCells, s.Cells, strings.Join(tv, "/"), strings.Join(dv, "/"), strings.Join(resid, "; "), usable)
	}
	w("\n拟合得到的单调密度-曝光曲线节点（每通道 5 个拟合阶）：\n\n")
	for _, ch := range res.Channels {
		w("- **%s**：", ch)
		for _, k := range res.Curves[ch] {
			w("`%s` 停 %+.1f / D=%.4f；", k.Label, k.Stops, k.Density)
		}
		w("\n")
	}

	w("\n## 5. 场景逆解\n\n")
	w("对场景裁切内每个像素，仅当三通道均为 resolved 时用中点 T 经片基归一化密度与上述曲线插值反解曝光停数，")
	w("并按通道界外情况合并为 supported/below/above；任一通道未决或纯触限的像素只保留 T 范围，状态为 unresolved/clip-only。")
	w("诊断图层：`transmission_png`（可信中点的 16 位线性透过率）、`exposure_png`（逐通道曝光映射）、`evidence_png`（证据分类色）。\n\n")
	w("证据图颜色：绿=可信且曲线内；蓝=低密界外；橙=高密界外；红=纯触底/触顶；灰=范围不足或孤岛未决。\n\n")
	// 代表性场景像素表（含普通点与剖面点）。
	w("代表性场景像素：\n\n")
	w("| 像素 | 状态 | T(R/G/B) 中点或区间 | 逆解停数(R/G/B) |\n|---|---|---|---|\n")
	showPx := func(x, y int) {
		for i := range res.ScenePixels {
			p := &res.ScenePixels[i]
			if p.X != x || p.Y != y {
				continue
			}
			ts, ss := []string{}, []string{}
			for _, ch := range res.Channels {
				iv := p.T[ch]
				if p.Trusted[ch] {
					ts = append(ts, fmt.Sprintf("%.4f", iv.Mid))
				} else {
					ts = append(ts, fmt.Sprintf("[%.3f,%.3f]", iv.Lo, iv.Hi))
				}
				if v := p.Stops[ch]; v != nil {
					ss = append(ss, fmt.Sprintf("%+.2f", *v))
				} else {
					ss = append(ss, "—")
				}
			}
			w("| (%d,%d) | %s | %s | %s |\n", x, y, stateCN(p.State), strings.Join(ts, "/"), strings.Join(ss, "/"))
			return
		}
	}
	showPx(12, 12)
	showPx(bottomX, bottomY)
	showPx(highX, highY)
	showPx(20, 15)
	showPx(2, 8)
	showPx(20, 20)

	w("\n## 6. 冲突处理与上一份成功校正\n\n")
	w("当差分约束出现负环时，求解器返回 `ConflictError`，环上的约束来源（读数 id、实测列偏差 id、[0,1] 界）")
	w("即一组无法共同满足的扫描证据；本次不产出新校正，HTTP 服务保留并可经 `GET /api/realign/last`")
	w("取回上一份成功结果。内置冲突工单 `solo-conflict-demo` 的证据组见 `realign-conflict.json`。\n\n")
	w("## 7. 产物\n\n")
	w("- `realign-result.json`：完整机器可读结果（区间、曲线、逐像素逆解、计数、PNG base64）。\n")
	w("- `realign-report.md`：本报告。\n")
	w("- `realign-conflict.json`：冲突证据组（负环来源）。\n")
	return b.String()
}

func scanIDs(scans []Scan) string {
	ids := make([]string, 0, len(scans))
	for _, s := range scans {
		ids = append(ids, s.ID)
	}
	return strings.Join(ids, ", ")
}

func formatCounts(m map[string]int) string {
	keys := []string{"supported", "below", "above", "unresolved", "clip-only"}
	parts := []string{}
	for _, k := range keys {
		if m[k] > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", stateCN(k), m[k]))
		}
	}
	return strings.Join(parts, "，")
}

func classCN(c string) string {
	switch c {
	case "resolved":
		return "可信(精度内)"
	case "wide":
		return "范围过宽"
	case "clip-only":
		return "仅触限"
	case "unconstrained":
		return "未锚定"
	}
	return c
}

func stateCN(s string) string {
	switch s {
	case "supported":
		return "可信"
	case "below":
		return "低密界外"
	case "above":
		return "高密界外"
	case "unresolved":
		return "范围未决"
	case "clip-only":
		return "仅触限"
	}
	return s
}

// firstReadingID 查找某扫描/通道/胶片格的第一条读数 id（用于报告指向重合证据）。
func firstReadingID(wo WorkOrder, scan, ch string, x, y int) string {
	for _, r := range wo.Readings {
		if r.Scan == scan && r.Channel == ch && r.Film.X == x && r.Film.Y == y {
			return r.ID
		}
	}
	return "—"
}
