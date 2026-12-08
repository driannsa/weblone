#!/usr/bin/env python3
"""weebclone backend smoke check (refactor parity gate).

Boots the backend binary on a scratch port with a fresh DB and checks
the behaviors that must not change across refactors:

  1. search merges all registered sources into one canonical series
  2. series detail unions chapters with per-source variants
  3. a MangaPill variant serves real pages
  4. the /img proxy serves a MangaPill page (Referer-gated CDN)
  5. the WeebCentral-driven hot list responds

Usage: python3 scripts/smoke.py [binary] [port]
Exit code 0 = all checks pass. Prints one line per check so runs can
be diffed before/after a refactor step.
"""
import json
import os
import subprocess
import sys
import time
import urllib.parse
import urllib.request

BINARY = sys.argv[1] if len(sys.argv) > 1 else "./weebclone"
PORT = int(sys.argv[2]) if len(sys.argv) > 2 else 18931
BASE = f"http://localhost:{PORT}"

fails = []


def check(name, cond, detail=""):
    print(f"{'PASS' if cond else 'FAIL'}  {name}  {detail}")
    if not cond:
        fails.append(name)


def get(path, timeout=90):
    with urllib.request.urlopen(BASE + path, timeout=timeout) as r:
        return r.status, r.headers.get("Content-Type"), r.read()


def get_json(path):
    _, _, body = get(path)
    return json.loads(body)


env = dict(os.environ)
env["WEEB_DB_PATH"] = f"/tmp/smoke-{PORT}.db"
env["PORT"] = str(PORT)
for suffix in ("", "-wal", "-shm"):
    try:
        os.remove(env["WEEB_DB_PATH"] + suffix)
    except OSError:
        pass
proc = subprocess.Popen(
    [BINARY],
    env=env,
    stdout=subprocess.DEVNULL,
    stderr=subprocess.DEVNULL,
)
try:
    for _ in range(40):
        try:
            get("/api/hot", timeout=5)
            break
        except Exception:
            time.sleep(0.5)

    s = get_json("/api/search?q=jujutsu+kaisen")
    jjk = next((x for x in s if x["title"] == "Jujutsu Kaisen"), None)
    check("search: JJK canonical found", jjk is not None)
    check(
        "search: JJK has 2 sources (Toonkotsu removed)",
        jjk and sorted(jjk["sources"]) == ["mangapill", "weebcentral"],
        str(jjk["sources"]) if jjk else "",
    )

    d = get_json(f"/api/series/{jjk['id']}")
    chs = d["chapters"]
    from collections import Counter

    vc = Counter(v["source"] for ch in chs for v in ch["variants"])
    check("series: union >= 275 chapters", len(chs) >= 275, f"got {len(chs)}")
    check("series: variants from both sources", set(vc) == {"weebcentral", "mangapill"}, str(dict(vc)))
    check("series: no toonkotsu anywhere", "toonkotsu" not in json.dumps(d).lower())

    ch1 = next(x for x in chs if x.get("number") == 1)
    mpv = next(v for v in ch1["variants"] if v["source"] == "mangapill")
    r = get_json(f"/api/chapter/{mpv['id']}")
    check("read: MangaPill ch.1 = 58 pages", len(r["pages"]) == 58, f"got {len(r['pages'])}")

    u = urllib.parse.quote(r["pages"][0], safe="")
    status, ctype, body = get(f"/img?u={u}")
    check("img: MangaPill page proxied", status == 200 and ctype.startswith("image/") and len(body) > 50000,
          f"{status} {ctype} {len(body)}B")

    hot = get_json("/api/hot")
    check("hot: non-empty list", isinstance(hot, list) and len(hot) >= 5, f"got {len(hot) if isinstance(hot, list) else '?'}")
finally:
    proc.terminate()
    try:
        proc.wait(timeout=5)
    except Exception:
        proc.kill()

print("SMOKE:", "ALL PASS" if not fails else f"{len(fails)} FAILURES: {fails}")
sys.exit(1 if fails else 0)
