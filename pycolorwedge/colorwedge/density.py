"""片基相对密度与扫描不确定范围。

扫描值扣除黑位后转为透过率，以同片基为参照转换光学密度：
    D = log10(T_base / T_patch)
透过率带扫描不确定范围时，密度同样按区间传播；工单给出的
密度误差限与扫描传播范围保守相加，得到格点密度区间。
"""

from __future__ import annotations

import math
from dataclasses import dataclass

from .intervals import Interval


def transmission(value: float, black: float, white: float) -> float:
    return (float(value) - float(black)) / float(white - black)


def relative_density(patch_t: float, base_t: float) -> float:
    return math.log10(base_t / patch_t)


def densities(patch_t: tuple[float, float, float],
              base_t: tuple[float, float, float]) -> tuple[float, float, float]:
    return tuple(relative_density(patch_t[c], base_t[c]) for c in range(3))  # type: ignore[return-value]


@dataclass(frozen=True)
class DensityBands:
    """每通道的密度中值与误差限（密度单位）。"""
    center: tuple[float, float, float]
    error: tuple[float, float, float]

    def interval(self, channel: int) -> Interval:
        d = self.center[channel]
        e = self.error[channel]
        return Interval(d - e, d + e)


def density_band(patch_t: Interval, base_t: Interval, work_order_error: float) -> Interval:
    """单通道密度区间。

    patch_t/base_t 为透过率的扫描不确定区间；工单密度误差限
    ``work_order_error`` 与传播后的密度半宽保守相加。
    """
    if patch_t.lo <= 0.0 or base_t.lo <= 0.0:
        raise ValueError("透过率区间必须为正才能转换密度")
    # log10(base/patch) 随 base 单调增、随 patch 单调减，
    # 端点直接取透过率区间的交叉组合即为严格外包。
    spread = Interval(
        math.log10(base_t.lo / patch_t.hi),
        math.log10(base_t.hi / patch_t.lo),
    )
    center = math.log10(base_t.mid / patch_t.mid)
    half_width = max(abs(spread.lo - center), abs(spread.hi - center))
    return Interval(center - half_width - work_order_error,
                    center + half_width + work_order_error)
