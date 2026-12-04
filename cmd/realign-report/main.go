// Command realign-report 运行内置确定性重扫工单，输出分离/校准/逆解的
// JSON 结果与中文计量报告；也可用 -wo 传入外部工单 JSON、-outdir 指定产物目录。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"local/density-wedge/internal/realign"
)

func main() {
	woPath := flag.String("wo", "", "外部工单 JSON 路径（缺省用内置演示工单）")
	outDir := flag.String("outdir", "reports", "报告与结果输出目录")
	flag.Parse()

	var wo realign.WorkOrder
	var truth realign.Truth
	if *woPath != "" {
		data, err := os.ReadFile(*woPath)
		if err != nil {
			fatal(err)
		}
		if err := json.Unmarshal(data, &wo); err != nil {
			fatal(err)
		}
	} else {
		wo, truth = realign.Sample()
	}

	res, err := realign.Solve(wo)
	if err != nil {
		if ce, ok := err.(*realign.ConflictError); ok {
			fmt.Println("== 冲突工单 ==")
			printWitness(ce.Witness)
			if err := writeConflict(*outDir, ce); err != nil {
				fatal(err)
			}
			os.Exit(2)
		}
		fatal(err)
	}

	printDiagnostics(wo, truth, res)
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatal(err)
	}
	if err := writeJSON(filepath.Join(*outDir, "realign-result.json"), res); err != nil {
		fatal(err)
	}
	md := realign.RenderMarkdown(wo, truth, res)
	if err := os.WriteFile(filepath.Join(*outDir, "realign-report.md"), []byte(md), 0o644); err != nil {
		fatal(err)
	}
	// 冲突演示单独跑一份，落盘证据组。
	cf := realign.ConflictWorkOrder()
	if _, err := realign.Solve(cf); err != nil {
		if ce, ok := err.(*realign.ConflictError); ok {
			if err := writeConflict(*outDir, ce); err != nil {
				fatal(err)
			}
			fmt.Println("\n冲突演示证据组已写入", filepath.Join(*outDir, "realign-conflict.json"))
		} else {
			fatal(err)
		}
	}
	fmt.Println("\n报告已写入", *outDir)
}

func printDiagnostics(wo realign.WorkOrder, truth realign.Truth, res *realign.Result) {
	fmt.Printf("工单 %s 精度半宽 %.4f 读数 %d（用 %d / 剔除 %d / 触底 %d / 触顶 %d）\n",
		res.OrderID, res.Precision, res.Counts.ReadingsTotal, res.Counts.ReadingsUsed,
		res.Counts.ReadingsRejected, res.Counts.ReadingsClipLow, res.Counts.ReadingsClipHigh)
	fmt.Printf("胶片格分类：resolved=%d wide=%d clip-only=%d unconstrained=%d\n",
		res.Counts.CellsResolved, res.Counts.CellsWide, res.Counts.CellsClipOnly, res.Counts.CellsUnconstrained)
	fmt.Printf("场景分类：%v\n", res.Counts.Scene)
	fmt.Printf("片基透过率：%v 可信格数 %v\n", res.Base, res.BaseTrusted)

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
	showCell := func(label string, x, y int) {
		fmt.Printf("\n[%s] 胶片(%d,%d)\n", label, x, y)
		for _, ch := range wo.Channels {
			c := cell(ch, x, y)
			if c == nil {
				fmt.Printf("  %s: 无结果\n", ch)
				continue
			}
			tt := ""
			if truth.T[ch] != nil {
				if tv, ok := truth.T[ch][realign.Cell{X: x, Y: y}.Key()]; ok {
					tt = fmt.Sprintf(" 真值T=%.5f", tv)
				}
			}
			fmt.Printf("  %s class=%-12s T∈[%.5f,%.5f] mid=%.5f half=%.5f trusted=%v%s 证据%d条\n",
				ch, c.Class, c.T.Lo, c.T.Hi, c.T.Mid, c.T.Width/2, c.Trusted, tt, len(c.Evidence))
		}
	}
	showCell("重合窄线", realign.FixtureLineX, 12)
	showCell("触底点", realign.FixtureBottomX, realign.FixtureBottomY)
	showCell("触顶点", realign.FixtureHighX, realign.FixtureHighY)
	showCell("复核孤岛", realign.FixtureRecheckX0, realign.FixtureRecheckY0)
	showCell("普通场景", 20, 15)
	showCell("片基", 3, 1)
	showCell("阶梯A", 5, 0)
	showCell("留验F", 23, 0)

	fmt.Println("\n关键列偏差（col 12 条纹）：")
	for _, ch := range wo.Channels {
		k := col(ch, 12)
		tv := truth.B[ch][12]
		fmt.Printf("  %s b∈[%.5f,%.5f] mid=%.5f 真值=%.5f 先验=%v\n", ch, k.Bias.Lo, k.Bias.Hi, k.Bias.Mid, tv, k.Prior)
	}

	fmt.Println("\n阶梯校准：")
	for _, s := range res.Steps {
		fmt.Printf("  %s stops=%+.1f holdout=%v 可信格=%d/%d usable=%v T=%v D=%v",
			s.Label, s.Stops, s.Holdout, s.TrustedCells, s.Cells, s.Usable, s.Transmission, s.Density)
		for ch, v := range s.Residual {
			fmt.Printf(" 残差[%s]=%+.5f停", ch, *v)
		}
		fmt.Println()
	}
	fmt.Println("\n曲线节点：")
	for ch, k := range res.Curves {
		fmt.Printf("  %s: ", ch)
		for _, n := range k {
			fmt.Printf("%s(%.2f停,D=%.4f) ", n.Label, n.Stops, n.Density)
		}
		fmt.Println()
	}

	fmt.Println("\n连通分量：")
	for _, c := range res.Components {
		fmt.Printf("  #%d cells=%d cols=%v roles=%v measured=%v%v recheckIsland=%v readings=%d\n",
			c.ID, len(c.Cells), c.Columns, c.Roles, c.HasMeasuredCol, c.MeasuredCols, c.IsRecheckIsland, c.ReadingCount)
	}
}

func printWitness(w realign.Witness) {
	fmt.Printf("通道 %s：%s\n", w.Channel, w.Message)
	for _, e := range w.Evidence {
		fmt.Printf("  - [%s] %s %s\n", e.Kind, e.ID, e.Detail)
	}
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func writeConflict(dir string, ce *realign.ConflictError) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "realign-conflict.json"), ce)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "错误：", err)
	os.Exit(1)
}
