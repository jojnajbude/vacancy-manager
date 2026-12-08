// Структурований профіль CV (форма на сторінці «Мої CV») і генерація з нього
// Markdown-тексту в тій самій структурі, що й адаптовані CV (див. prompt cv_structure).

export interface CvLink { label: string; url: string }
export interface CvJob { title: string; company: string; location: string; start: string; end: string; tech: string; bullets: string[] }
export interface CvProject { name: string; role: string; url: string; start: string; end: string; tech: string; bullets: string[] }
export interface CvSkill { group: string; items: string }
export interface CvEdu { degree: string; institution: string; location: string; start: string; end: string }
export interface CvCert { name: string; issuer: string; year: string; url: string }
export interface CvLang { language: string; level: string }

export interface CvProfile {
  name: string; title: string; location: string; phone: string; email: string
  links: CvLink[]; summary: string
  experience: CvJob[]; projects: CvProject[]; skills: CvSkill[]
  education: CvEdu[]; certifications: CvCert[]; languages: CvLang[]
}

export const LANG_LEVELS = ['Native', 'C2', 'C1', 'B2', 'B1', 'A2', 'A1']

export const emptyJob = (): CvJob => ({ title: '', company: '', location: '', start: '', end: '', tech: '', bullets: [''] })
export const emptyProject = (): CvProject => ({ name: '', role: '', url: '', start: '', end: '', tech: '', bullets: [''] })
export const emptyEdu = (): CvEdu => ({ degree: '', institution: '', location: '', start: '', end: '' })
export const emptyCert = (): CvCert => ({ name: '', issuer: '', year: '', url: '' })

export const emptyProfile = (): CvProfile => ({
  name: '', title: '', location: '', phone: '', email: '', links: [{ label: 'LinkedIn', url: '' }], summary: '',
  experience: [emptyJob()], projects: [], skills: [{ group: '', items: '' }],
  education: [emptyEdu()], certifications: [], languages: [{ language: 'English', level: 'C1' }, { language: 'Ukrainian', level: 'Native' }],
})

const s = (v: unknown) => (typeof v === 'string' ? v : v == null ? '' : String(v))
const arr = (v: unknown): any[] => (Array.isArray(v) ? v : [])
const strs = (v: unknown) => arr(v).map(s)

// Привести будь-який JSON (з бази чи від моделі) до повного профілю.
export function normalizeProfile(raw: any): CvProfile {
  const r = raw && typeof raw === 'object' ? raw : {}
  return {
    name: s(r.name), title: s(r.title), location: s(r.location), phone: s(r.phone), email: s(r.email),
    links: arr(r.links).map((l) => ({ label: s(l?.label), url: s(l?.url) })),
    summary: s(r.summary),
    experience: arr(r.experience).map((j) => ({ title: s(j?.title), company: s(j?.company), location: s(j?.location), start: s(j?.start), end: s(j?.end), tech: s(j?.tech), bullets: strs(j?.bullets) })),
    projects: arr(r.projects).map((p) => ({ name: s(p?.name), role: s(p?.role), url: s(p?.url), start: s(p?.start), end: s(p?.end), tech: s(p?.tech), bullets: strs(p?.bullets) })),
    skills: arr(r.skills).map((k) => ({ group: s(k?.group), items: s(k?.items) })),
    education: arr(r.education).map((e) => ({ degree: s(e?.degree), institution: s(e?.institution), location: s(e?.location), start: s(e?.start), end: s(e?.end) })),
    certifications: arr(r.certifications).map((c) => ({ name: s(c?.name), issuer: s(c?.issuer), year: s(c?.year), url: s(c?.url) })),
    languages: arr(r.languages).map((l) => ({ language: s(l?.language), level: s(l?.level) })),
  }
}

const t = (v: string) => v.trim()
const join = (parts: string[], sep: string) => parts.map(t).filter(Boolean).join(sep)
const range = (a: string, b: string) => join([a, b], ' – ')
const fullUrl = (u: string) => (/^https?:\/\//i.test(u) ? u : `https://${u}`)

// Markdown для агента. Порожні секції пропускаються.
export function profileToMarkdown(p: CvProfile): string {
  const out: string[] = []
  const links = p.links.filter((l) => t(l.url)).map((l) => `[${t(l.label) || t(l.url)}](${fullUrl(t(l.url))})`)
  out.push(`# ${t(p.name)}`)
  if (t(p.title)) out.push(t(p.title))
  const contact = join([p.location, p.phone, p.email, ...links], ' | ')
  if (contact) out.push(contact)

  if (t(p.summary)) out.push('', '## Summary', t(p.summary))

  const block = (head: string, meta: string, tech: string, bullets: string[]) => {
    out.push('', `### ${head}`)
    if (meta) out.push(`*${meta}*`)
    if (t(tech)) out.push(`Technologies: ${t(tech)}`)
    for (const b of bullets.map(t).filter(Boolean)) out.push(`- ${b}`)
  }

  const jobs = p.experience.filter((j) => t(j.title) || t(j.company))
  if (jobs.length) {
    out.push('', '## Experience')
    for (const j of jobs) block(join([j.title, j.company], ' — '), join([j.location, range(j.start, j.end)], ' | '), j.tech, j.bullets)
  }

  const projects = p.projects.filter((x) => t(x.name))
  if (projects.length) {
    out.push('', '## Projects')
    for (const x of projects) {
      const name = t(x.url) ? `[${t(x.name)}](${fullUrl(t(x.url))})` : t(x.name)
      block(join([name, x.role], ' — '), range(x.start, x.end), x.tech, x.bullets)
    }
  }

  const skills = p.skills.filter((k) => t(k.items))
  if (skills.length) {
    out.push('', '## Skills')
    for (const k of skills) out.push(t(k.group) ? `- **${t(k.group)}:** ${t(k.items)}` : `- ${t(k.items)}`)
  }

  const edu = p.education.filter((e) => t(e.degree) || t(e.institution))
  if (edu.length) {
    out.push('', '## Education')
    for (const e of edu) {
      out.push('', `### ${join([e.degree, e.institution], ' — ')}`)
      const meta = join([e.location, range(e.start, e.end)], ' | ')
      if (meta) out.push(`*${meta}*`)
    }
  }

  const certs = p.certifications.filter((c) => t(c.name))
  if (certs.length) {
    out.push('', '## Certifications')
    for (const c of certs) {
      const name = t(c.url) ? `[${t(c.name)}](${fullUrl(t(c.url))})` : t(c.name)
      out.push(`- ${join([name, c.issuer, c.year], ' — ')}`)
    }
  }

  const langs = p.languages.filter((l) => t(l.language))
  if (langs.length) {
    out.push('', '## Languages')
    for (const l of langs) out.push(t(l.level) ? `- **${t(l.language)}:** ${t(l.level)}` : `- **${t(l.language)}**`)
  }
  return out.join('\n').replace(/\n{3,}/g, '\n\n').trim() + '\n'
}
