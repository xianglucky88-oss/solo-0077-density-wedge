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

## 双药温对比工作流（同卷两温显影）

同一卷试片分两份、以两种药温显影；每份扫描各有片基与阶梯。第二份曝光记录与第一份只差一个整份共用倍率，折算到停数为固定偏移 δ（约定 δ = 第一份记录停数 − 第二份记录停数，同一实际曝光；s₁ = s₂ + δ）。

| 环节 | 规则 | 成功表现 | 异常或反例 | 检查名 |
| --- | --- | --- | --- | --- |
| 控制斑一一配对 | 工单给出每个第一份控制斑允许的第二份斑号与每候选对停数允差；枚举覆盖全部第一份斑的单射配对，同一实物斑不得重复充当证据；每对隐含偏移为两斑经各自阶梯反求停数之差（三通道中位），候选区间为 δ∈[d−τ,d+τ] | 报告所有完整配对交集合并出的全部 δ 范围及每段支持配对与斑对；两张污损标签可共同候选同一斑，但该斑在配对中只出现一次 | 候选图 Hall 违例或所有配对区间交集为空：列出冲突记录（缺失候选、共用斑、互斥区间缺口），`status=conflict` 并停止温差判读 | `temp-pair`、`temp-conflict`、`temp-record-conflict` |
| 检查段逐色反差判读 | 工单在第一份记录上圈出非零宽度段 [lo,hi]；对每色用各自仅含阶梯阶的拟合曲线求段内每停密度变化；对齐 δ 下第二份取 [lo−δ,hi−δ]；反差差为两斜率差绝对值，门限按色 | 全部可行 δ 覆盖整段且差值恒 `>门限` → `exceed`；全部覆盖且恒 `≤门限` → `within`；全覆盖但随 δ 翻转 → `alignment-dependent`；任一可行 δ 使端点越出第二份标尺停数跨度 → `out-of-ruler`，并给出 δ 分区窗 | 把控制斑当拟合阶、允许实物斑重复计数、只抽样不做精确分区都会使结论不可复核 | `temp-shoulder`、`temp-partial`、`temp-within` |
| 场景取样点核对 | 两图取样矩形分别经各自标尺反求；第一份直接按第一刻度报告；第二份对每个可行 δ 范围给出 s₁=s₂+δ 的完整区间；界外状态（Below/Above/Clipped）保留，两份原片随报告返回供按原片查看 | 中调点换算区间覆盖真实曝光；高密度点第二份高密界外仍带状态与全部换算范围，原片可下载 | 丢弃尺外读数或只报单一 δ 会丢失可行范围 | `temp-pair`（SP-1/SP-2） |

入口：`GET /api/temp-compare/sample|cases|case|acceptance`、`POST /api/temp-compare`；页面 `/compare.html`；详细验收 `./build/workbench -accept`；单元回归 `go test ./...`。领域实现位于 `internal/temp`（`types.go` 契约、`pair.go` 配对与范围、`segment.go` 精确分区判读、`compare.go` 编排与校验、`fixtures.go` 确定性合成工单）。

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

`./build/workbench -check all` 通过同一服务路由执行上述样例和失败分支（含 `temp-pair`、`temp-shoulder`、`temp-partial`、`temp-conflict`、`temp-record-conflict`、`temp-within` 六份双药温验收工单）。`./build/workbench -accept` 打印四份指定验收场景及两个变体的完整中间量与断言结果；`go test ./...` 运行配对、范围合并与判读分支的纯函数回归。项目使用确定性合成数据，不需要账户、数据库或远程服务。独立测试套件留待后续维护。
