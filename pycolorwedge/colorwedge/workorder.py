"""工单解析与联合换算流水线。

工单（JSON）结构：

{
  "black": 160, "white": 65160,
  "base_transmission": [0.82, 0.52, 0.33],
  "scan_uncertainty": 0.002,                 # 透过率扫描不确定范围（半宽）
  "density_error": 0.01,                    # 每格点密度误差限（缺省按格点覆盖）
  "numeric_tolerance": 0.02,                # 报告范围允许的数值误差（停）
  "width_limits": [0.15, 0.15, 0.15],       # 三轴可信幅宽上限（停）
  "color_chart": {
    "axes": {"red": [...], "green": [...], "blue": [...]},
    "points": [
      {"coord": [r,g,b],
       "transmission": [tr,tg,tb],
       "density_error": [e_r,e_g,e_b],      # 可选，覆盖全局 density_error
       "holdout": false, "label": "..."}
    ]
  },
  "gray_steps": [ ... ]                     # 可选：仅灰阶资料时走普通方式
}

缺省 color_chart 时整条流水线回退到 graywedge 的一维反求，
与原校正台行为一致。
"""

from __future__ import annotations

import json
from dataclasses import dataclass

from .density import density_band, relative_density, transmission
from .graywedge import Estimate, fit_gray_curves, invert_gray
from .intervals import Interval
from .jointgrid import Axis, GridPoint, JointGrid
from .solver import InverseReport, holdout_check, invert


@dataclass
class WorkOrder:
    black: float
    white: float
    base_transmission: tuple[float, float, float]
    base_uncertainty: tuple[float, float, float]
    scan_uncertainty: float
    density_error: float
    numeric_tolerance: float
    width_limits: tuple[float, float, float]
    color_chart: dict | None
    gray_steps: list[dict]

    @classmethod
    def parse(cls, raw: dict) -> "WorkOrder":
        required = ("black", "white", "base_transmission")
        for key in required:
            if key not in raw:
                raise ValueError(f"工单缺少字段 {key}")
        if raw["white"] <= raw["black"]:
            raise ValueError("白点必须大于黑点")
        base = tuple(float(v) for v in raw["base_transmission"])
        if len(base) != 3 or any(v <= 0 for v in base):
            raise ValueError("片基透过率必须为三个正值")
        unc = raw.get("base_uncertainty",
                      [raw.get("scan_uncertainty", 0.0)] * 3)
        base_unc = tuple(float(v) for v in unc)
        scan_unc = float(raw.get("scan_uncertainty", 0.0))
        if scan_unc < 0 or any(v < 0 for v in base_unc):
            raise ValueError("不确定范围不能为负")
        tol = float(raw.get("numeric_tolerance", 0.02))
        if tol <= 0:
            raise ValueError("numeric_tolerance 必须为正")
        limits = raw.get("width_limits", [0.2, 0.2, 0.2])
        width_limits = tuple(float(v) for v in limits)
        if len(width_limits) != 3 or any(v <= 0 for v in width_limits):
            raise ValueError("width_limits 必须为三个正值")
        return cls(
            black=float(raw["black"]),
            white=float(raw["white"]),
            base_transmission=base,  # type: ignore[arg-type]
            base_uncertainty=base_unc,  # type: ignore[arg-type]
            scan_uncertainty=scan_unc,
            density_error=float(raw.get("density_error", 0.0)),
            numeric_tolerance=tol,
            width_limits=width_limits,  # type: ignore[arg-type]
            color_chart=raw.get("color_chart"),
            gray_steps=raw.get("gray_steps", []),
        )

    def base_interval(self, channel: int) -> Interval:
        t = self.base_transmission[channel]
        e = self.base_uncertainty[channel]
        return Interval(max(t - e, 1e-9), t + e)

    def patch_interval(self, t: float) -> Interval:
        e = self.scan_uncertainty
        return Interval(max(t - e, 1e-9), t + e)


def _point_bands(order: WorkOrder, t: tuple[float, float, float],
                 per_point_error: tuple[float, float, float] | None
                 ) -> tuple[tuple[float, float, float],
                            tuple[float, float, float]]:
    centers: list[float] = []
    errors: list[float] = []
    for c in range(3):
        band = density_band(
            order.patch_interval(t[c]),
            order.base_interval(c),
            per_point_error[c] if per_point_error else order.density_error,
        )
        center = relative_density(t[c], order.base_transmission[c])
        centers.append(center)
        errors.append(max(abs(band.lo - center), abs(band.hi - center)))
    return tuple(centers), tuple(errors)  # type: ignore[return-value]


def build_joint_grid(order: WorkOrder) -> tuple[JointGrid, list[dict]]:
    """从工单色阶建立联合网格；留出色块不参加建尺，单独验收。"""
    if not order.color_chart:
        raise ValueError("工单未提供色阶资料")
    axes_raw = order.color_chart["axes"]
    axes = tuple(
        Axis(name=name, stops=tuple(float(v) for v in axes_raw[name]))
        for name in ("red", "green", "blue"))
    grid_points: list[GridPoint] = []
    holdouts_raw: list[dict] = []
    axis_values = [set(ax) for ax in (
        axes[0].stops, axes[1].stops, axes[2].stops)]
    for p in order.color_chart["points"]:
        coord = tuple(float(v) for v in p["coord"])
        t = tuple(float(v) for v in p["transmission"])
        if len(coord) != 3 or len(t) != 3 or any(v <= 0 for v in t):
            raise ValueError(f"格点 {p.get('label')} 数据非法")
        per_point = p.get("density_error")
        per_point = tuple(float(v) for v in per_point) if per_point else None
        center, error = _point_bands(order, t, per_point)  # type: ignore[arg-type]
        point = GridPoint(
            coord=coord,  # type: ignore[arg-type]
            density=center,  # type: ignore[arg-type]
            error=error,  # type: ignore[arg-type]
            holdout=bool(p.get("holdout", False)),
            label=str(p.get("label", "")),
        )
        on_grid = all(coord[a] in axis_values[a] for a in range(3))
        if point.holdout:
            # 留出色块：无论坐标是否在格点上都不参加建尺
            holdouts_raw.append({"point": point, "transmission": t})
        elif not on_grid:
            raise ValueError(
                f"非留验格点 {point.label} 坐标 {coord} 不在工单轴格点上")
        else:
            grid_points.append(point)
    grid = JointGrid(axes, grid_points)  # type: ignore[arg-type]

    holdout_results: list[dict] = []
    for item in holdouts_raw:
        p: GridPoint = item["point"]
        target_bands = tuple(p.band(c) for c in range(3))
        holdout_results.append(holdout_check(
            grid, target_bands,  # type: ignore[arg-type]
            order.numeric_tolerance, order.width_limits, p.coord))
    return grid, holdout_results


def build_gray_fallback(order: WorkOrder):
    """无色阶资料时的普通方式：逐通道一维灰阶反求。"""
    if not order.gray_steps:
        raise ValueError("工单既无色阶也无灰阶资料，无法定标")
    observations: list[dict] = []
    for step in order.gray_steps:
        t = tuple(float(v) for v in step["transmission"])
        density = tuple(
            relative_density(t[c], order.base_transmission[c]) for c in range(3))
        observations.append({
            "label": str(step.get("label", "")),
            "stops": float(step["stops"]),
            "holdout": bool(step.get("holdout", False)),
            "density": density,
        })
    curves, annotated = fit_gray_curves(observations)
    return curves, annotated


# ----------------------------------------------------------------------
# 场景像素入口
# ----------------------------------------------------------------------

def pixel_target_bands(order: WorkOrder,
                       t: tuple[float, float, float]
                       ) -> tuple[Interval, Interval, Interval]:
    """场景像素透过率 -> 三通道片基相对密度目标区间。"""
    bands: list[Interval] = []
    for c in range(3):
        bands.append(density_band(
            order.patch_interval(t[c]), order.base_interval(c), 0.0))
    return tuple(bands)  # type: ignore[return-value]


def solve_pixel(order: WorkOrder, grid: JointGrid,
                t: tuple[float, float, float]) -> InverseReport:
    targets = pixel_target_bands(order, t)
    return invert(grid, targets, order.numeric_tolerance, order.width_limits)


def solve_pixel_gray(order: WorkOrder, curves,
                     t: tuple[float, float, float]
                     ) -> tuple[tuple[float, float, float],
                                tuple[Estimate, Estimate, Estimate]]:
    density = tuple(
        relative_density(t[c], order.base_transmission[c]) for c in range(3))
    return invert_gray(density, curves)  # type: ignore[arg-type]


def load_order(path: str) -> WorkOrder:
    with open(path, "r", encoding="utf-8") as f:
        return WorkOrder.parse(json.load(f))
