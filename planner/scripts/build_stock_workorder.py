#!/usr/bin/env python3
"""Wrap the shipped deterministic sample project (planner/data/sample.json,
obtained from GET /api/density-wedge/sample) into a roster-planner work order.

The block universe is exactly the scan's own six physical blocks:
  A..E are the confirmed five-knot scale (-3,-1.5,0,1.5,3);
  F (label F, nominal +0.7, the product holdout) is the sole optional backup.
Protected coordinates are the three diagnostic scene features the sample
generator deliberately embeds: the +3.45 high-density blob centre, the
-3.45 low-density corner, and the B-channel scan-floor corner.

Stdlib only; run with `python3 -I build_stock_workorder.py`.
"""
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]  # /workspace
SAMPLE = ROOT / "planner" / "data" / "sample.json"
OUT = ROOT / "planner" / "data" / "workorder-stock.json"

# Same law constants as internal/product/sample.go and the planner demo.
SLOPE = [0.16, 0.185, 0.21]
APP_STOPS = [-3, -1.5, 0, 1.5, 3]


def main() -> int:
    sample = json.loads(SAMPLE.read_text())
    by_label = {s["label"]: s for s in sample["steps"]}

    blocks = []
    order = 0
    for label in ["A", "B", "C", "D", "E"]:
        s = by_label[label]
        order += 1
        blocks.append({
            "id": f"STOCK-{label}",
            "label": f"样例块{label}（已确认 {s['stops']:g} 停）",
            "area": s["area"],
            "stops": s["stops"],
            "role": "confirmed",
            "order": order,
        })
    f = by_label["F"]
    order += 1
    blocks.append({
        "id": "STOCK-F",
        "label": f"样例块F（唯一留验/可选备阶 {f['stops']:g} 停）",
        "area": f["area"],
        "stops": f["stops"],
        "role": "backup",
        "order": order,
    })

    approved = {"curves": [[
        {"label": f"APP-{s:g}", "stops": s,
         "density": round(SLOPE[c] * (s + 3.5), 9)}
        for s in APP_STOPS
    ] for c in range(3)]}

    wo = {
        "name": "workorder-stock-sample",
        "scan": sample["scan"],
        "base": sample["base"],
        "black": sample["black"],
        "white": sample["white"],
        "crop": sample["crop"],
        "display_min": sample["display_min"],
        "display_max": sample["display_max"],
        "blocks": blocks,
        "protected": [
            {"x": 171, "y": 84, "name": "STOCK-P-HIGH 高密度斑块中心(设计+3.45停)"},
            {"x": 215, "y": 40, "name": "STOCK-P-LOW  低密度角(设计-3.45停)"},
            {"x": 12, "y": 130, "name": "STOCK-P-CLIP B通道触黑位角(原始码0)"},
        ],
        "approved": approved,
        "tolerance": [0.10, 0.10, 0.10],
    }
    OUT.write_text(json.dumps(wo, ensure_ascii=False, indent=2) + "\n")
    print(f"wrote {OUT} ({OUT.stat().st_size} bytes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
