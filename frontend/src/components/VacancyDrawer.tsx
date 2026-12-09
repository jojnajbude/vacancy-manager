import { useCallback, useEffect, useState } from 'react'
import { vacancyLinkClick } from '../vacancyTab'
import { api, SOURCE_LABEL, vacancySources, STATUS_LABEL, type Contact, type Doc, type Status, type VacancyDetail } from '../api'
import { useStore } from '../store'
import { IExternal, ISparkle, IStar, ITrash, IX } from '../icons'
import { dateTime, formatText, levelText, locationText } from '../util'
import TailoredDocs from './TailoredDocs'
import VacancyDescription from './VacancyDescription'

const STATUSES = Object.keys(STATUS_LABEL) as Status[]
const EMPTY_CONTACT = { name: '', role: 'Recruiter', email: '', telegram: '', linkedin: '', phone: '', notes: '' }

export default function VacancyDrawer({ id, onClose }: { id: number; onClose: () => void }) {
  const { refresh, toast, meta, version, enqueueTailor, jobFor } = useStore()
  const [v, setV] = useState<VacancyDetail | null>(null)
  const [cvs, setCvs] = useState<Doc[]>([])
  const [letters, setLetters] = useState<Doc[]>([])
  const [notes, setNotes] = useState('')
  const [contactForm, setContactForm] = useState<Partial<Contact> | null>(null)
  const [showDesc, setShowDesc] = useState(false)

  const load = useCallback(async () => {
    const [d, c, l] = await Promise.all([api.vacancy(id), api.documents('cv'), api.documents('cover_letter')])
    setV(d)
    setNotes(d.notes)
    const mine = (x: Doc) => x.vacancy_id === null || x.vacancy_id === id
    setCvs(c.filter(mine))
    setLetters(l.filter(mine))
  }, [id])

  useEffect(() => { load().catch((e) => toast(e.message, true)) }, [load, toast, version])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && !contactForm && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose, contactForm])

  if (!v) return <><div className="overlay" onClick={onClose} /><aside className="drawer" /></>

  const patch = async (p: Parameters<typeof api.patchVacancy>[1]) => {
    try {
      await api.patchVacancy(v.id, p)
      await load()
      refresh()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  const saveContact = async () => {
    if (!contactForm) return
    try {
      if (contactForm.id) await api.updateContact(contactForm as Contact)
      else await api.addContact(v.id, contactForm)
      setContactForm(null)
      await load()
      refresh()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  const queued = jobFor(v.id)

  const remove = async () => {
    if (!window.confirm(`Видалити вакансію «${v.company || v.title}» назавжди?`)) return
    await api.deleteVacancy(v.id)
    refresh()
    onClose()
  }

  const loc = [locationText(v), formatText(v), levelText(v.level), v.salary].filter(Boolean).join(' · ')

  return (
    <>
      <div className="overlay" onClick={onClose} />
      <aside className="drawer">
        <div className="drawer-h">
          <div className="grow">
            <div className="small muted">{v.company || '—'} · {vacancySources(v).map((s) => SOURCE_LABEL[s.source] ?? s.source).join(', ')}</div>
            <h2>{v.title}</h2>
          </div>
          <button className="icon-btn" title={v.starred ? 'Прибрати із збережених' : 'Зберегти'} onClick={() => patch({ starred: !v.starred })}>
            <IStar size={20} filled={v.starred} />
          </button>
          <button className="icon-btn" onClick={onClose}><IX size={20} /></button>
        </div>
        <div className="drawer-b">
          {loc && <p className="muted" style={{ marginTop: 0 }}>{loc}</p>}
          <div className="row wrap" style={{ marginBottom: 22 }}>
            {vacancySources(v).length > 1
              ? vacancySources(v).map((s) => s.url && (
                <a key={s.source} className="btn sm" href={s.url} target="_blank" rel="noreferrer" onClick={vacancyLinkClick({ id: v.id, title: v.title, company: v.company, url: s.url })} title="Та сама вакансія на іншому сайті: обери, куди подаватися">
                  {SOURCE_LABEL[s.source] ?? s.source}{s.count > 1 ? ` ×${s.count}` : ''} <IExternal size={14} /></a>))
              : v.url && <a className="btn sm" href={v.url} target="_blank" rel="noreferrer" onClick={vacancyLinkClick({ id: v.id, title: v.title, company: v.company, url: v.url })}>Оригінал вакансії <IExternal size={14} /></a>}
            <select className="select" style={{ width: 'auto' }} value={v.status} onChange={(e) => patch({ status: e.target.value as Status })}>
              {STATUSES.map((s) => <option key={s} value={s}>{STATUS_LABEL[s]}</option>)}
            </select>
          </div>

          <div className="section">
            <h3>Що надіслав</h3>
            <div className="row">
              <div className="grow">
                <label className="label">Резюме</label>
                <select className="select" value={v.resume_id ?? ''}
                  onChange={(e) => patch(e.target.value ? { resume_id: Number(e.target.value) } : { clear_resume: true })}>
                  <option value="">— не вказано —</option>
                  {cvs.map((d) => <option key={d.id} value={d.id}>{d.title}{d.original ? ' (оригінал)' : ''}</option>)}
                </select>
              </div>
              <div className="grow">
                <label className="label">Супровідний лист</label>
                <select className="select" value={v.cover_letter_id ?? ''}
                  onChange={(e) => patch(e.target.value ? { cover_letter_id: Number(e.target.value) } : { clear_cover_letter: true })}>
                  <option value="">— без листа —</option>
                  {letters.map((d) => <option key={d.id} value={d.id}>{d.title}</option>)}
                </select>
              </div>
            </div>
          </div>

          <div className="section">
            <div className="row" style={{ marginBottom: 10 }}>
              <h3 style={{ margin: 0 }} className="grow">Під цю вакансію</h3>
              <button className="btn sm" disabled={!!queued || !meta?.ai_enabled} onClick={() => enqueueTailor(v.id)}
                title={meta?.ai_enabled ? 'Адаптація йде у фоні: можна закрити вакансію й працювати далі' : 'Додай GEMINI_API_KEY у .env'}>
                <ISparkle size={14} />{queued ? (queued.job.status === 'running' ? 'Агент пише…' : `У черзі (${queued.place})`) : 'Адаптувати CV'}
              </button>
            </div>
            <TailoredDocs docs={v.documents} onChange={load} />
          </div>

          <div className="section">
            <h3>Контакти рекрутерів</h3>
            {v.contacts.map((c) => (
              <div className="contact" key={c.id}>
                <div className="row">
                  <b className="grow">{c.name || 'Без імені'} <span className="muted small">{c.role}</span></b>
                  <button className="btn ghost sm" onClick={() => setContactForm(c)}>Змінити</button>
                  <button className="btn ghost sm icon" onClick={async () => { await api.deleteContact(c.id); load(); refresh() }}><ITrash size={14} /></button>
                </div>
                <div className="row wrap muted small" style={{ marginTop: 4 }}>
                  {c.email && <a href={`mailto:${c.email}`}>{c.email}</a>}
                  {c.telegram && <a href={`https://t.me/${c.telegram.replace(/^@|https?:\/\/t\.me\//g, '')}`} target="_blank" rel="noreferrer">{c.telegram}</a>}
                  {c.linkedin && <a href={c.linkedin} target="_blank" rel="noreferrer">LinkedIn</a>}
                  {c.phone && <span>{c.phone}</span>}
                </div>
                {c.notes && <div className="small" style={{ marginTop: 4 }}>{c.notes}</div>}
              </div>
            ))}
            {contactForm ? (
              <div className="contact">
                <div className="row" style={{ marginBottom: 8 }}>
                  <input className="input" placeholder="Ім'я" value={contactForm.name ?? ''} onChange={(e) => setContactForm({ ...contactForm, name: e.target.value })} />
                  <input className="input" placeholder="Роль" value={contactForm.role ?? ''} onChange={(e) => setContactForm({ ...contactForm, role: e.target.value })} />
                </div>
                <div className="row" style={{ marginBottom: 8 }}>
                  <input className="input" placeholder="Email" value={contactForm.email ?? ''} onChange={(e) => setContactForm({ ...contactForm, email: e.target.value })} />
                  <input className="input" placeholder="@telegram" value={contactForm.telegram ?? ''} onChange={(e) => setContactForm({ ...contactForm, telegram: e.target.value })} />
                </div>
                <div className="row" style={{ marginBottom: 8 }}>
                  <input className="input" placeholder="LinkedIn URL" value={contactForm.linkedin ?? ''} onChange={(e) => setContactForm({ ...contactForm, linkedin: e.target.value })} />
                  <input className="input" placeholder="Телефон" value={contactForm.phone ?? ''} onChange={(e) => setContactForm({ ...contactForm, phone: e.target.value })} />
                </div>
                <input className="input" placeholder="Нотатка" value={contactForm.notes ?? ''} onChange={(e) => setContactForm({ ...contactForm, notes: e.target.value })} />
                <div className="row" style={{ justifyContent: 'flex-end', marginTop: 10 }}>
                  <button className="btn ghost sm" onClick={() => setContactForm(null)}>Скасувати</button>
                  <button className="btn primary sm" onClick={saveContact}>Зберегти</button>
                </div>
              </div>
            ) : (
              <button className="btn sm" onClick={() => setContactForm({ ...EMPTY_CONTACT })}>+ Додати контакт</button>
            )}
          </div>

          <div className="section">
            <h3>Нотатки</h3>
            <textarea className="textarea" placeholder="Що питали, домовленості, зарплатні очікування…" value={notes}
              onChange={(e) => setNotes(e.target.value)} onBlur={() => notes !== v.notes && patch({ notes })} />
          </div>

          <div className="section">
            <h3>Історія</h3>
            <div className="hist">Знайдено: {dateTime(v.found_at)}</div>
            {v.history.map((h, i) => (
              <div className="hist" key={i}>{dateTime(h.at)} — {h.from ? `${STATUS_LABEL[h.from as Status] ?? h.from} → ` : ''}{STATUS_LABEL[h.to as Status] ?? h.to}</div>
            ))}
          </div>

          {v.description && (
            <div className="section">
              <button className="btn sm ghost" onClick={() => setShowDesc(!showDesc)}>{showDesc ? 'Сховати опис' : 'Показати опис вакансії'}</button>
              {showDesc && <div style={{ marginTop: 12 }}><VacancyDescription html={v.description} compact /></div>}
            </div>
          )}

          <button className="btn sm danger ghost" onClick={remove}><ITrash size={14} />Видалити вакансію</button>
        </div>
      </aside>
    </>
  )
}
