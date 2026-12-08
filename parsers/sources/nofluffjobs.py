"""No Fluff Jobs (Польща/ЦСЄ): пошукове API сайту, опис — зі сторінки вакансії в API.

Запити — nofluffjobs у спеціалізаціях config.json (синтаксис пошуку сайту, напр. "category=backend requirement=Go").
За замовчуванням лише віддалені вакансії (foreign_remote_only)."""
from __future__ import annotations

import time
import urllib.parse
from typing import Dict, List

from common import (
    classify_title, detect_english, detect_experience, detect_level, detect_skills, epoch_to_iso, html_to_text,
    http_json, log, salary_text, vacancy,
)

SOURCE = "nofluffjobs"
SEARCH = "https://nofluffjobs.com/api/search/posting?"
HEADERS = {"Content-Type": "application/infiniteSearch+json"}
LEVELS = {"trainee": "trainee", "junior": "junior", "mid": "middle", "senior": "senior", "expert": "lead", "lead": "lead"}


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    remote_only = config.get("foreign_remote_only", True)
    max_pages = int(config.get("nofluffjobs_max_pages", 5))
    max_detail = int(config.get("nofluffjobs_max_detail_pages", 150))

    seen: Dict[str, Dict] = {}
    ok, failed = 0, 0
    for spec in specs:
        for raw in config["specializations"].get(spec, {}).get("nofluffjobs", []):
            query = ("remote " if remote_only else "") + raw
            got = 0
            for page in range(1, max_pages + 1):
                qs = urllib.parse.urlencode({"pageTo": page, "pageSize": 100, "salaryCurrency": "USD",
                                             "salaryPeriod": "month", "region": "pl", "language": "en-GB"})
                try:
                    d = http_json(SEARCH + qs, data={"rawSearch": query}, headers=HEADERS)
                except Exception as e:
                    log(f"[nofluffjobs] {query}: {e}")
                    failed += 1
                    break
                ok += 1
                posts = d.get("postings") or []
                new = [p for p in posts if p.get("id") and p["id"] not in seen]
                for p in new:
                    seen[p["id"]] = _vacancy(p, spec, specs, config, techs)
                got += len(new)
                if not new or page >= int(d.get("totalPages") or 1):
                    break
                time.sleep(delay)
            log(f"[nofluffjobs] {query}: {got}")
    if failed and not ok:
        raise RuntimeError(f"пошук не відповідає ({failed} помилок)")

    out = {k: v for k, v in seen.items() if v}
    fetched = 0
    for pid, v in out.items():
        if pid in known_ids or fetched >= max_detail:
            continue
        fetched += 1
        try:
            d = http_json(f"https://nofluffjobs.com/api/posting/{urllib.parse.quote(pid)}")
            desc = (d.get("details") or {}).get("description") or ""
            tasks = ((d.get("specs") or {}).get("dailyTasks")) or []
            musts = [x.get("value", "") for x in (d.get("requirements") or {}).get("musts", [])]
            if tasks:
                desc += "<h3>Daily tasks</h3><ul>" + "".join(f"<li>{t}</li>" for t in tasks) + "</ul>"
            if musts:
                desc += "<h3>Requirements</h3><ul>" + "".join(f"<li>{m}</li>" for m in musts) + "</ul>"
            if desc:
                text = html_to_text(desc)
                v["description"] = desc
                v["skills"] = detect_skills(v["title"] + "\n" + text + "\n" + " ".join(musts), techs)
                v["experience"] = detect_experience(text)
                v["english"] = detect_english(text)
        except Exception as e:
            log(f"[nofluffjobs] {pid}: {e}")
        time.sleep(delay)
    log(f"[nofluffjobs] detail pages: {fetched}")
    return list(out.values())


def _vacancy(p: dict, spec: str, specs: List[str], config: dict, techs: List[str]):
    title = p.get("title", "")
    # Пошук за категорією ширший за наші спеціалізації — уточнюємо за назвою.
    spec = classify_title(title, specs, config)
    if not spec:
        return None
    places = (p.get("location") or {}).get("places") or []
    remote = any((pl.get("city") or "").lower() == "remote" for pl in places) or bool(p.get("fullyRemote"))
    countries = [((pl.get("country") or {}).get("name") or "") for pl in places]
    cities = [pl.get("city") for pl in places if pl.get("city") and pl.get("city").lower() != "remote"]
    sal = p.get("salary") or {}
    tiles = [t.get("value", "") for t in (p.get("tiles") or {}).get("values", [])]
    lvl = "/".join(dict.fromkeys(LEVELS.get(str(s).lower(), "") for s in p.get("seniority") or [] if LEVELS.get(str(s).lower())))
    return vacancy(
        external_id=p["id"], url="https://nofluffjobs.com/job/" + (p.get("url") or p["id"]), title=title,
        company=p.get("name", ""), specialization=spec, level=lvl or detect_level(title),
        remote=remote, office=bool(cities) and not remote, cities=[] if remote else cities[:5],
        country=next((c for c in countries if c), "Poland"),
        salary=(salary_text(sal.get("from"), sal.get("to"), sal.get("currency", ""), sal.get("period", ""))
                + (f" {sal.get('type')}" if sal.get("type") else "")).strip(),
        skills=detect_skills(title + " " + " ".join(tiles), techs),
        published_at=epoch_to_iso(p.get("renewed") or p.get("posted")),
    )
