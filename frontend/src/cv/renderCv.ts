/**
 * Markdown-CV від агента → самодостатній HTML (A4, дві колонки) для друку в PDF.
 *
 * Розуміє і новий формат (# Ім'я / ## Розділ / ### Посада — Компанія), і старіший,
 * де розділи — «### **SUMMARY**», а посади — «#### **Role**». Ліва колонка —
 * навички, мови, освіта, сертифікати; права — резюме, досвід, проєкти.
 */

export interface CvRenderOptions {
  /** Посилання з оригінального CV: підставляються, якщо агент написав «LinkedIn» без адреси. */
  knownLinks?: string[]
  /** <title> документа — його ж Chrome бере за назву PDF при «Зберегти як PDF». */
  docTitle?: string
}

interface Section {
  title: string
  lines: string[]
}

const SIDE = /^(skills|technical skills|core skills|key skills|tech stack|technologies|tools|languages|education|certifications?|certificates|courses|links|contacts?|interests|soft skills)$/i

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
const stripMd = (s: string) => s.replace(/\*\*|__/g, '').replace(/^\*(.*)\*$/, '$1').trim()
const prettyUrl = (u: string) => u.replace(/^mailto:/, '').replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '')

/** Інлайн-розмітка: **жирний**, *курсив*, [текст](url), голі URL і пошта стають посиланнями. */
function inline(src: string): string {
  const links: string[] = []
  const keep = (html: string) => `\u0000${links.push(html) - 1}\u0000`
  let s = src.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (_, t, u) => keep(`<a href="${esc(u)}">${esc(t)}</a>`))
  s = s.replace(/\bhttps?:\/\/[^\s|)]+/g, (u) => keep(`<a href="${esc(u)}">${esc(prettyUrl(u))}</a>`))
  s = s.replace(/\b[\w.+-]+@[\w-]+\.[\w.-]+\b/g, (m) => keep(`<a href="mailto:${esc(m)}">${esc(m)}</a>`))
  s = esc(s)
    .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
    .replace(/__(.+?)__/g, '<strong>$1</strong>')
    .replace(/(^|[^*\w])\*(?!\s)(.+?)\*(?!\w)/g, '$1<em>$2</em>')
  return s.replace(/\u0000(\d+)\u0000/g, (_, i) => links[Number(i)])
}

/** Тіло розділу: абзаци, списки, підзаголовки (### або рядок з самого жирного тексту), рядки *дат*. */
function block(lines: string[], subLevel: number): string {
  let html = ''
  let list: string[] = []
  let para: string[] = []
  const flush = () => {
    if (list.length) html += `<ul>${list.map((li) => `<li>${inline(li)}</li>`).join('')}</ul>`
    if (para.length) html += `<p>${inline(para.join(' '))}</p>`
    list = []
    para = []
  }
  for (const raw of lines) {
    const line = raw.trim()
    if (!line || /^(-{3,}|\*{3,}|_{3,})$/.test(line)) {
      flush()
      continue
    }
    const h = line.match(/^(#{2,6})\s+(.*)$/)
    const boldOnly = /^\*\*[^*]+\*\*:?$/.test(line)
    if ((h && h[1].length >= subLevel) || boldOnly) {
      flush()
      const text = stripMd(h ? h[2] : line).replace(/:$/, '')
      const [role, org] = text.split(/\s+[—–]\s+|\s+\|\s+|\s+@\s+|\s+at\s+(?=[A-Z])/, 2)
      html += `<h3>${inline(role)}${org ? ` <span class="org">${inline(org)}</span>` : ''}</h3>`
      continue
    }
    const bullet = line.match(/^(?:[-*•▪]|\d+[.)])\s+(.*)$/)
    if (bullet) {
      if (para.length) flush()
      list.push(bullet[1])
      continue
    }
    if (/^\*[^*].*\*$/.test(line) || /^_[^_].*_$/.test(line)) {
      flush()
      html += `<div class="meta">${inline(line.slice(1, -1))}</div>`
      continue
    }
    if (list.length) flush()
    para.push(line)
  }
  flush()
  return html
}

function contactItem(raw: string, knownLinks: string[]): string {
  const t = raw.trim()
  if (!t) return ''
  const md = t.match(/^\[([^\]]+)\]\(([^)\s]+)\)$/)
  if (md) return `<a href="${esc(md[2])}">${esc(prettyUrl(md[2]))}</a>`
  if (/^https?:\/\//.test(t)) return `<a href="${esc(t)}">${esc(prettyUrl(t))}</a>`
  if (/^[\w.+-]+@[\w-]+\.[\w.-]+$/.test(t)) return `<a href="mailto:${esc(t)}">${esc(t)}</a>`
  if (/^\+?[\d\s()-]{7,}$/.test(t)) return `<a href="tel:${esc(t.replace(/[^\d+]/g, ''))}">${esc(t)}</a>`
  // «LinkedIn» без адреси — беремо адресу з оригінального CV.
  const word = stripMd(t).toLowerCase()
  const hit = knownLinks.find((u) => word.length > 2 && u.toLowerCase().includes(word.replace(/\s+/g, '')))
  if (hit) return `<a href="${esc(hit)}">${esc(prettyUrl(hit))}</a>`
  return esc(stripMd(t))
}

export function parseCv(md: string) {
  const lines = md.replace(/\r/g, '').split('\n')
  let name = ''
  const header: string[] = []
  const sections: Section[] = []
  // Рівень розділів: найменший рівень заголовків, крім # (ім'я).
  const levels = lines.map((l) => l.match(/^(#{2,6})\s/)?.[1].length).filter(Boolean) as number[]
  const secLevel = levels.length ? Math.min(...levels) : 2
  for (const line of lines) {
    const h = line.match(/^(#{1,6})\s+(.*)$/)
    if (h && h[1].length === 1 && !name) {
      name = stripMd(h[2])
      continue
    }
    if (h && h[1].length === secLevel) {
      sections.push({ title: stripMd(h[2]).replace(/:$/, ''), lines: [] })
      continue
    }
    if (sections.length) sections[sections.length - 1].lines.push(line)
    else header.push(line)
  }
  const head = header.map((l) => l.trim()).filter((l) => l && !/^(-{3,}|\*{3,})$/.test(l))
  if (!name && head.length) name = stripMd(head.shift()!)
  const isContact = (l: string) => /\||@|https?:\/\/|\+\d|\]\(/.test(l)
  const title = head.filter((l) => !isContact(l)).map(stripMd).join(' · ')
  const contacts = head.filter(isContact).flatMap((l) => l.split(/\s*[|•·]\s*/))
  return { name, title, contacts, sections, subLevel: secLevel + 1 }
}

/** Блок «Links:» з оригінального CV (його додає extract_text.py). */
export function linksFromOriginal(text: string): string[] {
  return Array.from(new Set(text.match(/https?:\/\/[^\s)]+/g) ?? []))
}

export function buildCvHtml(md: string, opts: CvRenderOptions = {}): string {
  const cv = parseCv(md)
  const known = opts.knownLinks ?? []
  const sec = (s: Section) => {
    const body = block(s.lines, cv.subLevel)
    if (!body.trim()) return ''
    const title = s.title.charAt(0).toUpperCase() + s.title.slice(1).toLowerCase()
    return `<section><h2>${esc(title)}</h2>${body}</section>`
  }
  const side = cv.sections.filter((s) => SIDE.test(s.title.trim())).map(sec).join('')
  const main = cv.sections.filter((s) => !SIDE.test(s.title.trim())).map(sec).join('')
  const contacts = cv.contacts.map((c) => contactItem(c, known)).filter(Boolean)

  return `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<title>${esc(opts.docTitle ?? `${cv.name} — CV`)}</title>
<style>${CSS}</style></head>
<body>
<header>
  <h1>${esc(cv.name)}</h1>
  ${cv.title ? `<div class="role">${esc(cv.title)}</div>` : ''}
  ${contacts.length ? `<div class="contacts">${contacts.map((c) => `<span>${c}</span>`).join('')}</div>` : ''}
</header>
<div class="cols">
  <aside>${side}</aside>
  <main>${main}</main>
</div>
</body></html>`
}

const CSS = `
@page { size: A4; margin: 13mm 0 13mm 0; }
@page :first { margin-top: 0; }
* { box-sizing: border-box; }
html, body { margin: 0; padding: 0; }
body {
  font-family: "Helvetica Neue", Helvetica, Arial, sans-serif; font-size: 9.4pt; line-height: 1.48; color: #1f1b2b;
  -webkit-print-color-adjust: exact; print-color-adjust: exact;
}
a { color: inherit; text-decoration: none; }
header { padding: 14mm 15mm 7mm; border-bottom: 2.4pt solid #4a27b0; }
h1 { font-size: 25pt; line-height: 1.05; margin: 0; letter-spacing: -.4pt; color: #15121d; font-weight: 800; }
.role { font-size: 12pt; color: #4a27b0; font-weight: 700; margin-top: 4pt; }
.contacts { display: flex; flex-wrap: wrap; gap: 3pt 0; margin-top: 7pt; font-size: 8.8pt; color: #4b4560; }
.contacts span:not(:last-child)::after { content: "•"; color: #b3a6dd; margin: 0 7pt; }
.contacts a { color: #2f1a85; border-bottom: .6pt solid #c9bdf0; }
.cols { display: grid; grid-template-columns: 66mm 1fr; }
aside { padding: 7mm 6mm 0 14mm; }
main { padding: 7mm 15mm 0 7mm; border-left: .8pt solid #e3ddf3; }
section { margin-bottom: 8pt; }
h2 {
  font-size: 8.6pt; text-transform: uppercase; letter-spacing: 1.1pt; color: #4a27b0; font-weight: 800;
  margin: 0 0 6pt; padding-bottom: 3pt; border-bottom: .8pt solid #e3ddf3; break-after: avoid;
}
h3 { font-size: 10.2pt; margin: 9pt 0 1pt; color: #15121d; font-weight: 700; break-after: avoid; }
section > h3:first-of-type { margin-top: 0; }
h3 .org { color: #4a27b0; font-weight: 700; }
h3 .org::before { content: "— "; color: #9a8fc0; font-weight: 400; }
.meta { font-size: 8.6pt; color: #6b6480; font-style: italic; margin-bottom: 3pt; break-after: avoid; }
p { margin: 0 0 5pt; }
ul { margin: 2pt 0 5pt; padding: 0; list-style: none; }
li { position: relative; padding-left: 10pt; margin-bottom: 2.6pt; break-inside: avoid; }
li::before { content: ""; position: absolute; left: 1.5pt; top: .58em; width: 3.4pt; height: 3.4pt; border-radius: 50%; background: #7a52f0; }
strong { color: #15121d; font-weight: 700; }
em { color: #4b4560; }
aside { font-size: 8.6pt; line-height: 1.42; }
aside section { margin-bottom: 7pt; }
aside li { padding-left: 0; margin-bottom: 4.2pt; }
aside li::before { display: none; }
aside li strong { display: block; color: #2f1a85; font-size: 8.4pt; text-transform: uppercase; letter-spacing: .3pt; margin-bottom: .5pt; }
aside h3 { font-size: 9.4pt; margin-top: 6pt; }
aside h3 .org { display: block; font-weight: 600; }
aside h3 .org::before { content: ""; }
@media screen {
  body { background: #e9e6f0; }
  body > * { max-width: 210mm; margin-left: auto; margin-right: auto; background: #fff; }
  header { margin-top: 10mm; }
  .cols { padding-bottom: 12mm; margin-bottom: 10mm; }
}
`
