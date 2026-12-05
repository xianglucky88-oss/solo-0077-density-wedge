#!/usr/bin/env python3
"""统一测试入口：依次运行 LP、分类留验、端到端冒烟三组测试。"""
import os
import runpy
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
TESTS = ["test_lp.py", "test_classification.py", "smoke.py"]


def main() -> int:
    for name in TESTS:
        print("=" * 64)
        print("运行", name)
        print("-" * 64)
        try:
            runpy.run_path(os.path.join(HERE, name), run_name="__main__")
        except AssertionError as exc:
            print(f"\n{name} 断言失败：{exc}", file=sys.stderr)
            return 1
        except Exception as exc:  # noqa: BLE001
            print(f"\n{name} 异常：{type(exc).__name__}: {exc}", file=sys.stderr)
            return 1
        print()
    print("全部测试通过")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
