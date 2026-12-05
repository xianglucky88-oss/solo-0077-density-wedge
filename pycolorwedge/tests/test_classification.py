"""结果分类与留验规则的单元测试。

重点区分三种结论：
  * proven_no_support：全空间已证与目标区间无交集；
  * precision_limited：存在相交可能但无法在容差内证实可行点；
  * supported / width_exceeded：有已验证可行曝光。
并验证留出色块标称曝光超界时被拒绝、且不参加建尺。
"""
import dataclasses
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from colorwedge import (  # noqa: E402
    WorkOrder, build_joint_grid, pixel_target_bands, solve_pixel,
    InverseResult,
)
from colorwedge.solver import invert  # noqa: E402
from colorwedge.synthdata import (  # noqa: E402
    HOLDOUT_COORD, ambiguous_pixel, full_chart, response, to_transmission,
)

SAMPLES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "samples")


def load(name):
    with open(os.path.join(SAMPLES, name), encoding="utf-8") as f:
        return json.load(f)


def main():
    order = WorkOrder.parse(load("chart_full.json"))
    grid, holdouts = build_joint_grid(order)

    # 1. 极端读数：已证无支持，且不是预算截断
    impossible = tuple(to_transmission((2.5, 2.5, 2.5)))
    rep = solve_pixel(order, grid, impossible)
    assert rep.result == InverseResult.NO_SUPPORT, rep.result
    assert rep.proven_empty_cells == len(grid.cells)
    assert not rep.budget_exceeded
    print("通过 已证无支持（全部", rep.proven_empty_cells, "格无交集）")

    # 2. 合理读数：至少能进入求解，不允许误判成无支持
    good = tuple(to_transmission(response(0.0, 0.0, 0.0)))
    rep_good = solve_pixel(order, grid, good)
    assert rep_good.result != InverseResult.NO_SUPPORT
    print("通过 合理读数不被误判无支持：", rep_good.result.value)

    # 3. 精度不足与无支持的语义差异：人为把数值容差压到极小，
    #    边界盒可能无法在深度内证实 -> precision_limited，
    #    但极端读数仍必须稳定地 proven_no_support。
    tight = dataclasses.replace(order, numeric_tolerance=1e-6)
    rep_tight_imp = solve_pixel(tight, grid, impossible)
    assert rep_tight_imp.result == InverseResult.NO_SUPPORT
    print("通过 极紧容差下无支持结论保持稳定")

    # 4. 留验：标称曝光在候选逆解内（建尺时已排除该色块）
    assert len(holdouts) == 1 and holdouts[0]["accepted"]
    assert holdouts[0]["nominal"] == HOLDOUT_COORD
    print("通过 留出色块被排除建尺且标称曝光在候选逆解内")

    # 5. 留验拒绝：伪造一个标称严重超界的留验块
    bad_chart = full_chart(holdout_coord=None)
    bad_chart["color_chart"]["points"].append({
        "label": "bad_holdout",
        "coord": [0.5, 0.5, -0.5],
        "transmission": list(to_transmission(response(-2.0, 2.0, 1.0))),
        "holdout": True,
    })
    bad_order = WorkOrder.parse(bad_chart)
    _, bad_hold = build_joint_grid(bad_order)
    target = bad_hold[0]
    assert not target["accepted"], "标称超界的留验必须被拒绝"
    print("通过 标称超界留验被拒绝：", target["reason"])

    # 6. 歧义像素的两个解区都含严格可行盒，而非精度盒冒充
    amb = ambiguous_pixel()
    rep_amb = solve_pixel(order, grid, tuple(amb["transmission"]))
    credible = rep_amb.credible_regions()
    assert len(credible) == 2
    assert all(r.has_strict and not r.precision_limited for r in credible)
    print("通过 两个非相邻解区均由严格可行盒构成")

    print("\n分类与留验测试全部通过")


if __name__ == "__main__":
    main()
