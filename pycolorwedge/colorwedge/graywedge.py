"""灰阶反求（未提供三色阶资料时的普通方式）。

等价保留原校正台的逐通道一维做法：仅用拟合阶建立
密度 -> 曝光停数的单调分段线性曲线，留验阶单独报告残差，
界外与触界分别标记。色阶资料缺失时整条流水线自动走这里。
"""

from __future__ import annotations

from dataclasses import dataclass, field
from enum import Enum


class Estimate(str, Enum):
    SUPPORTED = "supported"
    BELOW = "below"          # 密度低于标尺低端
    ABOVE = "above"          # 密度高于标尺高端
    CLIPPED = "clipped"      # 扫描触黑白界


@dataclass(frozen=True)
class Knot:
    label: str
    stops: float
    density: float


@dataclass
class GrayCurve:
    channel: int
    knots: list[Knot] = field(default_factory=list)

    def lookup(self, d: float) -> tuple[float, Estimate]:
        n = len(self.knots) - 1
        if d < self.knots[0].density:
            return self.knots[0].stops, Estimate.BELOW
        if d > self.knots[n].density:
            return self.knots[n].stops, Estimate.ABOVE
        i = 1
        while i <= n and self.knots[i].density < d:
            i += 1
        if i > n:
            return self.knots[n].stops, Estimate.SUPPORTED
        a, b = self.knots[i - 1], self.knots[i]
        if b.density == a.density:
            return a.stops, Estimate.SUPPORTED
        return (
            a.stops + (b.stops - a.stops) * (d - a.density) / (b.density - a.density),
            Estimate.SUPPORTED,
        )


def fit_gray_curves(observations: list[dict]) -> tuple[list[GrayCurve], list[dict]]:
    """用非留验观测拟合一维单调曲线。

    observations 项含 label / stops / holdout / density 三元组。
    返回三通道曲线与附残差后的观测副本。
    """
    fit_points: list[list[Knot]] = [[], [], []]
    for obs in observations:
        if obs["holdout"]:
            continue
        for c in range(3):
            fit_points[c].append(
                Knot(label=obs["label"], stops=obs["stops"], density=obs["density"][c])
            )
    if len(fit_points[0]) < 3:
        raise ValueError("至少需要三个拟合阶梯")
    curves: list[GrayCurve] = []
    for c, points in enumerate(fit_points):
        points.sort(key=lambda k: k.stops)
        for i in range(1, len(points)):
            if points[i].stops - points[i - 1].stops < 0.01:
                raise ValueError(
                    f"通道 {c + 1} 的阶梯 {points[i - 1].label} 与 "
                    f"{points[i].label} 曝光无法区分")
            if points[i].density - points[i - 1].density < 0.003:
                raise ValueError(
                    f"通道 {c + 1} 的阶梯 {points[i - 1].label} 与 "
                    f"{points[i].label} 不形成可区分的单调曲线")
        curves.append(GrayCurve(channel=c, knots=points))
    annotated = [dict(obs) for obs in observations]
    for sample in annotated:
        if not sample["holdout"]:
            sample["residual"] = [None, None, None]
            continue
        residual: list[float | None] = []
        for c in range(3):
            predicted, state = curves[c].lookup(sample["density"][c])
            residual.append(predicted - sample["stops"] if state == Estimate.SUPPORTED else None)
        sample["residual"] = residual
    return curves, annotated


def invert_gray(density: tuple[float, float, float],
                curves: list[GrayCurve]) -> tuple[tuple[float, float, float],
                                                  tuple[Estimate, Estimate, Estimate]]:
    stops: list[float] = []
    states: list[Estimate] = []
    for c, d in enumerate(density):
        s, state = curves[c].lookup(d)
        stops.append(s)
        states.append(state)
    return tuple(stops), tuple(states)  # type: ignore[return-value]
