package realign

import (
	"fmt"
	"math"
	"sort"
)

const eps = 1e-9

// Validate 检查工单结构与坐标引用。
func Validate(wo WorkOrder) error {
	if wo.ID == "" {
		return &InvalidError{Msg: "缺少工单 id"}
	}
	if wo.Precision <= 0 || wo.Precision > 1 {
		return &InvalidError{Msg: "precision 必须在 (0,1] 之间"}
	}
	if len(wo.Channels) == 0 {
		return &InvalidError{Msg: "至少一个通道"}
	}
	chSet := map[string]bool{}
	for _, ch := range wo.Channels {
		if ch != "R" && ch != "G" && ch != "B" {
			return &InvalidError{Msg: fmt.Sprintf("未知通道 %q（只支持 R/G/B）", ch)}
		}
		if chSet[ch] {
			return &InvalidError{Msg: "通道重复：" + ch}
		}
		chSet[ch] = true
	}
	scans := map[string]Scan{}
	for _, s := range wo.Scans {
		if s.ID == "" {
			return &InvalidError{Msg: "存在无 id 的扫描"}
		}
		if _, dup := scans[s.ID]; dup {
			return &InvalidError{Msg: "扫描 id 重复：" + s.ID}
		}
		if s.White <= s.Black || s.White-s.Black < 256 {
			return &InvalidError{Msg: fmt.Sprintf("扫描 %s 黑白码值无效", s.ID)}
		}
		if s.Width <= 0 {
			return &InvalidError{Msg: fmt.Sprintf("扫描 %s 宽度无效", s.ID)}
		}
		scans[s.ID] = s
	}
	if len(scans) == 0 {
		return &InvalidError{Msg: "至少一次扫描"}
	}
	seenReading := map[string]bool{}
	for _, r := range wo.Readings {
		if r.ID == "" {
			return &InvalidError{Msg: "存在无 id 的读数"}
		}
		if seenReading[r.ID] {
			return &InvalidError{Msg: "读数 id 重复：" + r.ID}
		}
		seenReading[r.ID] = true
		s, ok := scans[r.Scan]
		if !ok {
			return &InvalidError{Msg: fmt.Sprintf("读数 %s 引用未知扫描 %q", r.ID, r.Scan)}
		}
		if !chSet[r.Channel] {
			return &InvalidError{Msg: fmt.Sprintf("读数 %s 的通道 %q 不在工单通道内", r.ID, r.Channel)}
		}
		if r.ScanCol < 0 || r.ScanCol >= s.Width {
			return &InvalidError{Msg: fmt.Sprintf("读数 %s 扫描列 %d 超出扫描宽度 %d", r.ID, r.ScanCol, s.Width)}
		}
		if r.Error < 0 || r.Error > 1 {
			return &InvalidError{Msg: fmt.Sprintf("读数 %s 误差无效", r.ID)}
		}
		switch r.Status {
		case StatusOK, StatusLow, StatusHigh, StatusRejected:
		default:
			return &InvalidError{Msg: fmt.Sprintf("读数 %s 状态 %q 未知", r.ID, r.Status)}
		}
	}
	for _, d := range wo.ColumnDev {
		if !chSet[d.Channel] {
			return &InvalidError{Msg: fmt.Sprintf("列偏差通道 %q 不在工单通道内", d.Channel)}
		}
		if d.Low > d.High || d.Low < -1 || d.High > 2 {
			return &InvalidError{Msg: fmt.Sprintf("列 %d 通道 %s 偏差范围无效", d.Column, d.Channel)}
		}
	}
	if wo.Scene.Width <= 0 || wo.Scene.Height <= 0 {
		return &InvalidError{Msg: "场景裁切矩形无效"}
	}
	return nil
}

type graphEdge struct {
	u, v int
	w    float64
	tag  EvidenceRef
}

type channelSolution struct {
	ch        string
	tRange    map[cellKey]Interval
	tClass    map[cellKey]string
	tEvidence map[cellKey][]string
	tClipOnly map[cellKey]bool
	bRange    map[int]Interval
	bPrior    map[int]Interval
	bMeasured map[int]bool
	used      []Reading
}

// solveChannel 对单个通道建立差分约束图并求所有 T、b 的精确可行区间。
func solveChannel(wo WorkOrder, ch string) (*channelSolution, error) {
	sol := &channelSolution{
		ch:        ch,
		tRange:    map[cellKey]Interval{},
		tClass:    map[cellKey]string{},
		tEvidence: map[cellKey][]string{},
		tClipOnly: map[cellKey]bool{},
		bRange:    map[int]Interval{},
		bPrior:    map[int]Interval{},
		bMeasured: map[int]bool{},
	}
	scanByID := map[string]Scan{}
	for _, s := range wo.Scans {
		scanByID[s.ID] = s
	}

	// 节点：Z=0 锚点；T:<cell> 真实透过率；B:<col> = -b 列偏差取负。
	nodeID := map[string]int{"Z": 0}
	nodes := []string{"Z"}
	addNode := func(name string) int {
		if id, ok := nodeID[name]; ok {
			return id
		}
		id := len(nodes)
		nodeID[name] = id
		nodes = append(nodes, name)
		return id
	}
	tNode := func(k cellKey) int { return addNode(fmt.Sprintf("T:%d,%d", k.X, k.Y)) }
	bNode := func(col int) int { return addNode(fmt.Sprintf("B:%d", col)) }

	var edges []graphEdge
	addEdge := func(u, v int, w float64, tag EvidenceRef) {
		edges = append(edges, graphEdge{u: u, v: v, w: w, tag: tag})
	}

	// 先收集本通道所有未剔除读数涉及的胶片格与列，并判定是否全部为触限读数。
	var used []Reading
	allClip := map[cellKey]bool{}
	for _, r := range wo.Readings {
		if r.Channel != ch || r.Status == StatusRejected {
			continue
		}
		used = append(used, r)
		k := r.Film.key()
		sol.tEvidence[k] = append(sol.tEvidence[k], r.ID)
		if r.Status == StatusOK {
			allClip[k] = false
		} else if _, seen := allClip[k]; !seen {
			allClip[k] = true
		}
	}
	sol.used = used
	sol.tClipOnly = allClip
	for k := range sol.tEvidence {
		tn := tNode(k)
		addEdge(nodeID["Z"], tn, 1, EvidenceRef{Kind: "bound", ID: "T[0,1]:" + cellName(k), Detail: "真实透过率上界 1"})
		addEdge(tn, nodeID["Z"], 0, EvidenceRef{Kind: "bound", ID: "T[0,1]:" + cellName(k), Detail: "真实透过率下界 0"})
	}

	// 列偏差实测范围先验：b∈[lo,hi] ⇒ B=-b∈[-hi,-lo]。
	for _, d := range wo.ColumnDev {
		if d.Channel != ch {
			continue
		}
		bn := bNode(d.Column)
		prior := makeInterval(d.Low, d.High)
		sol.bPrior[d.Column] = prior
		sol.bMeasured[d.Column] = true
		// B ≤ -lo：Z→B 权 -lo
		addEdge(nodeID["Z"], bn, -d.Low, EvidenceRef{Kind: "deviation", ID: fmt.Sprintf("dev:%s:%d", ch, d.Column), Detail: fmt.Sprintf("列 %d %s 实测偏差 [%+.4f,%+.4f]", d.Column, ch, d.Low, d.High)})
		// B ≥ -hi：B→Z 权 hi
		addEdge(bn, nodeID["Z"], d.High, EvidenceRef{Kind: "deviation", ID: fmt.Sprintf("dev:%s:%d", ch, d.Column), Detail: fmt.Sprintf("列 %d %s 实测偏差 [%+.4f,%+.4f]", d.Column, ch, d.Low, d.High)})
	}

	// 读数约束：归一化 q 与误差半宽 e。
	for _, r := range used {
		s := scanByID[r.Scan]
		q := r.Normalized(s)
		e := r.Error
		tn := tNode(r.Film.key())
		bn := bNode(r.ScanCol)
		ref := EvidenceRef{Kind: "reading", ID: r.ID, Detail: readingDetail(r, q)}
		switch r.Status {
		case StatusOK:
			L, U := q-e, q+e
			// T - B ≤ U：B→T 权 U
			addEdge(bn, tn, U, ref)
			// T - B ≥ L ⇔ B - T ≤ -L：T→B 权 -L
			addEdge(tn, bn, -L, ref)
		case StatusLow:
			// 触底只约束 latent q*=T+b ≤ 0+e（限值按归一化 0）。
			limit := 0.0
			addEdge(bn, tn, limit+e, ref)
		case StatusHigh:
			// 触顶只约束 T+b ≥ 1-e。
			limit := 1.0
			addEdge(tn, bn, -(limit - e), ref)
		}
	}

	// 可满足性 + 负环证据抽取。
	if cyc, ok := negativeCycle(len(nodes), edges); ok {
		return nil, &ConflictError{
			OrderID: wo.ID,
			Witness: extractWitness(ch, edges, cyc),
		}
	}

	// 可行时，用 Z 锚点最短路求各变量精确投影区间。
	fromZ := shortestFrom(len(nodes), edges, nodeID["Z"])
	rev := make([]graphEdge, 0, len(edges))
	for _, e := range edges {
		rev = append(rev, graphEdge{u: e.v, v: e.u, w: e.w, tag: e.tag})
	}
	toZ := shortestFrom(len(nodes), rev, nodeID["Z"]) // rev 中 Z→v = 原图 v→Z

	for name, id := range nodeID {
		if name == "Z" {
			continue
		}
		if len(name) > 2 && name[0] == 'T' {
			k := parseTName(name)
			hi := fromZ[id]
			lo := math.Inf(1)
			if math.IsInf(toZ[id], 0) == false {
				lo = -toZ[id]
			}
			iv := makeInterval(lo, hi)
			// 定义域 [0,1] 收口（图中已有界，这里消除数值余量）。
			iv.Lo = math.Max(0, iv.Lo)
			iv.Hi = math.Min(1, iv.Hi)
			if iv.Hi < iv.Lo {
				iv = makeInterval(iv.Lo, iv.Lo)
			}
			iv.Mid = (iv.Lo + iv.Hi) / 2
			iv.Width = iv.Hi - iv.Lo
			sol.tRange[k] = iv
			sol.tClass[k] = classify(iv, sol.tClipOnly[k], wo.Precision)
		} else if len(name) > 1 && name[0] == 'B' {
			col := parseBName(name)
			hiB := fromZ[id] // B 的上界
			loB := math.Inf(-1)
			if !math.IsInf(toZ[id], 0) {
				loB = -toZ[id] // B 的下界
			}
			// b = -B。
			bLo, bHi := -hiB, -loB
			if math.IsInf(bLo, 0) || math.IsInf(bHi, 0) {
				sol.bRange[col] = Interval{Lo: math.NaN(), Hi: math.NaN(), Mid: math.NaN(), Width: math.Inf(1)}
			} else {
				sol.bRange[col] = makeInterval(bLo, bHi)
			}
		}
	}
	return sol, nil
}

func classify(iv Interval, clipOnly bool, precision float64) string {
	if clipOnly {
		return "clip-only"
	}
	if math.IsNaN(iv.Mid) || math.IsInf(iv.Width, 0) {
		return "unconstrained"
	}
	if iv.Width/2 <= precision+1e-12 {
		return "resolved"
	}
	return "wide"
}

func cellName(k cellKey) string { return fmt.Sprintf("(%d,%d)", k.X, k.Y) }

func parseTName(name string) cellKey {
	var x, y int
	fmt.Sscanf(name, "T:%d,%d", &x, &y)
	return cellKey{X: x, Y: y}
}
func parseBName(name string) int {
	var col int
	fmt.Sscanf(name, "B:%d", &col)
	return col
}

func readingDetail(r Reading, q float64) string {
	return fmt.Sprintf("扫描 %s 列 %d→胶片(%d,%d) %s 归一化 %.4f±%.4f %s",
		r.Scan, r.ScanCol, r.Film.X, r.Film.Y, r.Channel, q, r.Error, statusText(r.Status))
}

func statusText(s string) string {
	switch s {
	case StatusOK:
		return "正常"
	case StatusLow:
		return "触底(下限)"
	case StatusHigh:
		return "触顶(上限)"
	case StatusRejected:
		return "已剔除"
	}
	return s
}

// negativeCycle 用全 0 初值的 Bellman-Ford（等价超级源）检测负环，
// 并通过前驱链抽取环上的边下标。
func negativeCycle(n int, edges []graphEdge) ([]int, bool) {
	dist := make([]float64, n)
	pred := make([]int, n)
	predEdge := make([]int, n)
	for i := range pred {
		pred[i] = -1
		predEdge[i] = -1
	}
	for iter := 0; iter < n; iter++ {
		updated := false
		for ei, e := range edges {
			nd := dist[e.u] + e.w
			if nd < dist[e.v]-1e-11 {
				dist[e.v] = nd
				pred[e.v] = e.u
				predEdge[e.v] = ei
				updated = true
			}
		}
		if !updated {
			return nil, false
		}
	}
	cand := -1
	for ei, e := range edges {
		if dist[e.u]+e.w < dist[e.v]-1e-11 {
			cand = e.v
			_ = ei
			break
		}
	}
	if cand == -1 {
		return nil, false
	}
	v := cand
	for i := 0; i < n; i++ {
		if pred[v] < 0 {
			return nil, false
		}
		v = pred[v]
	}
	cycle := []int{}
	cur := v
	for {
		pe := predEdge[cur]
		if pe < 0 {
			return nil, false
		}
		cycle = append(cycle, pe)
		cur = pred[cur]
		if cur == v {
			break
		}
		if len(cycle) > n+2 {
			return nil, false
		}
	}
	return cycle, true
}

func extractWitness(ch string, edges []graphEdge, cycle []int) Witness {
	w := Witness{Channel: ch, Message: fmt.Sprintf("通道 %s 的 %d 条约束构成负环", ch, len(cycle))}
	seen := map[string]bool{}
	ids := []string{}
	for _, ei := range cycle {
		tag := edges[ei].tag
		ids = append(ids, tag.ID)
		if tag.ID != "" && !seen[tag.ID] {
			seen[tag.ID] = true
			w.Evidence = append(w.Evidence, tag)
		}
	}
	w.CycleIDs = ids
	// 按证据类型排序，读数在前。
	sort.SliceStable(w.Evidence, func(i, j int) bool {
		order := map[string]int{"reading": 0, "deviation": 1, "bound": 2}
		return order[w.Evidence[i].Kind] < order[w.Evidence[j].Kind]
	})
	return w
}

// shortestFrom 在带权图上从 src 运行 Bellman-Ford，返回最短距离；
// 不可达为 +Inf。调用前须已确认无负环。
func shortestFrom(n int, edges []graphEdge, src int) []float64 {
	inf := math.Inf(1)
	dist := make([]float64, n)
	for i := range dist {
		dist[i] = inf
	}
	dist[src] = 0
	for iter := 0; iter < n-1; iter++ {
		updated := false
		for _, e := range edges {
			if math.IsInf(dist[e.u], 1) {
				continue
			}
			nd := dist[e.u] + e.w
			if nd < dist[e.v]-eps {
				dist[e.v] = nd
				updated = true
			}
		}
		if !updated {
			break
		}
	}
	return dist
}

// components 在建图层面（胶片格—扫描列—读数）求连通分量，
// 用于识别与任何实测偏差列都不相连的原片复核组。
func evidenceComponents(wo WorkOrder) []ComponentReport {
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] == "" {
			parent[x] = x
		}
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	measured := map[string]map[int]bool{} // channel -> cols
	for _, d := range wo.ColumnDev {
		if measured[d.Channel] == nil {
			measured[d.Channel] = map[int]bool{}
		}
		measured[d.Channel][d.Column] = true
	}
	cellNode := func(r Reading) string { return fmt.Sprintf("cell:%s:%d,%d", r.Channel, r.Film.X, r.Film.Y) }
	colNode := func(r Reading) string { return fmt.Sprintf("col:%s:%d", r.Channel, r.ScanCol) }

	var used []Reading
	for _, r := range wo.Readings {
		if r.Status == StatusRejected {
			continue
		}
		used = append(used, r)
		union(cellNode(r), colNode(r))
	}

	groups := map[string][]Reading{}
	for _, r := range used {
		root := find(cellNode(r))
		groups[root] = append(groups[root], r)
	}

	out := []ComponentReport{}
	for _, rs := range groups {
		cr := ComponentReport{ReadingCount: len(rs)}
		cells := map[Cell]bool{}
		cols := map[int]bool{}
		roles := map[string]bool{}
		mCols := map[int]bool{}
		for _, r := range rs {
			cells[r.Film] = true
			cols[r.ScanCol] = true
			roles[r.Role] = true
			if measured[r.Channel] != nil && measured[r.Channel][r.ScanCol] {
				mCols[r.ScanCol] = true
			}
		}
		for cell := range cells {
			cr.Cells = append(cr.Cells, cell)
		}
		for col := range cols {
			cr.Columns = append(cr.Columns, col)
		}
		for role := range roles {
			cr.Roles = append(cr.Roles, role)
		}
		for col := range mCols {
			cr.MeasuredCols = append(cr.MeasuredCols, col)
		}
		sort.Slice(cr.Cells, func(i, j int) bool {
			if cr.Cells[i].X != cr.Cells[j].X {
				return cr.Cells[i].X < cr.Cells[j].X
			}
			return cr.Cells[i].Y < cr.Cells[j].Y
		})
		sort.Ints(cr.Columns)
		sort.Strings(cr.Roles)
		sort.Ints(cr.MeasuredCols)
		cr.HasMeasuredCol = len(cr.MeasuredCols) > 0
		cr.IsRecheckIsland = len(cr.Roles) == 1 && cr.Roles[0] == RoleRecheck && !cr.HasMeasuredCol
		out = append(out, cr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReadingCount > out[j].ReadingCount })
	for i := range out {
		out[i].ID = i + 1
	}
	return out
}
