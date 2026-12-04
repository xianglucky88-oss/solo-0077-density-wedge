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

## 阶梯条调头与干扰条带定位（工单模式）

夹具可能把阶梯条调头，扫描图中还可能同时露出另一条类似条带。工单 JSON（`WedgeWorkOrder`）在既有 `scan`/`base`/`crop`/`black`/`white`/`display_min`/`display_max` 之外提供：

- `strips`：操作员在原扫描坐标圈出的窄条矩形（可多条；也接受裸 `{x,y,width,height}`）；
- `pitch_min`、`pitch_max`：相邻阶梯槽位中心的阶距范围（像素）；
- `position_tolerance`：相邻参考阶落在共同阶距格点上的位置容差（像素）；
- `max_missing`：允许被亮斑等盖住而缺失的槽位数（缺失格保留格点编号，不重新编号）；
- `check_tolerance`：独立核对阶的停数残差容差；
- `references`：多处独立参考阶的定位记录（`label`、`area` 或 `x/y`、`stops`），只用于几何锚定与事后核对，不进入密度曲线拟合；
- `ladder_start`、`ladder_step`：无参考锚定时按阅读方向分配槽位停数的名义阶梯参数。

`GET /api/density-wedge/work-order-sample` 返回确定性核验工单：倒置 9 格条（中间格被亮斑整格盖掉）、旁边一条 7 格但对不上定位记录的干扰条。

- `POST /api/density-wedge/locate`：在原扫描坐标枚举连续槽位格网，允许正反两个阅读方向；每个候选的实际采样块在 R/G/B 三通道上都要满足与既有 `fit` 一致的可分辨正向密度门槛（相邻阶 ≥ 0.003 OD）；相邻参考阶必须符合共同阶距与位置容差；仅用可信拟合阶建立曝光尺，再用独立参考阶逐通道核对残差。响应按“通过全部独立核对 → 可信拟合阶最多 → 残差/对齐质量”仲裁。唯一最优时 `status:"ready"` 且响应内含已发布的逆解 `report`；同分且槽位归属不同时 `status:"ambiguous"`，`tied`/`candidates` 给出每个槽位的原位坐标，且不含 `report`。
- `POST /api/density-wedge/locate/confirm`：请求体 `{"order": <工单>, "candidate_id": "<候选ID>"}`，在人工确认后发布所选归属的逆解（返回与主接口同构的 `Report`）。

工作台右侧“阶梯条定位工单”面板可载入核验图、运行仲裁、在原扫描坐标叠加图上查看每个候选的槽位/缺失格/参考阶坐标与核对表，并对同分候选执行确认发布。

检查入口（均通过生产 HTTP 路由与确定性合成数据）：`./build/workbench -check wedge-locate`（倒置条+亮斑缺格+干扰条全链路）、`-check wedge-ambiguity`（同分归属与确认闸门）、`-check wedge-bad-references`、`-check wedge-unknown-confirm`，以及别名 `wedge`、`locate`、`wedge-orientation`、`wedge-reverse`、`slot-locate`、`wedge-tie` 等；`-check all` 会运行全部检查。`go test ./...` 包含引擎单元测试。

## 运行检查

```sh
./build/workbench -check all
```

`-check` 也接受单个工作流名。检查通过生产 HTTP 入口，使用内置确定性数据。详细规则和工作流见 `PROJECT_SPEC.md`。独立测试套件留待后续维护。
