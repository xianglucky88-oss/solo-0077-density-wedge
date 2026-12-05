"""三曝光轴联合换算的网格模型。

工单给出红/绿/蓝三个曝光轴上的离散格点，以及每个格点上
三个扫描通道的片基相对密度区间（已含片基密度、扫描不确定
范围与工单密度误差限）。模型只在 *完整的相邻八角格* 内按
曝光坐标做独立线性（三线性）插值；缺任意一角的八角格不
建尺，任何求值都不会跨缺角猜测。
"""

from __future__ import annotations

from dataclasses import dataclass

from .intervals import Interval


@dataclass(frozen=True)
class GridPoint:
    """一个标称曝光坐标上的格点观测。"""
    coord: tuple[float, float, float]   # 红/绿/蓝曝光停数
    density: tuple[float, float, float]  # 三扫描通道密度中值
    error: tuple[float, float, float]    # 每通道密度误差限
    holdout: bool = False
    label: str = ""

    def band(self, channel: int) -> Interval:
        d = self.density[channel]
        e = self.error[channel]
        return Interval(d - e, d + e)


@dataclass(frozen=True)
class Axis:
    name: str
    stops: tuple[float, ...]

    def __post_init__(self) -> None:
        if len(self.stops) < 2:
            raise ValueError(f"轴 {self.name} 至少需要两个格点")
        if any(self.stops[i + 1] <= self.stops[i] for i in range(len(self.stops) - 1)):
            raise ValueError(f"轴 {self.name} 格点必须严格递增")


@dataclass(frozen=True)
class Cell:
    """一个完整八角格：三个轴上各占相邻两个格点。"""
    i0: int
    j0: int
    k0: int
    x0: float
    x1: float
    y0: float
    y1: float
    z0: float
    z1: float
    # 每通道 8 个角点密度区间，角点序按 (ix, iy, iz) 位编码
    corners: tuple[tuple[Interval, Interval, Interval], ...]


def _corner_index(ix: int, iy: int, iz: int) -> int:
    return ix | (iy << 1) | (iz << 2)


class JointGrid:
    """三曝光轴 -> 三扫描通道密度的分段三线性标尺。"""

    def __init__(self, axes: tuple[Axis, Axis, Axis], points: list[GridPoint]):
        self.axes = axes
        self._points: dict[tuple[int, int, int], GridPoint] = {}
        for p in points:
            key = self._coord_key(p.coord)
            if key in self._points:
                raise ValueError(f"格点 {p.coord} 重复")
            self._points[key] = p
        self.holdouts = [p for p in points if p.holdout]
        self.cells = self._build_cells()
        if not self.cells:
            raise ValueError("没有任何完整的相邻八角格，无法建立联合标尺")

    # ---- 构造 ----------------------------------------------------------
    def _coord_key(self, coord: tuple[float, float, float]) -> tuple[int, int, int]:
        idx: list[int] = []
        for axis, value in zip(self.axes, coord):
            try:
                i = axis.stops.index(value)
            except ValueError:
                raise ValueError(
                    f"曝光坐标 {coord} 的 {axis.name}={value} 不在工单格点上") from None
            idx.append(i)
        return tuple(idx)  # type: ignore[return-value]

    def _build_cells(self) -> list[Cell]:
        nx, ny, nz = (len(a.stops) for a in self.axes)
        cells: list[Cell] = []
        for i in range(nx - 1):
            for j in range(ny - 1):
                for k in range(nz - 1):
                    keys = [
                        (i + ix, j + iy, k + iz)
                        for ix in (0, 1) for iy in (0, 1) for iz in (0, 1)
                    ]
                    if any(key not in self._points for key in keys):
                        continue  # 缺角：不建尺，不猜测
                    corner_bands: list[tuple[Interval, Interval, Interval]] = [
                        (Interval(0.0, 0.0),) * 3 for _ in range(8)
                    ]
                    for ix in (0, 1):
                        for iy in (0, 1):
                            for iz in (0, 1):
                                p = self._points[(i + ix, j + iy, k + iz)]
                                corner_bands[_corner_index(ix, iy, iz)] = tuple(
                                    p.band(c) for c in range(3))  # type: ignore[arg-type]
                    ax, ay, az = self.axes
                    cells.append(Cell(
                        i0=i, j0=j, k0=k,
                        x0=ax.stops[i], x1=ax.stops[i + 1],
                        y0=ay.stops[j], y1=ay.stops[j + 1],
                        z0=az.stops[k], z1=az.stops[k + 1],
                        corners=tuple(corner_bands),
                    ))
        return cells

    # ---- 定位 ----------------------------------------------------------
    def containing_cell(self, coord: tuple[float, float, float]) -> Cell | None:
        """返回包含该曝光坐标的完整八角格；落在缺角区或界外返回 None。"""
        x, y, z = coord
        for cell in self.cells:
            if (cell.x0 <= x <= cell.x1 and cell.y0 <= y <= cell.y1
                    and cell.z0 <= z <= cell.z1):
                return cell
        return None

    def domain_box(self) -> tuple[tuple[float, float, float],
                                  tuple[float, float, float]]:
        ax, ay, az = self.axes
        return ((ax.stops[0], ay.stops[0], az.stops[0]),
                (ax.stops[-1], ay.stops[-1], az.stops[-1]))

    # ---- 前向求值 ------------------------------------------------------
    @staticmethod
    def _weights(cell: Cell, coord: tuple[float, float, float]) -> tuple[float, float, float]:
        x, y, z = coord
        tx = 0.0 if cell.x1 == cell.x0 else (x - cell.x0) / (cell.x1 - cell.x0)
        ty = 0.0 if cell.y1 == cell.y0 else (y - cell.y0) / (cell.y1 - cell.y0)
        tz = 0.0 if cell.z1 == cell.z0 else (z - cell.z0) / (cell.z1 - cell.z0)
        return tx, ty, tz

    def evaluate(self, coord: tuple[float, float, float]) -> tuple[Interval, Interval, Interval]:
        """点求值：角点密度区间经三线性混合后的外包区间。"""
        cell = self.containing_cell(coord)
        if cell is None:
            raise ValueError("曝光坐标落在无完整八角格支持的区域")
        return self.evaluate_cell(cell, coord)

    def evaluate_cell(self, cell: Cell,
                      coord: tuple[float, float, float]) -> tuple[Interval, Interval, Interval]:
        tx, ty, tz = self._weights(cell, coord)
        out: list[Interval] = []
        for c in range(3):
            lo = hi = 0.0
            for ix in (0, 1):
                wx = tx if ix else 1.0 - tx
                for iy in (0, 1):
                    wy = ty if iy else 1.0 - ty
                    for iz in (0, 1):
                        wz = tz if iz else 1.0 - tz
                        w = wx * wy * wz
                        band = cell.corners[_corner_index(ix, iy, iz)][c]
                        lo += w * band.lo
                        hi += w * band.hi
            out.append(Interval(lo, hi))
        return tuple(out)  # type: ignore[return-value]

    def evaluate_box(self, cell: Cell,
                     box: "ExposureBox") -> tuple[Interval, Interval, Interval]:
        """八角格内一个曝光长方体的严格密度外包。

        三线性函数在长方体上的极值出现在角点，故对盒子的
        8 个角点求值再取凸包，得到严格外包区间。
        """
        lo = [math_inf(), math_inf(), math_inf()]
        hi = [-math_inf(), -math_inf(), -math_inf()]
        for ix in (0, 1):
            for iy in (0, 1):
                for iz in (0, 1):
                    coord = (
                        box.x[ix], box.y[iy], box.z[iz],
                    )
                    bands = self.evaluate_cell(cell, coord)
                    for c in range(3):
                        lo[c] = min(lo[c], bands[c].lo)
                        hi[c] = max(hi[c], bands[c].hi)
        return tuple(Interval(lo[c], hi[c]) for c in range(3))  # type: ignore[return-value]

    def trilinear_form(self, cell: Cell, box: "ExposureBox", channel: int,
                       bound: str) -> dict:
        """子盒局部坐标 s∈[0,1]³ 上某密度界的精确三线性展开。

        角点界值经三线性插值得到 f(s)，把它拆成
            f(s) = c0 + c1 s1 + c2 s2 + c3 s3 + N(s)
        其中 N 含全部交叉项；三线性函数在立方体上的极值只在
        顶点出现，故 N 的取值范围由八个角点精确给出。于是
            f(s) ∈ [L(s)+n_min, L(s)+n_max]
        是逐点成立的严格外包，不会在盒内部放松过度。
        """
        f = [0.0] * 8
        for ix in (0, 1):
            for iy in (0, 1):
                for iz in (0, 1):
                    coord = (box.x[ix], box.y[iy], box.z[iz])
                    band = self.evaluate_cell(cell, coord)[channel]
                    f[_corner_index(ix, iy, iz)] = (
                        band.lo if bound == "lo" else band.hi)
        c0 = f[0]
        c1 = f[1] - f[0]
        c2 = f[2] - f[0]
        c3 = f[4] - f[0]
        # 角点处 L(s) 与 f(s) 之差即交叉项 N 的全部取值
        n_values = []
        for ix in (0, 1):
            for iy in (0, 1):
                for iz in (0, 1):
                    linear = c0 + c1 * ix + c2 * iy + c3 * iz
                    n_values.append(
                        f[_corner_index(ix, iy, iz)] - linear)
        return {
            "c0": c0,
            "linear": (c1, c2, c3),
            "n_min": min(n_values),
            "n_max": max(n_values),
        }

    def box_relaxation(self, cell: Cell, box: "ExposureBox"
                       ) -> list[dict]:
        """每通道给出密度下界/上界函数在盒上的精确三线性形式。"""
        out = []
        for c in range(3):
            out.append({
                "lo": self.trilinear_form(cell, box, c, "lo"),
                "hi": self.trilinear_form(cell, box, c, "hi"),
            })
        return out

    def local_to_global(self, box: "ExposureBox",
                        s: tuple[float, float, float]
                        ) -> tuple[float, float, float]:
        """局部归一化坐标 s∈[0,1]³ 转曝光坐标。"""
        return (
            box.x[0] + s[0] * (box.x[1] - box.x[0]),
            box.y[0] + s[1] * (box.y[1] - box.y[0]),
            box.z[0] + s[2] * (box.z[1] - box.z[0]),
        )


def math_inf() -> float:
    return float("inf")
