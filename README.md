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

## 区间标签共同标尺收货测量

部分曝光表档位只记录可能区间（`steps[].range = [lo, hi]`，`lo==hi` 表示确定值）。`internal/scale` 实现三通道共用同一物理曝光档的区间标尺求解：

1. 仅用拟合阶枚举三通道共同的有序排列，相邻阶须同时满足工单的最小曝光间隔（停）与同方向最小密度间隔；
2. 每个排列在标签区间多面体上建立逐段线性标尺（不把留出阶设为定标点）；
3. 用留出阶淘汰：每个留出阶须存在同一个落在其标称区间内的曝光值，使三通道反求分别落在 `order.holdout_tol` 内；
4. 对全部通过验证的解释求场景每通道上下界；界宽超过 `order.bound_width_cap` 只展示为“未证实”，`scan-black/scan-white`（触底/触顶）与 `outside-low/outside-high`（尺外）状态分别保留；
5. 矛盾时输出满足“去掉任一记录后不再矛盾”的最小阶记录组（MUS），并标明是拟合阶已经矛盾（`fit-contradiction`）还是没有标尺能通过留出（`holdout-contradiction`）。

运行两次收货测量与分支断言，生成 JSON/Markdown 报告：

```sh
CGO_ENABLED=0 go build -o build/commission ./cmd/commission
./build/commission -out out
# 或纳入工作台检查：
./build/workbench -check commission
```

内置四次确定性测量：主工单（全状态覆盖）、收货测量一（三通道各自标签可拟合但共同标签无解，MUS 为互换的 `B,C`，拟合阶矛盾）、收货测量二（留出前 S_range 宽 1.20 停 > 上限 0.60 判未证实，留出后收窄到 0.46 停并转已证实）、留出矛盾分支（MUS `A,B,H1,H2`，留出阶段矛盾，两个留出阶单独均可通过）。

对真实实测密度表，可导出同结构示例并提交任意工单 JSON：

```sh
./build/commission -dump-example examples/commission-measurement.json
./build/commission -in examples/commission-measurement.json -out out/custom
```
