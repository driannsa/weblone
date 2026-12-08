#!/usr/bin/env python3
"""weebclone smoke checks (silent-merge plan E2).

Staging/network only: run against a deployed base URL.

    python3 scripts/smoke.py https://staging.example

Checks the public contract plus the silent-merge invariants that
are observable from outside: one row per chapter, no source
names in error bodies, chapter reads succeeding, page
alternates present for multi-variant chapters.
"""
import json
import sys
import urllib.request

BASE = sys.argv[1].rstrip("/") if len(sys.argv) > 1 else "http://localhost:8078"
failures = []


def get(path):
    req = urllib.request.Request(BASE + path, headers={"User-Agent": "weebclone-smoke"})
    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def check(name, ok, detail=""):
    print(("PASS " if ok else "FAIL ") + name + ((" — " + detail) if detail and not ok else ""))
    if not ok:
        failures.append(name)


status, _ = get("/healthz")
check("healthz 200", status == 200)
status, body = get("/readyz")
check("readyz 200", status == 200, body[:120].decode("utf-8", "replace"))

status, body = get("/api/genres")
check("genres 200", status == 200)

status, body = get("/api/search?q=naruto")
rows = json.loads(body) if status == 200 else []
check("search returns rows", status == 200 and len(rows) > 0)

if rows:
    sid = rows[0]["id"]
    status, body = get(f"/api/series/{sid}")
    detail = json.loads(body) if status == 200 else {}
    chapters = detail.get("chapters", [])
    keys = [c.get("number") for c in chapters]
    check("one row per chapter number", len(keys) == len(set(keys)),
          f"{len(keys)} rows, {len(set(keys))} distinct")
    if chapters:
        cid = chapters[0]["id"]
        status, body = get(f"/api/chapter/{cid}")
        read = json.loads(body) if status == 200 else {}
        check("chapter reads with pages", status == 200 and len(read.get("pages", [])) > 0)
        status, body = get(f"/api/chapter/{cid}/page/0/alternates")
        alts = json.loads(body) if status == 200 else {}
        check("alternates endpoint answers", status == 200 and "alternates" in alts)

status, body = get("/api/chapter/does-not-exist")
check("missing chapter is a clean 404", status == 404 and b"source" not in body.lower())

print("\n%d failure(s)" % len(failures))
sys.exit(1 if failures else 0)
