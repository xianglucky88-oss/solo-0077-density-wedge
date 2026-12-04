package scale

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// WriteReport writes the machine-readable JSON and a Chinese Markdown report
// for the acceptance run into dir.
func WriteReport(dir string, rep *AcceptanceReport) (jsonPath, mdPath string, err error) {
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	jsonPath = filepath.Join(dir, "commission-report.json")
	mdPath = filepath.Join(dir, "commission-report.md")
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err = os.WriteFile(jsonPath, data, 0o644); err != nil {
		return "", "", err
	}
	md := RenderMarkdown(rep)
	if err = os.WriteFile(mdPath, []byte(md), 0o644); err != nil {
		return "", "", err
	}
	return jsonPath, mdPath, nil
}

// WriteResult writes a single arbitrary commission result as JSON + Markdown.
func WriteResult(dir string, r *Result) (jsonPath, mdPath string, err error) {
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	jsonPath = filepath.Join(dir, "commission-result.json")
	mdPath = filepath.Join(dir, "commission-result.md")
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err = os.WriteFile(jsonPath, data, 0o644); err != nil {
		return "", "", err
	}
	if err = os.WriteFile(mdPath, []byte(RenderResultMarkdown(r)), 0o644); err != nil {
		return "", "", err
	}
	return jsonPath, mdPath, nil
}

func fmtF(v float64) string {
	return fmt.Sprintf("%.3f", v)
}

func stateCN(st State) string {
	switch st {
	case StateSupported:
		return "尺内可信"
	case StateOutsideLow:
		return "尺外·低密界外"
	case StateOutsideHigh:
		return "尺外·高密界外"
	case StateScanBlack:
		return "触底·扫描黑位"
	case StateScanWhite:
		return "触顶·扫描白位"
	default:
		return string(st)
	}
}

func stageCN(s Stage) string {
	switch s {
	case StageOK:
		return "通过（存在共同标尺）"
	case StageFit:
		return "矛盾：拟合阶已经矛盾"
	case StageHoldout:
		return "矛盾：没有标尺能通过留出"
	case StageIncomplete:
		return "不完整（拟合阶不足）"
	default:
		return string(s)
	}
}

func RenderMarkdown(rep *AcceptanceReport) string {
	var b strings.Builder
	b.WriteString("# 区间标签三通道共同标尺——收货测量报告\n\n")
	fmt.Fprintf(&b, "生成时间：%s\n\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString("方法：仅用拟合阶枚举三通道共同的有序排列（相邻阶曝光间隔 ≥ 工单最小值、" +
		"三通道实测密度沿同一方向间隔 ≥ 工单密度量），在每个排列的标签区间多面体上建立逐段线性标尺；" +
		"再用留出阶淘汰——每个留出阶须存在同一个落在其标称区间内的曝光值，使三通道反求各自落在允差内；" +
		"最后以全部通过验证的解释求场景每通道上下界，界宽超过工单上限一律标为未证实，触底与尺外状态单独保留。\n\n")

	b.WriteString("## 一、收货断言\n\n")
	b.WriteString("| 检查 | 结果 | 证据 |\n| --- | --- | --- |\n")
	for _, ck := range rep.Checks {
		mark := "✅ 通过"
		if !ck.OK {
			mark = "❌ 失败"
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", ck.Name, mark, strings.ReplaceAll(ck.Detail, "|", "/"))
	}
	fmt.Fprintf(&b, "\n总体：**%s**\n\n", map[bool]string{true: "全部通过", false: "存在失败断言"}[rep.OK])

	for i, r := range rep.Results {
		b.WriteString("---\n\n")
		renderResultSection(&b, i+1, r)
	}
	return b.String()
}

// RenderResultMarkdown renders one arbitrary commission result.
func RenderResultMarkdown(r *Result) string {
	var b strings.Builder
	b.WriteString("# 区间标签三通道共同标尺——标定结果\n\n")
	fmt.Fprintf(&b, "生成时间：%s\n\n", time.Now().Format("2006-01-02 15:04:05"))
	b.WriteString(methodNote)
	b.WriteString("\n")
	renderResultSection(&b, 1, r)
	return b.String()
}

const methodNote = "方法：仅用拟合阶枚举三通道共同的有序排列（相邻阶曝光间隔 ≥ 工单最小值、" +
	"三通道实测密度沿同一方向间隔 ≥ 工单密度量），在每个排列的标签区间多面体上建立逐段线性标尺；" +
	"再用留出阶淘汰——每个留出阶须存在同一个落在其标称区间内的曝光值，使三通道反求各自落在允差内；" +
	"最后以全部通过验证的解释求场景每通道上下界，界宽超过工单上限一律标为未证实，触底与尺外状态单独保留。\n\n"

func renderResultSection(b *strings.Builder, num int, r *Result) {
	fmt.Fprintf(b, "## 场景 %d：%s\n\n", num, r.Title)
	fmt.Fprintf(b, "判定：**%s**\n\n", stageCN(r.Stage))
	if r.Reason != "" {
		fmt.Fprintf(b, "说明：%s\n\n", r.Reason)
	}
	renderOrderings(b, r)
	renderHoldouts(b, r)
	renderSolo(b, r)
	renderSceneBounds(b, r)
	renderMUS(b, r)
}

func renderOrderings(b *strings.Builder, r *Result) {
	if len(r.Orderings) == 0 {
		return
	}
	b.WriteString("### 允许的共同标尺（拟合阶）\n\n")
	b.WriteString("| 共同顺序（曝光由低到高） | 拟合阶最小曝光分配（按该顺序，停） | 通过留出 | 验证解释见证（按该顺序，停） |\n| --- | --- | --- | --- |\n")
	for _, o := range r.Orderings {
		asg := make([]string, len(o.OrderLabels))
		for k, lab := range o.OrderLabels {
			v := "—"
			if k < len(o.OrderAssignment) {
				v = fmtF(o.OrderAssignment[k])
			}
			asg[k] = fmt.Sprintf("%s=%s", lab, v)
		}
		wit := "—"
		if o.Validated {
			parts := make([]string, len(o.OrderLabels))
			for k, lab := range o.OrderLabels {
				v := "—"
				if k < len(o.OrderWitness) {
					v = fmtF(o.OrderWitness[k])
				}
				parts[k] = fmt.Sprintf("%s=%s", lab, v)
			}
			wit = strings.Join(parts, ", ")
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n",
			strings.Join(o.OrderLabels, " → "), strings.Join(asg, ", "),
			map[bool]string{true: "是", false: "否"}[o.Validated], wit)
	}
	b.WriteString("\n")
}

func renderHoldouts(b *strings.Builder, r *Result) {
	if len(r.HoldoutChecks) == 0 {
		return
	}
	b.WriteString("### 留出阶共同反求见证（首个通过验证的解释）\n\n")
	b.WriteString("| 留出阶 | 共同曝光 y（标称区间内） | R 反求 | G 反求 | B 反求 | 残差 R/G/B | 各通道允差内 | 最小裕度(停) |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, w := range r.HoldoutChecks {
		tol := []string{}
		for c := 0; c < 3; c++ {
			tol = append(tol, map[bool]string{true: "是", false: "否"}[w.WithinTol[c]])
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s/%s/%s | %s | %.4f |\n",
			w.Label, fmtF(w.Y), fmtF(w.Inverse[0]), fmtF(w.Inverse[1]), fmtF(w.Inverse[2]),
			fmtF(w.Residual[0]), fmtF(w.Residual[1]), fmtF(w.Residual[2]),
			strings.Join(tol, "/"), w.Margin)
	}
	b.WriteString("\n")
}

func renderSolo(b *strings.Builder, r *Result) {
	if len(r.Solo) == 0 {
		return
	}
	any := false
	for _, s := range r.Solo {
		if s.Feasible {
			any = true
			break
		}
	}
	if !any && r.Stage != StageFit {
		return
	}
	b.WriteString("### 分通道单独挑标签拟合证据\n\n")
	b.WriteString("| 通道 | 该通道密度序选出的标签顺序 | 顺序内曝光分配(停) | 相邻密度间隔 | 结论 |\n| --- | --- | --- | --- | --- |\n")
	names := []string{"R", "G", "B"}
	for _, s := range r.Solo {
		asg := make([]string, len(s.OrderLabels))
		for k, lab := range s.OrderLabels {
			asg[k] = fmt.Sprintf("%s=%s", lab, fmtF(s.Assignment[k]))
		}
		dg := make([]string, len(s.DensityGaps))
		for k, v := range s.DensityGaps {
			dg[k] = fmtF(v)
		}
		concl := "可拟合"
		if !s.Feasible {
			concl = "不可拟合：" + s.Reason
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s |\n", names[s.Channel],
			strings.Join(s.OrderLabels, " → "), strings.Join(asg, ", "), strings.Join(dg, ", "), concl)
	}
	b.WriteString("\n")
}

func renderSceneBounds(b *strings.Builder, r *Result) {
	if len(r.SceneBounds) == 0 {
		return
	}
	b.WriteString("### 场景每通道上下界（全部通过验证的解释包络）\n\n")
	for _, sb := range r.SceneBounds {
		fmt.Fprintf(b, "**%s**（工单界宽上限 %.2f 停）\n\n", sb.Name, sb.After[0].Cap)
		if hasBefore(sb) {
			b.WriteString("| 通道 | 留出前 下界 | 留出前 上界 | 前宽 | 前展示 | 留出后 下界 | 留出后 上界 | 后宽 | 后展示 | 状态 |\n")
			b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
			for c := 0; c < 3; c++ {
				bf, af := sb.Before[c], sb.After[c]
				fmt.Fprintf(b, "| %s | %s | %s | %.3f | %s | %s | %s | %.3f | **%s** | %s |\n",
					[]string{"R", "G", "B"}[c],
					fmtF(bf.Lo), fmtF(bf.Hi), bf.Width, verifyLabel(bf.Verified),
					fmtF(af.Lo), fmtF(af.Hi), af.Width, verifyLabel(af.Verified),
					stateList(af.States))
			}
		} else {
			b.WriteString("| 通道 | 下界 | 上界 | 区间宽 | 展示 | 状态 |\n| --- | --- | --- | --- | --- | --- |\n")
			for c := 0; c < 3; c++ {
				a := sb.After[c]
				fmt.Fprintf(b, "| %s | %s | %s | %.3f | **%s** | %s |\n",
					[]string{"R", "G", "B"}[c], fmtF(a.Lo), fmtF(a.Hi), a.Width,
					verifyLabel(a.Verified), stateList(a.States))
			}
		}
		b.WriteString("\n")
	}
}

func hasBefore(sb SceneBound) bool {
	for c := 0; c < 3; c++ {
		if sb.Before[c].Width != 0 || sb.Before[c].Lo != 0 || sb.Before[c].Hi != 0 {
			return true
		}
	}
	return false
}

func stateList(states []State) string {
	if len(states) == 0 {
		return "—"
	}
	parts := make([]string, len(states))
	for i, st := range states {
		parts[i] = stateCN(st)
	}
	return strings.Join(parts, "、")
}

func renderMUS(b *strings.Builder, r *Result) {
	if r.MUS == nil {
		return
	}
	fmt.Fprintf(b, "### 无法共存的最小阶记录组（MUS，阶段：%s）\n\n", stageCN(r.MUS.Stage))
	b.WriteString("该组本身矛盾；去掉其中任一记录后，剩余记录不再构成同一矛盾。\n\n")
	b.WriteString("| 记录 | 标称曝光区间(停) | 留验 | 实测密度 R/G/B |\n| --- | --- | --- | --- |\n")
	for _, rec := range r.MUS.Records {
		hold := "拟合阶"
		if rec.Holdout {
			hold = "留出阶"
		}
		fmt.Fprintf(b, "| %s | [%.3f, %.3f] | %s | %.4f / %.4f / %.4f |\n",
			rec.Label, rec.Range[0], rec.Range[1], hold, rec.Density[0], rec.Density[1], rec.Density[2])
	}
	b.WriteString("\n移除验证：\n\n")
	b.WriteString("| 移除记录 | 剩余系统判定 | 说明 |\n| --- | --- | --- |\n")
	for _, rc := range r.MUS.RemovalChecks {
		fmt.Fprintf(b, "| %s | %s | %s |\n", rc.Removed, stageCN(rc.Stage), rc.Detail)
	}
	b.WriteString("\n")
}
