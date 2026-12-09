#!/usr/bin/env python3
"""Запуск усіх парсерів: бере фільтри з бекенду, збирає вакансії, відправляє в /api/ingest.

    python3 run.py --api http://127.0.0.1:8080          # як запускає бекенд кожні 4 години
    python3 run.py --dry-run --source dou               # лише показати, що знайдено
Без --source беруться джерела з "enabled": true у config.json (бекенд передає увімкнені на сторінці «Парсери»).
Останній рядок stdout — JSON-підсумок для бекенду, з розбивкою по джерелах.
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from common import log  # noqa: E402
from sources import arbeitnow, careers, djinni, dou, himalayas, justjoin, nofluffjobs  # noqa: E402

SOURCES = {
    "dou": dou, "djinni": djinni, "careers": careers, "nofluffjobs": nofluffjobs,
    "justjoin": justjoin, "arbeitnow": arbeitnow, "himalayas": himalayas,
}
DEFAULT_FILTERS = {"specializations": ["frontend_fullstack"], "levels": ["junior"]}


def api_get(api: str, path: str):
    with urllib.request.urlopen(api + path, timeout=15) as r:
        return json.loads(r.read().decode())


def api_post(api: str, path: str, payload) -> dict:
    req = urllib.request.Request(
        api + path, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"}, method="POST"
    )
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.loads(r.read().decode())


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--api", default=os.environ.get("VM_API", "http://127.0.0.1:8080"))
    ap.add_argument("--source", choices=list(SOURCES), action="append", help="лише ці джерела")
    ap.add_argument("--dry-run", action="store_true", help="не відправляти в бекенд, вивести JSON")
    args = ap.parse_args()

    here = os.path.dirname(os.path.abspath(__file__))
    with open(os.path.join(here, "config.json"), encoding="utf-8") as f:
        config = json.load(f)

    filters = DEFAULT_FILTERS
    if not args.dry_run:
        try:
            filters = api_get(args.api, "/api/settings/filters")
        except Exception as e:
            log(f"Не вдалося взяти фільтри з бекенду ({e}), беру типові")
    log(f"Фільтри: спеціалізації={filters.get('specializations')} рівні={filters.get('levels')}")

    names = args.source or [n for n in SOURCES if (config.get("sources") or {}).get(n, {}).get("enabled", True)]
    total_found, total_inserted, failed = 0, 0, []
    per_source = {}
    dump = {}
    for name in names:
        mod = SOURCES[name]
        known = set()
        if not args.dry_run:
            try:
                known = set(api_get(args.api, "/api/ingest/known?" + urllib.parse.urlencode({"source": name})))
            except Exception as e:
                log(f"[{name}] known ids: {e}")
        try:
            vacancies = mod.fetch(filters, config, known)
        except Exception as e:
            log(f"[{name}] ПОМИЛКА: {e}")
            failed.append(name)
            per_source[name] = {"found": 0, "inserted": 0, "error": str(e)[:300]}
            continue
        total_found += len(vacancies)
        per_source[name] = {"found": len(vacancies), "inserted": 0, "error": ""}
        if args.dry_run:
            dump[name] = vacancies
            continue
        try:
            res = api_post(args.api, "/api/ingest", {"source": name, "vacancies": vacancies})
        except Exception as e:
            log(f"[{name}] не вдалося зберегти: {e}")
            failed.append(name)
            per_source[name]["error"] = f"збереження: {e}"[:300]
            continue
        total_inserted += res.get("inserted", 0)
        per_source[name]["inserted"] = res.get("inserted", 0)
        dup = res.get("duplicates", 0)
        log(f"[{name}] знайдено {len(vacancies)}, нових {res.get('inserted', 0)}" + (f", ще публікацій наявних вакансій (додано посиланням) {dup}" if dup else ""))

    if args.dry_run:
        for name, items in dump.items():
            for v in items:
                v = dict(v, description=f"<{len(v['description'])} chars>")
                print(json.dumps(v, ensure_ascii=False))
    print(json.dumps({"found": total_found, "inserted": total_inserted, "failed": failed, "sources": per_source}))
    return 1 if failed and len(failed) == len(names) else 0


if __name__ == "__main__":
    sys.exit(main())
