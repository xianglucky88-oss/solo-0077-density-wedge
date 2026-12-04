// Command rosterplan selects the minimum ordered backup-step roster that
// survives the loss of any one physical block, using the same sampling and
// curve rules as the density-wedge workbench.
//
// Usage:
//
//	rosterplan -wo workorder.json -out report.json [-png positive.png]
//	rosterplan -demo both -dir /workspace/planner/out
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"local/density-wedge/internal/film"
)

func main() {
	woPath := flag.String("wo", "", "工单 JSON 路径（含 base64 scan）")
	outPath := flag.String("out", "", "标定/选择报告 JSON 输出路径")
	pngPath := flag.String("png", "", "选定名单直出正片 PNG 路径（默认与报告同名 -positive.png）")
	demo := flag.String("demo", "", "生成内置确定性工单：canonical / tight / both")
	dir := flag.String("dir", "planner/out", "demo 产物目录")
	flag.Parse()

	switch {
	case *demo != "":
		profiles := []string{*demo}
		if *demo == "both" {
			profiles = []string{"canonical", "tight"}
		} else if *demo != "canonical" && *demo != "tight" {
			fatalf("-demo 只接受 canonical、tight 或 both")
		}
		if err := os.MkdirAll(*dir, 0o755); err != nil {
			fatalf("创建输出目录：%v", err)
		}
		dataDir := filepath.Join(filepath.Dir(*dir), "data")
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			fatalf("创建数据目录：%v", err)
		}
		for _, prof := range profiles {
			wo, err := film.DemoWorkOrder(prof)
			if err != nil {
				fatalf("生成 demo 工单 %s：%v", prof, err)
			}
			woJSON, err := json.MarshalIndent(wo, "", "  ")
			if err != nil {
				fatalf("编码工单：%v", err)
			}
			woFile := filepath.Join(dataDir, "workorder-"+prof+".json")
			if err := os.WriteFile(woFile, append(woJSON, '\n'), 0o644); err != nil {
				fatalf("写工单：%v", err)
			}
			rep, err := film.PlanRoster(wo)
			if err != nil {
				fatalf("规划 %s：%v", prof, err)
			}
			repJSON, err := film.WriteReportJSON(rep)
			if err != nil {
				fatalf("编码报告：%v", err)
			}
			repFile := filepath.Join(*dir, "plan-"+prof+".json")
			if err := os.WriteFile(repFile, repJSON, 0o644); err != nil {
				fatalf("写报告：%v", err)
			}
			pngFile := ""
			if len(rep.PositivePNG) > 0 {
				pngFile = filepath.Join(*dir, "positive-"+prof+".png")
				if err := os.WriteFile(pngFile, rep.PositivePNG, 0o644); err != nil {
					fatalf("写正片：%v", err)
				}
			}
			printSummary(prof, rep, woFile, repFile, pngFile)
		}
	case *woPath != "":
		data, err := os.ReadFile(*woPath)
		if err != nil {
			fatalf("读工单：%v", err)
		}
		wo, err := film.LoadWorkOrder(data)
		if err != nil {
			fatalf("%v", err)
		}
		rep, err := film.PlanRoster(wo)
		if err != nil {
			fatalf("规划失败：%v", err)
		}
		reportBytes, err := film.WriteReportJSON(rep)
		if err != nil {
			fatalf("编码报告：%v", err)
		}
		out := *outPath
		if out == "" {
			out = strings.TrimSuffix(*woPath, filepath.Ext(*woPath)) + "-plan.json"
		}
		if err := os.WriteFile(out, reportBytes, 0o644); err != nil {
			fatalf("写报告：%v", err)
		}
		png := *pngPath
		if len(rep.PositivePNG) > 0 {
			if png == "" {
				png = strings.TrimSuffix(out, ".json") + "-positive.png"
			}
			if err := os.WriteFile(png, rep.PositivePNG, 0o644); err != nil {
				fatalf("写正片：%v", err)
			}
			fmt.Printf("正片已写出：%s（%d×%d，%d 位）\n", png, rep.PositiveWidth, rep.PositiveHeight, rep.PositiveBitDepth)
		}
		printSummary(wo.Name, rep, *woPath, out, png)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

func printSummary(profile string, rep *film.PlanReport, woFile, repFile, pngFile string) {
	fmt.Printf("================ 备拍阶稳健性规划：%s ================\n", profile)
	fmt.Printf("工单：%s\n报告：%s\n", woFile, repFile)
	if pngFile != "" {
		fmt.Printf("正片：%s\n", pngFile)
	}
	fmt.Printf("候选备阶（工单顺序）：%s\n", strings.Join(rep.CandidateIDsInOrder, ", "))
	fmt.Printf("已确认阶：%s\n", strings.Join(rep.ConfirmedIDs, ", "))
	fmt.Printf("穷举子集数：%d\n", rep.SubsetsEvaluated)
	if !rep.Feasible {
		fmt.Printf("结论：没有合格名单（即使纳入全部 %d 个候选备阶）。\n", len(rep.CandidateIDsInOrder))
		for _, sc := range rep.MaxRosterScenarios {
			if sc.OK {
				continue
			}
			label := "完好"
			if sc.Kind == "lost" {
				label = fmt.Sprintf("撤下 %s（%s）", sc.LostID, sc.LostRole)
			}
			fmt.Printf("  [失败情景] %s\n", label)
			if sc.CurveError != "" {
				fmt.Printf("    制尺失败：%s\n", sc.CurveError)
			}
			for _, f := range sc.Failures {
				fmt.Printf("    - %s @(%d,%d) 通道%s：%s\n", f.Name, f.X, f.Y, f.ChannelName, f.Reason)
			}
		}
		return
	}
	fmt.Printf("结论：最少新增备阶 %d 个：%s（按工单顺序 %s）\n",
		rep.MinBackupCount, strings.Join(rep.ChosenBackupIDs, "+"), strings.Join(rep.ChosenBackupByOrder, ", "))
	if len(rep.TiedMinBackupSets) > 1 {
		fmt.Printf("同数量并列名单（按工单顺序取第一个）：\n")
		for _, t := range rep.TiedMinBackupSets {
			fmt.Printf("  - %s\n", strings.Join(t, "+"))
		}
	}
	fmt.Printf("最终制尺名单（按工单顺序）：%s\n", strings.Join(rep.RosterIDs, ", "))
	for _, sc := range rep.ChosenScenarios {
		label := "未丢任何块"
		if sc.Kind == "lost" {
			label = fmt.Sprintf("只丢名单中一块：%s（%s）", sc.LostID, sc.LostRole)
		}
		if sc.OK {
			fmt.Printf("  [通过] %s：三通道单调标尺有效，%d 个保护像素×3 色全部在实测密度范围内且档差符合容差\n", label, len(sc.Checks)/3)
			continue
		}
		fmt.Printf("  [失败] %s", label)
		if sc.CurveError != "" {
			fmt.Printf("：%s", sc.CurveError)
		}
		fmt.Println()
		for _, f := range sc.Failures {
			fmt.Printf("    - %s @(%d,%d) 通道%s：%s\n", f.Name, f.X, f.Y, f.ChannelName, f.Reason)
		}
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
