"""Спільні утиліти для парсерів: HTTP, RSS, витяг рівня, стеку, формату роботи."""
from __future__ import annotations

import html
import json
import re
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from datetime import timezone
from email.utils import parsedate_to_datetime
from typing import Iterable, List, Optional

USER_AGENT = (
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 "
    "(KHTML, like Gecko) Chrome/124.0 Safari/537.36 VacancyManager/1.0"
)


def _ssl_context() -> ssl.SSLContext:
    # Python з python.org на macOS часто не бачить системних сертифікатів — беремо certifi, якщо є.
    try:
        import certifi  # type: ignore

        return ssl.create_default_context(cafile=certifi.where())
    except Exception:
        return ssl.create_default_context()


_CTX = _ssl_context()


def log(*args) -> None:
    print(*args, file=sys.stderr, flush=True)


def http_get(url: str, retries: int = 2, timeout: int = 30) -> str:
    last: Optional[Exception] = None
    for attempt in range(retries + 1):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept-Language": "uk,en;q=0.8"})
            with urllib.request.urlopen(req, timeout=timeout, context=_CTX) as resp:
                charset = resp.headers.get_content_charset() or "utf-8"
                return resp.read().decode(charset, errors="replace")
        except urllib.error.HTTPError as e:
            last = e
            if e.code in (403, 404):
                break
        except Exception as e:  # мережа, таймаут
            last = e
        time.sleep(2 * (attempt + 1))
    raise RuntimeError(f"GET {url}: {last}")


def parse_rss(xml_text: str) -> List[dict]:
    root = ET.fromstring(xml_text.encode("utf-8"))
    items = []
    for it in root.iter("item"):
        def t(tag: str) -> str:
            el = it.find(tag)
            return (el.text or "").strip() if el is not None else ""

        items.append({
            "title": html.unescape(t("title")),
            "link": t("link"),
            "description": t("description"),
            "pubDate": t("pubDate"),
            "categories": [(c.text or "").strip() for c in it.findall("category") if (c.text or "").strip()],
        })
    return items


def rfc822_to_iso(s: str) -> str:
    try:
        return parsedate_to_datetime(s).astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    except Exception:
        return ""


def strip_query(url: str) -> str:
    p = urllib.parse.urlsplit(url)
    return urllib.parse.urlunsplit((p.scheme or "https", p.netloc, p.path, "", ""))


TAG_RE = re.compile(r"<[^>]+>")


def html_to_text(s: str) -> str:
    s = re.sub(r"(?i)<br\s*/?>|</p>|</li>|</h\d>", "\n", s)
    s = TAG_RE.sub(" ", s)
    s = html.unescape(s)
    s = re.sub(r"[ \t\xa0]+", " ", s)
    return re.sub(r"\n\s*\n+", "\n", s).strip()


# ---------- Рівень ----------

LEVEL_PATTERNS = [
    ("trainee", r"\b(trainee|intern(ship)?|стаж[ую]?[ре]|стажист|стажування)\b"),
    ("junior", r"\b(junior|джун|jun)\b"),
    ("middle", r"\b(middle|mid-level|mid)\b"),
    ("senior", r"\b(senior|sr\.?)\b"),
    ("lead", r"\b(lead|team ?lead|tech ?lead|head of|principal|architect)\b"),
]


def detect_level(title: str, text: str = "", fallback: str = "") -> str:
    """Повертає рівні через "/", напр. "junior/middle". Порожньо — невідомо."""
    found = [lvl for lvl, pat in LEVEL_PATTERNS if re.search(pat, title, re.I)]
    if "trainee" in found and "junior" in found:
        found.remove("trainee")
    if found:
        return "/".join(found)
    years = detect_years(text)
    if years is not None:
        if years < 1:
            return "junior"
        if years < 2:
            return "junior"
        if years < 3:
            return "junior/middle"
        if years < 5:
            return "middle"
        return "senior"
    return fallback


def detect_years(text: str) -> Optional[float]:
    t = text.lower()
    if re.search(r"(без досвіду|no experience|no commercial experience|without experience)", t):
        return 0
    m = re.search(r"(\d+(?:[.,]\d)?)\s*\+?\s*(?:years?|рок|років|роки|yrs)", t)
    if m:
        try:
            return float(m.group(1).replace(",", "."))
        except ValueError:
            return None
    return None


ENGLISH_RE = re.compile(
    r"\b(A1|A2|B1|B2|C1|C2|Pre[- ]?Intermediate|Upper[- ]?Intermediate|Intermediate|Advanced|Fluent|Elementary)\b", re.I
)


def detect_english(text: str) -> str:
    m = re.search(r"(?:english|англійськ\w*)[^.\n]{0,60}", text, re.I)
    scope = m.group(0) if m else text
    m2 = ENGLISH_RE.search(scope)
    return m2.group(1) if m2 else ""


def detect_experience(text: str) -> str:
    m = re.search(r"(\d+(?:[.,]\d)?\s*\+?\s*(?:years?|рок\w*|yrs))", text, re.I)
    if m:
        return m.group(1)
    if re.search(r"(без досвіду|no experience)", text, re.I):
        return "No experience"
    return ""


# ---------- Стек ----------

def _tech_pattern(name: str) -> re.Pattern:
    aliases = {
        "React.js": r"react(?:\.?js)?(?!\s*native)",
        "Next.js": r"next\.?js",
        "Vue.js": r"vue(?:\.?js)?",
        "Node.js": r"node(?:\.?js)?",
        "Express.js": r"express(?:\.?js)?",
        "NestJS": r"nest\.?js",
        "Go": r"golang|go(?=\s*(?:lang|developer|engineer|,|/|\)))",
        "C#": r"c#|\.net",
        "REST API": r"rest(?:ful)?\s*api",
        "JavaScript": r"javascript|\bjs\b",
        "TypeScript": r"typescript|\bts\b",
        "PostgreSQL": r"postgres(?:ql)?",
        "Three.js": r"three\.?js",
        "Tailwind": r"tailwind",
        "WebSocket": r"web\s?sockets?",
    }
    pat = aliases.get(name, re.escape(name))
    return re.compile(r"(?<![\w.])(?:" + pat + r")(?![\w])", re.I)


_TECH_CACHE: dict = {}


def detect_skills(text: str, technologies: Iterable[str]) -> List[str]:
    out = []
    for tech in technologies:
        pat = _TECH_CACHE.setdefault(tech, _tech_pattern(tech))
        if pat.search(text):
            out.append(tech)
    return out


# ---------- Локація / формат ----------

UA_CITIES = {
    "київ": "Kyiv", "kyiv": "Kyiv", "kiev": "Kyiv",
    "львів": "Lviv", "lviv": "Lviv",
    "харків": "Kharkiv", "kharkiv": "Kharkiv",
    "одеса": "Odesa", "odesa": "Odesa", "odessa": "Odesa",
    "дніпро": "Dnipro", "dnipro": "Dnipro",
    "запоріжжя": "Zaporizhzhia", "zaporizhzhia": "Zaporizhzhia",
    "вінниця": "Vinnytsia", "vinnytsia": "Vinnytsia",
    "івано-франківськ": "Ivano-Frankivsk", "ivano-frankivsk": "Ivano-Frankivsk",
    "тернопіль": "Ternopil", "ternopil": "Ternopil",
    "луцьк": "Lutsk", "lutsk": "Lutsk",
    "рівне": "Rivne", "rivne": "Rivne",
    "ужгород": "Uzhhorod", "uzhhorod": "Uzhhorod",
    "чернівці": "Chernivtsi", "chernivtsi": "Chernivtsi",
    "хмельницький": "Khmelnytskyi", "khmelnytskyi": "Khmelnytskyi",
    "житомир": "Zhytomyr", "zhytomyr": "Zhytomyr",
    "полтава": "Poltava", "poltava": "Poltava",
    "черкаси": "Cherkasy", "cherkasy": "Cherkasy",
    "чернігів": "Chernihiv", "chernihiv": "Chernihiv",
    "суми": "Sumy", "sumy": "Sumy",
    "миколаїв": "Mykolaiv", "mykolaiv": "Mykolaiv",
    "херсон": "Kherson", "kherson": "Kherson",
    "кропивницький": "Kropyvnytskyi", "kropyvnytskyi": "Kropyvnytskyi",
    "кременчук": "Kremenchuk", "kremenchuk": "Kremenchuk",
    "кривий ріг": "Kryvyi Rih", "kryvyi rih": "Kryvyi Rih",
    "біла церква": "Bila Tserkva", "bila tserkva": "Bila Tserkva",
    "кам'янець-подільський": "Kamianets-Podilskyi", "кам’янець-подільський": "Kamianets-Podilskyi",
    "мукачево": "Mukachevo", "mukachevo": "Mukachevo",
    "дрогобич": "Drohobych", "drohobych": "Drohobych",
    "бровари": "Brovary", "brovary": "Brovary",
    "ірпінь": "Irpin", "irpin": "Irpin",
    "буча": "Bucha", "bucha": "Bucha",
    "краматорськ": "Kramatorsk", "kramatorsk": "Kramatorsk",
    "слов'янськ": "Sloviansk", "слов’янськ": "Sloviansk",
    "павлоград": "Pavlohrad", "кам'янське": "Kamianske", "кам’янське": "Kamianske",
    "умань": "Uman", "uman": "Uman", "бердичів": "Berdychiv", "ковель": "Kovel",
    "нововолинськ": "Novovolynsk", "калуш": "Kalush", "коломия": "Kolomyia", "стрий": "Stryi",
}

# Країни в заголовках DOU («Компанія, Cyprus», «…, Польща») — це локація, а не частина назви.
COUNTRIES = {
    "україна": "Ukraine", "ukraine": "Ukraine",
    "кіпр": "Cyprus", "cyprus": "Cyprus", "польща": "Poland", "poland": "Poland",
    "німеччина": "Germany", "germany": "Germany", "чехія": "Czechia", "czechia": "Czechia", "czech republic": "Czechia",
    "словаччина": "Slovakia", "slovakia": "Slovakia", "румунія": "Romania", "romania": "Romania",
    "болгарія": "Bulgaria", "bulgaria": "Bulgaria", "португалія": "Portugal", "portugal": "Portugal",
    "іспанія": "Spain", "spain": "Spain", "естонія": "Estonia", "estonia": "Estonia",
    "литва": "Lithuania", "lithuania": "Lithuania", "латвія": "Latvia", "latvia": "Latvia",
    "нідерланди": "Netherlands", "netherlands": "Netherlands", "велика британія": "UK", "uk": "UK", "united kingdom": "UK",
    "сша": "USA", "usa": "USA", "оае": "UAE", "uae": "UAE", "ізраїль": "Israel", "israel": "Israel",
    "грузія": "Georgia", "georgia": "Georgia", "молдова": "Moldova", "moldova": "Moldova",
    "угорщина": "Hungary", "hungary": "Hungary", "австрія": "Austria", "austria": "Austria",
    "швеція": "Sweden", "sweden": "Sweden", "фінляндія": "Finland", "finland": "Finland",
    "мальта": "Malta", "malta": "Malta", "сербія": "Serbia", "serbia": "Serbia", "хорватія": "Croatia", "croatia": "Croatia",
}

REMOTE_RE = re.compile(r"(віддален\w*|дистанційн\w*|remote|work from home|wfh|full[- ]?remote)", re.I)
OFFICE_RE = re.compile(r"(офіс\w*|office|гібрид\w*|hybrid|on-?site)", re.I)


def find_cities(text: str) -> List[str]:
    out = []
    low = text.lower()
    for key, city in UA_CITIES.items():
        if re.search(r"(?<![\w-])" + re.escape(key) + r"(?![\w-])", low) and city not in out:
            out.append(city)
    return out


def jsonld_job(page_html: str) -> Optional[dict]:
    """Шукає schema.org JobPosting у <script type="application/ld+json">."""
    for m in re.finditer(r'<script[^>]+application/ld\+json[^>]*>(.*?)</script>', page_html, re.S | re.I):
        try:
            data = json.loads(m.group(1).strip())
        except Exception:
            continue
        stack = data if isinstance(data, list) else [data]
        while stack:
            d = stack.pop()
            if isinstance(d, dict):
                t = d.get("@type")
                if t == "JobPosting" or (isinstance(t, list) and "JobPosting" in t):
                    return d
                if "@graph" in d and isinstance(d["@graph"], list):
                    stack.extend(d["@graph"])
            elif isinstance(d, list):
                stack.extend(d)
    return None


def _jsonld_texts(v) -> list:
    """Значення поля JSON-LD як список рядків: буває рядок, список (Djinni:
    "addressLocality": ["Київ"]) або об'єкт з name."""
    if v is None:
        return []
    if isinstance(v, dict):
        v = v.get("name")
    if isinstance(v, (list, tuple)):
        out = []
        for x in v:
            out.extend(_jsonld_texts(x))
        return out
    s = str(v).strip()
    return [s] if s else []


def jsonld_fields(job: dict) -> dict:
    out: dict = {}
    org = job.get("hiringOrganization")
    if isinstance(org, dict):
        names = _jsonld_texts(org.get("name"))
        out["company"] = names[0] if names else ""
    elif isinstance(org, str):
        out["company"] = "" if org.strip().lower() == "confidential" else org.strip()
    if str(job.get("jobLocationType", "")).upper() == "TELECOMMUTE":
        out["remote"] = True
    locs = job.get("jobLocation") or []
    if isinstance(locs, dict):
        locs = [locs]
    cities, country = [], ""
    for loc in locs:
        addr = (loc or {}).get("address") or {}
        if isinstance(addr, dict):
            for city in _jsonld_texts(addr.get("addressLocality")):
                city = UA_CITIES.get(city.lower(), city)
                if city not in cities:
                    cities.append(city)
            c = _jsonld_texts(addr.get("addressCountry"))
            if c and not country:
                country = c[0]
    if cities:
        out["cities"] = cities
        out["office"] = True
    if country:
        out["country"] = {"UA": "Ukraine", "Україна": "Ukraine"}.get(country, country)
    exp = job.get("experienceRequirements")
    if isinstance(exp, dict) and exp.get("monthsOfExperience") is not None:
        try:
            out["years"] = float(exp["monthsOfExperience"]) / 12
        except (TypeError, ValueError):
            pass
    return out
