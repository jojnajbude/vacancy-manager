"""Himalayas: віддалені вакансії, дозволені з України (пошукове API з country=Ukraine).

Запити — himalayas у спеціалізаціях config.json. Країна вакансії: Ukraine, якщо Україна є серед
дозволених країн, інакше Worldwide (обмежень немає)."""
from __future__ import annotations

import time
import urllib.parse
from typing import Dict, List

from common import (
    classify_title, detect_english, detect_experience, detect_level, detect_skills, epoch_to_iso, html_to_text,
    http_json, log, salary_text, vacancy,
)

SOURCE = "himalayas"
API = "https://himalayas.app/jobs/api/search?"
LEVELS = {"entry-level": "junior", "junior": "junior", "mid-level": "middle", "senior": "senior",
          "manager": "lead", "director": "lead", "executive": "lead"}


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    max_pages = int(config.get("himalayas_max_pages", 3))

    out: Dict[str, Dict] = {}
    ok, failed = 0, 0
    for spec in specs:
        for q in config["specializations"].get(spec, {}).get("himalayas", []):
            got = 0
            for page in range(1, max_pages + 1):
                try:
                    d = http_json(API + urllib.parse.urlencode({"q": q, "country": "Ukraine", "page": page}))
                except Exception as e:
                    log(f"[himalayas] {q}: {e}")
                    failed += 1
                    break
                ok += 1
                jobs = d.get("jobs") or []
                for j in jobs:
                    ext = (j.get("guid") or j.get("applicationLink") or "").rstrip("/")
                    if not ext or ext in out:
                        continue
                    v = _vacancy(j, ext, specs, config, techs)
                    if v:
                        out[ext] = v
                        got += 1
                if len(jobs) < 20:
                    break
                time.sleep(delay)
            log(f"[himalayas] {q}: {got}")
    if failed and not ok:
        raise RuntimeError(f"API не відповідає ({failed} помилок)")
    return list(out.values())


def _vacancy(j: dict, ext: str, specs: List[str], config: dict, techs: List[str]):
    title = j.get("title", "")
    spec = classify_title(title, specs, config)
    if not spec:
        return None
    desc = j.get("description") or ""
    text = html_to_text(desc)
    allowed = j.get("locationRestrictions") or []
    lvl = "/".join(dict.fromkeys(LEVELS[s.lower()] for s in j.get("seniority") or [] if s.lower() in LEVELS))
    return vacancy(
        external_id=ext, url=j.get("applicationLink") or ext, title=title, company=j.get("companyName", ""),
        specialization=spec, level=detect_level(title, text) or lvl, remote=True, office=False,
        country="Ukraine" if "Ukraine" in allowed else ("Worldwide" if not allowed else allowed[0]),
        salary=salary_text(j.get("minSalary"), j.get("maxSalary"), j.get("currency", ""), j.get("salaryPeriod", "")),
        skills=detect_skills(title + "\n" + text + " " + " ".join(j.get("categories") or []), techs),
        description=desc, experience=detect_experience(text), english=detect_english(text),
        published_at=epoch_to_iso(j.get("pubDate")),
    )
