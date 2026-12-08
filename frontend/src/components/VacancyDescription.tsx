import { useMemo } from 'react'
import { sanitizeHtml } from '../util'

/**
 * Опис вакансії, розбитий на блоки («Про компанію», «Обов'язки», «Вимоги»…).
 * Сайти верстають заголовки по-різному: <h3>, абзац із самого жирного тексту,
 * рядок «Requirements:» між <br>, а списки — рядками з «—» чи «•». Тут усе
 * це зводиться до секцій із заголовком і нормальними списками.
 */

export type SectionKind = 'about' | 'role' | 'responsibilities' | 'requirements' | 'nice' | 'stack' | 'offer' | 'process' | 'other'

export interface DescSection {
  title: string
  kind: SectionKind
  html: string
  /** Підрозділ групи (тип узято з групового заголовка) */
  sub?: boolean
}

const KIND_LABEL: Record<SectionKind, string> = {
  about: 'Про компанію',
  role: 'Про роль',
  responsibilities: "Обов'язки",
  requirements: 'Вимоги',
  nice: 'Буде плюсом',
  stack: 'Стек',
  offer: 'Пропонують',
  process: 'Процес найму',
  other: '',
}

// Порядок важливий: «Nice to have skills» — це плюс, а не вимоги.
const KIND_RULES: [SectionKind, RegExp][] = [
  ['nice', /nice to have|nice-to-have|a plus|bonus|advantage|preferred|бажано|буде плюсом|буде перевагою|перевагою|будет плюсом|преимуществ/],
  ['stack', /stack|стек|технолог|^the tech$|^tools$/],
  ['offer', /offer|awaits|expect from (?!you)|sets us apart|cool to work|турбот|комфортн|інвестиц|даємо|чому варто|benefit|perks|why join|why us|why .*\?|love it|what we provide|what you.?ll get(?! to do)|what you get|compensation|health|wellbeing|well-being|learning|growth|пропону|запропону|отримаєш|умови|бенефіт|предлагаем|условия/],
  ['process', /interview|hiring|хайринг|apply|відгукнутися|reference check|expect when|recruitment|selection process|the process|process$|next steps|expect next|before you apply|етап|співбесід|відбір|процес найму|этапы|собеседован/],
  ['requirements', /requir|great fit|навичк|очікування|метч|для нас важливо|reqir|qualific|looking for|must have|must-have|you have|you bring|match if you|what we expect|expect from you|what matters|skills|experience|ideal candidate|about you|вимог|очікуєм|досвід|для тебе, якщо|що потрібно(?! робити)|ти маєш|від тебе|шукаємо|требован|ожидаем|ищем/],
  ['responsibilities', /responsib|ти будеш|what you.?ll|what you will|you will|get to do|work(ing)? on|duties|tasks|day.to.day|your role|your mission|impact|scope|обов.язк|завдання|задач|чим займатим|робитимеш|будете робити|потрібно робити|обязанност|задачи|чем заниматься/],
  ['role', /role|position|позиці|роль|вакансі|о роли|о вакансии/],
  ['about', /about|хто ми|напрям|our goals|company|who we are|our team|team|product|project|overview|mission|values|culture|про нас|про компанію|про проєкт|про проект|про продукт|команд|огляд|о компании|о проекте|о нас/],
]

export function classify(title: string): SectionKind {
  const t = title.toLowerCase()
  for (const [kind, re] of KIND_RULES) if (re.test(t)) return kind
  return 'other'
}

type Seg =
  | { t: 'heading'; text: string }
  | { t: 'line'; html: string; text: string }
  | { t: 'break' }
  | { t: 'block'; html: string }

const WRAPPERS = new Set(['DIV', 'SECTION', 'ARTICLE', 'BLOCKQUOTE', 'MAIN', 'HEADER', 'FOOTER', 'CENTER', 'SPAN', 'FONT'])
const BLOCKS = new Set(['P', 'UL', 'OL', 'DIV', 'SECTION', 'ARTICLE', 'BLOCKQUOTE', 'TABLE', 'PRE', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'HR'])
const BULLET = /^(?:\s|&nbsp;)*(?:[—–•·*▪●◦✓✔►▸➤→]|-(?=\s))(?:\s|&nbsp;)*/

const text = (n: Node) => (n.textContent ?? '').replace(/\s+/g, ' ').trim()

/** Уся видима частина рядка — жирна (або в заголовку). */
function boldOnly(container: HTMLElement): boolean {
  const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT)
  let any = false
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (!n.textContent?.trim()) continue
    let p = n.parentElement
    let bold = false
    while (p && p !== container) {
      if (/^(STRONG|B|H[1-6])$/.test(p.tagName)) bold = true
      p = p.parentElement
    }
    if (!bold) return false
    any = true
  }
  return any
}

function isHeadingLine(html: string, t: string): boolean {
  if (t.length < 2 || t.length > 80 || t.split(' ').length > 10) return false
  const box = document.createElement('div')
  box.innerHTML = html
  if (box.querySelector('a')) return false
  if (boldOnly(box)) return !/[.!,;]$/.test(t) // «Why join us?» — заголовок, речення з крапкою — ні
  // Нежирний рядок «Tech stack:» — теж заголовок, якщо короткий і без речень усередині.
  return /:$/.test(t) && t.length <= 60 && !/[.!?]/.test(t.slice(0, -1))
}

/** Абзац із <br> → окремі рядки; порожній рядок — розрив абзацу. */
function pushLines(nodes: Node[], out: Seg[]) {
  let buf: Node[] = []
  const flush = () => {
    const box = document.createElement('div')
    buf.forEach((n) => box.appendChild(n.cloneNode(true)))
    const t = text(box)
    if (t) out.push({ t: 'line', html: box.innerHTML.trim(), text: t })
    else if (out.length && out[out.length - 1].t !== 'break') out.push({ t: 'break' })
    buf = []
  }
  for (const n of nodes) {
    if (n.nodeName === 'BR') flush()
    else buf.push(n)
  }
  flush()
  out.push({ t: 'break' })
}

function collect(parent: Node, out: Seg[]) {
  let inline: Node[] = []
  const flushInline = () => {
    if (inline.length) pushLines(inline, out)
    inline = []
  }
  parent.childNodes.forEach((n) => {
    if (n.nodeType === Node.TEXT_NODE) {
      inline.push(n)
      return
    }
    if (n.nodeType !== Node.ELEMENT_NODE) return
    const el = n as HTMLElement
    const tag = el.tagName
    if (!BLOCKS.has(tag) && !WRAPPERS.has(tag)) {
      inline.push(n)
      return
    }
    flushInline()
    if (/^H[1-6]$/.test(tag)) {
      const t = text(el)
      if (t) out.push({ t: 'heading', text: t })
    } else if (tag === 'P') {
      pushLines(Array.from(el.childNodes), out)
    } else if (tag === 'UL' || tag === 'OL' || tag === 'TABLE' || tag === 'PRE') {
      if (text(el)) out.push({ t: 'block', html: el.outerHTML })
    } else if (tag === 'HR') {
      out.push({ t: 'break' })
    } else if (WRAPPERS.has(tag)) {
      // Обгортка з блоками всередині — розкриваємо; без блоків — це абзац.
      if (Array.from(el.children).some((c) => BLOCKS.has(c.tagName))) collect(el, out)
      else pushLines(Array.from(el.childNodes), out)
    }
  })
  flushInline()
}

/** Рядки секції → HTML: «— пункт» стають списком, решта — абзацами. */
function renderBody(segs: Seg[]): string {
  let html = ''
  let list: string[] = []
  const flushList = () => {
    if (list.length) html += `<ul>${list.map((li) => `<li>${li}</li>`).join('')}</ul>`
    list = []
  }
  for (const s of segs) {
    if (s.t === 'line' && BULLET.test(s.html) && s.text.length > 1) {
      list.push(s.html.replace(BULLET, ''))
      continue
    }
    flushList()
    if (s.t === 'line') html += `<p>${s.html}</p>`
    else if (s.t === 'block') html += s.html
  }
  flushList()
  return html
}

export function splitDescription(raw: string): DescSection[] {
  const doc = new DOMParser().parseFromString(sanitizeHtml(raw), 'text/html')
  const segs: Seg[] = []
  collect(doc.body, segs)

  const sections: { title: string; segs: Seg[] }[] = [{ title: '', segs: [] }]
  for (const s of segs) {
    if (s.t === 'heading' || (s.t === 'line' && isHeadingLine(s.html, s.text))) {
      const title = (s.t === 'heading' ? s.text : s.text).replace(/[:：]\s*$/, '').trim()
      sections.push({ title, segs: [] })
    } else {
      sections[sections.length - 1].segs.push(s)
    }
  }
  // Заголовок без тексту, за яким ідуть інші («Responsibilities» → «Backend», «Frontend»…),
  // лишається груповим заголовком, а підрозділи без власного типу переймають його тип.
  const out: DescSection[] = []
  let groupKind: SectionKind | null = null
  for (const sec of sections) {
    const html = renderBody(sec.segs)
    const own: SectionKind = sec.title ? classify(sec.title) : 'other'
    if (!html.trim()) {
      if (sec.title) {
        out.push({ title: sec.title, kind: own, html: '' })
        groupKind = own
      }
      continue
    }
    // Усередині групи «Про компанію» чи без типу — це підрозділ групи; інший тип починає новий розділ.
    const inGroup = groupKind !== null && (own === 'other' || own === 'about')
    const kind = inGroup ? groupKind! : own
    if (!inGroup) groupKind = null
    out.push({ title: sec.title, kind, html, sub: inGroup })
  }
  // Груповий заголовок у самому кінці без підрозділів не потрібен.
  while (out.length && !out[out.length - 1].html) out.pop()
  return out
}

const ICON: Record<SectionKind, string> = {
  about: '◎',
  role: '◇',
  responsibilities: '▸',
  requirements: '✓',
  nice: '+',
  stack: '⌘',
  offer: '★',
  process: '⋯',
  other: '•',
}

export default function VacancyDescription({ html, compact }: { html: string; compact?: boolean }) {
  const sections = useMemo(() => splitDescription(html || ''), [html])
  if (!sections.length) return <p className="muted">Опис відсутній — відкрий оригінал.</p>
  return (
    <div className={`vdesc ${compact ? 'compact' : ''}`}>
      {sections.map((s, i) =>
        s.title && !s.html ? (
          <div key={i} className={`vgroup k-${s.kind}`}>
            <span className="vsec-ico" aria-hidden>{ICON[s.kind]}</span>{s.title}
          </div>
        ) : s.title ? (
          <section key={i} className={`vsec k-${s.kind}`}>
            <div className="vsec-h">
              <span className="vsec-ico" aria-hidden>{ICON[s.kind]}</span>
              <span className="vsec-title">{s.title}</span>
              {!s.sub && KIND_LABEL[s.kind] && KIND_LABEL[s.kind].toLowerCase() !== s.title.toLowerCase() && (
                <span className="vsec-tag">{KIND_LABEL[s.kind]}</span>
              )}
            </div>
            <div className="vsec-body" dangerouslySetInnerHTML={{ __html: s.html }} />
          </section>
        ) : (
          <div key={i} className="vsec-intro" dangerouslySetInnerHTML={{ __html: s.html }} />
        ),
      )}
    </div>
  )
}
