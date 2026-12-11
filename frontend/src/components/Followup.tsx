import { useEffect, useState } from 'react'
import { api, type Contact, type Followup } from '../api'
import { useStore } from '../store'
import { ICopy, ISparkle } from '../icons'

/** Ім'я рекрутера замість {name}; без імені — просто «Hi,». */
export function personalize(text: string, c?: Contact | null) {
  const first = (c?.name ?? '').trim().split(/\s+/)[0] ?? ''
  const name = /^[\p{L}'-]{2,}$/u.test(first) ? first : ''
  return text.replace(/\s*\{name\}/g, name ? ` ${name}` : '')
}

const telegramHandle = (t: string) => t.replace(/^@|https?:\/\/t\.me\//g, '')

/** Кнопки зв'язку на картці рекрутера. Якщо є чернетка — текст іде в буфер, щоб одразу вставити в чат. */
export function ContactActions({ c, draft }: { c: Contact; draft: Followup | null }) {
  const { toast } = useStore()
  const message = draft ? personalize(draft.message, c) : ''
  const short = draft ? personalize(draft.short, c) : ''
  const copy = (text: string, what: string) => navigator.clipboard.writeText(text).then(() => toast(`${what} скопійовано — встав у чат`))

  const mailto = c.email
    ? `mailto:${c.email}` + (draft ? `?subject=${encodeURIComponent(draft.subject)}&body=${encodeURIComponent(message)}` : '')
    : ''

  return (
    <div className="row wrap contact-actions">
      {c.linkedin && (
        <a className="btn sm li" href={c.linkedin} target="_blank" rel="noreferrer"
          title={draft ? 'Відкрити профіль і скопіювати повідомлення' : 'Відкрити профіль у LinkedIn'}
          onClick={() => { if (message) copy(message, 'Повідомлення') }}>
          <b>in</b>LinkedIn
        </a>
      )}
      {c.email && (
        <a className="btn sm" href={mailto} title={draft ? 'Новий лист з темою й текстом чернетки' : c.email}>✉ Email</a>
      )}
      {c.telegram && (
        <a className="btn sm" href={`https://t.me/${telegramHandle(c.telegram)}`} target="_blank" rel="noreferrer"
          title={draft ? 'Відкрити чат і скопіювати повідомлення' : c.telegram}
          onClick={() => { if (message) copy(message, 'Повідомлення') }}>
          ✈ Telegram
        </a>
      )}
      {c.phone && <a className="btn sm" href={`tel:${c.phone.replace(/[^\d+]/g, '')}`}>☎ {c.phone}</a>}
      {draft && (
        <>
          <button className="btn ghost sm" onClick={() => copy(message, 'Повідомлення')}><ICopy size={13} />Повідомлення</button>
          {c.linkedin && short && (
            <button className="btn ghost sm" title="Нотатка до запиту на контакт у LinkedIn (до 300 символів)"
              onClick={() => copy(short, 'Запрошення')}><ICopy size={13} />Запрошення</button>
          )}
        </>
      )}
    </div>
  )
}

/** Чернетка follow-up для рекрутерів вакансії: написати агентом, поправити руками. */
export function FollowupDraft({ vacancyId, draft, aiEnabled, onChange }: {
  vacancyId: number; draft: Followup | null; aiEnabled: boolean; onChange: (f: Followup) => void
}) {
  const { toast } = useStore()
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(false)
  const [f, setF] = useState<Followup | null>(draft)
  useEffect(() => { setF(draft) }, [draft])

  const write = async () => {
    if (draft && !window.confirm('Переписати чернетку? Твої правки в ній пропадуть.')) return
    setBusy(true)
    try {
      const res = await api.writeFollowup(vacancyId)
      onChange(res)
      setOpen(true)
      toast('Чернетка готова — перевір і поправ перед відправкою')
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }

  const save = async () => {
    if (!f || !draft || (f.subject === draft.subject && f.message === draft.message && f.short === draft.short)) return
    try {
      onChange(await api.saveFollowup(vacancyId, f))
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  const shortLen = f?.short.length ?? 0
  return (
    <div className="followup">
      <div className="row">
        <button className="btn sm" disabled={busy || !aiEnabled} onClick={write}
          title={aiEnabled ? 'Агент напише повідомлення рекрутерам з урахуванням CV і вакансії' : 'Додай ключ Gemini або Claude у «Налаштуваннях»'}>
          <ISparkle size={14} />{busy ? 'Агент пише…' : draft ? 'Переписати follow-up' : 'Чернетка follow-up'}
        </button>
        {draft && (
          <button className="btn ghost sm" onClick={() => setOpen(!open)}>{open ? 'Сховати чернетку' : 'Показати чернетку'}</button>
        )}
      </div>
      {f && open && (
        <div className="followup-body">
          <p className="muted small">
            <code>{'{name}'}</code> заміниться іменем рекрутера, коли копіюєш повідомлення або відкриваєш Email з його картки.
          </p>
          <label className="label">Тема листа</label>
          <input className="input" value={f.subject} onChange={(e) => setF({ ...f, subject: e.target.value })} onBlur={save} />
          <label className="label">Повідомлення (LinkedIn, Telegram, email)</label>
          <textarea className="textarea" rows={8} value={f.message} onChange={(e) => setF({ ...f, message: e.target.value })} onBlur={save} />
          <label className="label">
            Запрошення в LinkedIn <span className={shortLen > 300 ? 'warn' : 'muted'}>{shortLen}/300</span>
          </label>
          <textarea className="textarea" rows={3} value={f.short} onChange={(e) => setF({ ...f, short: e.target.value })} onBlur={save} />
          {f.model && <div className="muted small" style={{ marginTop: 4 }}>Написала модель {f.model}</div>}
        </div>
      )}
    </div>
  )
}
