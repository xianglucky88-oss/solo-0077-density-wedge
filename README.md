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

## 双药温对比验收台（同一卷试片两种显影药温）

同一卷试片分两份、以两种药温显影，每份扫描各含片基与阶梯；第二份曝光记录相对第一份只差一个整份共用倍率，折算到停数即固定偏移 δ（约定 δ = 第一份停数 − 第二份停数，同一实际曝光；第二份读数换算到第一份刻度为 s₁ = s₂ + δ）。

打开 `http://127.0.0.1:8080/compare.html`（或首页右上角链接）使用对比验收台：选择内置验收工单后自动比对，页面展示全部完整配对支持的 δ 范围与对应控制斑、逐检查段逐颜色的反差判读与对齐分区、场景取样点在第一份刻度上的全部可行换算范围，以及带区域框的两份原片（尺外读数仍可按原片下载核对）。

HTTP 接口（请求体为 `temp.WorkOrder`，`scan` 为 Base64 的 16 位彩色 PNG）：

- `GET /api/temp-compare/sample`：歧义配对旗舰工单（两张污损标签共同候选同一实物斑 B-04）。
- `GET /api/temp-compare/cases`、`GET /api/temp-compare/case?name=pair|shoulder|partial|conflict|record-conflict|within`：六份确定性验收工单。
- `POST /api/temp-compare`：执行对比，返回配对、可行偏移范围、检查段逐色判读、场景换算与两份原片。
- `GET /api/temp-compare/acceptance`：在服务端跑全部验收断言，返回每份工单通过与否。

命令行详细验收（打印每个偏移范围、配对、斜率、窗口与取样换算）：

```sh
./build/workbench -accept
```

接入 `-check` 的新工作流：`temp-pair`（污损标签共对同一斑且一一不重复）、`temp-shoulder`（肩部段所有有效对齐均超限）、`temp-partial`（检查段只在部分对齐下超限）、`temp-conflict`（无完整配对，指出冲突并停止判读）、`temp-record-conflict`（候选偏移互斥变体）、`temp-within`（所有对齐均未超限对照）。领域逻辑在 `internal/temp`，纯函数回归测试见 `internal/temp/temp_test.go`（`go test ./...`）。

判读规则要点：控制斑只用于对齐、绝不进入阶梯拟合；每个第一份控制斑必须恰有一处对应，同一第二份实物斑在任一完整配对中至多使用一次。枚举全部一一完整配对，每条配对的候选允差区间取交集，合并重叠段得到“所有获得完整配对支持的偏移范围”。检查段圈在第一份记录刻度上；对每个颜色，在每个可行 δ 下把段映射到第二份标尺同一实际曝光区间，计算两份标尺的每停密度变化量（分段线性精确求斜率）与反差差绝对值：全部可行对齐都覆盖整段且差值恒严格超过该色门限才判“温差超限”；全部覆盖且均不超才判“未超限”；全覆盖但结论随 δ 翻转判“因对齐不同结论不同”；存在任一可行对齐使段落到尺外判“尺外”，并保留各 δ 分区。无完整配对时返回 `status=conflict`、`stopped=true` 与可定位的冲突记录，不产出温差判读。
