"""Arbeitnow (Німеччина/ЄС): публічне API, сторінки по 300 найновіших вакансій.

API не шукає за словами, тож беремо arbeitnow_pages останніх сторінок і відбираємо за назвою
(title_keywords). За замовчуванням лише віддалені (foreign_remote_only)."""
from __future__ import annotations

import html
import time
from typing import Dict, List

from common import (
    classify_title, detect_english, detect_experience, detect_level, detect_skills, epoch_to_iso, html_to_text,
    http_json, log, place_info, vacancy,
)

SOURCE = "arbeitnow"
API = "https://www.arbeitnow.com/api/job-board-api?page="


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    remote_only = config.get("foreign_remote_only", True)
    pages = int(config.get("arbeitnow_pages", 3))

    out: Dict[str, Dict] = {}
    total, ok = 0, 0
    for page in range(1, pages + 1):
        try:
            d = http_json(API + str(page))
        except Exception as e:
            log(f"[arbeitnow] page {page}: {e}")
            if not ok:
                raise RuntimeError(f"API не відповідає: {e}")
            break
        ok += 1
        jobs = d.get("data") or []
        total += len(jobs)
        for j in jobs:
            if remote_only and not j.get("remote"):
                continue
            title = j.get("title", "")
            spec = classify_title(title, specs, config)
            if not spec or not j.get("slug"):
                continue
            desc = html.unescape(j.get("description") or "")
            text = html_to_text(desc)
            place = place_info(j.get("location") or "", "Remote" if j.get("remote") else "")
            out[j["slug"]] = vacancy(
                external_id=j["slug"], url=j.get("url", ""), title=title, company=j.get("company_name", ""),
                specialization=spec, level=detect_level(title, text), remote=bool(j.get("remote")),
                office=not j.get("remote"), cities=place["cities"], country=place["country"] or "Germany",
                skills=detect_skills(title + "\n" + text + " " + " ".join(j.get("tags") or []), techs),
                description=desc, experience=detect_experience(text), english=detect_english(text),
                published_at=epoch_to_iso(j.get("created_at")),
            )
        if not (d.get("links") or {}).get("next"):
            break
        time.sleep(delay)
    log(f"[arbeitnow] переглянуто {total}, під фільтр за назвою {len(out)}")
    return list(out.values())
