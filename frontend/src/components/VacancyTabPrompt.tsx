import { useState } from 'react'
import { useLocation } from 'react-router-dom'
import { api, type Vacancy } from '../api'
import { useStore } from '../store'
import { dismissClosedQuestion, useVacancyTab } from '../vacancyTab'
import { ICheck, ISend, IX } from '../icons'
import Modal from './Modal'
import ApplyDialog from './ApplyDialog'

/**
 * Ти закрив вкладку вакансії, яку відкрив наш сервіс, а рішення ще немає — питаємо, що там було.
 * У стрічці на цій самій вакансії питає сама стрічка (у панелі дій), тут — на всіх інших сторінках.
 */
export default function VacancyTabPrompt() {
  const { closedUndecided: t } = useVacancyTab()
  const { pathname } = useLocation()
  const { refresh, toast } = useStore()
  const [apply, setApply] = useState<Vacancy | null>(null)
  const [busy, setBusy] = useState(false)

  if (apply) {
    return <ApplyDialog vacancy={apply} onClose={() => setApply(null)} onDone={() => { setApply(null); refresh() }} />
  }
  if (!t || pathname === `/feed/${t.id}`) return null

  const setStatus = async (status: 'shortlist' | 'not_interested', msg: string) => {
    setBusy(true)
    try {
      await api.patchVacancy(t.id, { status }) // знімає питання і закриває вкладку
      refresh()
      toast(msg)
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }
  const applied = async () => {
    setBusy(true)
    try {
      setApply(await api.vacancy(t.id))
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title="Ти закрив сторінку вакансії" onClose={dismissClosedQuestion}>
      <p style={{ marginTop: -8 }}>
        <b>{t.title}</b>{t.company && <span className="muted"> · {t.company}</span>}
      </p>
      <p className="muted small">Що ти там зробив?</p>
      <div className="row wrap" style={{ marginTop: 16 }}>
        <button className="btn primary" disabled={busy} onClick={applied}><ICheck />Подався</button>
        <button className="btn" disabled={busy} onClick={() => setStatus('shortlist', 'Додано в «Буду подаватися»')}><ISend size={16} />Буду подаватися</button>
        <button className="btn" disabled={busy} onClick={() => setStatus('not_interested', 'Позначено як «Не цікаво»')}><IX />Не цікаво</button>
        <button className="btn ghost" disabled={busy} onClick={dismissClosedQuestion}>Ще нічого</button>
      </div>
    </Modal>
  )
}
