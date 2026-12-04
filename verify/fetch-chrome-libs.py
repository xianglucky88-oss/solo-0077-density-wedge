#!/usr/bin/env python3
"""Fetch Debian bookworm arm64 runtime debs for headless Chromium and extract
them into a local prefix (no root). Uses only the stdlib."""
import gzip
import os
import re
import subprocess
import sys
import urllib.request

MIRROR = "https://deb.debian.org/debian"
DIST = "dists/bookworm/main/binary-arm64/Packages.gz"
DEB_DIR = "/tmp/chrome-debs"
LIB_DIR = "/tmp/chrome-libs"

SEEDS = [
    "libxcomposite1", "libxdamage1", "libxfixes3", "libxrandr2", "libasound2",
    "libatk1.0-0", "libatspi2.0-0", "libdbus-1-3", "libdrm2", "libgbm1",
    "libnspr4", "libnss3", "libxkbcommon0",
    "libatk-bridge2.0-0", "libcups2", "libpango-1.0-0", "libpangocairo-1.0-0",
    "libcairo2", "libglib2.0-0", "libexpat1", "libfontconfig1", "libfreetype6",
    "libxcb1", "libx11-6", "libxext6", "libxau6", "libxdmcp6", "libxcb-render0",
    "libxcb-shm0", "libxcb-randr0", "libxcb-dri3-0", "libxcb-present0",
    "libxcb-sync1", "libxcb-xfixes0", "libxshmfence1", "libwayland-client0",
    "libwayland-server0", "libffi8", "libpcre2-8-0", "libpng16-16", "libzstd1",
    "liblzma5", "libgcrypt20", "libgpg-error0", "libsqlite3-0", "libpixman-1-0",
    "libxcb-render-util0", "libthai0", "libdatrie1", "libharfbuzz0b",
    "libgraphite2-3", "libcroco3", "libxml2", "libgdk-pixbuf-2.0-0",
    "libgtk-3-0", "libxinerama1", "libxi6", "libxss1", "libxtst6",
    "libx11-xcb1", "libxcb-glx0", "libxcb-keysyms1", "libxcb-image0",
    "libxcb-util1", "libxcb-composite0", "libxcb-cursor0", "libxcb-damage0",
    "libxcb-dpms0", "libxcb-dri2-0", "libxcb-ewmh2", "libxcb-res0",
    "libxcb-screensaver0", "libxcb-shape0", "libxcb-xinerama0", "libxcb-xkb1",
    "libxkbfile1", "libxrender1", "libgl1", "libglx1", "libegl1", "libgles2",
    "libvulkan1", "libudev1", "libsystemd0", "libcap2", "libbsd0", "libmd0",
    "libzlic?" ,
]
SEEDS = [s for s in SEEDS if not s.endswith("?")]

os.makedirs(DEB_DIR, exist_ok=True)
os.makedirs(LIB_DIR, exist_ok=True)

idx_path = "/tmp/Packages-arm64.gz"
if not os.path.exists(idx_path):
    print("downloading package index ...", flush=True)
    urllib.request.urlretrieve(f"{MIRROR}/{DIST}", idx_path)

packages = {}
with gzip.open(idx_path, "rt", encoding="utf-8", errors="replace") as f:
    block = []
    for line in f:
        if line.strip() == "":
            if block:
                text = "\n".join(block)
                name = re.search(r"^Package: (.+)$", text, re.M)
                fn = re.search(r"^Filename: (.+)$", text, re.M)
                dep = re.search(r"^Depends: (.+)$", text, re.M)
                if name and fn:
                    packages[name.group(1).strip()] = (
                        fn.group(1).strip(),
                        dep.group(1).strip() if dep else "",
                    )
                block = []
        else:
            block.append(line.rstrip("\n"))

def dep_names(spec):
    names = []
    for item in spec.split(","):
        item = item.strip()
        if not item or item.startswith("${"):
            continue
        m = re.match(r"([A-Za-z0-9+.-]+)", item)
        if m:
            names.append(m.group(1))
    return names

want = set(SEEDS)
queue = list(SEEDS)
while queue:
    name = queue.pop()
    if name in packages:
        for d in dep_names(packages[name][1]):
            if d not in want and d in packages:
                want.add(d)
                queue.append(d)

print(f"resolved {len(want)} packages")
failed = []
for name in sorted(want):
    if name not in packages:
        continue
    filename, _ = packages[name]
    deb_path = os.path.join(DEB_DIR, os.path.basename(filename))
    if not os.path.exists(deb_path):
        url = f"{MIRROR}/{filename}"
        try:
            urllib.request.urlretrieve(url, deb_path)
        except Exception as e:
            failed.append((name, str(e)))
            continue
    r = subprocess.run(["dpkg-deb", "-x", deb_path, LIB_DIR], capture_output=True, text=True)
    if r.returncode != 0:
        failed.append((name, r.stderr.strip()))

print("failed:", failed if failed else "none")
# List extracted shared lib dirs
for root, dirs, files in os.walk(LIB_DIR):
    if any(f.endswith(".so") or ".so." in f for f in files):
        print("libdir:", root, "so-files:", sum(1 for f in files if ".so" in f))
