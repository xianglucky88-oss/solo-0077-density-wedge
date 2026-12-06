package product

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"local/density-wedge/internal/temp"
	"local/density-wedge/internal/webkit"
)

const tempEndpoint = "/api/temp-compare"

func tempExtraRoutes() []webkit.ExtraRoute {
	return []webkit.ExtraRoute{
		{Method: "GET", Path: tempEndpoint + "/sample", Handler: func(w http.ResponseWriter, r *http.Request) {
			webkit.JSON(w, http.StatusOK, temp.Sample())
		}},
		{Method: "GET", Path: tempEndpoint + "/cases", Handler: func(w http.ResponseWriter, r *http.Request) {
			webkit.JSON(w, http.StatusOK, temp.Cases())
		}},
		{Method: "GET", Path: tempEndpoint + "/case", Handler: func(w http.ResponseWriter, r *http.Request) {
			name := r.URL.Query().Get("name")
			wo, ok := temp.Cases()[name]
			if !ok {
				webkit.Problem(w, http.StatusNotFound, fmt.Errorf("未知验收工单 %q", name))
				return
			}
			webkit.JSON(w, http.StatusOK, wo)
		}},
		{Method: "GET", Path: tempEndpoint + "/acceptance", Handler: tempAcceptance},
		{Method: "POST", Path: tempEndpoint, BodyLimit: 24 << 20, Handler: tempWork},
	}
}

// AcceptanceResult 是单份验收工单的浏览器/接口验收结果。
type AcceptanceResult struct {
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	OK     bool     `json:"ok"`
	Fails  []string `json:"fails"`
	Status string   `json:"status"`
}

func tempAcceptance(w http.ResponseWriter, r *http.Request) {
	names := []string{"pair", "shoulder", "partial", "conflict", "record-conflict", "within"}
	results := make([]AcceptanceResult, 0, len(names))
	passed := 0
	for _, name := range names {
		wo := temp.Cases()[name]
		rep, err := temp.Compare(r.Context(), wo)
		res := AcceptanceResult{Name: name, Title: wo.Title, Fails: []string{}}
		if err != nil {
			res.Fails = append(res.Fails, err.Error())
		} else {
			res.Status = rep.Status
			res.Fails = AssertScenario(name, rep)
		}
		res.OK = len(res.Fails) == 0
		if res.OK {
			passed++
		}
		results = append(results, res)
	}
	webkit.JSON(w, http.StatusOK, map[string]any{"passed": passed, "total": len(names), "results": results})
}

func tempWork(w http.ResponseWriter, r *http.Request) {
	var wo temp.WorkOrder
	if e := webkit.Decode(r, &wo); e != nil {
		webkit.Problem(w, 400, e)
		return
	}
	out, e := temp.Compare(r.Context(), wo)
	if e != nil {
		webkit.Problem(w, 422, e)
		return
	}
	webkit.JSON(w, 200, out)
}

// Acceptance 运行四份指定验收工单及两个分支变体，打印可核对的中间量，
// 并返回进程退出码（0 全部验收通过）。
func Acceptance(w io.Writer) int {
	names := []string{"pair", "shoulder", "partial", "conflict", "record-conflict", "within"}
	passed := 0
	for _, name := range names {
		wo := temp.Cases()[name]
		rep, err := temp.Compare(context.Background(), wo)
		fmt.Fprintf(w, "\n================ 验收工单 %s：%s ================\n", name, wo.Title)
		if err != nil {
			fmt.Fprintf(w, "  [致命错误] %v\n", err)
			continue
		}
		printAcceptanceReport(w, name, rep)
		fails := AssertScenario(name, rep)
		if len(fails) == 0 {
			fmt.Fprintf(w, "  [验收通过] %s\n", name)
			passed++
		} else {
			for _, f := range fails {
				fmt.Fprintf(w, "  [验收失败] %s\n", f)
			}
		}
	}
	fmt.Fprintf(w, "\n合计 %d/%d 份工单验收通过。\n", passed, len(names))
	if passed == len(names) {
		return 0
	}
	return 1
}

func printAcceptanceReport(w io.Writer, name string, r *temp.Report) {
	fmt.Fprintf(w, "  状态: %s%s\n", r.Status, map[bool]string{true: "（温差判读已停止）", false: ""}[r.Stopped])
	for _, cr := range r.Conflicts {
		fmt.Fprintf(w, "  冲突[%s] %s\n", cr.Kind, cr.Message)
	}
	p := r.Pairing
	fmt.Fprintf(w, "  控制斑反求（停，R/G/B；状态 0可信 1低界外 2高界外 3触界）:\n")
	for _, cr := range p.ControlReadings {
		fmt.Fprintf(w, "    %-6s %-8s d=%.4f/%.4f/%.4f stops=%.4f/%.4f/%.4f state=%d/%d/%d%s\n",
			cr.Side, cr.ID, cr.Density[0], cr.Density[1], cr.Density[2],
			cr.Stops[0], cr.Stops[1], cr.Stops[2], cr.State[0], cr.State[1], cr.State[2],
			damagedMark(cr.Damaged))
	}
	for _, ss := range p.SharedSpots {
		fmt.Fprintf(w, "  共用实物斑: %s ← 候选第一份斑 %s（同一斑不得重复计数）\n", ss.Second, strings.Join(ss.Firsts, ","))
	}
	fmt.Fprintf(w, "  枚举到 %d 条一一完整配对：\n", len(p.Matchings))
	for _, m := range p.Matchings {
		pairs := make([]string, 0, len(m.Pairs))
		for _, e := range m.Pairs {
			pairs = append(pairs, fmt.Sprintf("%s→%s(δ=%.3f±%.2f)", e.First, e.Second, e.Offset, e.Tolerance))
		}
		if m.Supported {
			fmt.Fprintf(w, "    #%d 支持 区间[%.4f, %.4f]  %s\n", m.Index, (*m.Interval)[0], (*m.Interval)[1], strings.Join(pairs, " "))
		} else {
			fmt.Fprintf(w, "    #%d 不支持  %s\n          冲突: %s\n", m.Index, strings.Join(pairs, " "), m.Conflict.Message)
		}
	}
	fmt.Fprintf(w, "  获得完整配对支持的偏移范围 %d 段:\n", len(p.FeasibleRanges))
	for _, rg := range p.FeasibleRanges {
		fmt.Fprintf(w, "    δ ∈ [%.4f, %.4f] 停 （支持配对索引 %v）\n", rg.Lo, rg.Hi, rg.MatchingIndexes)
	}
	for _, seg := range r.Segments {
		fmt.Fprintf(w, "  检查段 %s %s [%.2f, %.2f] 总判读=%s\n", seg.ID, seg.Label, seg.FirstInterval[0], seg.FirstInterval[1], seg.OverallVerdict)
		for _, c := range seg.Cells {
			fmt.Fprintf(w, "    %s色 门限%.3f | 第一标尺斜率 %.4f 第二标尺斜率随δ变化 | 反差差范围 [%.4f, %.4f] | 判读=%s\n",
				c.ChannelName, c.Gate, c.FirstSlope, c.MinDiff, c.MaxDiff, c.Verdict)
			for _, win := range c.Windows {
				tag := win.Outcome
				if !win.Covered {
					tag = "尺外"
				}
				fmt.Fprintf(w, "        δ[%.3f, %.3f] → %s\n", win.Offset[0], win.Offset[1], tag)
			}
		}
	}
	for _, sp := range r.ScenePoints {
		fmt.Fprintf(w, "  场景取样点 %s %s 尺外=%v\n", sp.ID, sp.Name, sp.OutOfRuler)
		for _, ch := range sp.Channels {
			ranges := make([]string, 0, len(ch.Converted))
			for _, cr := range ch.Converted {
				ranges = append(ranges, fmt.Sprintf("δ[%.2f,%.2f]→s₁[%.4f,%.4f]", cr.Offset[0], cr.Offset[1], cr.Low, cr.High))
			}
			fmt.Fprintf(w, "    %s色 第一份 s=%.4f(state%d) 第二份 s=%.4f(state%d) 换算: %s\n",
				channelName(ch.Channel), ch.FirstStops, ch.FirstState, ch.SecondStops, ch.SecondState, strings.Join(ranges, "; "))
		}
	}
}

func damagedMark(d bool) string {
	if d {
		return " [标签污损]"
	}
	return ""
}

func channelName(c int) string { return []string{"红", "绿", "蓝"}[c] }

// AssertScenario 对指定验收工单的报告执行可核对的验收断言，返回失败说明列表。
func AssertScenario(name string, r *temp.Report) []string {
	var fails []string
	must := func(cond bool, msg string) {
		if !cond {
			fails = append(fails, msg)
		}
	}
	switch name {
	case "pair":
		must(r.Status == temp.StatusComplete, "pair：状态应为 complete")
		must(len(r.Pairing.FeasibleRanges) == 1, fmt.Sprintf("pair：应只有 1 段可行偏移范围，实际 %d", len(r.Pairing.FeasibleRanges)))
		if len(r.Pairing.FeasibleRanges) == 1 {
			rg := r.Pairing.FeasibleRanges[0]
			must(rg.Lo > 0.30 && rg.Hi < 0.70 && rg.Lo < 0.5 && rg.Hi > 0.5,
				fmt.Sprintf("pair：可行范围应覆盖真实偏移 0.5 且落在 [0.30,0.70]，实际 [%.4f,%.4f]", rg.Lo, rg.Hi))
			must(len(rg.MatchingIndexes) == 1 && rg.MatchingIndexes[0] == 0, "pair：范围应由唯一真实配对 #0 支持")
			if len(rg.MatchingIndexes) == 1 {
				m := r.Pairing.Matchings[rg.MatchingIndexes[0]]
				got := map[string]string{}
				for _, e := range m.Pairs {
					got[e.First] = e.Second
				}
				want := map[string]string{"C-01": "B-01", "C-02": "B-02", "C-03": "B-03", "C-04": "B-04"}
				for a, b := range want {
					must(got[a] == b, fmt.Sprintf("pair：真实配对 %s 应对应 %s，实际 %s", a, b, got[a]))
				}
			}
		}
		// 每条枚举配对都必须是一一对应：第二份斑号互不重复，且覆盖全部 4 个第一份斑。
		for _, m := range r.Pairing.Matchings {
			used := map[string]bool{}
			for _, e := range m.Pairs {
				must(!used[e.Second], fmt.Sprintf("pair：配对 #%d 重复使用同一实物斑 %s", m.Index, e.Second))
				used[e.Second] = true
			}
			must(len(m.Pairs) == 4, fmt.Sprintf("pair：配对 #%d 应覆盖 4 个第一份控制斑", m.Index))
		}
		shared := map[string][]string{}
		for _, ss := range r.Pairing.SharedSpots {
			shared[ss.Second] = ss.Firsts
		}
		f4 := shared["B-04"]
		must(containsAll(f4, "C-02", "C-03", "C-04"), fmt.Sprintf("pair：B-04 应被 C-02/C-03/C-04 共同候选，实际 %v", f4))
		seg := findSegment(r, "SEG-EDGE")
		must(seg != nil, "pair：缺少 SEG-EDGE 检查段")
		if seg != nil {
			for _, c := range seg.Cells {
				must(c.Verdict == temp.VerdictOutOfRuler, fmt.Sprintf("pair：SEG-EDGE %s色应为 out-of-ruler，实际 %s", c.ChannelName, c.Verdict))
				hasOut, hasCovered := false, false
				for _, w := range c.Windows {
					if !w.Covered {
						hasOut = true
					} else {
						hasCovered = true
					}
				}
				must(hasOut && hasCovered, fmt.Sprintf("pair：SEG-EDGE %s色应同时存在尺外与覆盖对齐窗", c.ChannelName))
			}
		}
		sp1 := findPoint(r, "SP-1")
		sp2 := findPoint(r, "SP-2")
		must(sp1 != nil && !sp1.OutOfRuler, "pair：SP-1 应为可信尺内读数")
		must(sp2 != nil && sp2.OutOfRuler, "pair：SP-2 第二份高密度读数应标记尺外并保留原片")
		if sp2 != nil {
			for _, ch := range sp2.Channels {
				must(len(ch.Converted) == 1, "pair：尺外取样点仍须保留全部可行换算范围")
				must(ch.SecondState == uint8(2), fmt.Sprintf("pair：SP-2 蓝/绿/红第二份状态应为高密界外(2)，实际 %d", ch.SecondState))
			}
		}

	case "shoulder":
		must(r.Status == temp.StatusComplete, "shoulder：状态应为 complete")
		seg := findSegment(r, "SEG-SHOULDER")
		must(seg != nil, "shoulder：缺少肩部段")
		if seg != nil {
			for _, c := range seg.Cells {
				must(c.Verdict == temp.VerdictExceed, fmt.Sprintf("shoulder：肩部段 %s色应所有对齐超限，实际 %s（diff [%.4f,%.4f] gate %.3f）",
					c.ChannelName, c.Verdict, c.MinDiff, c.MaxDiff, c.Gate))
				must(c.CoveredAll && !c.OutOfRuler, fmt.Sprintf("shoulder：%s色所有对齐都应覆盖整段", c.ChannelName))
				must(c.MinDiff > c.Gate, fmt.Sprintf("shoulder：%s色最小反差差 %.4f 仍应大于门限 %.3f", c.ChannelName, c.MinDiff, c.Gate))
			}
		}

	case "partial":
		must(r.Status == temp.StatusComplete, "partial：状态应为 complete")
		seg := findSegment(r, "SEG-KNEE")
		must(seg != nil, "partial：缺少膝部过渡段")
		if seg != nil {
			for _, c := range seg.Cells {
				must(c.Verdict == temp.VerdictDependent, fmt.Sprintf("partial：过渡段 %s色应因对齐不同而结论不同，实际 %s", c.ChannelName, c.Verdict))
				must(c.CoveredAll && !c.OutOfRuler, fmt.Sprintf("partial：过渡段 %s色所有对齐都应在尺内", c.ChannelName))
				exceedHigh, withinLow := false, false
				for _, w := range c.Windows {
					// 超限窗须延伸到高 δ 区（约 0.6 以上仍超限），
					// 未超限窗须占据低 δ 子带（其上界不超过 0.4）。
					if w.Outcome == temp.WindowExceed && w.Offset[1] >= 0.6 {
						exceedHigh = true
					}
					if w.Outcome == temp.WindowWithin && w.Offset[1] <= 0.4 {
						withinLow = true
					}
				}
				must(exceedHigh, fmt.Sprintf("partial：%s色应在高 δ 对齐下存在超限窗", c.ChannelName))
				must(withinLow, fmt.Sprintf("partial：%s色应在低 δ 对齐下存在未超限窗", c.ChannelName))
			}
		}

	case "conflict":
		must(r.Status == temp.StatusConflict, "conflict：状态应为 conflict")
		must(r.Stopped, "conflict：温差判读必须停止")
		must(len(r.Conflicts) > 0, "conflict：必须指出相冲突的记录")
		joined := ""
		for _, cf := range r.Conflicts {
			joined += cf.Message + "\n"
		}
		must(strings.Contains(joined, "B-01") && strings.Contains(joined, "一一"), "conflict：冲突说明应定位共用斑 B-01 与一一对应约束")
		must(len(r.Segments) == 0, "conflict：无完整配对时不应产出温差判读段结果")

	case "record-conflict":
		must(r.Status == temp.StatusConflict, "record-conflict：状态应为 conflict")
		must(r.Stopped, "record-conflict：判读应停止")
		hasInterval := false
		for _, cf := range r.Conflicts {
			if cf.Kind == "interval" && strings.Contains(cf.Message, "缺口") {
				hasInterval = true
			}
		}
		must(hasInterval, "record-conflict：应报告候选对停数区间互斥的缺口冲突")

	case "within":
		must(r.Status == temp.StatusComplete, "within：状态应为 complete")
		seg := findSegment(r, "SEG-FLAT")
		must(seg != nil, "within：缺少线性中段段")
		if seg != nil {
			for _, c := range seg.Cells {
				must(c.Verdict == temp.VerdictWithin, fmt.Sprintf("within：%s色应全部对齐未超限，实际 %s（max diff %.4f gate %.3f）",
					c.ChannelName, c.Verdict, c.MaxDiff, c.Gate))
				must(c.MaxDiff <= c.Gate+1e-6, fmt.Sprintf("within：%s色最大反差差 %.4f 不应超过门限 %.3f", c.ChannelName, c.MaxDiff, c.Gate))
			}
		}
	}
	return fails
}

func findSegment(r *temp.Report, id string) *temp.SegmentReport {
	for i := range r.Segments {
		if r.Segments[i].ID == id {
			return &r.Segments[i]
		}
	}
	return nil
}

func findPoint(r *temp.Report, id string) *temp.ScenePointReport {
	for i := range r.ScenePoints {
		if r.ScenePoints[i].ID == id {
			return &r.ScenePoints[i]
		}
	}
	return nil
}

func containsAll(list []string, want ...string) bool {
	set := map[string]bool{}
	for _, v := range list {
		set[v] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}
