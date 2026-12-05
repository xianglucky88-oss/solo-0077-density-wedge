"""闭区间 [lo, hi] 上的严格区间运算。

区间用于沿三个曝光轴传播不确定度：只要区间包含真实值，
区间运算给出的外包范围就一定包含真实结果，因此可以
严格区分「已证无支持」与「数值精度不足」。
"""

from __future__ import annotations

import math
from dataclasses import dataclass


@dataclass(frozen=True)
class Interval:
    lo: float
    hi: float

    def __post_init__(self) -> None:
        if self.lo > self.hi:
            raise ValueError(f"非法区间 {self.lo} > {self.hi}")

    @staticmethod
    def point(v: float) -> "Interval":
        return Interval(float(v), float(v))

    @property
    def width(self) -> float:
        return self.hi - self.lo

    @property
    def mid(self) -> float:
        return 0.5 * (self.lo + self.hi)

    def contains(self, v: float, eps: float = 0.0) -> bool:
        return self.lo - eps <= v <= self.hi + eps

    def __add__(self, other: "Interval") -> "Interval":
        return Interval(self.lo + other.lo, self.hi + other.hi)

    def __sub__(self, other: "Interval") -> "Interval":
        return Interval(self.lo - other.hi, self.hi - other.lo)

    def __neg__(self) -> "Interval":
        return Interval(-self.hi, -self.lo)

    def scale(self, k: float) -> "Interval":
        if k >= 0.0:
            return Interval(k * self.lo, k * self.hi)
        return Interval(k * self.hi, k * self.lo)

    def __mul__(self, other: "Interval") -> "Interval":
        ends = (
            self.lo * other.lo,
            self.lo * other.hi,
            self.hi * other.lo,
            self.hi * other.hi,
        )
        return Interval(min(ends), max(ends))

    def hull(self, other: "Interval") -> "Interval":
        return Interval(min(self.lo, other.lo), max(self.hi, other.hi))

    def is_empty_intersection(self, other: "Interval") -> bool:
        """与另一区间是否严格不相交（端点接触算相交）。"""
        return self.hi < other.lo or other.hi < self.lo

    def intersection(self, other: "Interval") -> "Interval | None":
        lo = max(self.lo, other.lo)
        hi = min(self.hi, other.hi)
        if lo > hi:
            return None
        return Interval(lo, hi)


def interval_log10(x: Interval) -> Interval:
    """log10 的单调区间像。"""
    if x.lo <= 0.0:
        raise ValueError("对数区间必须为正")
    return Interval(math.log10(x.lo), math.log10(x.hi))
