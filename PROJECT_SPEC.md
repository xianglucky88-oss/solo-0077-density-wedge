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
| 夹缝漏光相容审计 | 提交原扫描坐标夹缝范围、见证透过率区间和安全阶区 | 保留全部相容组合，稳健取样并由留出阶通过后签发 | 单一缝与两条缝均可解释同一组异色见证，其中一种解释使留出阶面积不足 | `leak-audit` |
| 矛盾见证停止签发 | 加入压住全部可行解释的三色干净见证 | 返回 stopped、相容组合数 0 和冲突见证 | 漏光与干净证据不能同时成立时不得签发可信正片 | `leak-conflict` |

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
- `internal/leakaudit` 提供夹缝组合枚举、见证硬判、稳健安全取样、留出验证、场景三分类和确定性扫描核对；`internal/product/leak.go` 暴露 `/api/leak-audit` 与 `/leak.html`。

## 验证

`./build/workbench -check all` 通过同一服务路由执行上述样例、失败分支、漏光相容审计和矛盾见证分支。项目使用确定性合成数据，不需要账户、数据库或远程服务。`internal/leakaudit/audit_test.go` 另有 canonical 扫描的 Go 测试。独立测试套件留待后续维护。
