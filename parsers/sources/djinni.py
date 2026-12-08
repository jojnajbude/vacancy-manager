"""Djinni.co — RSS за ключовими словами + сторінка вакансії (JSON-LD) для компанії й локації."""
from __future__ import annotations

import re
import time
import urllib.parse
from typing import Dict, List

from common import (
    OFFICE_RE, REMOTE_RE, detect_english, detect_experience, detect_level, detect_skills, find_cities,
    html_to_text, http_get, jsonld_fields, jsonld_job, log, parse_rss, rfc822_to_iso, strip_query,
)

SOURCE = "djinni"
FEED = "https://djinni.co/jobs/rss/"


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    max_pages = int(config.get("djinni_max_detail_pages", 80))

    seen: Dict[str, Dict] = {}
    ok_feeds, failed_feeds = 0, 0
    for spec in specs:
        for kw in config["specializations"].get(spec, {}).get("djinni", []):
            url = FEED + "?" + urllib.parse.urlencode({"primary_keyword": kw})
            try:
                items = parse_rss(http_get(url))
            except Exception as e:
                log(f"[djinni] {url}: {e}")
                failed_feeds += 1
                continue
            ok_feeds += 1
            # Невідоме ключове слово Djinni мовчки ігнорує й віддає останні вакансії
            # всіх категорій (маркетинг, саппорт…). Лишаємо лише ті, де категорія —
            # саме це ключове слово.
            own = [it for it in items if kw.lower() in (c.lower() for c in it["categories"])]
            if items and not own:
                log(f"[djinni] {kw}: Djinni не знає такого ключового слова — пропускаю (виправ parsers/config.json)")
            elif len(own) < len(items):
                log(f"[djinni] {kw}: {len(own)} (відкинуто {len(items) - len(own)} з інших категорій)")
            else:
                log(f"[djinni] {kw}: {len(own)}")
            for it in own:
                m = re.search(r"/jobs/(\d+)", it["link"])
                if not m or m.group(1) in seen:
                    continue
                ext_id = m.group(1)
                text = html_to_text(it["description"])
                head = text[:3000]
                cities = find_cities(head)
                remote = bool(REMOTE_RE.search(head))
                office = bool(OFFICE_RE.search(head)) or (bool(cities) and not remote)
                seen[ext_id] = {
                    "external_id": ext_id,
                    "url": strip_query(it["link"]),
                    "title": it["title"],
                    "company": "",
                    "specialization": spec,
                    "level": detect_level(it["title"], text),
                    "remote": remote,
                    "office": office,
                    "cities": cities,
                    "country": "",
                    "salary": "",
                    "skills": detect_skills(it["title"] + "\n" + text + " " + " ".join(it["categories"]), techs),
                    "description": it["description"],
                    "experience": detect_experience(text),
                    "english": detect_english(text),
                    "published_at": rfc822_to_iso(it["pubDate"]),
                }

    if failed_feeds and not ok_feeds:
        raise RuntimeError(f"жодна RSS-стрічка не завантажилась ({failed_feeds} помилок)")

    # Сторінки вакансій — лише для нових (компанії в RSS немає)
    fetched = 0
    for ext_id, v in seen.items():
        if ext_id in known_ids or fetched >= max_pages:
            continue
        fetched += 1
        try:
            page = http_get(v["url"])
        except Exception as e:
            log(f"[djinni] {v['url']}: {e}")
            continue
        # Одна дивна сторінка не має зірвати все джерело: лишаємо дані з RSS.
        try:
            enrich_from_page(v, page)
        except Exception as e:
            log(f"[djinni] {v['url']}: не вдалося розібрати сторінку: {e}")
        time.sleep(delay)
    log(f"[djinni] detail pages: {fetched}")
    return list(seen.values())


def enrich_from_page(v: Dict, page: str) -> None:
    job = jsonld_job(page)
    if job:
        f = jsonld_fields(job)
        v["company"] = f.get("company") or v["company"]
        if f.get("remote"):
            v["remote"] = True
        if f.get("cities"):
            v["cities"] = f["cities"]
            v["office"] = v["office"] or not f.get("remote")
        if f.get("country"):
            v["country"] = f["country"]
        if not v["level"] and f.get("years") is not None:
            v["level"] = detect_level("", f"{f['years']} years")
        sal = job.get("baseSalary")
        if isinstance(sal, dict):
            val = sal.get("value") or {}
            if isinstance(val, dict):
                lo, hi = val.get("minValue"), val.get("maxValue")
                cur = sal.get("currency", "$").replace("USD", "$")
                if lo or hi:
                    v["salary"] = f"{cur}{lo}–{hi}" if lo and hi and lo != hi else f"{cur}{lo or hi}"
    if not v["company"]:
        # запасний варіант: <title>Посада — Компанія | Djinni</title> / og:title
        m = re.search(r'<meta[^>]+property="og:title"[^>]+content="([^"]+)"', page)
        if m and " at " in m.group(1):
            v["company"] = m.group(1).rsplit(" at ", 1)[1].split("|")[0].strip()
