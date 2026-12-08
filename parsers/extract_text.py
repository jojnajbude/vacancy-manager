#!/usr/bin/env python3
"""Витягує текст із CV (PDF, DOCX, TXT, MD) — для агента адаптації резюме.
PDF: pypdf (pip install pypdf) або утиліта pdftotext, якщо встановлена."""
import re
import shutil
import subprocess
import sys
import zipfile


def from_pdf(path: str) -> str:
    try:
        from pypdf import PdfReader  # type: ignore

        return "\n".join((p.extract_text() or "") for p in PdfReader(path).pages)
    except ImportError:
        pass
    if shutil.which("pdftotext"):
        return subprocess.run(["pdftotext", "-layout", path, "-"], capture_output=True, text=True).stdout
    return ""


def from_docx(path: str) -> str:
    with zipfile.ZipFile(path) as z:
        xml = z.read("word/document.xml").decode("utf-8", errors="replace")
    xml = re.sub(r"</w:p>", "\n", xml)
    xml = re.sub(r"<w:tab/>", "\t", xml)
    return re.sub(r"<[^>]+>", "", xml)


def links_pdf(path: str) -> list:
    """Посилання з PDF: текст «LinkedIn» часто веде на адресу, яка в самому тексті не видна."""
    try:
        from pypdf import PdfReader  # type: ignore
    except ImportError:
        return []
    out = []
    try:
        for page in PdfReader(path).pages:
            for a in page.get("/Annots") or []:
                act = a.get_object().get("/A")
                uri = act.get_object().get("/URI") if act else None
                if uri:
                    out.append(str(uri))
    except Exception:
        pass
    return out


def links_docx(path: str) -> list:
    try:
        with zipfile.ZipFile(path) as z:
            rels = z.read("word/_rels/document.xml.rels").decode("utf-8", errors="replace")
    except (KeyError, zipfile.BadZipFile):
        return []
    return re.findall(r'Target="([^"]+)"[^>]*TargetMode="External"', rels) + \
        re.findall(r'TargetMode="External"[^>]*Target="([^"]+)"', rels)


def links_section(text: str, links: list) -> str:
    """Блок «Links:» з адресами, яких ще немає в тексті (без tel:, mailto: — лише якщо пошти в тексті нема)."""
    seen, lines = set(), []
    for url in links:
        url = url.strip()
        if not url or url.startswith("tel:") or url in seen:
            continue
        seen.add(url)
        bare = url[len("mailto:"):] if url.startswith("mailto:") else url
        if bare in text or bare.rstrip("/") in text:
            continue
        lines.append("- " + bare)
    return ("\n\nLinks:\n" + "\n".join(lines)) if lines else ""


def main() -> None:
    path = sys.argv[1]
    low = path.lower()
    links = []
    if low.endswith(".pdf"):
        text = from_pdf(path)
        links = links_pdf(path)
    elif low.endswith(".docx"):
        text = from_docx(path)
        links = links_docx(path)
    else:
        with open(path, encoding="utf-8", errors="replace") as f:
            text = f.read()
    text = re.sub(r"\n{3,}", "\n\n", text).strip()
    print(text + links_section(text, links))


if __name__ == "__main__":
    main()
