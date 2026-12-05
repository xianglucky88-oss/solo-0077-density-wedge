"""三色阶梯联合换算包。

有色阶资料：JointGrid（完整八角格三线性插值）+ invert（区间分支定界逆解）。
无色阶资料：fit_gray_curves / invert_gray（保留的普通灰阶反求方式）。
"""

from .density import density_band, densities, relative_density, transmission
from .graywedge import Estimate, GrayCurve, fit_gray_curves, invert_gray
from .intervals import Interval
from .jointgrid import Axis, Cell, GridPoint, JointGrid
from .lpsimplex import LPStatus, feasible as lp_feasible
from .solver import (BoxStatus, ExposureBox, InverseReport, InverseResult,
                     SolutionRegion, holdout_check, invert)
from .workorder import (WorkOrder, build_gray_fallback, build_joint_grid,
                        load_order, pixel_target_bands, solve_pixel,
                        solve_pixel_gray)

__all__ = [
    "Interval", "Axis", "Cell", "GridPoint", "JointGrid", "ExposureBox",
    "BoxStatus", "InverseReport", "InverseResult", "SolutionRegion",
    "invert", "holdout_check",
    "Estimate", "GrayCurve", "fit_gray_curves", "invert_gray",
    "WorkOrder", "build_joint_grid", "build_gray_fallback", "load_order",
    "pixel_target_bands", "solve_pixel", "solve_pixel_gray",
    "density_band", "densities", "relative_density", "transmission",
]
