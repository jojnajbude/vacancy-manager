import { Fragment, useEffect, useState } from 'react'
import { api, type ParserRun } from '../api'
import { useStore } from '../store'
import { IRefresh } from '../icons'
import { dateTime } from '../util'

export default function ParsersPage() {
  const { toast, refresh, stats } = useStore()
  const [state, setState] = useState<{ running: boolean; interval: string; next_at: string; runs: ParserRun[] } | null>(null)
  const [openLog, setOpenLog] = useState<number | null>(null)
  const [goals, setGoals] = useState({ daily_applications: 8, daily_followups: 3 })

  const load = () => api.parserRuns().then(setState).catch((e) => toast(e.message, true))

  useEffect(() => { load(); api.goals().then(setGoals) }, [])
  // Поки парсер працює — опитуємо статус
  useEffect(() => {
    if (!state?.running) return
    const t = window.setInterval(() => api.parserRuns().then((s) => {
      setState(s)
      if (!s.running) refresh()
    }), 3000)
    return () => window.clearInterval(t)
  }, [state?.running, refresh])

  const run = async () => {
    try {
      await api.runParsers()
      toast('Парсер запущено: Djinni і DOU, зазвичай 1–3 хвилини')
      window.setTimeout(load, 800)
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  return (
    <div className="page" style={{ maxWidth: 1100 }}>
      <div className="grid2" style={{ marginBottom: 20 }}>
        <section className="panel">
          <h2>Парсери: Djinni, DOU</h2>
          <p className="muted small">
            Запускаються автоматично кожні {state?.interval.replace('h0m0s', ' год') ?? '4 год'}, беруть спеціалізації й рівні з фільтра.
            Решту фільтрів (місто, формат, стек) застосовує стрічка «Нові».
          </p>
          <p className="small">
            Знайдено всього: <b>{stats?.total_found ?? 0}</b> · підходять під фільтр: <b>{stats?.new_matching ?? 0}</b>
            <br />Наступний запуск: <b>{state?.next_at ? dateTime(state.next_at) : 'після першого запуску'}</b>
          </p>
          <button className="btn primary" disabled={state?.running} onClick={run}>
            <IRefresh size={16} />{state?.running ? 'Парсер працює…' : 'Запустити зараз'}
          </button>
        </section>
        <section className="panel">
          <h2>Денні цілі</h2>
          <p className="muted small">Для кілець «Статистика за сьогодні» на дошці.</p>
          <div className="row">
            <div className="field grow"><label className="label">Відгуків на день</label>
              <input className="input" type="number" min={0} value={goals.daily_applications}
                onChange={(e) => setGoals({ ...goals, daily_applications: Number(e.target.value) })} /></div>
            <div className="field grow"><label className="label">Фолоу-апів на день</label>
              <input className="input" type="number" min={0} value={goals.daily_followups}
                onChange={(e) => setGoals({ ...goals, daily_followups: Number(e.target.value) })} /></div>
          </div>
          <button className="btn sm" onClick={async () => { await api.saveGoals(goals); refresh(); toast('Цілі збережено') }}>Зберегти</button>
        </section>
      </div>

      <section className="panel">
        <h2 style={{ marginBottom: 12 }}>Історія запусків</h2>
        <table className="tbl">
          <thead><tr><th>Старт</th><th>Тривалість</th><th>Тригер</th><th>Результат</th><th>Знайдено</th><th>Нових</th><th></th></tr></thead>
          <tbody>
            {state?.runs.map((r) => {
              const dur = r.finished_at ? Math.round((new Date(r.finished_at).getTime() - new Date(r.started_at).getTime()) / 1000) : null
              return (
                <Fragment key={r.id}>
                  <tr>
                    <td>{dateTime(r.started_at)}</td>
                    <td className="muted">{dur !== null ? `${dur} с` : '…'}</td>
                    <td className="muted">{{ schedule: 'розклад', manual: 'вручну', startup: 'старт' }[r.trigger] ?? r.trigger}</td>
                    <td>{!r.finished_at ? <span className="status">працює</span>
                      : r.ok ? <span className="status interview">ок</span> : <span className="status rejected">помилка</span>}</td>
                    <td>{r.found}</td>
                    <td><b>{r.inserted}</b></td>
                    <td><button className="btn ghost sm" onClick={() => setOpenLog(openLog === r.id ? null : r.id)}>Лог</button></td>
                  </tr>
                  {openLog === r.id && <tr><td colSpan={7}><pre className="log">{r.log || '—'}</pre></td></tr>}
                </Fragment>
              )
            })}
            {!state?.runs.length && <tr><td colSpan={7} className="muted">Запусків ще не було.</td></tr>}
          </tbody>
        </table>
      </section>
    </div>
  )
}
