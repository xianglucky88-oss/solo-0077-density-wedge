# 胶片阶梯密度校正台产品规格

用已知曝光阶梯标定负片透扫结果的扫描人员使用本工作台。扫描室操作员导入一张线性彩色透扫及多块同片基的已知曝光阶梯区域，测量片基、拟合各通道密度与曝光关系，对负片执行逆解并标记外推和扫描饱和。

## 输入和产物

JSON 的 `scan` 是 Base64 编码的 16 位彩色 PNG。`base` 为片基矩形，`steps` 含标签、记录曝光停数、采样矩形及是否留验，`crop` 为场景区域。`black`、`white` 是扫描黑白码值，`display_min`、`display_max` 为预览曝光范围。坐标原点在左上。

载入样例查看各通道密度曲线及留验阶的曝光残差。切换曝光图与证据图，下载选中图层或独立标定报告。

## 计算规则

扫描值扣除黑位后转为透过率，以同片基为参照转换光学密度。逐通道仅用拟合阶建立单调曲线，留验阶单独测误差。逐像素反解曝光，记录可信、低密界外、高密界外和扫描触界。输出是诊断用预览与计量报告。

## 工作流

| 工作流 | 操作 | 成功表现 | 异常或反例 | 检查名 |
| --- | --- | --- | --- | --- |
| 采片基与曝光阶 | 输入同帧阶梯 | 各通道从片基归一化密度建立曝光标尺 | 阶梯排序与密度关系相悖时无法定标 | `curve` |
| 独立留验 | 查看留验阶曝光残差 | 留验不参与拟合且能单独报告停数误差 | 用全部阶拟合会掩盖留验偏差 | `holdout` |
| 逐像素报告逆解证据 | 切换证据图 | 触界、外推和可信像素分类与报告计数一致 | 触界或界外像素不会被计入可信 | `evidence` |
| 导出曝光预览 | 下载曝光图层 | 输出为目标裁切尺寸的 16 位 PNG | 位深或场景原点改变会影响交付图 | `export` |
| 拦截错误曝光标尺 | 提交反向或重叠条件的阶梯 | 给出校验错误，保留上一份已生成结果 | 逆解不能使用不满足条件的曲线 | `bad-curve` |

## 模块与边界

`cmd/workbench` 启动进程。`internal/webkit` 负责 HTTP 协议、请求大小限制和检查入口。`internal/product` 负责 JSON 输入、调用领域逻辑和输出。`web/js` 负责表单、图形或播放控件和导出交互。

- `internal/film/calibration.go` 提供 `calibrate`。
- `internal/film/confidence.go` 提供 `combined`。
- `internal/film/density.go` 提供 `densities`。
- `internal/film/fit.go` 提供 `fit`、`lookup`。
- `internal/film/images.go` 提供 `encode`。
- `internal/film/invert.go` 提供 `invert`。
- `internal/film/patch.go` 提供 `patch`。
- `internal/film/pixel.go` 提供 `asImage`、`evaluate`。
- `internal/film/validate.go` 提供 `validate`。

## 验证

`./build/workbench -check all` 通过同一服务路由执行上述样例和失败分支。项目使用确定性合成数据，不需要账户、数据库或远程服务。独立测试套件留待后续维护。

## 扩展工作流：多扫描列偏差分离（`realign`）

同一负片在同一灯档下平移若干整像素重扫：扫描头列方向有固定加性竖条纹偏差 `b_c[col]`，负片上另有随胶片格走的真实透过率 `T_c[x,y]∈[0,1]`。工单提供每次扫描的扫描列↔胶片格坐标对应、黑白码值、每条读数误差、剔除坏点，以及扫描头若干列各色单独测得的偏差范围。

计算规则（`internal/realign`）：

1. 按扫描黑白点把码值归一化为线性读数 `q`，逐通道建立 `q = T + b` 的区间约束；正常读数双侧，触下限/上限只加单侧约束（分别为 `T+b≤0+e`、`T+b≥1-e`），`rejected` 读数不参与。
2. 实测列偏差范围作为 `b` 的区间先验；片基、阶梯、场景、复核共用同一组列偏差。把 `B=-b` 后全部约束化为差分约束，Bellman-Ford 判定可行性并抽取负环；负环上的来源（读数、偏差列、[0,1] 界）即一组无法共同满足的扫描证据。
3. 可行时以 Z=0 锚点最短路给出每个 `T`、`b` 的精确可行区间。胶片格在某通道为双侧证据、非纯触限且区间半宽 ≤ 工单 `precision` 才判可信，用区间中点重做片基归一化、阶梯密度与单调曲线拟合、留验残差和场景逆解；其余像素保留范围并标记 `wide/clip-only/unconstrained`，不得作为可信阶梯或场景读数。
4. 冲突时 `POST /api/realign` 返回 422 与证据组，服务端存储不被覆盖，`GET /api/realign/last` 保留上一份成功校正。

内置确定性工单 `realign.Sample()` 明确植入：col12 条纹在首张 S0 与胶片 x=12 的窄线重合、S1/S2 平移后分开（中点恢复真值到 1e-4 量级）；胶片格 (2,12) 三通道三次扫描只剩触底读数（clip-only 单侧范围）；(34,21) 全触顶；x50..53/y24..27 复核组两遍重叠、使用列 58..62，与任何实测偏差列（≤42）及主扫描列（≤43）不相连，构成每通道一个复核孤岛，全部复核格半宽 >0.4 不可信；另有 6 个剔除坏点。`realign.ConflictWorkOrder()` 构造 cf-r1/cf-r2 与两个实测列先验互斥的负环。

| 检查名 | 验证内容 |
| --- | --- |
| `realign` | 三情景数值断言、col12 偏差恢复、5 节点曲线与留验残差 <0.05 停、场景分类全覆盖、PNG 尺寸、HTTP 样例/求解/报告 |
| `realign-conflict` | 冲突 422 且证据组含 `cf-r1`/`cf-r2`/`dev:R:10`/`dev:R:20`、`retained_last_good=true`、`/last` 仍为上一份成功工单、无效工单 400 |

产物命令：`go run ./cmd/realign-report [-wo 工单.json] [-outdir reports]`，写出 `realign-report.md`、`realign-result.json`、`realign-conflict.json`。浏览器页面为 `/realign.html`（`web/js/realign.js`、`web/css/realign.css`）。
