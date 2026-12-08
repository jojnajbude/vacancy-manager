"""DOU.ua — RSS-стрічки вакансій за категоріями (jobs.dou.ua/vacancies/feeds)."""
from __future__ import annotations

import re
import urllib.parse
from typing import Dict, List

from common import (
    COUNTRIES, UA_CITIES, detect_english, detect_experience, detect_level, detect_skills, html_to_text, http_get, log,
    parse_rss, rfc822_to_iso, strip_query,
)

SOURCE = "dou"
FEED = "https://jobs.dou.ua/vacancies/feeds/"
EXP_TO_LEVEL = {"0-1": "junior", "1-3": "junior/middle", "3-5": "middle/senior", "5plus": "senior"}

SALARY_RE = re.compile(r"(\$|€|грн|uah|usd)", re.I)


REGION_RE = re.compile(r"(област[ьі]|обл\.?|region|oblast)$", re.I)


def _norm(s: str) -> str:
    return re.sub(r"[^a-zа-яіїєґ0-9]", "", s.lower())


def _slug_matches(name: str, slug: str) -> bool:
    """Чи схожа назва компанії на її slug з посилання DOU (beetroot ↔ Beetroot, epam-systems ↔ EPAM Systems)."""
    n, s = _norm(name), _norm(slug)
    return bool(n) and bool(s) and (n == s or s.startswith(n) or n.startswith(s))


def parse_title(raw: str, slug: str = "") -> Dict:
    """'Junior Fullstack Engineer в Softjourn, від $1000, Івано-Франківськ, віддалено'
    -> посада, компанія, зарплата, міста, віддалено, країна.
    slug — компанія з посилання вакансії (jobs.dou.ua/companies/<slug>/…), допомагає
    відрізнити назву компанії від міст, яких немає в словнику."""
    title = raw.replace("\xa0", " ").strip()
    position, sep, rest = title.partition(" в ")
    if not sep:
        return {"title": title, "company": "", "salary": "", "cities": [], "remote": False, "country": "Ukraine"}
    parts = [p.strip() for p in rest.split(",") if p.strip()]
    cities: List[str] = []
    salary, remote, country = "", False, "Ukraine"
    # Ідемо з кінця: локації і зарплата стоять після назви компанії
    while len(parts) > 1:
        p = parts[-1]
        low = p.lower()
        if low in ("віддалено", "remote"):
            remote = True
        elif low == "за кордоном":
            country = "Abroad"
        elif low in UA_CITIES:
            cities.insert(0, UA_CITIES[low])
        elif low in COUNTRIES:
            country = COUNTRIES[low]
        elif re.search(r"\(([^)]+)\)$", p):  # 'Дубай (ОАЕ)', 'Варшава (Польща)'
            country = re.search(r"\(([^)]+)\)$", p).group(1)
            cities.insert(0, p.split("(")[0].strip())
        elif REGION_RE.search(p):  # 'Дніпропетровська область'
            cities.insert(0, p)
        elif SALARY_RE.search(p) and re.search(r"\d", p) or re.match(r"(від|до)\s*\d", low):
            salary = p
        else:
            break
        parts.pop()
    # Лишилось кілька частин, і перша збігається з компанією з посилання — решта це міста,
    # яких немає в словнику ('Beetroot, Кременчук').
    if len(parts) > 1 and slug:
        # Найдовший початок, що збігається зі slug: 'Acme, Inc.' ↔ acme-inc лишається цілим.
        exact = [k for k in range(len(parts), 0, -1) if _norm(", ".join(parts[:k])) == _norm(slug)]
        loose = [k for k in range(len(parts), 0, -1) if _slug_matches(", ".join(parts[:k]), slug)]
        k = (exact or loose or [0])[0]
        if k:
            cities = parts[k:] + cities
            parts = parts[:k]
    return {
        "title": position.strip(),
        "company": ", ".join(parts).strip(),
        "salary": salary,
        "cities": cities,
        "remote": remote,
        "country": country,
    }


def feed_url(entry: str, exp: str) -> str:
    params = {}
    if entry.startswith("search:"):
        params["search"] = entry[len("search:"):]
    else:
        params["category"] = entry
    if exp:
        params["exp"] = exp
    return FEED + "?" + urllib.parse.urlencode(params)


def fetch(filters: dict, config: dict, known_ids: set) -> List[Dict]:
    specs = filters.get("specializations") or list(config["specializations"].keys())
    levels = filters.get("levels") or []
    exps: List[str] = []
    for lvl in levels:
        for e in config.get("dou_experience", {}).get(lvl, []):
            if e not in exps:
                exps.append(e)
    if not exps:
        exps = [""]

    techs = config.get("technologies", [])
    seen: Dict[str, Dict] = {}
    ok_feeds, failed_feeds = 0, 0
    for spec in specs:
        entries = config["specializations"].get(spec, {}).get("dou", [])
        for entry in entries:
            for exp in exps:
                url = feed_url(entry, exp)
                try:
                    items = parse_rss(http_get(url))
                except Exception as e:
                    log(f"[dou] {url}: {e}")
                    failed_feeds += 1
                    continue
                ok_feeds += 1
                log(f"[dou] {entry} exp={exp or 'any'}: {len(items)}")
                for it in items:
                    m = re.search(r"/vacancies/(\d+)", it["link"])
                    if not m:
                        continue
                    ext_id = m.group(1)
                    if ext_id in seen:
                        continue
                    slug = re.search(r"/companies/([^/]+)/", it["link"])
                    t = parse_title(it["title"], slug.group(1) if slug else "")
                    text = html_to_text(it["description"])
                    level = detect_level(t["title"], text, fallback=EXP_TO_LEVEL.get(exp, ""))
                    seen[ext_id] = {
                        "external_id": ext_id,
                        "url": strip_query(it["link"]),
                        "title": t["title"],
                        "company": t["company"],
                        "specialization": spec,
                        "level": level,
                        "remote": t["remote"],
                        "office": bool(t["cities"]),
                        "cities": t["cities"],
                        "country": t["country"],
                        "salary": t["salary"],
                        "skills": detect_skills(t["title"] + "\n" + text, techs),
                        "description": it["description"],
                        "experience": detect_experience(text),
                        "english": detect_english(text),
                        "published_at": rfc822_to_iso(it["pubDate"]),
                    }
    if failed_feeds and not ok_feeds:
        raise RuntimeError(f"жодна RSS-стрічка не завантажилась ({failed_feeds} помилок)")
    return list(seen.values())
