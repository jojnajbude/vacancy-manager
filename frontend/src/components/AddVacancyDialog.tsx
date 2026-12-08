import { useState } from 'react'
import { api, BOARD_COLUMNS, type Status } from '../api'
import { useStore } from '../store'
import Modal from './Modal'

/** «Зовнішня вакансія» — та, яку знайшов сам (LinkedIn, Telegram, сайт компанії). */
export default function AddVacancyDialog({ onClose }: { onClose: () => void }) {
  const { refresh, toast } = useStore()
  const [v, setV] = useState({ title: '', company: '', url: '', salary: '', notes: '', status: 'applied' as Status })
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (!v.title.trim()) return toast('Вкажи посаду', true)
    setBusy(true)
    try {
      await api.createVacancy(v)
      refresh()
      onClose()
    } catch (e) {
      toast((e as Error).message, true)
      setBusy(false)
    }
  }

  return (
    <Modal title="Зовнішня вакансія" onClose={onClose}>
      <div className="field"><label className="label">Посада *</label>
        <input className="input" autoFocus value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} placeholder="Front-end developer (React.js)" /></div>
      <div className="field"><label className="label">Компанія</label>
        <input className="input" value={v.company} onChange={(e) => setV({ ...v, company: e.target.value })} /></div>
      <div className="field"><label className="label">Посилання на вакансію</label>
        <input className="input" value={v.url} onChange={(e) => setV({ ...v, url: e.target.value })} placeholder="https://…" /></div>
      <div className="row">
        <div className="field grow"><label className="label">Зарплата</label>
          <input className="input" value={v.salary} onChange={(e) => setV({ ...v, salary: e.target.value })} /></div>
        <div className="field grow"><label className="label">Стадія</label>
          <select className="select" value={v.status} onChange={(e) => setV({ ...v, status: e.target.value as Status })}>
            {BOARD_COLUMNS.map((c) => <option key={c.status} value={c.status}>{c.label}</option>)}
          </select></div>
      </div>
      <div className="field"><label className="label">Нотатки</label>
        <textarea className="textarea" value={v.notes} onChange={(e) => setV({ ...v, notes: e.target.value })} /></div>
      <div className="row" style={{ justifyContent: 'flex-end' }}>
        <button className="btn ghost" onClick={onClose}>Скасувати</button>
        <button className="btn primary" disabled={busy} onClick={submit}>Додати</button>
      </div>
    </Modal>
  )
}
