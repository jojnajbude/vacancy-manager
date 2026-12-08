import { useEffect, useState } from 'react'
import { api, type Doc, type Vacancy } from '../api'
import { useStore } from '../store'
import Modal from './Modal'
import { localDate } from '../util'


/** «Так, я подався»: фіксуємо, яке CV і лист пішли, контакт рекрутера і нагадування про фолоу-ап. */
export default function ApplyDialog({ vacancy, onClose, onDone }: { vacancy: Vacancy; onClose: () => void; onDone: () => void }) {
  const { toast } = useStore()
  const [cvs, setCvs] = useState<Doc[]>([])
  const [letters, setLetters] = useState<Doc[]>([])
  const [resumeId, setResumeId] = useState<number | ''>('')
  const [letterId, setLetterId] = useState<number | ''>('')
  const [recruiter, setRecruiter] = useState({ name: '', contact: '' })
  const [remind, setRemind] = useState(true)
  const [days, setDays] = useState(5)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    Promise.all([api.documents('cv'), api.documents('cover_letter')]).then(([c, l]) => {
      const mine = (d: Doc) => d.vacancy_id === null || d.vacancy_id === vacancy.id
      const cv = c.filter(mine)
      const lt = l.filter(mine)
      setCvs(cv)
      setLetters(lt)
      const tailored = cv.find((d) => d.vacancy_id === vacancy.id)
      setResumeId((tailored ?? cv.find((d) => d.original) ?? cv[0])?.id ?? '')
      setLetterId(lt.find((d) => d.vacancy_id === vacancy.id)?.id ?? '')
    })
  }, [vacancy.id])

  const submit = async () => {
    setBusy(true)
    try {
      await api.patchVacancy(vacancy.id, {
        status: 'applied',
        ...(resumeId ? { resume_id: resumeId } : {}),
        ...(letterId ? { cover_letter_id: letterId } : {}),
      })
      if (recruiter.name || recruiter.contact) {
        const c = recruiter.contact.trim()
        await api.addContact(vacancy.id, {
          name: recruiter.name,
          role: 'Recruiter',
          email: c.includes('@') && !c.startsWith('@') ? c : '',
          telegram: c.startsWith('@') || c.includes('t.me') ? c : '',
          linkedin: c.includes('linkedin') ? c : '',
        })
      }
      if (remind) {
        await api.addTask({ title: `Фолоу-ап: ${vacancy.company || vacancy.title}`, due_date: localDate(days), vacancy_id: vacancy.id })
      }
      toast(`Відгук на «${vacancy.company || vacancy.title}» додано на дошку`)
      onDone()
    } catch (e) {
      toast((e as Error).message, true)
      setBusy(false)
    }
  }

  return (
    <Modal title="Ти подався — що надіслав?" onClose={onClose}>
      <div className="field">
        <label className="label">Резюме</label>
        <select className="select" value={resumeId} onChange={(e) => setResumeId(e.target.value ? Number(e.target.value) : '')}>
          <option value="">— не вказувати —</option>
          {cvs.map((d) => (
            <option key={d.id} value={d.id}>{d.title}{d.original ? ' (оригінал)' : d.vacancy_id ? ' (під цю вакансію)' : ''}</option>
          ))}
        </select>
        {!cvs.length && <p className="small dim">Завантаж CV на сторінці «Мої CV», щоб обирати його тут.</p>}
      </div>
      <div className="field">
        <label className="label">Супровідний лист</label>
        <select className="select" value={letterId} onChange={(e) => setLetterId(e.target.value ? Number(e.target.value) : '')}>
          <option value="">— без листа —</option>
          {letters.map((d) => <option key={d.id} value={d.id}>{d.title}</option>)}
        </select>
      </div>
      <div className="field">
        <label className="label">Рекрутер (якщо відомий)</label>
        <div className="row">
          <input className="input" placeholder="Ім'я" value={recruiter.name} onChange={(e) => setRecruiter({ ...recruiter, name: e.target.value })} />
          <input className="input" placeholder="@telegram, email або LinkedIn" value={recruiter.contact}
            onChange={(e) => setRecruiter({ ...recruiter, contact: e.target.value })} />
        </div>
      </div>
      <label className="row small" style={{ marginBottom: 20 }}>
        <input type="checkbox" checked={remind} onChange={(e) => setRemind(e.target.checked)} />
        Нагадати про фолоу-ап через
        <input className="input" type="number" min={1} max={30} value={days} style={{ width: 64, padding: '4px 8px' }}
          onChange={(e) => setDays(Number(e.target.value) || 5)} />
        днів
      </label>
      <div className="row" style={{ justifyContent: 'flex-end' }}>
        <button className="btn ghost" onClick={onClose}>Скасувати</button>
        <button className="btn primary" disabled={busy} onClick={submit}>Зберегти відгук</button>
      </div>
    </Modal>
  )
}
