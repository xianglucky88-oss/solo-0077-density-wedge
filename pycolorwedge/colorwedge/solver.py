"""联合逆解：扫描读数 -> 可行曝光集合。

每个完整八角格做两级分支定界：
  1. 区间外包快速判定：与目标区间不相交 -> 已证无支持；
     外包完全落入目标 -> 整盒可行。
  2. 落在边界上的盒：用两阶段单纯形解 3 变量线性规划，
     严格判断盒内是否存在同时满足三通道误差的曝光点，
     正确处理通道间相关性（逐通道外包做不到这一点）。
  3. 盒三轴宽度都 <= 工单数值容差仍横跨边界 -> 精度不足；
     若达到工作量预算仍未判定，同样归为精度不足，绝不
     冒充「已证无支持」。

可行盒按八角格邻接关系聚成连通解区分别报告；两个被无支持
空间分隔的解区不会被包围盒中间的无解值合并。
"""

from __future__ import annotations

from dataclasses import dataclass, field
from enum import Enum

from .intervals import Interval
from .jointgrid import Cell, JointGrid
from .lpsimplex import LPStatus, feasible as lp_feasible


class BoxStatus(str, Enum):
    INSIDE = "inside"                   # 已存在逐点验证通过的可行曝光
    UNVERIFIED = "unverified"           # LP 松弛可行但候选点未通过真值验证
    PRECISION_LIMITED = "precision"     # 达到数值容差/预算仍无法判定
    PROVEN_EMPTY = "empty"              # 已证无支持


@dataclass(frozen=True)
class ExposureBox:
    x: tuple[float, float]
    y: tuple[float, float]
    z: tuple[float, float]

    @property
    def widths(self) -> tuple[float, float, float]:
        return (self.x[1] - self.x[0], self.y[1] - self.y[0], self.z[1] - self.z[0])

    @property
    def center(self) -> tuple[float, float, float]:
        return (0.5 * (self.x[0] + self.x[1]),
                0.5 * (self.y[0] + self.y[1]),
                0.5 * (self.z[0] + self.z[1]))

    def within_tolerance(self, tol: float) -> bool:
        return all(w <= tol + 1e-12 for w in self.widths)

    def split(self) -> list["ExposureBox"]:
        widths = self.widths
        axis = max(range(3), key=lambda a: widths[a])
        return self.split_axis(axis)

    def split_widest(self, width_limits: tuple[float, float, float] | None = None
                     ) -> list["ExposureBox"]:
        """沿最宽的超标轴二分；都达标时退化为普通最宽轴二分。"""
        widths = self.widths
        if width_limits is None:
            axis = max(range(3), key=lambda a: widths[a])
        else:
            over = [a for a in range(3) if widths[a] > width_limits[a] + 1e-12]
            axis = max(over, key=lambda a: widths[a]) if over else max(
                range(3), key=lambda a: widths[a])
        return self.split_axis(axis)

    def split_axis(self, axis: int) -> list["ExposureBox"]:
        mid = self.center[axis]
        coords = [list(self.x), list(self.y), list(self.z)]
        lo = [tuple(v) for v in coords]
        hi = [tuple(v) for v in coords]
        lo[axis] = (lo[axis][0], mid)
        hi[axis] = (mid, hi[axis][1])
        return [ExposureBox(lo[0], lo[1], lo[2]),
                ExposureBox(hi[0], hi[1], hi[2])]


@dataclass
class SolutionRegion:
    """一个连通的可行曝光解区。"""
    index: int
    boxes: list[ExposureBox] = field(default_factory=list)
    precision_limited: bool = False
    has_strict: bool = False

    def range(self) -> tuple[tuple[float, float],
                             tuple[float, float],
                             tuple[float, float]]:
        return (
            (min(b.x[0] for b in self.boxes), max(b.x[1] for b in self.boxes)),
            (min(b.y[0] for b in self.boxes), max(b.y[1] for b in self.boxes)),
            (min(b.z[0] for b in self.boxes), max(b.z[1] for b in self.boxes)),
        )

    def widths(self) -> tuple[float, float, float]:
        r = self.range()
        return (r[0][1] - r[0][0], r[1][1] - r[1][0], r[2][1] - r[2][0])

    def center(self) -> tuple[float, float, float]:
        r = self.range()
        return (0.5 * (r[0][0] + r[0][1]),
                0.5 * (r[1][0] + r[1][1]),
                0.5 * (r[2][0] + r[2][1]))


class InverseResult(str, Enum):
    SUPPORTED = "supported"                 # 至少一个可信解区，三轴幅宽全部达标
    WIDTH_EXCEEDED = "width_exceeded"       # 有严格可行解但所有解区幅宽超标
    IMPRECISE = "precision_limited"         # 相交但数值精度/预算不足以下可信结论
    NO_SUPPORT = "proven_no_support"        # 全空间已证无支持


@dataclass
class InverseReport:
    result: InverseResult
    regions: list[SolutionRegion]
    tolerance: float
    width_limits: tuple[float, float, float]
    proven_empty_cells: int
    max_depth: int
    budget_exceeded: bool = False
    message: str = ""

    def credible_regions(self) -> list[SolutionRegion]:
        return [
            r for r in self.regions
            if r.has_strict
            and all(r.widths()[a] <= self.width_limits[a] + 1e-12
                    for a in range(3))
        ]


def _box_of_cell(cell: Cell) -> ExposureBox:
    return ExposureBox(
        (cell.x0, cell.x1), (cell.y0, cell.y1), (cell.z0, cell.z1))


def _envelope_status(grid: JointGrid, cell: Cell, box: ExposureBox,
                     targets: tuple[Interval, Interval, Interval]) -> BoxStatus | None:
    """区间外包快速判定；无法定论返回 None 交 LP。"""
    bands = grid.evaluate_box(cell, box)
    if any(bands[c].is_empty_intersection(targets[c]) for c in range(3)):
        return BoxStatus.PROVEN_EMPTY
    if all(targets[c].lo <= bands[c].lo and bands[c].hi <= targets[c].hi
           for c in range(3)):
        return BoxStatus.INSIDE
    return None


def _point_satisfies(grid: JointGrid, cell: Cell,
                     coord: tuple[float, float, float],
                     targets: tuple[Interval, Interval, Interval]) -> bool:
    """候选曝光点的预测密度区间是否与目标读数区间相容（相交）。

    不确定范围内相容即视为该曝光可解释当前读数，而不是要求
    预测带整体落入目标带——后者会把格点自身的测量误差重复计一次。
    """
    bands = grid.evaluate_cell(cell, coord)
    return all(not bands[c].is_empty_intersection(targets[c])
               for c in range(3))


def _lp_status(grid: JointGrid, cell: Cell, box: ExposureBox,
               targets: tuple[Interval, Interval, Interval]) -> BoxStatus:
    """三线性松弛 + 候选点真值验证的盒可行性判定。

    在子盒局部坐标 s∈[0,1]³ 上，密度下界/上界各是精确三线性
    函数 f(s)=L(s)+N(s)，L 为线性部分、N 为交叉项且其盒上取值
    范围由八个角点精确界定。目标 d_c∈[t_lo,t_hi] 给出对 L(s)
    的两条线性约束，连同 0<=s_i<=1 组成 LP：

      * LP 不可行 -> 松弛都无解，盒内已证无支持；
      * LP 可行 -> 取候选点做真实区间验证，通过则确有可行曝光；
      * 验证失败 -> 只是松弛未排除，交回驱动继续细分。
    """
    relaxation = grid.box_relaxation(cell, box)
    constraints: list[tuple[tuple[float, float, float], float, float]] = [
        ((1.0, 0.0, 0.0), 0.0, 1.0),
        ((0.0, 1.0, 0.0), 0.0, 1.0),
        ((0.0, 0.0, 1.0), 0.0, 1.0),
    ]
    for c, forms in enumerate(relaxation):
        lo_form, hi_form = forms["lo"], forms["hi"]
        a_lo, n_max_lo = lo_form["linear"], lo_form["n_max"]
        a_hi, n_min_hi = hi_form["linear"], hi_form["n_min"]
        # 区间相交语义：预测带 [f_lo, f_hi] 与目标带 [t_lo,t_hi] 相交
        # 当且仅当 f_lo <= t_hi 且 f_hi >= t_lo。
        # f_lo(s) = L_lo + N_lo，用交叉项最大值给上界约束；
        # f_hi(s) = L_hi + N_hi，用交叉项最小值给下界约束。
        constraints.append((
            a_lo,
            float("-inf"),
            targets[c].hi - lo_form["c0"] - n_max_lo,
        ))
        constraints.append((
            a_hi,
            targets[c].lo - hi_form["c0"] - n_min_hi,
            float("inf"),
        ))
    result = lp_feasible(constraints, 3)
    if result is None:
        return BoxStatus.PRECISION_LIMITED
    if result.status == LPStatus.INFEASIBLE:
        return BoxStatus.PROVEN_EMPTY
    candidate = grid.local_to_global(box, result.point)
    if _point_satisfies(grid, cell, candidate, targets):
        return BoxStatus.INSIDE
    return BoxStatus.UNVERIFIED


def _classify(grid: JointGrid, cell: Cell, box: ExposureBox,
              targets: tuple[Interval, Interval, Interval]) -> BoxStatus:
    quick = _envelope_status(grid, cell, box, targets)
    if quick is not None:
        return quick
    return _lp_status(grid, cell, box, targets)


def _merge_regions(accepted: list[tuple[Cell, ExposureBox, bool]],
                   grid: JointGrid | None = None,
                   targets: tuple[Interval, Interval, Interval] | None = None,
                   tolerance: float = 0.02
                   ) -> list[SolutionRegion]:
    """聚合连通解区。

    同一八角格内：二分兄弟盒只共享面/棱，但其间无无支持间隙，
    面接触即合并。跨八角格：仅在共享界面 *存在可行曝光点* 时才
    合并；若界面已被证无支持（如折叠峰），两侧解区必须保持独立，
    不能用界面处的无解值把它们连成一个包围盒。
    """
    parent = list(range(len(accepted)))

    def find(i: int) -> int:
        while parent[i] != i:
            parent[i] = parent[parent[i]]
            i = parent[i]
        return i

    def union(a: int, b: int) -> None:
        ra, rb = find(a), find(b)
        if ra != rb:
            parent[rb] = ra

    def face_touch(a: ExposureBox, b: ExposureBox) -> bool:
        for axis in range(3):
            pa, pb = (a.x, a.y, a.z)[axis], (b.x, b.y, b.z)[axis]
            if max(pa[0], pb[0]) > min(pa[1], pb[1]) + 1e-12:
                return False
        return True

    def interface_feasible(bi: ExposureBox, bj: ExposureBox) -> bool:
        """两跨格盒共享界面上是否存在可行曝光点。

        在界面交叠面上递归细分（二维），对每个面元：
          * 面元角点外包与目标不相交 -> 剪枝；
          * 任一面点通过真值验证 -> 界面连通；
          * 细分到数值容差仍横跨边界 -> 保守判连通，宁可少分隔
            也不把真实连续的解区误切开。
        """
        face_axis = -1
        for axis in range(3):
            pa = (bi.x, bi.y, bi.z)[axis]
            pb = (bj.x, bj.y, bj.z)[axis]
            if abs(pa[1] - pb[0]) <= 1e-12 or abs(pb[1] - pa[0]) <= 1e-12:
                face_axis = axis
                break
        if face_axis < 0:
            return True  # 存在正体积重叠，必然连通
        face_value = 0.5 * (
            min((bi.x, bi.y, bi.z)[face_axis][1],
                (bj.x, bj.y, bj.z)[face_axis][1])
            + max((bi.x, bi.y, bi.z)[face_axis][0],
                  (bj.x, bj.y, bj.z)[face_axis][0]))
        free_axes = [a for a in range(3) if a != face_axis]
        span = []
        for a in free_axes:
            pa = (bi.x, bi.y, bi.z)[a]
            pb = (bj.x, bj.y, bj.z)[a]
            span.append([max(pa[0], pb[0]), min(pa[1], pb[1])])

        def make_point(c0: float, c1: float):
            p = [0.0, 0.0, 0.0]
            p[face_axis] = face_value
            p[free_axes[0]], p[free_axes[1]] = c0, c1
            return tuple(p)

        stack = [(span[0][:], span[1][:], 0)]
        while stack:
            (s0lo, s0hi), (s1lo, s1hi), depth = stack.pop()
            corners = [
                make_point(s0lo, s1lo), make_point(s0hi, s1lo),
                make_point(s0lo, s1hi), make_point(s0hi, s1hi),
            ]
            host = grid.containing_cell(corners[0]) or ci
            disjoint = False
            for c in range(3):
                los, his = [], []
                for point in corners:
                    cell_here = grid.containing_cell(point) or host
                    band = grid.evaluate_cell(cell_here, point)[c]
                    los.append(band.lo)
                    his.append(band.hi)
                if Interval(min(los), max(his)).is_empty_intersection(targets[c]):
                    disjoint = True
                    break
            if disjoint:
                continue
            if any(_point_satisfies(grid,
                                    grid.containing_cell(point) or host,
                                    point, targets) for point in corners):
                return True
            width0, width1 = s0hi - s0lo, s1hi - s1lo
            if max(width0, width1) <= tolerance or depth >= 24:
                return True
            if width0 >= width1:
                mid = 0.5 * (s0lo + s0hi)
                stack.append(([s0lo, mid], [s1lo, s1hi], depth + 1))
                stack.append(([mid, s0hi], [s1lo, s1hi], depth + 1))
            else:
                mid = 0.5 * (s1lo + s1hi)
                stack.append(([s0lo, s0hi], [s1lo, mid], depth + 1))
                stack.append(([s0lo, s0hi], [mid, s1hi], depth + 1))
        return False

    for i in range(len(accepted)):
        for j in range(i + 1, len(accepted)):
            # 严格可行盒与精度不足盒绝不合并：后者没有任何已验证
            # 可行点，并入会用未经证实的范围撑大可信解区。
            if accepted[i][2] != accepted[j][2]:
                continue
            ci, cj = accepted[i][0], accepted[j][0]
            same_cell = (ci.i0, ci.j0, ci.k0) == (cj.i0, cj.j0, cj.k0)
            manhattan = abs(ci.i0 - cj.i0) + abs(ci.j0 - cj.j0) + abs(ci.k0 - cj.k0)
            bi, bj = accepted[i][1], accepted[j][1]
            if not face_touch(bi, bj):
                continue
            if same_cell:
                union(i, j)
            elif manhattan == 1 and grid is not None and targets is not None:
                # 仅当共享界面上确有可行点时才连通，
                # 否则两解区被无支持界面分隔，必须独立报告
                if interface_feasible(bi, bj):
                    union(i, j)

    groups: dict[int, list[int]] = {}
    for i in range(len(accepted)):
        groups.setdefault(find(i), []).append(i)
    regions: list[SolutionRegion] = []
    for n, (_, members) in enumerate(sorted(groups.items())):
        region = SolutionRegion(index=n)
        for i in members:
            _, box, limited = accepted[i]
            region.boxes.append(box)
            region.precision_limited = region.precision_limited or limited
            region.has_strict = region.has_strict or not limited
        regions.append(region)
    return regions


def invert(grid: JointGrid,
           targets: tuple[Interval, Interval, Interval],
           tolerance: float,
           width_limits: tuple[float, float, float],
           max_depth: int = 30,
           box_budget: int = 20000) -> InverseReport:
    """在所有完整八角格内求满足三通道误差的曝光范围。

    即使整盒被证可行也继续细分到工单数值容差：误差带较宽时
    整格可行并不等于幅宽达标，细分后的可行叶盒聚成解区，
    才能按三轴幅宽决定是否可信交付。
    """
    accepted: list[tuple[Cell, ExposureBox, bool]] = []
    proven_empty_cells = 0
    deepest = 0
    boxes_used = 0
    budget_exceeded = False

    for cell in grid.cells:
        root = _box_of_cell(cell)
        if _classify(grid, cell, root, targets) == BoxStatus.PROVEN_EMPTY:
            proven_empty_cells += 1
            continue
        stack: list[tuple[ExposureBox, int]] = [(root, 0)]
        cell_supported = False
        while stack:
            box, depth = stack.pop()
            boxes_used += 1
            if boxes_used > box_budget:
                # 预算耗尽：未判定盒按精度不足保留，绝不改判无支持
                budget_exceeded = True
                accepted.append((cell, box, True))
                cell_supported = True
                stack.clear()
                break
            deepest = max(deepest, depth)
            status = _classify(grid, cell, box, targets)
            if status == BoxStatus.PROVEN_EMPTY:
                continue
            cell_supported = True
            if status == BoxStatus.INSIDE:
                # 已验证确有可行曝光：细分到数值容差尺度再交付，
                # 避免用横跨可行域外缘的大盒高估解区范围；
                # 三轴幅宽是否达标留到解区聚合后统一判定。
                if box.within_tolerance(tolerance):
                    accepted.append((cell, box, False))
                    continue
                if depth >= max_depth:
                    accepted.append((cell, box, True))
                    continue
                for child in box.split_widest(width_limits):
                    stack.append((child, depth + 1))
                continue
            # UNVERIFIED / PRECISION_LIMITED：松弛可行但未拿到验证点。
            # 达到数值容差仍无法定论 -> 精度不足盒（不冒充无支持）；
            # 否则继续细分，交叉项随盒缩小而衰减，子盒可被验证。
            if box.within_tolerance(tolerance) or depth >= max_depth:
                accepted.append((cell, box, True))
                continue
            for child in box.split_widest(width_limits):
                stack.append((child, depth + 1))
        if not cell_supported:
            proven_empty_cells += 1

    if not accepted:
        return InverseReport(
            result=InverseResult.NO_SUPPORT,
            regions=[],
            tolerance=tolerance,
            width_limits=width_limits,
            proven_empty_cells=proven_empty_cells,
            max_depth=deepest,
            message="所有完整八角格均已证与三通道目标区间无交集",
        )

    regions = _merge_regions(accepted, grid, targets, tolerance)

    def _within_limits(r: SolutionRegion) -> bool:
        return all(r.widths()[a] <= width_limits[a] + 1e-12 for a in range(3))

    credible = [r for r in regions if _within_limits(r) and r.has_strict]
    wide_strict = [r for r in regions if not _within_limits(r) and r.has_strict]
    only_precision = [r for r in regions if not r.has_strict]

    if credible:
        result = InverseResult.SUPPORTED
        message = (f"{len(credible)} 个连通可信解区三轴幅宽均达标"
                   + (f"；{len(wide_strict)} 个严格解区超宽未交付"
                      if wide_strict else ""))
        if budget_exceeded:
            message += "；部分区域触及工作量预算，按精度不足标注"
    elif wide_strict:
        # 有被证明的可行曝光，但可行集本身超过工单幅宽限值：
        # 这是确定的“过宽”，不是数值精度不足
        result = InverseResult.WIDTH_EXCEEDED
        message = (f"{len(wide_strict)} 个解区含已证可行曝光但三轴幅宽"
                   f"超过工单限值，不交付为可信")
    else:
        result = InverseResult.IMPRECISE
        message = "仅得到精度不足解区，无法证明可信的曝光范围"
        if budget_exceeded:
            message += "（已达数值工作量预算）"

    return InverseReport(
        result=result,
        regions=regions,
        tolerance=tolerance,
        width_limits=width_limits,
        proven_empty_cells=proven_empty_cells,
        max_depth=deepest,
        budget_exceeded=budget_exceeded,
        message=message,
    )


def holdout_check(grid: JointGrid,
                  target_bands: tuple[Interval, Interval, Interval],
                  tolerance: float,
                  width_limits: tuple[float, float, float],
                  nominal: tuple[float, float, float]) -> dict:
    """留出色块校验：标称曝光必须落在某个候选逆解区内。

    留出色块不参与建尺（构造网格时已排除），这里只做独立验收。
    """
    report = invert(grid, target_bands, tolerance, width_limits)
    if report.result == InverseResult.NO_SUPPORT:
        return {"nominal": nominal, "accepted": False,
                "reason": "留出色块在标尺内已证无支持解", "report": report}
    for region in report.regions:
        r = region.range()
        if all(r[a][0] - 1e-12 <= nominal[a] <= r[a][1] + 1e-12 for a in range(3)):
            return {"nominal": nominal, "accepted": True,
                    "region_index": region.index, "report": report}
    return {"nominal": nominal, "accepted": False,
            "reason": "标称曝光不在任何候选逆解范围内", "report": report}
