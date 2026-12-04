# 调色件验收脚本（补充验证，不参与 Go 构建）

项目自带的生产入口检查是 `./build/workbench -check all`（含 `grading`）。
本目录是题目验收场景的独立自动化补充：

- `core-check.cjs`：用 Node 直接加载 `../web/js/grading.js` 的 UMD 核心，
  对 `POST /api/density-wedge/grading` 产出的 `pkg.json` 做 17 组断言
  （四类证据标记、码值、显示压白、调暗恢复蓝色层次、子区缺数据计数）。
  运行前先启动服务并下载包：

  ```sh
  ./../build/workbench -addr 127.0.0.1:8090 &
  curl -s http://127.0.0.1:8090/api/density-wedge/acceptance -o /tmp/acceptance.json
  curl -s -X POST http://127.0.0.1:8090/api/density-wedge/grading \
    -H 'Content-Type: application/json' --data-binary @/tmp/acceptance.json \
    -o /tmp/grading-live/pkg.json
  node core-check.cjs   # 脚本内路径默认指向 /tmp/grading-live/pkg.json
  ```

- `browser-acceptance.cjs`：Playwright + Chromium 端到端走查三条路径：
  A. 服务端下载的单文件 `胶片调色件.html` 经 `file://` 独立重开（含 reload）；
  B. 工作台页载入「验收场景」→ 按钮下载 HTML → 头部「打开调色件」重开 JSON 包
     → 再用查看器打开下载的 HTML → 返回校正台；
  C. 工作台 `/grading.html` 独立查看页打开 JSON 包。
  覆盖 48 项断言：非零原点裁区、红扫描触底、蓝仅显示压白且 EV=-2 恢复
  `124…219` 八级层次、相邻绿扫描触顶、尺上/尺下、查询码不变、状态保持、
  子区超裁区标 348 缺数据、汇总表、视图显隐与恢复原设置逐像素白档。

本机无 root 且 Chromium 缺少系统库时，`fetch-chrome-libs.py` /
`fetch-missing-libs.py` 从 Debian bookworm 镜像下载 `.deb` 并解包到
`/tmp/chrome-libs`，随后以 `LD_LIBRARY_PATH=$(find /tmp/chrome-libs -name '*.so*' -printf '%h\n' | sort -u | tr '\n' ':')`
运行浏览器脚本。常规环境只需 `npm install playwright && npx playwright install chromium`
并按 Playwright 提示安装系统依赖。
