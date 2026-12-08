"""Кар'єрні сторінки компаній через публічні API систем найму (Ashby, Greenhouse, Lever, Recruitee).

Список компаній — careers_companies у config.json: {"name", "ats", "board"}. Беремо лише вакансії,
назва яких підходить під увімкнені спеціалізації (title_keywords)."""
from __future__ import annotations

import html
import time
from typing import Dict, List

from common import (
    classify_title, detect_english, detect_experience, detect_level, detect_skills, epoch_to_iso, html_to_text,
    http_json, log, place_info, salary_text, vacancy,
)

SOURCE = "careers"


def _ashby(board: str) -> List[dict]:
    d = http_json(f"https://api.ashbyhq.com/posting-api/job-board/{board}?includeCompensation=true")
    out = []
    for j in d.get("jobs", []):
        if j.get("isListed") is False:
            continue
        locs = [j.get("location") or ""] + [(x or {}).get("location", "") for x in j.get("secondaryLocations") or []]
        if j.get("isRemote") or str(j.get("workplaceType", "")).lower() == "remote":
            locs.append("Remote")
        comp = j.get("compensation") or {}
        out.append({
            "id": j.get("id"), "title": j.get("title", ""), "url": j.get("jobUrl", ""), "locations": locs,
            "description": j.get("descriptionHtml", ""), "published": j.get("publishedAt", ""),
            "salary": comp.get("compensationTierSummary", "") if j.get("shouldDisplayCompensationOnJobPostings") else "",
        })
    return out


def _greenhouse(board: str) -> List[dict]:
    d = http_json(f"https://boards-api.greenhouse.io/v1/boards/{board}/jobs?content=true")
    return [{
        "id": j.get("id"), "title": j.get("title", ""), "url": j.get("absolute_url", ""),
        "locations": [(j.get("location") or {}).get("name", "")],
        "description": html.unescape(j.get("content", "")),
        "published": j.get("first_published") or j.get("updated_at", ""), "salary": "",
    } for j in d.get("jobs", [])]


def _lever(board: str) -> List[dict]:
    d = http_json(f"https://api.lever.co/v0/postings/{board}?mode=json")
    out = []
    for j in d:
        cat = j.get("categories") or {}
        locs = [cat.get("location") or ""] + list(cat.get("allLocations") or [])
        if str(j.get("workplaceType", "")).lower() == "remote":
            locs.append("Remote")
        parts = [j.get("description", "")]
        for lst in j.get("lists") or []:
            parts.append(f"<h3>{lst.get('text', '')}</h3><ul>{lst.get('content', '')}</ul>")
        parts.append(j.get("additional", ""))
        sal = j.get("salaryRange") or {}
        out.append({
            "id": j.get("id"), "title": j.get("text", ""), "url": j.get("hostedUrl", ""), "locations": locs,
            "description": "".join(parts), "published": epoch_to_iso(j.get("createdAt")),
            "salary": salary_text(sal.get("min"), sal.get("max"), sal.get("currency", ""), sal.get("interval", "")),
        })
    return out


def _recruitee(board: str) -> List[dict]:
    d = http_json(f"https://{board}.recruitee.com/api/offers/")
    out = []
    for j in d.get("offers", []):
        locs = [j.get("location") or "", j.get("country") or ""]
        if j.get("remote"):
            locs.append("Remote")
        out.append({
            "id": j.get("id"), "title": j.get("title", ""), "url": j.get("careers_url", ""), "locations": locs,
            "description": (j.get("description") or "") + (j.get("requirements") or ""),
            "published": (j.get("published_at") or "").replace(" ", "T")[:19] + "Z" if j.get("published_at") else "",
            "salary": "",
        })
    return out


ATS = {"ashby": _ashby, "greenhouse": _greenhouse, "lever": _lever, "recruitee": _recruitee}


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    techs = config.get("technologies", [])
    delay = float(config.get("request_delay_seconds", 1.0))
    companies = config.get("careers_companies", [])
    out: Dict[str, Dict] = {}
    ok, failed = 0, 0
    for c in companies:
        ats, board, name = c.get("ats", ""), c.get("board", ""), c.get("name", "") or c.get("board", "")
        if ats not in ATS or not board:
            log(f"[careers] {name}: невідома система найму «{ats}»")
            continue
        try:
            jobs = ATS[ats](board)
        except Exception as e:
            log(f"[careers] {name} ({ats}/{board}): {e}")
            failed += 1
            continue
        ok += 1
        mine = 0
        for j in jobs:
            spec = classify_title(j["title"], specs, config)
            if not spec or not j.get("id"):
                continue
            mine += 1
            text = html_to_text(j["description"])
            place = place_info(*j["locations"])
            ext = f"{ats}:{board}:{j['id']}"
            out[ext] = vacancy(
                external_id=ext, url=j["url"], title=j["title"].strip(), company=name, specialization=spec,
                level=detect_level(j["title"], text), remote=place["remote"], office=place["office"],
                cities=place["cities"], country=place["country"], salary=j["salary"],
                skills=detect_skills(j["title"] + "\n" + text, techs), description=j["description"],
                experience=detect_experience(text), english=detect_english(text), published_at=j["published"],
            )
        log(f"[careers] {name}: {len(jobs)} вакансій, під фільтр за назвою {mine}")
        time.sleep(delay / 2)
    if failed and not ok:
        raise RuntimeError(f"жодна кар'єрна сторінка не завантажилась ({failed} помилок)")
    return list(out.values())
