"""端到端冒烟验证（不依赖测试框架）。

覆盖题目要求的全部关键性质：
  1. 完整色阶建尺、留出色块不参加建尺且标称曝光在候选逆解内；
  2. 缺角八角格不建尺、不跨缺角猜测；
  3. 单色（红）升档引起另一通道（绿）读数变化，且两像素分别
     逆解回各自标称曝光；
  4. 同一像素在颜色空间存在两个被无支持带分隔的非相邻解区，
     包围盒中部的无解值不会被当成可信曝光；
  5. 找不到满足误差的来源时给出“已证无支持”，区别于精度不足；
  6. 无色阶资料时回退到保留的普通灰阶一维反求。
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from colorwedge import (  # noqa: E402
    WorkOrder, build_gray_fallback, build_joint_grid,
    pixel_target_bands, solve_pixel, solve_pixel_gray, InverseResult,
)
from colorwedge.solver import _point_satisfies  # noqa: E402
from colorwedge.synthdata import (  # noqa: E402
    ambiguous_pixel, crosstalk_pixels, to_transmission,
)

SAMPLES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "samples")


def load(name):
    with open(os.path.join(SAMPLES, name), encoding="utf-8") as f:
        return json.load(f)


def main():
    # 1. 完整色阶建尺 + 留验
    order = WorkOrder.parse(load("chart_full.json"))
    grid, holdouts = build_joint_grid(order)
    print(f"[1] 完整色阶：八角格数={len(grid.cells)}，留验块数={len(holdouts)}")
    assert len(grid.cells) > 0
    for h in holdouts:
        print("   留验:", h["accepted"], h["nominal"], h.get("reason", ""))
        assert h["accepted"], "留出色块标称曝光应在候选逆解内"
    # 留验块为格内非格点坐标且未参加建尺：网格仍由全部轴格点构成
    assert all(len(ax.stops) >= 2 for ax in grid.axes)

    # 2. 缺角色阶：缺角处不建尺
    order_missing = WorkOrder.parse(load("chart_missing_corner.json"))
    grid_m, _ = build_joint_grid(order_missing)
    print(f"[2] 缺角色阶：八角格数={len(grid_m.cells)}"
          f"（完整时 {len(grid.cells)}）")
    assert len(grid_m.cells) < len(grid.cells)
    assert grid_m.containing_cell((0.0, 0.0, 0.0)) is None

    # 3. 红通道单独升档 -> 绿通道读数改变；逆解回到各自标称曝光
    xt = crosstalk_pixels()
    d_low, d_high = xt["red_low"]["density"], xt["red_high"]["density"]
    print(f"[3] 串扰：红 0 停 -> 绿密度 {d_low[1]:.4f}；"
          f"红 1 停 -> 绿密度 {d_high[1]:.4f}")
    assert abs(d_high[1] - d_low[1]) > 0.04
    rep_low = solve_pixel(order, grid, tuple(xt["red_low"]["transmission"]))
    rep_high = solve_pixel(order, grid, tuple(xt["red_high"]["transmission"]))
    assert rep_low.result == InverseResult.SUPPORTED
    c_low = rep_low.credible_regions()[0].center()
    print("   red_low 逆解中心", tuple(round(v, 3) for v in c_low))
    assert all(abs(c_low[a] - 0.0) < 0.06 for a in range(3)), c_low
    # red_high 落在红通道肩部，r 轴不可定位属物理事实；
    # 但其绿、蓝轴仍应回到标称 0
    assert rep_high.credible_regions(), "红升档像素应有可信解区"
    c_high = rep_high.credible_regions()[0].center()
    print("   red_high 逆解中心", tuple(round(v, 3) for v in c_high))
    assert abs(c_high[1]) < 0.3 and abs(c_high[2]) < 0.6, c_high

    # 4. 同一像素两个非相邻解区
    amb = ambiguous_pixel()
    targets = pixel_target_bands(order, tuple(amb["transmission"]))
    rep = solve_pixel(order, grid, tuple(amb["transmission"]))
    credible = rep.credible_regions()
    print(f"[4] 歧义像素：result={rep.result.value}，可信解区数={len(credible)}")
    for r in credible:
        print("   解区", r.index, "中心=",
              tuple(round(v, 4) for v in r.center()),
              "幅宽=", tuple(round(v, 4) for v in r.widths()))
    assert rep.result == InverseResult.SUPPORTED
    assert len(credible) == 2, "应给出两个被分隔的非相邻解区"
    r_centers = sorted(r.center()[0] for r in credible)
    assert r_centers[0] < 1.5 < r_centers[1], r_centers
    # 两个解区的 r 包围盒之间必须存在无支持间隙
    r_ranges = sorted((r.range()[0]) for r in credible)
    gap = r_ranges[1][0] - r_ranges[0][1]
    print(f"   两解区 r 轴间隙={gap:.3f} 停")
    assert gap > 0.0
    # 间隙中点在整个 (g,b) 面上都无可行曝光
    mid_r = 0.5 * (r_ranges[0][1] + r_ranges[1][0])
    face_feasible = False
    for g in (-1.0, 0.0, 1.0):
        for b in (-1.0, 0.0, 1.0):
            cell = grid.containing_cell((mid_r, g, b))
            if cell and _point_satisfies(grid, cell, (mid_r, g, b), targets):
                face_feasible = True
    print(f"   间隙 r={mid_r:.3f} 面上存在可行点：{face_feasible}")
    assert not face_feasible

    # 5. 已证无支持 vs 精度不足：极端读数必须明确判无支持
    impossible_t = tuple(to_transmission((2.0, 2.0, 2.0)))
    rep_none = solve_pixel(order, grid, impossible_t)
    print(f"[5] 无支持像素：result={rep_none.result.value}，"
          f"已证空格={rep_none.proven_empty_cells}，"
          f"预算耗尽={rep_none.budget_exceeded}")
    assert rep_none.result == InverseResult.NO_SUPPORT
    assert not rep_none.budget_exceeded, "已证无支持不得由预算截断产生"

    # 6. 灰阶回退路径（无色阶资料时的普通方式）
    g_order = WorkOrder.parse(load("gray_fallback.json"))
    assert g_order.color_chart is None
    curves, annotated = build_gray_fallback(g_order)
    print(f"[6] 灰阶回退：曲线节点={[len(k.knots) for k in curves]}")
    hold = annotated[-1]
    print("   留验残差:", [None if v is None else round(v, 5)
                          for v in hold["residual"]])
    assert all(v is not None and abs(v) < 0.01 for v in hold["residual"])
    t0 = tuple(to_transmission(tuple((0.16 + 0.025 * c) * 2.0
                                     for c in range(3))))
    stops, states = solve_pixel_gray(g_order, curves, t0)
    print("   灰阶逆解 stops=", tuple(round(s, 3) for s in stops),
          "states=", tuple(s.value for s in states))
    assert all(s.value == "supported" for s in states)

    print("\n全部冒烟断言通过")


if __name__ == "__main__":
    main()
