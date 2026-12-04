# 透扫夹缝漏光相容审计——确定性扫描核对结果

## 已实现的核对入口

- 领域包：`internal/leakaudit/`
- HTTP：`GET /api/leak-audit/sample`、`POST /api/leak-audit`
- 页面：`/leak.html`（首页右上角“夹缝漏光审计”）
- 检查：
  - `./build/workbench -check leak-audit`
  - `./build/workbench -check leak-conflict`
  - `./build/workbench -check all`
- Go 测试：`go test ./internal/leakaudit`

完整机器可读结果保存在 `out/leak-audit/report.json`，图像层为 `out/leak-audit/{geometry,exposure,evidence,scan_crop}.png`；冲突分支结果为 `out/leak-audit/conflict-report.json`。

## 内置扫描与证据坐标

确定性 PNG 为 440×260、16 位彩色，黑位 160、白位 65160，坐标原点在左上。

| 项目 | 原扫描坐标/范围 | 证据 |
| --- | --- | --- |
| 宽缝 `S-A-common` | 矩形 `(120,10)`，130×240 | 同时覆盖两个异色漏光见证 |
| 左缝 `S-B-left` | 矩形 `(120,10)`，50×60 | 覆盖红色漏光见证 |
| 右缝 `S-C-right` | 矩形 `(200,10)`，50×60 | 覆盖绿色漏光见证 |
| 同时漏光上限 | `max_active=2` | 排除三缝同开 |
| 红色漏光见证 `W-R-red` | 点 `(145,34)`，5×5 采样 `(143,32)` | 中位 T=(0.75, 0.28, 0.18)，C1 落入漏光区间 |
| 绿色漏光见证 `W-G-green` | 点 `(225,34)`，5×5 采样 `(223,32)` | 中位 T=(0.38, 0.72, 0.18)，C2 落入漏光区间 |
| 干净见证 `W-C-clean` | 点 `(330,34)` | T=(0.38,0.28,0.18)，三色均在干净区间 |
| 模糊见证 `W-X-ambiguous` | 点 `(285,34)` | T=(0.55,0.28,0.18)，不作硬判 |
| 片内亮斑 | 中心 `(380,120)`，半径 10 | 中心色值与 `W-R-red` 完全相同，但不在任何夹缝范围 |

确认区间为：

- 漏光：R `[0.65,0.95]`、G `[0.60,0.90]`、B `[0.55,0.85]`
- 干净：R `[0.30,0.45]`、G `[0.22,0.34]`、B `[0.12,0.24]`

## 保留的相容组合

枚举 1 至 2 条缝的全部子集后，共有 4 个相容组合：

1. `S-A-common`：同一条宽缝解释红、绿两个漏光见证。
2. `S-A-common + S-B-left`：宽缝加左缝；两条缝均有漏光支持。
3. `S-A-common + S-C-right`：宽缝加右缝；两条缝均有漏光支持。
4. `S-B-left + S-C-right`：另外两条缝共同解释，`S-B-left` 支持红色见证，`S-C-right` 支持绿色见证。

`S-B-left` 单独不能覆盖 `W-G-green`，`S-C-right` 单独不能覆盖 `W-R-red`；三缝组合超过本次确认的上限 2。所有相容组合均避开 `W-C-clean`，且每条入选夹缝至少有一处硬漏光支持。

## 取样面积与签发结论

任何相容组合都会污染的候选缝并集包含 A、B、C 三条缝的标定范围。因此拟合/留出取样只使用该并集之外且三通道读数均有效的像素，每阶最低要求 700 个有效像素。

- 拟合阶 `F0/F1/F2/F5/F6` 保留，分别位于停数 `-3,-1.5,0,1.5,3`，形成每通道 5 个单调节点。
- 被宽缝完全覆盖的拟合阶 `F3-contaminated` 剩余 0 像素，弃用。
- 留出阶 `H1-ambiguous-hypothesis`（停数 0.7）与 `S-A-common` 重叠 1200 像素：
  - 在单缝解释 `{S-A-common}` 下只剩 `600/700` 有效像素，面积不足；
  - 在 `{S-B-left+S-C-right}` 解释下不与 B/C 相交，保留 `1800/700` 像素；
  - 因 `{S-A-common}` 仍是保留的相容组合，稳健规则下 H1 全阶只剩 600 个通用安全像素，故弃用 H1。
- 留出阶 `H2-verified`（停数 2.2）保留 `1650` 个有效像素，三通道残差分别为 `-0.0001464`、`-0.0001241`、`-0.0000158` 停，均小于容限 `0.02` 停。

因此审计状态为 `issued`，`trusted_positive=true`，可签发可信正片。

## 场景原位分类与尺域

裁切区为 `(0,60)`、440×140，共 61600 像素：

- 所有 4 个相容组合都污染：1000 px，即 B/C 与 A 重叠且进入场景的顶部条带；
- 仅部分相容组合污染：17200 px，主要是宽缝 A 在场景内的其余区域；
- 所有相容组合均不污染：43400 px，包含 `(380,120)` 的同亮片内斑，其类别为 `none`，不能归因于夹缝漏光。

使用安全拟合曲线逐通道反解：按三通道计数，184512 个通道读数在尺域内，288 个通道读数触及扫描黑白界（两个 48 px 触界角块），无低密/高密界外通道。输出 `exposure.png`、`evidence.png`、`geometry.png`、`scan_crop.png`。

## 矛盾见证停止分支

在同一扫描上追加 `W-CONF-CLEAN(150,34)` 的 1×1 干净见证；该点同时位于 `S-A-common` 与 `S-B-left`，而红色漏光见证 `W-R-red(145,34)` 的可解释缝集合也是 `{S-A-common,S-B-left}`。所有原相容组合都会压住这个新干净点，结果为：

- `status=stopped`
- `trusted_positive=false`
- `compatible_count=0`

报告明确指出 `W-CONF-CLEAN` 与 `W-R-red` 不能同时成立；检查 `leak-conflict` 通过，服务不签发正片。

## 验证命令结果

```text
通过 bad-curve
通过 curve
通过 evidence
通过 export
通过 holdout
通过 leak-audit
通过 leak-conflict
ok  local/density-wedge/internal/leakaudit
```
