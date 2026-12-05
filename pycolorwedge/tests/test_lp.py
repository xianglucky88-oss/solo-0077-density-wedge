"""单纯形可行性判定的单元测试。"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from colorwedge.lpsimplex import LPStatus, feasible  # noqa: E402


def check(name, got, want):
    assert got == want, f"{name}: 得到 {got}，预期 {want}"
    print(f"通过 {name}")


def main():
    # 0 <= x <= 1, 0 <= y <= 1, 0 <= z <= 1 可行
    r = feasible([
        ((1, 0, 0), 0, 1),
        ((0, 1, 0), 0, 1),
        ((0, 0, 1), 0, 1),
    ], 3)
    check("单位立方体可行", r.status, LPStatus.FEASIBLE)

    # x <= 0 且 x >= 1 矛盾
    r = feasible([((1, 0, 0), 1, 2), ((1, 0, 0), 0, 0)], 1)
    check("单变量矛盾不可行", r.status, LPStatus.INFEASIBLE)

    # x+y <= 1 与 x+y >= 2 矛盾（三变量）
    r = feasible([
        ((1, 1, 0), 0, 1),
        ((1, 1, 0), 2, 3),
        ((0, 0, 1), 0, 1),
    ], 3)
    check("组合约束矛盾不可行", r.status, LPStatus.INFEASIBLE)

    # 通道相关：x-y 在 [0.5,1]，x 在 [0,1]，y 在 [0,1] -> 可行 (x=1,y=0.2)
    r = feasible([
        ((1, 0, 0), 0, 1),
        ((0, 1, 0), 0, 1),
        ((1, -1, 0), 0.5, 1),
    ], 3)
    check("相关约束可行", r.status, LPStatus.FEASIBLE)

    # 同样相关但要求 x-y >= 2（x,y 均 <=1）-> 不可行
    r = feasible([
        ((1, 0, 0), 0, 1),
        ((0, 1, 0), 0, 1),
        ((1, -1, 0), 2, 3),
    ], 3)
    check("相关约束过紧不可行", r.status, LPStatus.INFEASIBLE)

    # 可行点数值验证
    r = feasible([
        ((2, 0, 0), 0.4, 0.6),   # x in [0.2,0.3]
        ((0, 3, 0), 0.9, 1.2),   # y in [0.3,0.4]
        ((1, 1, 1), 0.6, 1.0),
    ], 3)
    check("窄区间可行", r.status, LPStatus.FEASIBLE)
    x, y, z = r.point
    assert 0.2 - 1e-7 <= x <= 0.3 + 1e-7
    assert 0.3 - 1e-7 <= y <= 0.4 + 1e-7
    print("   解点 =", (round(x, 5), round(y, 5), round(z, 5)))

    print("\nLP 单元测试全部通过")


if __name__ == "__main__":
    main()
