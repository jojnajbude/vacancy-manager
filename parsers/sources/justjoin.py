"""Just Join IT (Польща): API сайту за категоріями, опис — з картки вакансії.

Категорії — justjoin у спеціалізаціях config.json. За замовчуванням лише віддалені (foreign_remote_only)."""
from __future__ import annotations

import time
import urllib.parse
from typing import Dict, List

from common import (
    classify_title, detect_english, detect_experience, detect_level, detect_skills, html_to_text, http_json, log,
    salary_text, vacancy,
)

SOURCE = "justjoin"
API = "https://justjoin.it/api/candidate-api/offers"
LEVELS = {"junior": "junior", "mid": "middle", "senior": "senior", "c_level": "lead", "manager": "lead"}


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    remote_only = config.get("foreign_remote_only", True)
    max_detail = int(config.get("justjoin_max_detail_pages", 150))

    cats = []
    for spec in specs:
        for c in config["specializations"].get(spec, {}).get("justjoin", []):
            if c not in cats:
                cats.append(c)
    seen: Dict[str, Dict] = {}
    ok, failed = 0, 0
    for cat in cats:
        cursor, got = 0, 0
        while cursor is not None and cursor < 2000:
            try:
                d = http_json(API + "?" + urllib.parse.urlencode({"categories": cat, "from": cursor, "itemsCount": 100}))
            except Exception as e:
                log(f"[justjoin] {cat}: {e}")
                failed += 1
                break
            ok += 1
            for o in d.get("data") or []:
                if o.get("slug") in seen or (remote_only and o.get("workplaceType") != "remote"):
                    continue
                v = _vacancy(o, specs, config, techs)
                if v:
                    seen[o["slug"]] = v
                    got += 1
            nxt = (d.get("meta") or {}).get("next") or {}
            cursor = nxt.get("cursor") if d.get("data") else None
            time.sleep(delay / 2)
        log(f"[justjoin] {cat}: {got}")
    if failed and not ok:
        raise RuntimeError(f"API не відповідає ({failed} помилок)")

    fetched = 0
    for slug, v in seen.items():
        if slug in known_ids or fetched >= max_detail:
            continue
        fetched += 1
        try:
            d = http_json(f"{API}/{urllib.parse.quote(slug)}")
            body = d.get("body") or ""
            skills = [s.get("name", "") for s in (d.get("requiredSkills") or []) + (d.get("niceToHaveSkills") or [])]
            if body:
                text = html_to_text(body)
                v["description"] = body
                v["skills"] = detect_skills(v["title"] + "\n" + text + "\n" + " ".join(skills), techs)
                v["experience"] = detect_experience(text)
                v["english"] = detect_english(text) or next(
                    (l.get("level", "") for l in d.get("languages") or [] if str(l.get("code", "")).lower() == "en"), "")
        except Exception as e:
            log(f"[justjoin] {slug}: {e}")
        time.sleep(delay)
    log(f"[justjoin] detail pages: {fetched}")
    return list(seen.values())


def _vacancy(o: dict, specs: List[str], config: dict, techs: List[str]):
    title = o.get("title", "")
    spec = classify_title(title, specs, config)
    if not spec:
        return None
    remote = o.get("workplaceType") == "remote"
    cities = list(dict.fromkeys(l.get("city") for l in o.get("locations") or [] if l.get("city")))
    sal = ""
    for et in o.get("employmentTypes") or []:
        if et.get("from") or et.get("to"):
            # from/to — уже місячна сума (для погодинних ставок сайт перераховує, ставка — у fromPerUnit).
            sal = salary_text(et.get("from"), et.get("to"), et.get("currency", ""), "month")
            if et.get("type"):
                sal += f" {et['type']}"
            break
    return vacancy(
        external_id=o["slug"], url="https://justjoin.it/job-offer/" + o["slug"], title=title,
        company=o.get("companyName", ""), specialization=spec,
        level=LEVELS.get(str(o.get("experienceLevel", "")).lower(), "") or detect_level(title),
        remote=remote, office=not remote, cities=[] if remote else cities[:5], country="Poland", salary=sal,
        skills=detect_skills(title, techs), published_at=(o.get("publishedAt") or "")[:19] + "Z" if o.get("publishedAt") else "",
    )
