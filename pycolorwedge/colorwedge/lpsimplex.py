"""两阶段单纯形线性规划可行性判定（仅依赖标准库）。

逆解器用它判断某个曝光长方体内是否存在同时满足三个通道
密度上下界的点。问题固定为 3 个变量、十余条有限约束，
表上作业法足以快速给出严格结论。

每条 lo <= a·x <= hi 归一为有限右端项等式 a'·x + s = rhs'
（rhs' 非负），再引入非负人工变量做第一阶段最小化；
lo/hi 取 ±inf 的单边约束只生成有限的那一行。
"""

from __future__ import annotations

import math
from dataclasses import dataclass

_EPS = 1e-12


class LPStatus:
    FEASIBLE = "feasible"
    INFEASIBLE = "infeasible"


@dataclass
class LPResult:
    status: str
    point: tuple[float, ...] | None = None


def _pivot(tableau: list[list[float]], basic: list[int],
           skip_cols: tuple[int, int] | None) -> bool:
    """Bland 规则一次旋转；返回 False 表示已最优。"""
    rows = len(tableau)
    cols = len(tableau[0]) - 1  # 末列为右端项
    enter = -1
    for j in range(cols):
        if skip_cols and skip_cols[0] <= j < skip_cols[1]:
            continue
        if tableau[-1][j] < -_EPS:
            enter = j
            break
    if enter < 0:
        return False
    leave = -1
    best = float("inf")
    for i in range(rows - 1):
        aij = tableau[i][enter]
        if aij > _EPS:
            ratio = tableau[i][-1] / aij
            if ratio < best - _EPS or (
                    abs(ratio - best) <= _EPS and
                    (leave < 0 or basic[i] < basic[leave])):
                best = ratio
                leave = i
    if leave < 0:
        return False
    pivot_row = tableau[leave]
    div = pivot_row[enter]
    for j in range(len(pivot_row)):
        pivot_row[j] /= div
    for i in range(rows):
        if i == leave:
            continue
        factor = tableau[i][enter]
        if abs(factor) <= _EPS:
            continue
        for j in range(len(tableau[i])):
            tableau[i][j] -= factor * pivot_row[j]
    basic[leave] = enter
    return True


def feasible(constraints: list[tuple[tuple[float, ...], float, float]],
             n_vars: int) -> LPResult | None:
    """判断是否存在 x 使每条约束的 lo <= a·x <= hi 同时成立。

    lo/hi 允许取 ±inf 表示单边约束。
    返回 None 表示数值退化无法判定，调用方按精度不足处理。
    """
    # 归一化为有限右端项的等式行：a·x (+s) = rhs，统一附松弛变量
    rows_spec: list[tuple[tuple[float, ...], float]] = []
    for a, lo, hi in constraints:
        if math.isfinite(hi):
            rows_spec.append((tuple(a), hi))
        if math.isfinite(lo):
            rows_spec.append((tuple(-v for v in a), -lo))
    m = len(rows_spec)
    if m == 0:
        return LPResult(LPStatus.FEASIBLE, point=tuple([0.0] * n_vars))
    n_slack = m
    n_art = m
    n_struct = n_vars + n_slack           # 结构变量（原变量+松弛）
    width = n_struct + n_art + 1          # +右端项
    tableau: list[list[float]] = []
    basic: list[int] = []
    for row, (a, rhs) in enumerate(rows_spec):
        line = [0.0] * width
        for j, v in enumerate(a):
            line[j] = v
        line[n_vars + row] = 1.0          # 松弛变量
        line[-1] = rhs
        if rhs < 0.0:                     # 右端项非负化
            line = [-v for v in line]
            line[-1] = -rhs
        art_col = n_struct + row
        line[art_col] = 1.0
        tableau.append(line)
        basic.append(art_col)

    # 第一阶段目标行：min sum(art) = -sum(所有等式行)
    obj = [0.0] * width
    for line in tableau:
        for j in range(width):
            obj[j] -= line[j]
    tableau.append(obj)
    art_skip = (n_struct, n_struct + n_art)
    while _pivot(tableau, basic, art_skip):
        pass
    # 基中仍有人工变量取正值 -> 约束系统不可行
    for i, bcol in enumerate(basic):
        if art_skip[0] <= bcol < art_skip[1] and tableau[i][-1] > 1e-8:
            return LPResult(LPStatus.INFEASIBLE)
    if tableau[-1][-1] < -1e-8:
        return LPResult(LPStatus.INFEASIBLE)

    # 恢复原变量取值：从最终表中找出原变量对应的单位列
    point = [0.0] * n_vars
    for j in range(n_vars):
        pivot_row = -1
        unit = True
        for i in range(m):
            v = tableau[i][j]
            if abs(v) <= 1e-10:
                continue
            if abs(v - 1.0) <= 1e-8 and pivot_row < 0:
                pivot_row = i
            else:
                unit = False
                break
        if unit and pivot_row >= 0:
            point[j] = tableau[pivot_row][-1]
    # 校验（应对退化旋转中的数值漂移，跳过无穷界）
    for a, lo, hi in constraints:
        value = sum(a[j] * point[j] for j in range(n_vars))
        if math.isfinite(lo) and value < lo - 1e-6:
            return None
        if math.isfinite(hi) and value > hi + 1e-6:
            return None
    return LPResult(LPStatus.FEASIBLE, point=tuple(point))
