// Command commission runs the interval-label common-scale acceptance
// measurements and writes a JSON + Markdown report. With -in commission.json
// it instead analyzes one arbitrary commission document (same schema as the
// scale.Commission JSON tags) and writes a single-result report.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"local/density-wedge/internal/scale"
)

func main() {
	out := flag.String("out", "out", "report output directory")
	in := flag.String("in", "", "optional commission JSON file to analyze instead of the built-in acceptance measurements")
	dump := flag.String("dump-example", "", "write the 收货二 commission as JSON to this path and exit")
	flag.Parse()

	if *dump != "" {
		writeExample(*dump)
		return
	}
	if *in != "" {
		runFile(*in, *out)
		return
	}
	runAcceptance(*out)
}

func writeExample(path string) {
	c := scale.AcceptHoldoutRange()
	round6 := func(v float64) float64 { return float64(int64(v*1e6+0.5)) / 1e6 }
	for i := range c.Steps {
		for ch := 0; ch < 3; ch++ {
			c.Steps[i].Density[ch] = round6(c.Steps[i].Density[ch])
		}
	}
	for i := range c.Scene {
		for ch := 0; ch < 3; ch++ {
			c.Scene[i].Density[ch] = round6(c.Scene[i].Density[ch])
		}
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写示例失败：", err)
		os.Exit(2)
	}
	fmt.Println("示例工单已写入：", path)
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}

func runAcceptance(outDir string) {
	rep, err := scale.Acceptance()
	if rep != nil {
		jsonPath, mdPath, werr := scale.WriteReport(outDir, rep)
		if werr != nil {
			fmt.Fprintln(os.Stderr, "写报告失败：", werr)
			os.Exit(2)
		}
		fmt.Println("报告：", jsonPath)
		fmt.Println("报告：", mdPath)
		for _, ck := range rep.Checks {
			mark := "通过"
			if !ck.OK {
				mark = "失败"
			}
			fmt.Printf("[%s] %s — %s\n", mark, ck.Name, ck.Detail)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "收货测量未通过：", err)
		os.Exit(1)
	}
	fmt.Println("两次收货测量及全部分支断言通过")
}

func runFile(inPath, outDir string) {
	raw, err := os.ReadFile(inPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取输入失败：", err)
		os.Exit(2)
	}
	var c scale.Commission
	if err := json.Unmarshal(raw, &c); err != nil {
		fmt.Fprintln(os.Stderr, "解析 commission JSON 失败：", err)
		os.Exit(2)
	}
	r := scale.Analyze(c)
	jsonPath, mdPath, err := scale.WriteResult(outDir, r)
	if err != nil {
		fmt.Fprintln(os.Stderr, "写报告失败：", err)
		os.Exit(2)
	}
	fmt.Println("判定：", r.Stage, "—", r.Reason)
	fmt.Println("报告：", jsonPath)
	fmt.Println("报告：", mdPath)
	if r.Stage == scale.StageFit || r.Stage == scale.StageHoldout {
		os.Exit(1)
	}
}
