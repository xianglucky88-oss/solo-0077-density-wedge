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
| 调头条槽位定位 | 提交调头条、亮斑缺格与旁边干扰条的定位工单 | 在原扫描坐标找回连续槽位（含反向阅读），缺格保留编号，拟合尺通过全部独立参考阶核对并发布逆解 | 干扰条自身可拟合但核对不对时不得胜出；参考阶不符合共同阶距/容差时报错 | `wedge-locate` |
| 同分归属人工确认 | 两条同构条带形成同分且归属不同的候选 | 返回各候选原位坐标与 `ambiguous` 状态且不发布逆解；按候选 ID 确认后才发布对应归属 | 未确认就出现新逆解，或确认后槽位归属不随选择改变 | `wedge-ambiguity` |

## 阶梯槽位定位工单规则

工单在既有输入之外携带圈出窄条 `strips`、阶距范围 `pitch_min/pitch_max`、位置容差 `position_tolerance`、可缺失拟合阶数 `max_missing` 与多处独立参考阶 `references`，片基仍用既有 `base` 圈法与 `patch`/`densities` 归一化。

1. 在原扫描坐标（不做旋转或重采样）对每条圈选框及全图检出的细长条带枚举格距与相位，格网编号沿条带长轴连续；两个阅读方向都评估。
2. 相邻参考阶的定位位置必须落在同一共同阶距格点上，误差不超过位置容差；否则工单校验失败。
3. 每个候选的实际采样块经既有 `patch` 取中位数密度，并在三个扫描颜色上沿阅读方向满足与 `fit` 相同的可分辨正向密度门槛（相邻阶密度差 ≥ 0.003 OD）。
4. 被亮斑等盖住而采样失败的槽位记为缺失，保留其格点编号与坐标；跨越缺失的相邻块仍受单调闸门约束，不得把后续槽重新编号。
5. 仅以非参考的可信拟合阶建立逐通道曲线（复用 `fit`/`lookup`）；独立参考阶的密度不进入拟合，只用定位记录的记录停数做事后残差核对（三通道均须在容差内且处于支持区间）。
6. 仲裁优先级：通过全部独立核对 > 可信拟合阶数最多 > 核对残差小 > 采样对齐质量。唯一最优时 `POST /api/density-wedge/locate` 返回 `ready` 与已发布 `Report`；最高实质评分持平但槽位归属不同时返回 `ambiguous`、并列候选及全部原位坐标，且不返回 `Report`。
7. `POST /api/density-wedge/locate/confirm` 凭工单与候选稳定 ID 重新计算并发布所选归属的逆解；未知 ID 或不可拟合候选返回 422。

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
- `internal/film/wedge.go`、`wedge_locate.go`、`wedge_bands.go`、`wedge_candidate.go` 提供工单槽位定位、双向阅读、参考阶几何核对、候选评分仲裁与确认发布（`Analyze`、`Locate`、`Confirm`）。
- `internal/product/wedge_sample.go`、`wedge_routes.go`、`wedge_check.go` 提供定位核验样例、`/api/density-wedge/locate` 与 `/locate/confirm` 路由，以及 `wedge-locate`、`wedge-ambiguity` 等检查。
- `web/js/wedge-locate.js` 提供原扫描坐标槽位叠加图、候选坐标表与同分人工确认界面。

## 验证

`./build/workbench -check all` 通过同一服务路由执行上述样例和失败分支。项目使用确定性合成数据，不需要账户、数据库或远程服务。独立测试套件留待后续维护。
