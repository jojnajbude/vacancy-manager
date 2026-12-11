#!/usr/bin/env python3
"""Пошук рекрутерів для вакансії — щоб написати їм follow-up особисто.

Два етапи:
  1. Опис вакансії: email, Telegram і посилання на LinkedIn, які компанія сама
     залишила в тексті. Безкоштовно й найточніше.
  2. Пошуковик (якщо задано ключ у SEARCH_API_KEY): профілі LinkedIn рекрутерів
     компанії. SEARCH_PROVIDER — serper (Google через serper.dev) або brave. Сам LinkedIn не парсимо — це
     заборонено його правилами.

    python3 parsers/recruiters.py --company "Forbytes" --title "Senior Node.js"
    python3 parsers/recruiters.py --company "Forbytes" --description-file vacancy.html --no-search
    echo '{"company": "...", "title": "...", "description": "..."}' | python3 parsers/recruiters.py --stdin

Друкує JSON: {"contacts": [...], "searched": true|false, "query": "...", "error": ""}.
Кожен контакт: name, role, email, telegram, linkedin, notes, source (description|search),
confidence (high|medium|low). Лише стандартна бібліотека.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import List, Optional

from common import _CTX, USER_AGENT, html_to_text, log

BRAVE_URL = "https://api.search.brave.com/res/v1/web/search"
SERPER_URL = "https://google.serper.dev/search"
PROVIDER_LABEL = {"brave": "Brave", "serper": "Google (Serper)"}
MAX_SEARCH_CONTACTS = 3

# ---------- Етап 1: опис вакансії ----------

EMAIL_RE = re.compile(r"(?<![\w.+-])[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}(?![\w-])")
TG_LINK_RE = re.compile(r"(?:https?://)?(?:t\.me|telegram\.me)/([A-Za-z][\w]{4,31})", re.I)
# @handle, якщо поруч слово «telegram/телеграм/tg» — інакше це може бути Instagram чи Twitter.
TG_AT_RE = re.compile(r"(?:telegram|телеграм|телеграмі|tg)[^@\n]{0,40}@([A-Za-z][\w]{4,31})\b", re.I)
LINKEDIN_RE = re.compile(r"(?:https?://)?(?:[a-z]{2,3}\.)?linkedin\.com/in/([\w%-]+)/?", re.I)

# Скриньки, на які не пишуть людині: служби підтримки, приватність, розсилки.
SKIP_EMAIL_PREFIXES = ("noreply", "no-reply", "donotreply", "privacy", "gdpr", "rodo", "iod", "dpo",
                       "support", "info@nofluffjobs", "abuse", "legal", "marketing", "sales", "newsletter")
SKIP_EMAIL_DOMAINS = ("djinni.co", "dou.ua", "nofluffjobs.com", "justjoin.it", "himalayas.app",
                      "example.com", "sentry.io")
GENERIC_EMAIL_PREFIXES = ("hr", "jobs", "job", "career", "careers", "recruitment", "recruiting", "hiring",
                          "talent", "cv", "rekrutacja", "praca", "people", "work")


def name_from_slug(slug: str) -> str:
    """«olena-kovalenko-1a2b3c» → «Olena Kovalenko»."""
    slug = urllib.parse.unquote(slug)
    parts = [p for p in re.split(r"[-_]", slug) if p and not re.search(r"\d", p)]
    return " ".join(p.capitalize() for p in parts[:3])


def from_description(description: str) -> List[dict]:
    text = html_to_text(description or "")
    # посилання в HTML теж: href="mailto:…", href="https://t.me/…"
    blob = text + "\n" + " ".join(re.findall(r'href="([^"]+)"', description or ""))
    out: List[dict] = []
    seen = set()

    for email in EMAIL_RE.findall(blob):
        e = email.lower().rstrip(".")
        local, _, domain = e.partition("@")
        if e in seen or domain.endswith(SKIP_EMAIL_DOMAINS) or e.startswith(SKIP_EMAIL_PREFIXES):
            continue
        if re.search(r"\.(png|jpe?g|gif|svg|webp)$", e):
            continue
        seen.add(e)
        generic = local.split(".")[0].split("+")[0] in GENERIC_EMAIL_PREFIXES
        out.append({
            "name": "" if generic else name_from_slug(local.replace(".", "-")),
            "role": "HR (загальна пошта)" if generic else "Recruiter",
            "email": e, "telegram": "", "linkedin": "",
        })

    for handle in TG_LINK_RE.findall(blob) + TG_AT_RE.findall(blob):
        h = "@" + handle
        if h.lower() in seen or handle.lower() in ("joinchat", "share", "s"):
            continue
        seen.add(h.lower())
        out.append({"name": "", "role": "Recruiter", "email": "", "telegram": h, "linkedin": ""})

    for slug in LINKEDIN_RE.findall(blob):
        url = f"https://www.linkedin.com/in/{slug.strip('/')}/"
        if url.lower() in seen:
            continue
        seen.add(url.lower())
        out.append({"name": name_from_slug(slug), "role": "Recruiter", "email": "", "telegram": "", "linkedin": url})

    for c in out:
        c.update(source="description", confidence="high",
                 notes="Знайдено автоматично: контакт з опису вакансії")
    return out


# ---------- Етап 2: пошук профілів LinkedIn ----------

LEGAL_SUFFIX_RE = re.compile(
    r"\b(sp\.?\s*z\s*o\.?\s*o\.?|spółka.*$|s\.?\s*a\.?|llc|ltd\.?|limited|inc\.?|gmbh|ag|b\.?v\.?|"
    r"ou|oü|tov|тов|corp\.?|corporation|group|company|co\.)\s*$", re.I)
RECRUITER_RE = re.compile(
    r"recruit|talent|\bhr\b|human resources|hiring|people partner|people & culture|sourc|headhunt|"
    r"рекрут|кадр|hr-|rekrut", re.I)


def clean_company(name: str) -> str:
    name = re.sub(r"\(.*?\)", "", name or "").strip(" ,.-")
    for _ in range(3):  # «Lumicode Sp. z o.o. Group» — знімаємо по одному суфіксу
        stripped = LEGAL_SUFFIX_RE.sub("", name).strip(" ,.-")
        if stripped == name or not stripped:
            break
        name = stripped
    return name


def norm(s: str) -> str:
    return re.sub(r"[^a-zа-яіїєґ0-9]+", " ", (s or "").lower()).strip()


def build_query(company: str) -> str:
    # Коротко: довгий ланцюжок OR Google часто зводить до нуля результатів.
    return f'site:linkedin.com/in "{company}" (recruiter OR "talent acquisition" OR HR)'


def brave_search(query: str, key: str, count: int = 10) -> List[dict]:
    url = BRAVE_URL + "?" + urllib.parse.urlencode({"q": query, "count": count})
    req = urllib.request.Request(url, headers={
        "Accept": "application/json", "X-Subscription-Token": key, "User-Agent": USER_AGENT,
    })
    try:
        with urllib.request.urlopen(req, timeout=20, context=_CTX) as resp:
            data = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", "replace")
        try:
            body = json.loads(body)["error"]["detail"]
        except Exception:
            body = body[:200]
        raise RuntimeError(f"Brave Search, HTTP {e.code}: {body}")
    return ((data.get("web") or {}).get("results")) or []


def serper_search(query: str, key: str, count: int = 10) -> List[dict]:
    # Безкоштовний тариф Serper відхиляє num > 10 («Query pattern not allowed for free accounts»).
    body = json.dumps({"q": query, "num": count}).encode("utf-8")
    req = urllib.request.Request(SERPER_URL, data=body, method="POST", headers={
        "Content-Type": "application/json", "X-API-KEY": key, "User-Agent": USER_AGENT,
    })
    try:
        with urllib.request.urlopen(req, timeout=20, context=_CTX) as resp:
            data = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", "replace")
        try:
            body = json.loads(body)["message"]
        except Exception:
            body = body[:200]
        raise RuntimeError(f"Serper, HTTP {e.code}: {body}")
    # до спільного вигляду: url, title, description
    return [{"url": r.get("link", ""), "title": r.get("title", ""), "description": r.get("snippet", "")}
            for r in data.get("organic") or []]


SEARCHERS = {"brave": brave_search, "serper": serper_search}


def parse_profile(result: dict) -> Optional[dict]:
    """Заголовок результату: «Olena K. – Talent Acquisition – Forbytes | LinkedIn»."""
    m = LINKEDIN_RE.search(result.get("url", ""))
    if not m:
        return None
    title = html_to_text(result.get("title", ""))
    title = re.sub(r"\s*[|·]\s*LinkedIn.*$", "", title, flags=re.I)
    parts = [p.strip() for p in re.split(r"\s+[-–—|]\s+", title) if p.strip()]
    name = parts[0] if parts else name_from_slug(m.group(1))
    headline = " – ".join(parts[1:])
    return {
        "name": name,
        "headline": headline,
        "snippet": html_to_text(result.get("description", "")),
        "linkedin": f"https://www.linkedin.com/in/{m.group(1).strip('/')}/",
    }


LEGAL_WORDS = {"sp", "s.a.", "sa", "llc", "ltd", "inc", "gmbh", "ag", "bv", "corp", "group", "spółka", "s.a"}
PRESENT_RE = re.compile(r"present|current|now|зараз|дотепер|obecnie|heute|actualidad", re.I)
# «Feb. 2018 – Sept. 2018», «2019 - 2021»: діапазон, що закінчився
PAST_RANGE_RE = re.compile(r"\b(?:19|20)\d\d\s*[–—-]\s*(?:[^\W\d]+\.?\s*)?(?:19|20)\d\d\b")


def recruiter_at_company(text: str, company: str) -> str:
    """Роль з тексту («Recruitment Manager — DOIT Software»), якщо в ньому є «<роль рекрутера> … at|@|w|в <Компанія>» про теперішню роботу.

    Назва має стояти після роздільника, а не всередині чужої назви («G's Fresh Beetroot»),
    і за нею не може йти інше слово з великої літери («Univio Consultants» — інша
    компанія), крім юридичної форми («Braver IT S.A.»). "" — не знайдено.
    """
    pat = re.compile(r"(?:\bat|@|\bw|\bв|\bu|[–—\-|·,.:;(])\s*(" + re.escape(company) + r")\b", re.I)
    for m in pat.finditer(text):
        after = text[m.end():m.end() + 25]
        nxt = re.match(r"\s+([A-ZА-ЯІЇЄҐ][\w.&'-]*)", after)
        if nxt and nxt.group(1).lower().rstrip(",") not in LEGAL_WORDS:
            continue
        before = text[max(0, m.start() - 70):m.start()]
        if not RECRUITER_RE.search(before):
            continue
        tail = text[m.end():m.end() + 60]
        if PAST_RANGE_RE.search(tail) and not PRESENT_RE.search(tail):
            continue  # там уже не працює
        if re.search(r"\b(ex|former|previously|колишн\w*)\W*$", before.split("·")[-1], re.I):
            continue
        role = re.split(r"[·;|•]", before.rstrip(" .,–—-:@(").removesuffix(" at").removesuffix(" w"))[-1]
        role = re.sub(r"\s+(at|w|в|u)$", "", role.strip(" .,–—-:@("), flags=re.I).strip()
        return f"{role} — {m.group(1)}" if role else m.group(1)
    return ""


def run_search(provider: str, key: str, cname: str) -> tuple[str, List[dict]]:
    query = build_query(cname)
    results = SEARCHERS[provider](query, key)
    if not results:  # лапки й дужки іноді дають нуль — пробуємо простіше
        query = f"site:linkedin.com/in {cname} recruiter"
        results = SEARCHERS[provider](query, key)
    return query, results


def from_search(company: str, key: str, provider: str = "brave") -> tuple[str, List[dict]]:
    cname = clean_company(company)
    if not cname:
        return "", []
    query, results = run_search(provider, key, cname)
    scored = []
    seen = set()
    for r in results:
        p = parse_profile(r)
        if not p or p["linkedin"].lower() in seen:
            continue
        seen.add(p["linkedin"].lower())
        # Заголовок профілю — теперішня посада, тому вона важить більше за фрагмент сторінки.
        role = recruiter_at_company(p["headline"], cname)
        rank = 0
        if not role:
            role, rank = recruiter_at_company(p["snippet"], cname), 1
        if not role:
            continue  # не рекрутер, інша компанія або колишнє місце роботи
        p["role"] = p["headline"] if rank == 0 else role
        scored.append((rank, len(scored), p))
    scored.sort(key=lambda x: (x[0], x[1]))  # порядок пошуковика — всередині групи

    out = []
    for rank, _, p in scored[:MAX_SEARCH_CONTACTS]:
        out.append({
            "name": p["name"][:80], "role": (p["role"] or "Recruiter")[:120],
            "email": "", "telegram": "", "linkedin": p["linkedin"],
            "source": "search", "confidence": "medium" if rank == 0 else "low",
            "notes": f"Знайдено автоматично: пошук LinkedIn через {PROVIDER_LABEL[provider]} — "
                     + ("рекрутер компанії за заголовком профілю" if rank == 0 else "рекрутер компанії за текстом профілю")
                     + ", перевір профіль, перш ніж писати",
        })
    return query, out


# ---------- Головне ----------

def find(company: str, title: str, description: str, key: str, search: bool = True, provider: str = "brave") -> dict:
    contacts = from_description(description)
    res = {"contacts": contacts, "searched": False, "query": "", "error": ""}
    if search and key and company:
        try:
            res["query"], found = from_search(company, key, provider)
            res["searched"] = True
            contacts.extend(found)
        except Exception as e:  # пошук не обов'язковий — контакти з опису лишаються
            log(f"[recruiters] {e}")
            res["error"] = str(e)
    return res


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--stdin", action="store_true", help="JSON {company, title, description} зі stdin")
    ap.add_argument("--company", default="")
    ap.add_argument("--title", default="")
    ap.add_argument("--description-file", help="HTML або текст опису вакансії")
    ap.add_argument("--no-search", action="store_true", help="лише опис, без пошуковика")
    args = ap.parse_args()

    if args.stdin:
        d = json.load(sys.stdin)
        company, title, description = d.get("company", ""), d.get("title", ""), d.get("description", "")
    else:
        company, title = args.company, args.title
        description = open(args.description_file, encoding="utf-8").read() if args.description_file else ""

    key = os.environ.get("SEARCH_API_KEY", "").strip()
    provider = os.environ.get("SEARCH_PROVIDER", "").strip().lower() or "brave"
    if provider not in SEARCHERS:
        print(json.dumps({"contacts": [], "searched": False, "query": "", "error": f"невідомий провайдер пошуку: {provider}"}))
        return 2
    print(json.dumps(find(company, title, description, key, not args.no_search, provider), ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
