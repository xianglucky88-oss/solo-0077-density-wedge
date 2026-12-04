package product

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"

	"local/density-wedge/internal/film"
	"local/density-wedge/web"
)

// standaloneGradingHTML 把调色件数据与查看器（CSS+JS）内联为单个 HTML，
// 使调色同事无需运行工作台、无需原扫描/工单/阶梯图，双击即可独立重开。
// 数据包以 Base64 内嵌，杜绝 </script> 与 Unicode 行分隔符的转义问题。
func standaloneGradingHTML(pkg film.GradingPackage) ([]byte, error) {
	css, err := web.Assets.ReadFile("css/grading.css")
	if err != nil {
		return nil, fmt.Errorf("读取调色件样式：%w", err)
	}
	js, err := web.Assets.ReadFile("js/grading.js")
	if err != nil {
		return nil, fmt.Errorf("读取调色件查看器：%w", err)
	}
	pkgJSON, err := json.Marshal(pkg)
	if err != nil {
		return nil, err
	}
	pkgB64 := base64.StdEncoding.EncodeToString(pkgJSON)

	const page = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>胶片负片反求 · 调色件</title>
<style>
%s
</style>
</head>
<body class="grading-standalone">
<div id="grading-root"></div>
<script>window.__GRADING_PACKAGE_B64__ = "%s";</script>
<script>
%s
</script>
<script>window.Grading.bootStandalone();</script>
</body>
</html>
`
	out := fmt.Sprintf(page, css, pkgB64, js)
	return []byte(out), nil
}

func gradingContentDisposition() string {
	return fmt.Sprintf(`attachment; filename="grading-package.html"; filename*=UTF-8''%s`,
		url.PathEscape(film.GradingArtifactName))
}
