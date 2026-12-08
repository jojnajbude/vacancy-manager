import { useEffect, useMemo, useState } from 'react'
import { api, type TailorJob } from '../api'
import { useStore } from '../store'
import { IRefresh } from '../icons'
import { dateTime } from '../util'
import VacancyDrawer from '../components/VacancyDrawer'

const STATUS: Record<TailorJob['status'], string> = {
  queued: 'У черзі', running: 'Працює', done: 'Готово', error: 'Помилка',
}
const KIND: Record<TailorJob['kind'], string> = { tailor: 'CV і лист', company: 'Оцінка компанії' }

/** Скільки тривала задача: від старту до кінця. */
function duration(j: TailorJob): string {
  if (!j.started_at || !j.finished_at) return ''
  const s = Math.round((Date.parse(j.finished_at) - Date.parse(j.started_at)) / 1000)
  if (!(s >= 0)) return ''
  return s < 60 ? `${s} с` : `${Math.floor(s / 60)} хв ${s % 60} с`
}

/** «Історія агента»: усі задачі, зокрема прибрані зі сповіщень кнопкою Clear all. */
export default function AgentHistoryPage() {
  const { toast, jobs: live, reloadJobs } = useStore()
  const [items, setItems] = useState<TailorJob[]>([])
  const [loaded, setLoaded] = useState(false)
  const [kind, setKind] = useState('')
  const [status, setStatus] = useState('')
  const [q, setQ] = useState('')
  const [openId, setOpenId] = useState<number | null>(null)

  const load = () => api.tailorHistory().then((d) => { setItems(d); setLoaded(true) }).catch((e) => toast((e as Error).message, true))
  // Перечитуємо, коли змінюється жива черга (задача стартувала, завершилась).
  const liveKey = live.map((j) => `${j.id}:${j.status}`).join(',')
  useEffect(() => { load() }, [liveKey])

  const rows = useMemo(() => {
    const needle = q.trim().toLowerCase()
    return items.filter((j) =>
      (!kind || j.kind === kind) && (!status || j.status === status) &&
      (!needle || `${j.title} ${j.company} ${j.model} ${j.error}`.toLowerCase().includes(needle)))
  }, [items, kind, status, q])

  const counts = useMemo(() => {
    const c = { done: 0, error: 0, active: 0 }
    for (const j of items) j.status === 'done' ? c.done++ : j.status === 'error' ? c.error++ : c.active++
    return c
  }, [items])

  const retry = async (j: TailorJob) => {
    try {
      await api.retryTailorJob(j.id)
      reloadJobs()
      load()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  return (
    <div className="page allv">
      <div className="row" style={{ marginBottom: 12 }}>
        <h2 className="grow" style={{ margin: 0 }}>Історія агента</h2>
        <span className="small dim">Усього {items.length}: готово {counts.done}, помилок {counts.error}, у роботі {counts.active}</span>
      </div>
      <div className="allv-bar">
        <input className="input" style={{ width: 260 }} placeholder="Пошук: вакансія, компанія, модель, помилка" value={q} onChange={(e) => setQ(e.target.value)} />
        <select className="select" value={kind} onChange={(e) => setKind(e.target.value)}>
          <option value="">Усі задачі</option>
          <option value="tailor">CV і лист</option>
          <option value="company">Оцінка компанії</option>
        </select>
        <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">Будь-який статус</option>
          {Object.entries(STATUS).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
        </select>
        <span className="small dim">Показано {rows.length}</span>
      </div>

      <div className="tbl-wrap">
        <table className="tbl">
          <thead>
            <tr><th>#</th><th>Задача</th><th>Вакансія</th><th>Компанія</th><th>Статус</th><th>Модель</th><th>Створено</th><th>Завершено</th><th>Тривалість</th><th /></tr>
          </thead>
          <tbody>
            {rows.map((j) => (
              <tr key={j.id}>
                <td className="dim nowrap">{j.id}</td>
                <td className="nowrap">{KIND[j.kind]}</td>
                <td className="title clickable" title="Відкрити вакансію" onClick={() => setOpenId(j.vacancy_id)}>{j.title}</td>
                <td className="strong">{j.company || j.company_key}</td>
                <td>
                  <span className={`tq-st ${j.status}`}>{STATUS[j.status]}</span>
                  {j.status === 'error' && <div className="small dim" style={{ maxWidth: 280 }}>{j.error}</div>}
                </td>
                <td className="nowrap small">{j.model}</td>
                <td className="nowrap small">{dateTime(j.created_at)}</td>
                <td className="nowrap small">{j.finished_at ? dateTime(j.finished_at) : ''}</td>
                <td className="nowrap small">{duration(j)}</td>
                <td className="actions">
                  {j.status === 'error' && <button className="btn ghost sm icon" title="Спробувати ще раз" onClick={() => retry(j)}><IRefresh size={14} /></button>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {loaded && !rows.length && <p className="small dim" style={{ padding: 16 }}>Задач немає.</p>}
      </div>
      {openId !== null && <VacancyDrawer id={openId} onClose={() => setOpenId(null)} />}
    </div>
  )
}
