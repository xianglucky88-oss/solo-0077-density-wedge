#!/usr/bin/env python3
"""Fetch only the libraries ldd still reports missing for Chromium."""
import gzip, os, re, subprocess, urllib.request

MIRROR = "https://deb.debian.org/debian"
INDEX = "/tmp/Packages-arm64.gz"
DEB_DIR = "/tmp/chrome-debs2"
LIB_DIR = "/tmp/chrome-libs"
NEEDED = [
    "libxcomposite1", "libxdamage1", "libxfixes3", "libxi6", "libxrandr2",
    "libnspr4", "libnss3", "libwayland-server0", "libxkbcommon0",
]
os.makedirs(DEB_DIR, exist_ok=True)
pkgs = {}
with gzip.open(INDEX, "rt", encoding="utf-8", errors="replace") as f:
    block = []
    for line in f:
        if line.strip() == "":
            if block:
                text = "\n".join(block)
                name = re.search(r"^Package: (.+)$", text, re.M)
                fn = re.search(r"^Filename: (.+)$", text, re.M)
                if name and fn:
                    pkgs[name.group(1).strip()] = fn.group(1).strip()
                block = []
        else:
            block.append(line.rstrip("\n"))

for name in NEEDED:
    fn = pkgs.get(name)
    if not fn:
        print("INDEX MISS", name); continue
    deb = os.path.join(DEB_DIR, os.path.basename(fn))
    if not os.path.exists(deb):
        print("download", name, fn, flush=True)
        urllib.request.urlretrieve(f"{MIRROR}/{fn}", deb)
    r = subprocess.run(["dpkg-deb", "-x", deb, LIB_DIR], capture_output=True, text=True)
    print("extract", name, "ok" if r.returncode == 0 else r.stderr)
print("done")
