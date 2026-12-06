package product

import (
	"fmt"

	"local/density-wedge/internal/temp"
	"local/density-wedge/internal/webkit"
)

// tempChecks 把双药温对比的六份验收工单接入生产 HTTP 检查入口，
// 与既有五个工作流一样通过 httptest 路由执行。
func tempChecks() map[string]webkit.Check {
	names := []string{"temp-pair", "temp-shoulder", "temp-partial", "temp-conflict", "temp-record-conflict", "temp-within"}
	out := make(map[string]webkit.Check, len(names))
	for _, checkName := range names {
		caseName := checkName[len("temp-"):]
		name := caseName
		out[checkName] = func(p webkit.Probe) error {
			wo, ok := temp.Cases()[name]
			if !ok {
				return fmt.Errorf("缺少验收工单 %s", name)
			}
			var rep temp.Report
			if e := p.Call("POST", tempEndpoint, wo, &rep, 200); e != nil {
				return e
			}
			fails := AssertScenario(name, &rep)
			if len(fails) > 0 {
				return fmt.Errorf("%s 验收断言失败：\n  - %s", name, joinFails(fails))
			}
			return nil
		}
	}
	return out
}

func joinFails(fails []string) string {
	out := ""
	for i, f := range fails {
		if i > 0 {
			out += "\n  - "
		}
		out += f
	}
	return out
}
