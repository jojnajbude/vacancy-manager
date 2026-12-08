import { LEVEL_LABEL, type Vacancy } from './api'

export function ddmm(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  return `${String(d.getDate()).padStart(2, '0')}.${String(d.getMonth() + 1).padStart(2, '0')}`
}

export function dateTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  return d.toLocaleString('uk-UA', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })
}

export function ago(iso: string): string {
  if (!iso) return ''
  const diff = Date.now() - new Date(iso).getTime()
  const h = Math.floor(diff / 3_600_000)
  if (h < 1) return 'щойно'
  if (h < 24) return `${h} год тому`
  const d = Math.floor(h / 24)
  if (d < 30) return `${d} д тому`
  return ddmm(iso)
}

export function levelText(level: string): string {
  return level.split('/').filter(Boolean).map((l) => LEVEL_LABEL[l] ?? l).join(' / ')
}

export function formatText(v: Vacancy): string {
  if (v.remote && v.office) return 'Офіс / віддалено'
  if (v.remote) return 'Віддалено'
  if (v.office) return 'Офіс'
  return ''
}

export function locationText(v: Vacancy): string {
  const parts = [...v.cities]
  if (v.country && !parts.length) parts.push(v.country)
  else if (v.country && v.country !== 'Ukraine') parts.push(v.country)
  else if (v.country === 'Ukraine' && parts.length) parts.push('Ukraine')
  return parts.join(', ')
}

// Опис вакансії приходить HTML-ом зі сторонніх сайтів — прибираємо все виконуване.
export function sanitizeHtml(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('script, style, iframe, object, embed, form, link, meta').forEach((el) => el.remove())
  doc.querySelectorAll('*').forEach((el) => {
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase()
      if (name.startsWith('on') || name === 'style' || name === 'class' || name === 'id') el.removeAttribute(attr.name)
      if ((name === 'href' || name === 'src') && /^\s*javascript:/i.test(attr.value)) el.removeAttribute(attr.name)
    }
    if (el.tagName === 'A') {
      el.setAttribute('target', '_blank')
      el.setAttribute('rel', 'noopener noreferrer')
    }
  })
  return doc.body.innerHTML
}

export function cls(...xs: (string | false | null | undefined)[]): string {
  return xs.filter(Boolean).join(' ')
}

/** YYYY-MM-DD у локальному часовому поясі (toISOString дав би UTC). */
export function localDate(offsetDays = 0): string {
  const d = new Date()
  d.setDate(d.getDate() + offsetDays)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
