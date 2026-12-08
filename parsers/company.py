#!/usr/bin/env python3
"""Інформація про компанію і відгуки з DOU — для оцінки компанії агентом.

    python3 parsers/company.py dou <slug>        # завантажити з jobs.dou.ua
    python3 parsers/company.py dou <slug> --company page.html --reviews reviews.html   # з файлів (для тестів)

Друкує JSON: назва, розмір, офіси, сайт, опис і відгуки (роль автора, дата,
текст, скільки людей підтримало, чи відповіла компанія, чи відгук з архіву).
Імена авторів не зберігаються. Лише стандартна бібліотека.
"""
from __future__ import annotations

import argparse
import html
import json
import re
import sys
import time
from datetime import date

from common import html_to_text, http_get

MONTHS = {
    "січня": 1, "лютого": 2, "березня": 3, "квітня": 4, "травня": 5, "червня": 6,
    "липня": 7, "серпня": 8, "вересня": 9, "жовтня": 10, "листопада": 11, "грудня": 12,
}
REPLY_RE = re.compile(r'class="b-comment\s+level-0"')
MAX_REVIEWS = 60          # найновіші; архів (старі відгуки) — після них
MAX_REVIEW_CHARS = 1500
MAX_ABOUT_CHARS = 3000


def text_of(fragment: str) -> str:
    return re.sub(r"\s+", " ", html.unescape(re.sub(r"<[^>]+>", " ", fragment))).strip()


def first(pattern: str, s: str, flags: int = re.S) -> str:
    m = re.search(pattern, s, flags)
    return m.group(1) if m else ""


def parse_date(s: str) -> str:
    """«30 липня 14:33» (поточний рік) або «12 березня 2023 11:53» → YYYY-MM-DD."""
    m = re.match(r"\s*(\d{1,2})\s+(\S+)(?:\s+(\d{4}))?", s)
    if not m or m.group(2) not in MONTHS:
        return ""
    today = date.today()
    year = int(m.group(3)) if m.group(3) else today.year
    try:
        d = date(year, MONTHS[m.group(2)], int(m.group(1)))
    except ValueError:
        return ""
    if not m.group(3) and d > today:  # «30 грудня» у січні — це минулий рік
        d = d.replace(year=year - 1)
    return d.isoformat()


def parse_company(page: str) -> dict:
    head = first(r'<div class="company-info">(.*?)</div>\s*<ul class="company-nav">', page)
    name = text_of(first(r"<h1[^>]*>(.*?)</h1>", head))
    size = first(r"</h1>\s*([^<]*?)\s*<div", head).strip()
    offices = text_of(first(r'<div class="offices[^"]*">(.*?)</div>', head))
    site = first(r'<div class="site">\s*<a href="([^"]+)"', head)
    about = ""
    m = re.search(r'<div class="b-typo">(.*?)<div class="cell m-hide">', page, re.S)
    if m:
        frag = re.sub(r"(?is)<(script|style)[^>]*>.*?</\1>", "", m.group(1))
        about = html_to_text(frag)[:MAX_ABOUT_CHARS]
    return {"name": name, "size": size, "offices": offices, "site": site, "about": about}


def parse_reviews(page: str) -> tuple[int, list[dict]]:
    total = int(first(r'id="lblCommentsCount">\s*(\d+)', page) or 0)
    archive_at = page.find('class="old-reviews"')
    reviews = []
    # Верхній рівень — class="b-comment " (з пробілом); відповіді — "b-comment level-0".
    starts = [m.start() for m in re.finditer(r'<div class="b-comment ">', page)]
    for i, start in enumerate(starts):
        chunk = page[start: starts[i + 1] if i + 1 < len(starts) else len(page)]
        own = REPLY_RE.split(chunk, 1)[0]  # без відповідей
        text = html_to_text(first(r'<div class="l-text b-typo">(.*?)</div>', own))
        if not text:
            continue
        role = text_of(first(r'<span class="prof">(.*?)</span>', own))
        when = text_of(first(r'class="comment-link"[^>]*>(.*?)</a>', own))
        supports = len(re.findall(r"<a user=", first(r'<div class="sup-users">(.*?)</div>', own)))
        replied = bool(REPLY_RE.search(chunk))
        reviews.append({
            "role": role,
            "date": parse_date(when),
            "text": text[:MAX_REVIEW_CHARS],
            "supports": supports,
            "company_replied": replied,
            "archived": archive_at >= 0 and start > archive_at,
        })
    fresh = sorted([r for r in reviews if not r["archived"]], key=lambda r: r["date"], reverse=True)
    old = sorted([r for r in reviews if r["archived"]], key=lambda r: r["date"], reverse=True)
    return total or len(reviews), (fresh + old)[:MAX_REVIEWS]


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("source", choices=["dou"])
    ap.add_argument("slug")
    ap.add_argument("--company", help="HTML сторінки компанії з файлу")
    ap.add_argument("--reviews", help="HTML сторінки відгуків з файлу")
    args = ap.parse_args()
    if not re.fullmatch(r"[\w.-]+", args.slug):
        print(json.dumps({"error": "bad slug"}))
        return 2

    base = f"https://jobs.dou.ua/companies/{args.slug}/"
    if args.company:
        page = open(args.company, encoding="utf-8").read()
    else:
        page = http_get(base)
    if args.reviews:
        rpage = open(args.reviews, encoding="utf-8").read()
    else:
        time.sleep(1)  # не смикаємо DOU двома запитами поспіль
        rpage = http_get(base + "reviews/")

    info = parse_company(page)
    total, reviews = parse_reviews(rpage)
    print(json.dumps({
        "source": "dou", "slug": args.slug, "url": base, **info,
        "reviews_total": total, "reviews": reviews,
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
