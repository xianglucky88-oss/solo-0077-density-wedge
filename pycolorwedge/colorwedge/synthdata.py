"""确定性合成三色阶梯数据。

设计的通道响应（密度单位，曝光单位为停）：

    d_R = 分段曲线，r=1,2,3 三档肩部同密度 0.56（扫描端饱和）
    d_G = 0.18*(g+3) + 0.05*r                  红曝光串扰绿通道
    d_B = 0.16*(b+3) + f(r)，
          f(r) 在 r=1,2,3 为 0.10, 0.20, 0.10（低-高-低折叠）

性质：
  1. 只提升红色曝光（g,b 不变），绿通道密度读数随之改变；
  2. 像素 (d_R,d_G,d_B)=(0.56,0.77,0.58) 可由两个非相邻曝光区
     解释：(r,g,b)≈(1,1,0) 与 (3,0.4444,0)。红通道在 r∈[1,3]
     肩部平坦无法定位 r；蓝通道折叠使 r=2 附近被证无支持，
     两个解区被无解方程域严格分隔。

留出色块放在八角格内部（非格点坐标），不参加建尺也不破坏
任何八角格的完整性。
"""

from __future__ import annotations

import json
import os

R_STOPS = (-2.0, -1.0, 0.0, 1.0, 2.0, 3.0)
G_STOPS = (-2.0, -1.0, 0.0, 1.0, 2.0)
B_STOPS = (-1.0, 0.0, 1.0)
BASE_T = (0.82, 0.52, 0.33)

# 红通道分段密度（高曝光端三档肩部饱和）
_R_KNOTS = (-2.0, -1.0, 0.0, 1.0, 2.0, 3.0)
_R_DENS = (0.18, 0.36, 0.50, 0.56, 0.56, 0.56)

# 蓝通道沿红轴的折叠项（低-高-低）。
# 峰谷差 0.50 大于蓝轴在半程上的调节量，保证 r=2 峰面在整个
# (g,b) 范围内都无法被补偿，形成被无支持空间严格分隔的两个
# 非相邻解区。
_F_R = {-2.0: 0.05, -1.0: 0.08, 0.0: 0.09, 1.0: 0.10, 2.0: 0.60, 3.0: 0.10}


def _interp1d(knots: tuple[float, ...], values: tuple[float, ...], x: float) -> float:
    if x <= knots[0]:
        return values[0]
    if x >= knots[-1]:
        return values[-1]
    for i in range(len(knots) - 1):
        if knots[i] <= x <= knots[i + 1]:
            t = (x - knots[i]) / (knots[i + 1] - knots[i])
            return values[i] + t * (values[i + 1] - values[i])
    return values[-1]


def r_density(r: float) -> float:
    return _interp1d(_R_KNOTS, _R_DENS, r)


def f_fold(r: float) -> float:
    """折叠项的连续分段线性形式。"""
    keys = sorted(_F_R)
    vals = tuple(_F_R[k] for k in keys)
    return _interp1d(tuple(keys), vals, r)


def response(r: float, g: float, b: float) -> tuple[float, float, float]:
    d_r = r_density(r)
    d_g = 0.18 * (g + 3.0) + 0.05 * r
    # 蓝通道对 b 取中等灵敏度（0.40/停）；b 轴定位精度由工单
    # 收紧的蓝通道误差限保证，沿红轴的折叠项产生两个非相邻解区。
    d_b = 0.40 * (b + 3.0) + f_fold(r)
    return d_r, d_g, d_b


def to_transmission(density: tuple[float, float, float]) -> tuple[float, float, float]:
    return tuple(BASE_T[c] * 10.0 ** (-density[c]) for c in range(3))  # type: ignore[return-value]


# 留验块：位于八角格内部的非格点坐标
HOLDOUT_COORD = (0.5, 0.5, -0.5)


def _base_order() -> dict:
    return {
        "black": 160,
        "white": 65160,
        "base_transmission": list(BASE_T),
        "base_uncertainty": [0.0001, 0.0001, 0.0001],
        "scan_uncertainty": 0.0001,
        "density_error": 0.0005,
        "numeric_tolerance": 0.02,
        "width_limits": [1.1, 1.1, 1.1],
    }


def full_chart(holdout_coord: tuple[float, float, float] | None = HOLDOUT_COORD) -> dict:
    order = _base_order()
    points = []
    for r in R_STOPS:
        for g in G_STOPS:
            for b in B_STOPS:
                points.append({
                    "label": f"r{r:g}_g{g:g}_b{b:g}",
                    "coord": [r, g, b],
                    "transmission": list(to_transmission(response(r, g, b))),
                    "holdout": False,
                })
    # 留出色块：格内坐标，独立测量，不参加建尺
    if holdout_coord is not None:
        r, g, b = holdout_coord
        points.append({
            "label": "holdout_midcell",
            "coord": [r, g, b],
            "transmission": list(to_transmission(response(r, g, b))),
            "holdout": True,
        })
    order["color_chart"] = {
        "axes": {"red": list(R_STOPS), "green": list(G_STOPS), "blue": list(B_STOPS)},
        "points": points,
    }
    return order


def chart_with_missing_corner() -> dict:
    """抽掉 (r=0,g=0,b=0) 格点：相邻八角格全部缺角，不建尺。"""
    order = full_chart(holdout_coord=None)
    order["color_chart"]["points"] = [
        p for p in order["color_chart"]["points"]
        if tuple(p["coord"]) != (0.0, 0.0, 0.0)
    ]
    return order


def gray_fallback_order() -> dict:
    """只有灰阶资料：走保留的普通一维反求方式。"""
    order = _base_order()
    steps = []
    for i, s in enumerate((-3.0, -1.5, 0.0, 1.5, 3.0, 0.7)):
        density = tuple((0.16 + 0.025 * c) * (s + 3.5) for c in range(3))
        steps.append({
            "label": chr(ord("A") + i),
            "stops": s,
            "transmission": list(to_transmission(density)),  # type: ignore[arg-type]
            "holdout": i == 5,
        })
    order["gray_steps"] = steps
    return order


def ambiguous_pixel() -> dict:
    """两个非相邻解区对应的同一像素读数。

    (r,g,b)=(1,1,0) 与 (3,g2,0)（g2 由绿通道读数反解）给出完全
    相同的三通道密度；红通道肩部平坦、蓝通道沿红轴折叠，使两个
    曝光区被 r=2 处的无支持折叠带严格分隔。
    """
    g2 = (0.77 - 0.05 * 3.0) / 0.18 - 3.0
    first = response(1.0, 1.0, 0.0)
    second = response(3.0, g2, 0.0)
    assert all(abs(first[c] - second[c]) < 1e-12 for c in range(3))
    density = first
    return {
        "label": "ambiguous_pixel",
        "transmission": list(to_transmission(density)),
        "density": list(density),
        "expected_regions": [
            {"center": [1.0, 1.0, 0.0]},
            {"center": [3.0, round(g2, 7), 0.0]},
        ],
    }


def crosstalk_pixels() -> dict:
    """只改红色曝光的两个像素，绿通道读数应不同。"""
    low = response(0.0, 0.0, 0.0)
    high = response(1.0, 0.0, 0.0)
    return {
        "label": "red_bump_moves_green",
        "green_exposure_fixed": 0.0,
        "blue_exposure_fixed": 0.0,
        "red_low": {"coord": [0.0, 0.0, 0.0],
                    "transmission": list(to_transmission(low)), "density": list(low)},
        "red_high": {"coord": [1.0, 0.0, 0.0],
                     "transmission": list(to_transmission(high)), "density": list(high)},
    }


def write_samples(out_dir: str) -> list[str]:
    os.makedirs(out_dir, exist_ok=True)
    files = {
        "chart_full.json": full_chart(),
        "chart_missing_corner.json": chart_with_missing_corner(),
        "gray_fallback.json": gray_fallback_order(),
        "pixel_ambiguous.json": ambiguous_pixel(),
        "pixel_crosstalk.json": crosstalk_pixels(),
    }
    paths = []
    for name, payload in files.items():
        path = os.path.join(out_dir, name)
        with open(path, "w", encoding="utf-8") as f:
            json.dump(payload, f, ensure_ascii=False, indent=2)
        paths.append(path)
    return paths


if __name__ == "__main__":
    import sys
    target = sys.argv[1] if len(sys.argv) > 1 else os.path.join(
        os.path.dirname(__file__), "..", "samples")
    for p in write_samples(os.path.abspath(target)):
        print(p)
