# 胶片阶梯密度校正台

扫描室操作员导入一张线性彩色透扫及多块同片基的已知曝光阶梯区域，测量片基、拟合各通道密度与曝光关系，对负片执行逆解并标记外推和扫描饱和。

## 在 Linux 上启动

安装 Go 1.23 或以上版本和现代浏览器。运行使用 Go 标准库和嵌入式静态资源。

```sh
mkdir -p build && CGO_ENABLED=0 go build -o build/workbench ./cmd/workbench
./build/workbench -addr 127.0.0.1:8080
```

浏览器打开 `http://127.0.0.1:8080`；并行启动多个仓库时，为每个进程指定不同的 `-addr` 端口。页面会自动打开内置样例。

载入样例查看各通道密度曲线及留验阶的曝光残差。切换曝光图与证据图，下载选中图层或独立标定报告。

## 项目输入

JSON 的 `scan` 是 Base64 编码的 16 位彩色 PNG。`base` 为片基矩形，`steps` 含标签、记录曝光停数、采样矩形及是否留验，`crop` 为场景区域。`black`、`white` 是扫描黑白码值，`display_min`、`display_max` 为预览曝光范围。坐标原点在左上。

通过 `GET /api/density-wedge/sample` 获取内置项目 JSON。将同结构的 JSON 提交到 `POST /api/density-wedge` 可得到工作流结果或可读错误。服务默认仅监听本机。浏览器前端使用 HTML、CSS 和原生 JavaScript 模块。

## 运行检查

```sh
./build/workbench -check all
```

`-check` 也接受单个工作流名。检查通过生产 HTTP 入口，使用内置确定性数据。详细规则和工作流见 `PROJECT_SPEC.md`。独立测试套件留待后续维护。

## 多扫描竖条纹分离工作流（`realign`）

针对“扫描头固定竖向条纹 + 负片真实竖线 + 同负片整像素平移重扫”的工单，新增独立工作流，核心实现位于 `internal/realign`：

- 模型（逐通道、归一化线性读数）：`q = T(胶片格) + b(原扫描列)`，`T∈[0,1]`；同一组列偏差被片基、阶梯、场景和全部重扫共用。
- 每条读数带 ±误差区间；触上下限读数只加单侧约束；`rejected` 坏点不进约束图；工单给出的单列各色偏差范围作为 `b` 先验。
- 区间和约束改写为差分约束，Bellman-Ford 判定可满足性、抽取负环作为“无法共同满足的证据组”，并用 Z 锚点最短路求每个 `T`/`b` 的精确可行区间。
- 只有双侧证据确定且区间半宽 ≤ 工单 `precision` 的像素判为可信，以区间中点重做片基/阶梯密度校准（复用同一套密度—单调曲线—留验残差规则）与场景逆解；其余像素保留范围，标记 `wide/clip-only/unconstrained`，不得作为可信阶梯或场景读数。
- 冲突时返回 422 与证据组（读数 id + 实测列偏差 id + 界），服务端保留上一份成功校正，`GET /api/realign/last` 可取回。

HTTP 入口（与原校正台同进程）：

| 方法与路径 | 作用 |
| --- | --- |
| `GET /api/realign/sample` | 内置确定性工单（含条纹×窄线首张重合后分离、一处全触底、一组复核孤岛、6 个剔除坏点） |
| `POST /api/realign` | 提交 `WorkOrder` JSON（结构见 `internal/realign/model.go`），返回区间/校准/逐像素逆解/PNG 图层/Markdown 报告；冲突 422 |
| `GET /api/realign/last` | 上一份成功校正 |
| `GET /realign.html` | 多扫描分离台浏览器页面（载入样例、情景表格、图层、工单 JSON 提交、报告下载） |

检查名：`./build/workbench -check realign`（数值断言三个指定情景、校准/留验残差、场景覆盖与 HTTP 入口）和 `./build/workbench -check realign-conflict`（冲突证据组点名 `cf-r1/cf-r2`、422、last 保留）。二者已包含在 `-check all` 中；`go test ./...` 含 `internal/realign` 的单元测试。

命令行直接产出计量报告（内置工单或外部工单）：

```sh
go run ./cmd/realign-report -outdir reports
# 或：go run ./cmd/realign-report -wo /path/to/workorder.json -outdir reports
```

产物：`reports/realign-report.md`（中文报告，含真值对照）、`reports/realign-result.json`（完整结果与 PNG base64）、`reports/realign-conflict.json`（冲突证据组）。
