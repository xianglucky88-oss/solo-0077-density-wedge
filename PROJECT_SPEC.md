# 胶片阶梯密度校正台产品规格

用已知曝光阶梯标定负片透扫结果的扫描人员使用本工作台。扫描室操作员导入一张线性彩色透扫及多块同片基的已知曝光阶梯区域，测量片基、拟合各通道密度与曝光关系，对负片执行逆解并标记外推和扫描饱和。

## 输入和产物

JSON 的 `scan` 是 Base64 编码的 16 位彩色 PNG。`base` 为片基矩形，`steps` 含标签、记录曝光停数、采样矩形及是否留验，`crop` 为场景区域。`black`、`white` 是扫描黑白码值，`display_min`、`display_max` 为预览曝光范围。坐标原点在左上。

载入样例查看各通道密度曲线及留验阶的曝光残差。切换曝光图与证据图，下载选中图层或独立标定报告。另可下载自包含调色件（JSON 包或内联查看器的单文件 HTML），由工作台或双击独立重开：交件范围只限首次反求裁区，接手人凭包内原扫描整数码、五类证据与原校准按原扫描坐标选子区、改显示曝光并逐位置查询证据。

## 计算规则

扫描值扣除黑位后转为透过率，以同片基为参照转换光学密度。逐通道仅用拟合阶建立单调曲线，留验阶单独测误差。逐像素反解曝光，记录可信、低密界外、高密界外和扫描触界。输出是诊断用预览与计量报告。

## 工作流

| 工作流 | 操作 | 成功表现 | 异常或反例 | 检查名 |
| --- | --- | --- | --- | --- |
| 采片基与曝光阶 | 输入同帧阶梯 | 各通道从片基归一化密度建立曝光标尺 | 阶梯排序与密度关系相悖时无法定标 | `curve` |
| 独立留验 | 查看留验阶曝光残差 | 留验不参与拟合且能单独报告停数误差 | 用全部阶拟合会掩盖留验偏差 | `holdout` |
| 逐像素报告逆解证据 | 切换证据图 | 触界、外推和可信像素分类与报告计数一致 | 触界或界外像素不会被计入可信 | `evidence` |
| 导出曝光预览 | 下载曝光图层 | 输出为目标裁切尺寸的 16 位 PNG | 位深或场景原点改变会影响交付图 | `export` |
| 交付可独立重开的调色件 | 下载调色件并在工作台重开 | 包内含非零原点裁区的原扫描码、五类证据、原校准与首次成片 PNG；调暗恢复显示压白的蓝色层次且查询码不变，红绿截断状态保持，超裁区标缺数据 | 把显示边界档误当扫描读数；调色件夹带裁区外扫描；改曝光改写证据 | `grading` |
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
- `internal/film/grading.go` 提供 `GradingPackage`、`BuildGradingPackage` 与五类证据码。
- `internal/product/acceptance.go` 提供非零原点裁区的确定性验收项目与标记坐标。
- `internal/product/artifact.go` 提供内联查看器的单文件 HTML 调色件装配。
- `web/js/grading.js` 是调色件纯逻辑核心与 DOM 查看器（UMD，可在 Node 验收）；`web/grading.html` 是工作台内独立查看页。

## 验证

`./build/workbench -check all` 通过同一服务路由执行上述样例和失败分支。`grading` 检查经生产 HTTP 入口获取验收项目、运行首次反求、拉取调色件 JSON 与 HTML，断言标记像素（红扫描触底、蓝仅显示压白的渐变、相邻绿扫描触顶、尺上、尺下）的码值与证据、标尺内码差至多一码、计数一致、首次成片 PNG 逐字节内嵌及 HTML 产物自包含。项目使用确定性合成数据，不需要账户、数据库或远程服务。`verify/` 下的 Node 核心检查与 Playwright 浏览器走查为补充验收，不参与 Go 构建。独立测试套件留待后续维护。
